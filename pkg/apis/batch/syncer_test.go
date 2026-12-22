//nolint:staticcheck // RadixDeploymentSpec.AppName is deprecated but still used by these tests
package batch

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	certfake "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/fake"
	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/securitycontext"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/clock"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	fakeradix "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	"github.com/stretchr/testify/suite"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/runtime"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/controller-runtime/pkg/client"
	secretproviderfake "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned/fake"
)

type syncerTestSuite struct {
	suite.Suite
	kubeClient    *fake.Clientset
	radixClient   *fakeradix.Clientset
	kubeUtil      *kube.Kube
	dynamicClient client.Client
	certClient    *certfake.Clientset
	kedaClient    *kedafake.Clientset
}

func TestSyncerTestSuite(t *testing.T) {
	suite.Run(t, new(syncerTestSuite))
}

func (s *syncerTestSuite) createSyncer(forJob *radixv1.RadixBatch, cfg config.Config, options ...SyncerOption) Syncer {
	defaultRR := utils.ARadixRegistration().BuildRR()
	// A RadixBatch always lives in an environment namespace of the application
	s.createNamespace(forJob.GetNamespace(), defaultRR.GetName())

	return NewSyncer(s.kubeClient, s.kubeUtil, s.radixClient, defaultRR, forJob, cfg, options...)
}

// createNamespace creates the namespace with the radix-app label, unless it exists
func (s *syncerTestSuite) createNamespace(namespace, appName string) {
	ns := &corev1.Namespace{Name: namespace, Labels: map[string]string{kube.RadixAppLabel: appName}}
	if _, err := s.kubeClient.CoreV1().Namespaces().Create(context.Background(), ns, metav1.CreateOptions{}); !k8serrors.IsAlreadyExists(err) {
		s.Require().NoError(err)
	}
}

func (s *syncerTestSuite) applyRadixDeploymentEnvVarsConfigMaps(kubeUtil *kube.Kube, rd *radixv1.RadixDeployment) map[string]*corev1.ConfigMap {
	envVarConfigMapsMap := map[string]*corev1.ConfigMap{}
	for _, deployComponent := range rd.Spec.Components {
		envVarConfigMapsMap[deployComponent.GetName()] = s.ensurePopulatedEnvVarsConfigMaps(kubeUtil, rd, &deployComponent)
	}
	for _, deployJoyComponent := range rd.Spec.Jobs {
		envVarConfigMapsMap[deployJoyComponent.GetName()] = s.ensurePopulatedEnvVarsConfigMaps(kubeUtil, rd, &deployJoyComponent)
	}
	return envVarConfigMapsMap
}

func (s *syncerTestSuite) ensurePopulatedEnvVarsConfigMaps(kubeUtil *kube.Kube, rd *radixv1.RadixDeployment, deployComponent radixv1.RadixCommonDeployComponent) *corev1.ConfigMap {
	initialEnvVarsConfigMap, _, _ := kubeUtil.GetOrCreateEnvVarsConfigMapAndMetadataMap(context.Background(), rd.GetNamespace(),
		rd.Spec.AppName, deployComponent.GetName()) //nolint:staticcheck
	desiredConfigMap := initialEnvVarsConfigMap.DeepCopy()
	for envVarName, envVarValue := range deployComponent.GetEnvironmentVariables() {
		if strings.HasPrefix(envVarName, "RADIX_") {
			continue
		}
		desiredConfigMap.Data[envVarName] = envVarValue
	}
	err := kubeUtil.ApplyConfigMap(context.Background(), rd.GetNamespace(), initialEnvVarsConfigMap, desiredConfigMap)
	s.Require().NoError(err)

	return desiredConfigMap
}

func (s *syncerTestSuite) SetupTest() {
	s.setupTest()
}

func (s *syncerTestSuite) SetupSubTest() {
	s.setupTest()
}

func (s *syncerTestSuite) setupTest() {
	s.kubeClient = fake.NewSimpleClientset()
	s.radixClient = fakeradix.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	s.kedaClient = kedafake.NewSimpleClientset()
	s.dynamicClient = test.CreateClient()
	s.certClient = certfake.NewSimpleClientset()
	s.kubeUtil, _ = kube.New(s.kubeClient, s.radixClient, s.kedaClient, secretproviderfake.NewSimpleClientset())
}

func (s *syncerTestSuite) Test_ReconcileStatus() {
	rd := &radixv1.RadixDeployment{
		Name: "any-rd", Namespace: "any-ns",
		Spec: radixv1.RadixDeploymentSpec{
			Jobs: []radixv1.RadixDeployJobComponent{
				{Name: "job"},
			},
		},
	}
	rd, err := s.radixClient.RadixV1().RadixDeployments(rd.Namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	rb := &radixv1.RadixBatch{
		Name: "any-name", Namespace: rd.Namespace, Generation: 42,
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{
					Name: rd.Name,
				},
				Job: "job",
			},
		},
	}
	rb, err = s.radixClient.RadixV1().RadixBatches(rb.Namespace).Create(context.Background(), rb, metav1.CreateOptions{})
	s.Require().NoError(err)

	// First sync sets status
	expectedGen := rb.Generation
	sut := s.createSyncer(rb, config.Config{})
	err = sut.OnSync(context.Background())
	s.Require().NoError(err)
	rb, err = s.radixClient.RadixV1().RadixBatches(rb.Namespace).Get(context.Background(), rb.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(radixv1.RadixBatchReconcileSucceeded, rb.Status.ReconcileStatus)
	s.Empty(rb.Status.Message)
	s.Equal(expectedGen, rb.Status.ObservedGeneration)
	s.False(rb.Status.Reconciled.IsZero())

	// Second sync with updated generation
	rb.Generation++
	expectedGen = rb.Generation
	sut = s.createSyncer(rb, config.Config{})
	err = sut.OnSync(context.Background())
	s.Require().NoError(err)
	rb, err = s.radixClient.RadixV1().RadixBatches(rb.Namespace).Get(context.Background(), rb.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(radixv1.RadixBatchReconcileSucceeded, rb.Status.ReconcileStatus)
	s.Empty(rb.Status.Message)
	s.Equal(expectedGen, rb.Status.ObservedGeneration)
	s.False(rb.Status.Reconciled.IsZero())

	// Sync with error
	errorMsg := "any sync error"
	s.radixClient.PrependReactor("get", "radixdeployments", func(action k8stesting.Action) (handled bool, ret runtime.Object, err error) {
		return true, nil, errors.New(errorMsg)
	})
	rb.Generation++
	expectedGen = rb.Generation
	sut = s.createSyncer(rb, config.Config{})
	err = sut.OnSync(context.Background())
	s.Require().ErrorContains(err, errorMsg)
	rb, err = s.radixClient.RadixV1().RadixBatches(rb.Namespace).Get(context.Background(), rb.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(radixv1.RadixBatchReconcileFailed, rb.Status.ReconcileStatus)
	s.Contains(rb.Status.Message, errorMsg)
	s.Equal(expectedGen, rb.Status.ObservedGeneration)
	s.False(rb.Status.Reconciled.IsZero())
}

func (s *syncerTestSuite) Test_ShouldSkipReconcileResourcesWhenBatchConditionIsDone() {
	doneConditions := []radixv1.RadixBatchConditionType{radixv1.BatchConditionTypeCompleted}

	for i, conditionType := range doneConditions {
		s.Run(string(conditionType), func() {
			jobName, namespace := fmt.Sprintf("any-job-%d", i), "any-ns"
			expectedStatus := radixv1.RadixBatchStatus{Condition: radixv1.RadixBatchCondition{Type: conditionType}}
			batch := &radixv1.RadixBatch{
				Name:   jobName,
				Status: expectedStatus,
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(context.Background()))
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), jobName, metav1.GetOptions{})
			s.Require().NoError(err)
			s.Equal(expectedStatus, batch.Status)
			jobs, err := s.kubeClient.BatchV1().Jobs(metav1.NamespaceAll).List(context.Background(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Len(jobs.Items, 0)
			services, err := s.kubeClient.CoreV1().Services(metav1.NamespaceAll).List(context.Background(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Len(services.Items, 0)
		})
	}

}

func (s *syncerTestSuite) Test_ServiceCreated() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:  componentName,
					Ports: []radixv1.ComponentPort{{Name: "port1", Port: 8000}, {Name: "port2", Port: 9000}},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allServices, _ := s.kubeClient.CoreV1().Services(namespace).List(context.Background(), metav1.ListOptions{})
	s.Len(allServices.Items, 2)
	for _, jobName := range []string{job1Name, job2Name} {
		jobServices := slice.FindAll(allServices.Items, func(svc corev1.Service) bool { return svc.Name == getKubeServiceName(batchName, jobName) })
		s.Len(jobServices, 1)
		service := jobServices[0]
		expectedServiceLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAppIDLabel: "00000000000000000000000001", kube.RadixComponentLabel: componentName, kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule, kube.RadixBatchNameLabel: batchName, kube.RadixBatchJobNameLabel: jobName}
		s.Equal(expectedServiceLabels, service.Labels, "service labels")
		s.Equal(ownerReference(batch), service.OwnerReferences)
		expectedSelectorLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAppIDLabel: "00000000000000000000000001", kube.RadixComponentLabel: componentName, kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule, kube.RadixBatchNameLabel: batchName, kube.RadixBatchJobNameLabel: jobName}
		s.Equal(expectedSelectorLabels, service.Spec.Selector, "selector")
		s.ElementsMatch([]corev1.ServicePort{{Name: "port1", Port: 8000, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt(8000)}, {Name: "port2", Port: 9000, Protocol: corev1.ProtocolTCP, TargetPort: intstr.FromInt(9000)}}, service.Spec.Ports)
	}
}

func (s *syncerTestSuite) Test_ServiceNotCreatedWhenPortsIsEmpty() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name := "job1"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allServices, _ := s.kubeClient.CoreV1().Services(namespace).List(context.Background(), metav1.ListOptions{})
	s.Len(allServices.Items, 0)
}

func (s *syncerTestSuite) Test_ServiceNotCreatedForJobWithPhaseDone() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: "job1"},
				{Name: "job2"},
				{Name: "job3"},
				{Name: "job4"},
				{Name: "job5"},
			},
		},
		Status: radixv1.RadixBatchStatus{
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: "job1", Phase: radixv1.BatchJobPhaseSucceeded},
				{Name: "job2", Phase: radixv1.BatchJobPhaseFailed},
				{Name: "job3", Phase: radixv1.BatchJobPhaseStopped},
				{Name: "job4", Phase: radixv1.BatchJobPhaseWaiting},
				{Name: "job5", Phase: radixv1.BatchJobPhaseActive},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:  componentName,
					Ports: []radixv1.ComponentPort{{Name: "port1", Port: 8000}, {Name: "port2", Port: 9000}},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allServices, _ := s.kubeClient.CoreV1().Services(namespace).List(context.Background(), metav1.ListOptions{})
	s.ElementsMatch([]string{getKubeServiceName(batchName, "job4"), getKubeServiceName(batchName, "job5")}, slice.Map(allServices.Items, func(svc corev1.Service) string { return svc.GetName() }))
}

func (s *syncerTestSuite) Test_BatchStaticConfiguration() {
	appName, batchName, componentName, namespace, rdName, imageName := "any-app", "any-batch", "compute", "any-ns", "any-rd", "any-image"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:                 componentName,
					Image:                imageName,
					EnvironmentVariables: radixv1.EnvVarsMap{"VAR1": "any-val", "VAR2": "any-val"},
					Secrets:              []string{"SECRET1", "SECRET2"},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	rd, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.applyRadixDeploymentEnvVarsConfigMaps(s.kubeUtil, rd)

	expectedPodSecurityContext := securitycontext.Pod(securitycontext.WithPodSeccompProfile(corev1.SeccompProfileTypeRuntimeDefault))
	expectedContainerSecurityContext := securitycontext.Container(securitycontext.WithContainerSeccompProfileType(corev1.SeccompProfileTypeRuntimeDefault))
	expectedAffinity := &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
		{Key: kube.RadixJobNodeLabel, Operator: corev1.NodeSelectorOpExists},
		{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
		{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorArchitecture}},
	}}}}}}
	expectedTolerations := []corev1.Toleration{{Key: kube.NodeTaintJobsKey, Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}}

	cfg := config.Config{
		Runtime: config.RuntimeConfig{
			DefaultArchitecture: defaults.DefaultNodeSelectorArchitecture,
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						RestartPolicy:                corev1.RestartPolicyNever,
						SecurityContext:              expectedPodSecurityContext,
						Containers: []corev1.Container{
							{
								Name:            config.WorkloadContainerName,
								ImagePullPolicy: corev1.PullAlways,
								SecurityContext: expectedContainerSecurityContext,
							},
						},
					},
				},
			},
			Architectures: map[string]config.ArchitectureSpec{
				defaults.DefaultNodeSelectorArchitecture: {
					JobTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Affinity:    expectedAffinity,
							Tolerations: expectedTolerations,
						},
					},
				},
			},
		},
	}

	sut := s.createSyncer(batch, cfg)
	s.Require().NoError(sut.OnSync(context.Background()))

	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Len(allJobs.Items, 2)
	for _, jobName := range []string{job1Name, job2Name} {
		jobKubeJobs := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.Name == getKubeJobName(batchName, jobName) })
		s.Len(jobKubeJobs, 1)
		kubejob := jobKubeJobs[0]
		expectedJobLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAppIDLabel: "00000000000000000000000001", kube.RadixComponentLabel: componentName, kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule, kube.RadixBatchNameLabel: batchName, kube.RadixBatchJobNameLabel: jobName}
		s.Equal(expectedJobLabels, kubejob.Labels, "job labels")
		expectedPodLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAppIDLabel: "00000000000000000000000001", kube.RadixComponentLabel: componentName, kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule, kube.RadixBatchNameLabel: batchName, kube.RadixBatchJobNameLabel: jobName}
		s.Equal(expectedPodLabels, kubejob.Spec.Template.Labels, "pod labels")
		expectedPodAnnotations := map[string]string{"cluster-autoscaler.kubernetes.io/safe-to-evict": "true"}
		s.Equal(expectedPodAnnotations, kubejob.Spec.Template.Annotations)
		s.Equal(ownerReference(batch), kubejob.OwnerReferences)
		s.Equal(new(int32(0)), kubejob.Spec.BackoffLimit)
		s.Equal(new(int32(86400)), kubejob.Spec.TTLSecondsAfterFinished)
		s.Equal(corev1.RestartPolicyNever, kubejob.Spec.Template.Spec.RestartPolicy)
		s.Equal(expectedPodSecurityContext, kubejob.Spec.Template.Spec.SecurityContext)
		s.Require().Len(kubejob.Spec.Template.Spec.Containers, 1)
		s.Equal(componentName, kubejob.Spec.Template.Spec.Containers[0].Name)
		s.Equal(imageName, kubejob.Spec.Template.Spec.Containers[0].Image)
		s.Equal(expectedContainerSecurityContext, kubejob.Spec.Template.Spec.Containers[0].SecurityContext)
		s.Len(kubejob.Spec.Template.Spec.Containers[0].Resources.Limits, 0)
		s.Len(kubejob.Spec.Template.Spec.Containers[0].Resources.Requests, 0)
		s.Len(kubejob.Spec.Template.Spec.Containers[0].Env, 12)
		s.True(slice.Any(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
			return env.Name == "VAR1" && env.ValueFrom.ConfigMapKeyRef.Key == "VAR1" && env.ValueFrom.ConfigMapKeyRef.LocalObjectReference.Name == kube.GetEnvVarsConfigMapName(componentName)
		}))
		s.True(slice.Any(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
			return env.Name == "VAR2" && env.ValueFrom.ConfigMapKeyRef.Key == "VAR2" && env.ValueFrom.ConfigMapKeyRef.LocalObjectReference.Name == kube.GetEnvVarsConfigMapName(componentName)
		}))
		s.True(slice.Any(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
			return env.Name == "SECRET1" && env.ValueFrom.SecretKeyRef.Key == "SECRET1" && env.ValueFrom.SecretKeyRef.LocalObjectReference.Name == utils.GetComponentSecretName(componentName)
		}))
		s.True(slice.Any(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
			return env.Name == "SECRET2" && env.ValueFrom.SecretKeyRef.Key == "SECRET2" && env.ValueFrom.SecretKeyRef.LocalObjectReference.Name == utils.GetComponentSecretName(componentName)
		}))
		s.True(slice.Any(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
			return env.Name == defaults.RadixScheduleJobNameEnvironmentVariable && env.Value == kubejob.GetName()
		}))
		s.Equal(corev1.PullAlways, kubejob.Spec.Template.Spec.Containers[0].ImagePullPolicy)
		s.Equal("default", kubejob.Spec.Template.Spec.ServiceAccountName)
		s.Equal(new(false), kubejob.Spec.Template.Spec.AutomountServiceAccountToken)
		s.Equal(expectedAffinity, kubejob.Spec.Template.Spec.Affinity)
		s.Len(kubejob.Spec.Template.Spec.Tolerations, 1)
		s.ElementsMatch(expectedTolerations, kubejob.Spec.Template.Spec.Tolerations)
		s.Len(kubejob.Spec.Template.Spec.Volumes, 0)
		s.Len(kubejob.Spec.Template.Spec.Containers[0].VolumeMounts, 0)
		services, err := s.kubeClient.CoreV1().Services(namespace).List(context.Background(), metav1.ListOptions{})
		s.Require().NoError(err)
		s.Len(services.Items, 0)
	}
}

func (s *syncerTestSuite) Test_BatchJobVariableOverridesComponentEnvVar() {
	// Reproduces a reconcile failure where a batch job variable overrides a job
	// component environment variable that is backed by the env-vars ConfigMap.
	// The resulting container env var must not have both Value and ValueFrom set,
	// otherwise Kubernetes rejects the Job with:
	//   spec.template.spec.containers[0].env[N].valueFrom: Invalid value: "":
	//   may not be specified when `value` is not empty
	appName, batchName, componentName, namespace, rdName, imageName := "any-app", "any-batch", "update-database", "any-ns", "any-rd", "any-image"
	jobName := "job1"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: jobName, Variables: radixv1.EnvVarsMap{"UPDATE_SCOPE": "computed"}},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:                 componentName,
					Image:                imageName,
					EnvironmentVariables: radixv1.EnvVarsMap{"MODE": "DEV", "UPDATE_SCOPE": "full"},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	rd, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	// Populate the env-vars ConfigMap so that UPDATE_SCOPE becomes a ConfigMapKeyRef env var
	s.applyRadixDeploymentEnvVarsConfigMaps(s.kubeUtil, rd)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	kubejob := jobs.Items[0]

	// No env var may have both Value and ValueFrom set
	for i, env := range kubejob.Spec.Template.Spec.Containers[0].Env {
		if env.Value != "" && env.ValueFrom != nil {
			s.Failf("invalid env var", "env[%d] %q has both Value (%q) and ValueFrom set", i, env.Name, env.Value)
		}
	}

	// The batch job variable must override the component env var value and clear ValueFrom
	updateScope, ok := slice.FindFirst(kubejob.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool {
		return env.Name == "UPDATE_SCOPE"
	})
	s.Require().True(ok, "UPDATE_SCOPE env var should exist")
	s.Equal("computed", updateScope.Value)
	s.Nil(updateScope.ValueFrom)
}

func (s *syncerTestSuite) Test_JobVariables() {
	const batchName, componentName, namespace, rdName, jobName1 = "any-batch", "compute", "any-ns", "any-rd", "job1"
	expectedJobName := getKubeJobName(batchName, jobName1)

	tests := map[string]struct {
		jobComponentVariables radixv1.EnvVarsMap
		jobVariables          radixv1.EnvVarsMap
		want                  map[string]string
	}{
		"no component and job env vars": {
			want: map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: expectedJobName},
		},
		"component env vars, no job env vars": {
			jobComponentVariables: radixv1.EnvVarsMap{"VAR1": "value1", "VAR2": "value2"},
			want:                  map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: expectedJobName, "VAR1": "value1", "VAR2": "value2"},
		},
		"no component env vars, job env vars": {
			jobVariables: radixv1.EnvVarsMap{"VAR1": "value1", "VAR2": "value2"},
			want:         map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: expectedJobName, "VAR1": "value1", "VAR2": "value2"},
		},
		"component env vars, job env vars": {
			jobComponentVariables: radixv1.EnvVarsMap{"VAR1": "value1", "VAR2": "value2"},
			jobVariables:          radixv1.EnvVarsMap{"VAR2": "value11", "VAR3": "value3"},
			want:                  map[string]string{defaults.RadixScheduleJobNameEnvironmentVariable: expectedJobName, "VAR1": "value1", "VAR2": "value11", "VAR3": "value3"},
		},
	}

	for name, tt := range tests {
		s.Run(name, func() {
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  componentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: jobName1, Variables: tt.jobVariables},
					},
				},
			}
			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					Jobs: []radixv1.RadixDeployJobComponent{
						{
							Name:                 componentName,
							Image:                "any-image",
							EnvironmentVariables: tt.jobComponentVariables,
						},
					},
				},
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(s.T().Context(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(s.T().Context()))

			jobs, err := s.kubeClient.BatchV1().Jobs(namespace).List(s.T().Context(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Require().Len(jobs.Items, 1)

			envVarMap := make(map[string]string)
			for _, envVar := range jobs.Items[0].Spec.Template.Spec.Containers[0].Env {
				envVarMap[envVar.Name] = envVar.Value
			}
			for expectedName, expectedValue := range tt.want {
				s.Equal(expectedValue, envVarMap[expectedName], "should return expected environment variable for key %s", expectedName)
			}
		})
	}
}

func (s *syncerTestSuite) Test_BatchRetainsPodStatusesWhenRunningPodDeleted() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := &radixv1.RadixBatchJob{Name: "job1"}
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")

	// Emulate starting a Kubernetes job and pod as a result of the RadixBatchJob being created
	jobs := []*batchv1.Job{{
		Name: getKubeJobName(batch.Name, batchJob.Name), Labels: jobLabels,
		Status: batchv1.JobStatus{Active: 1},
	}}
	pod := &corev1.Pod{
		Name: "any-pod", Labels: jobLabels,
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	_, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	s.Require().NoError(err)

	// Save the observed running pod status as a previous reconcile would.
	status, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}
	expectedPodStatuses := status.RadixBatchJobPodStatuses
	s.Require().Len(expectedPodStatuses, 1)
	s.Require().Equal(radixv1.PodRunning, expectedPodStatuses[0].Phase)

	// Deleting the pod, without deleting the Job, should not erase the previously recorded pod status.
	s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}))
	updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 1,
		"deleting a running pod must not erase its previously recorded status")
	s.Equal(expectedPodStatuses, updatedStatus.RadixBatchJobPodStatuses,
		"the previously recorded pod status must be retained")
}

func (s *syncerTestSuite) Test_RestartDoesNotCountPreviousExecutionPodSuccess() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
			Jobs:                  []radixv1.RadixBatchJob{{Name: "job1"}},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := &batch.Spec.Jobs[0]
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")
	oldJob := &batchv1.Job{UID: "previous-execution"}
	currentJob := &batchv1.Job{
		Name:   getKubeJobName(batch.Name, batchJob.Name),
		Labels: jobLabels,
		UID:    "current-execution",
		Status: batchv1.JobStatus{Active: 1},
	}
	podForJob := func(name string, owner *batchv1.Job, phase corev1.PodPhase) *corev1.Pod {
		return &corev1.Pod{
			Name:            name,
			Labels:          jobLabels,
			OwnerReferences: []metav1.OwnerReference{{UID: owner.UID, Controller: new(true)}},
			Status:          corev1.PodStatus{Phase: phase},
		}
	}
	for _, pod := range []*corev1.Pod{
		podForJob("old-success", oldJob, corev1.PodSucceeded),
		podForJob("current-running", currentJob, corev1.PodRunning),
	} {
		_, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
		s.Require().NoError(err)
	}

	// During background deletion, a pod from the previous execution can still match the batch-job labels.
	status, err := sut.buildBatchJobStatus(ctx, batchJob, []*batchv1.Job{currentJob})
	s.Require().NoError(err)
	s.Require().Len(status.RadixBatchJobPodStatuses, 1)
	s.Equal("current-running", status.RadixBatchJobPodStatuses[0].Name)
	sut.radixBatch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}

	for _, podName := range []string{"old-success", "current-running"} {
		s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, podName, metav1.DeleteOptions{}))
	}
	currentJob.Status = batchv1.JobStatus{
		Succeeded: 1,
		Conditions: []batchv1.JobCondition{{
			Type: batchv1.JobComplete, Status: corev1.ConditionTrue, LastTransitionTime: metav1.Now(),
		}},
	}

	updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, []*batchv1.Job{currentJob})
	s.Require().NoError(err)
	s.Equal(radixv1.BatchJobPhaseSucceeded, updatedStatus.Phase)
	s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 1)
	s.Equal("current-running", updatedStatus.RadixBatchJobPodStatuses[0].Name)
	s.Equal(radixv1.PodSucceeded, updatedStatus.RadixBatchJobPodStatuses[0].Phase)
}

func (s *syncerTestSuite) Test_FailedBatchJobDoesNotReportDeletedPodAsRunning() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := &radixv1.RadixBatchJob{Name: "job1"}
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")
	jobs := []*batchv1.Job{{
		Name: getKubeJobName(batch.Name, batchJob.Name), Labels: jobLabels,
		Status: batchv1.JobStatus{Active: 1},
	}}
	pod := &corev1.Pod{
		Name: "any-pod", Labels: jobLabels,
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	_, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	s.Require().NoError(err)

	// Save the running pod status before its final state becomes unavailable.
	status, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}
	s.Require().Len(status.RadixBatchJobPodStatuses, 1)
	s.Require().Equal(radixv1.PodRunning, status.RadixBatchJobPodStatuses[0].Phase)

	// Kubernetes reports Job failure after the pod has been deleted.
	s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}))
	jobs[0].Status = batchv1.JobStatus{
		Failed: 1,
		Conditions: []batchv1.JobCondition{{
			Type: batchv1.JobFailed, Status: corev1.ConditionTrue,
			Reason: "BackoffLimitExceeded", Message: "Job has reached the specified backoff limit",
			LastTransitionTime: metav1.Now(),
		}},
	}
	updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	s.Equal(radixv1.BatchJobPhaseFailed, updatedStatus.Phase)
	s.Equal("BackoffLimitExceeded", updatedStatus.Reason)
	s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 1)
	s.Equal(pod.Name, updatedStatus.RadixBatchJobPodStatuses[0].Name)
	s.Equal(radixv1.PodFailed, updatedStatus.RadixBatchJobPodStatuses[0].Phase)
	s.Nil(updatedStatus.RadixBatchJobPodStatuses[0].EndTime, "the pod's actual termination time is unknown")
	s.Equal(radixv1.PodRunning, status.RadixBatchJobPodStatuses[0].Phase, "the previous status must not be mutated")
}

// A successful retry must not leave missing attempts active or mark all attempts successful.
func (s *syncerTestSuite) Test_SucceededBatchJobMarksMissingAttemptsFailed() {
	jobStatus := &radixv1.RadixBatchJobStatus{
		Phase: radixv1.BatchJobPhaseSucceeded,
		RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{
			{Name: "deleted-running-attempt", Phase: radixv1.PodRunning},
			{Name: "deleted-pending-attempt", Phase: radixv1.PodPending},
			{Name: "failed-attempt", Phase: radixv1.PodFailed},
			{Name: "successful-retry", Phase: radixv1.PodSucceeded},
		},
	}

	markMissingPodStatusesForTerminalJob(jobStatus, []corev1.Pod{{Name: "successful-retry"}}, 1)

	s.Equal([]radixv1.RadixBatchJobPodPhase{
		radixv1.PodFailed,
		radixv1.PodFailed,
		radixv1.PodFailed,
		radixv1.PodSucceeded,
	}, []radixv1.RadixBatchJobPodPhase{
		jobStatus.RadixBatchJobPodStatuses[0].Phase,
		jobStatus.RadixBatchJobPodStatuses[1].Phase,
		jobStatus.RadixBatchJobPodStatuses[2].Phase,
		jobStatus.RadixBatchJobPodStatuses[3].Phase,
	})
}

func (s *syncerTestSuite) Test_SucceededBatchJobMarksMissingSuccessfulAttemptSucceeded() {
	jobStatus := &radixv1.RadixBatchJobStatus{
		Phase: radixv1.BatchJobPhaseSucceeded,
		RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{
			{Name: "failed-attempt", Phase: radixv1.PodFailed},
			{Name: "deleted-successful-retry", Phase: radixv1.PodRunning},
		},
	}

	markMissingPodStatusesForTerminalJob(jobStatus, nil, 1)

	s.Equal(radixv1.PodFailed, jobStatus.RadixBatchJobPodStatuses[0].Phase)
	s.Equal(radixv1.PodSucceeded, jobStatus.RadixBatchJobPodStatuses[1].Phase)
}

func (s *syncerTestSuite) Test_SucceededBatchJobMarksNewestMissingAttemptSucceeded() {
	oldest := metav1.NewTime(time.Date(2026, 11, 13, 10, 0, 0, 0, time.UTC))
	newest := metav1.NewTime(time.Date(2026, 11, 13, 10, 1, 0, 0, time.UTC))
	jobStatus := &radixv1.RadixBatchJobStatus{
		Phase: radixv1.BatchJobPhaseSucceeded,
		RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{
			// Deliberately reverse chronological order to model an arbitrary list order.
			{Name: "newer-attempt", Phase: radixv1.PodRunning, CreationTime: &newest},
			{Name: "older-attempt", Phase: radixv1.PodRunning, CreationTime: &oldest},
		},
	}

	markMissingPodStatusesForTerminalJob(jobStatus, nil, 1)

	s.Equal(radixv1.PodSucceeded, jobStatus.RadixBatchJobPodStatuses[0].Phase)
	s.Equal(radixv1.PodFailed, jobStatus.RadixBatchJobPodStatuses[1].Phase)
}

func (s *syncerTestSuite) Test_SyncStatusDoesNotSaveTerminalStatusWhenPodListFails() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
			Jobs:                  []radixv1.RadixBatchJob{{Name: "job1"}},
		},
		Status: radixv1.RadixBatchStatus{JobStatuses: []radixv1.RadixBatchJobStatus{{
			Name: "job1", Phase: radixv1.BatchJobPhaseRunning,
			RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{{Name: "deleted-pod", Phase: radixv1.PodRunning}},
		}}},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(batch.Namespace).Create(ctx, batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	jobLabels := sut.batchJobIdentifierLabel("job1", "any-app")
	_, err = s.kubeClient.BatchV1().Jobs(batch.Namespace).Create(ctx, &batchv1.Job{
		Name: getKubeJobName(batch.Name, "job1"), Labels: jobLabels,
		Status: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{
			Type: batchv1.JobComplete, Status: corev1.ConditionTrue,
		}}},
	}, metav1.CreateOptions{})
	s.Require().NoError(err)

	listError := true
	s.kubeClient.PrependReactor("list", "pods", func(action k8stesting.Action) (bool, runtime.Object, error) {
		if listError {
			return true, nil, errors.New("pod list unavailable")
		}
		return false, nil, nil
	})
	s.Require().ErrorContains(sut.syncStatus(ctx, nil), "pod list unavailable")
	savedBatch, err := s.radixClient.RadixV1().RadixBatches(batch.Namespace).Get(ctx, batch.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Require().Len(savedBatch.Status.JobStatuses, 1)
	s.Equal(radixv1.BatchJobPhaseRunning, savedBatch.Status.JobStatuses[0].Phase)
	s.Equal(radixv1.PodRunning, savedBatch.Status.JobStatuses[0].RadixBatchJobPodStatuses[0].Phase,
		"a failed pod listing must not persist a guessed terminal pod phase")

	listError = false
	s.Require().NoError(sut.syncStatus(ctx, nil))
	savedBatch, err = s.radixClient.RadixV1().RadixBatches(batch.Namespace).Get(ctx, batch.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(radixv1.BatchJobPhaseSucceeded, savedBatch.Status.JobStatuses[0].Phase)
	s.Equal(radixv1.PodFailed, savedBatch.Status.JobStatuses[0].RadixBatchJobPodStatuses[0].Phase)
}

// When a stop request is reconciled after the pod has disappeared,
// retained Pending or Running pod statuses should become Stopped.
func (s *syncerTestSuite) Test_StoppedBatchJobMarksMissingActivePodsStopped() {
	for _, podPhase := range []corev1.PodPhase{corev1.PodPending, corev1.PodRunning} {
		s.Run(string(podPhase), func() {
			ctx := s.T().Context()
			batch := &radixv1.RadixBatch{
				Name: "any-batch", Namespace: "any-ns",
				Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
				},
			}
			sut := s.createSyncer(batch, config.Config{}).(*syncer)
			batchJob := &radixv1.RadixBatchJob{Name: "job1"}
			jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")
			jobs := []*batchv1.Job{{Name: "any-job", Labels: jobLabels, Status: batchv1.JobStatus{Active: 1}}}
			pod := &corev1.Pod{Name: "any-pod", Labels: jobLabels, Status: corev1.PodStatus{Phase: podPhase}}
			_, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
			s.Require().NoError(err)
			status, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
			s.Require().NoError(err)
			batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}
			s.Require().Len(status.RadixBatchJobPodStatuses, 1)
			s.Require().Equal(radixv1.RadixBatchJobPodPhase(podPhase), status.RadixBatchJobPodStatuses[0].Phase)

			// A stop must normalize retained active entries even after the pod has disappeared.
			s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}))
			batchJob.Stop = new(true)
			updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, nil)
			s.Require().NoError(err)
			s.Equal(radixv1.BatchJobPhaseStopped, updatedStatus.Phase)
			s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 1)
			s.Equal(pod.Name, updatedStatus.RadixBatchJobPodStatuses[0].Name)
			s.Equal(radixv1.PodStopped, updatedStatus.RadixBatchJobPodStatuses[0].Phase)
			s.Equal(radixv1.RadixBatchJobPodPhase(podPhase), status.RadixBatchJobPodStatuses[0].Phase,
				"the previous status must not be mutated")
		})
	}
}

// Deleting a retry pod while an earlier failed pod remains must not discard
// either attempt's recorded status while the same Kubernetes Job exists.
func (s *syncerTestSuite) Test_BatchRetainsDeletedRetryPodStatusWhenFailedAttemptRemains() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := &radixv1.RadixBatchJob{Name: "job1", BackoffLimit: new(int32(2))}
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")
	jobOwner := []metav1.OwnerReference{{UID: "same-job", Controller: new(true)}}
	jobs := []*batchv1.Job{{
		Name: "any-job", UID: "same-job", Labels: jobLabels,
		Spec:   batchv1.JobSpec{BackoffLimit: batchJob.BackoffLimit},
		Status: batchv1.JobStatus{Active: 1, Failed: 1},
	}}
	for _, pod := range []*corev1.Pod{
		{Name: "failed-attempt", Labels: jobLabels, OwnerReferences: jobOwner, Status: corev1.PodStatus{Phase: corev1.PodFailed}},
		{Name: "running-retry", Labels: jobLabels, OwnerReferences: jobOwner, Status: corev1.PodStatus{Phase: corev1.PodRunning}},
	} {
		_, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
		s.Require().NoError(err)
	}
	status, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}
	s.Require().Len(status.RadixBatchJobPodStatuses, 2)

	// The failed attempt remains listable, but must not cause the deleted retry's history to be discarded.
	s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, "running-retry", metav1.DeleteOptions{}))
	updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	s.Equal(radixv1.BatchJobPhaseActive, updatedStatus.Phase)
	s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 2,
		"both attempts must be retained while the same Kubernetes Job exists")
	s.ElementsMatch(status.RadixBatchJobPodStatuses, updatedStatus.RadixBatchJobPodStatuses)
}

// When a new retry is observed, the history of previous attempts must be preserved
// while updating the status of the new retry.
func (s *syncerTestSuite) Test_BatchRefreshesObservedRetryWithoutChangingHistory() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	jobStatus := &radixv1.RadixBatchJobStatus{
		Name: "job1", Phase: radixv1.BatchJobPhaseActive,
		RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{
			{Name: "failed-attempt", Phase: radixv1.PodFailed, PodIndex: 0},
			{Name: "deleted-retry", Phase: radixv1.PodRunning, PodIndex: 1},
		},
	}
	expectedHistory := jobStatus.DeepCopy().RadixBatchJobPodStatuses
	newRetry, err := s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, &corev1.Pod{
		Name: "new-retry", Labels: sut.batchJobIdentifierLabel(jobStatus.Name, "any-app"),
		Status: corev1.PodStatus{Phase: corev1.PodPending, ContainerStatuses: []corev1.ContainerStatus{{
			Name: "compute", State: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "ContainerCreating"}},
		}}},
	}, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.Require().NoError(sut.updateJobAndPodStatuses(ctx, jobStatus.Name, jobStatus, 0, nil))
	s.Require().Len(jobStatus.RadixBatchJobPodStatuses, 3)
	s.Require().Equal("ContainerCreating", jobStatus.RadixBatchJobPodStatuses[2].Reason)

	// Refresh the observed retry, preserving history and clearing its obsolete waiting reason.
	newRetry.Status = corev1.PodStatus{Phase: corev1.PodRunning}
	_, err = s.kubeClient.CoreV1().Pods(batch.Namespace).UpdateStatus(ctx, newRetry, metav1.UpdateOptions{})
	s.Require().NoError(err)
	s.Require().NoError(sut.updateJobAndPodStatuses(ctx, jobStatus.Name, jobStatus, 0, nil))
	s.Require().Len(jobStatus.RadixBatchJobPodStatuses, 3)
	s.Equal(expectedHistory, jobStatus.RadixBatchJobPodStatuses[:2])
	s.Equal("new-retry", jobStatus.RadixBatchJobPodStatuses[2].Name)
	s.Equal(radixv1.PodRunning, jobStatus.RadixBatchJobPodStatuses[2].Phase)
	s.Equal(2, jobStatus.RadixBatchJobPodStatuses[2].PodIndex)
	s.Empty(jobStatus.RadixBatchJobPodStatuses[2].Reason)
}

// After a restart, the first status save drops old pod history; later
// saves must keep the new history.
func (s *syncerTestSuite) Test_RecreatedJobRetainsPodHistoryAcrossStatusUpdates() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
			Jobs:                  []radixv1.RadixBatchJob{{Name: "job1"}},
		},
		Status: radixv1.RadixBatchStatus{JobStatuses: []radixv1.RadixBatchJobStatus{{
			Name: "job1", Phase: radixv1.BatchJobPhaseActive,
			RadixBatchJobPodStatuses: []radixv1.RadixBatchJobPodStatus{{Name: "previous-execution", Phase: radixv1.PodFailed}},
		}}},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(batch.Namespace).Create(ctx, batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := batch.Spec.Jobs[0]
	sut.restartedJobs[batchJob.Name] = batchJob
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")
	_, err = s.kubeClient.BatchV1().Jobs(batch.Namespace).Create(ctx, &batchv1.Job{
		Name: "recreated-job", Labels: jobLabels, Status: batchv1.JobStatus{Active: 1},
	}, metav1.CreateOptions{})
	s.Require().NoError(err)
	pod := &corev1.Pod{Name: "new-pod", Labels: jobLabels, Status: corev1.PodStatus{Phase: corev1.PodRunning}}
	_, err = s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	s.Require().NoError(err)

	// An intermediate save must replace history from the previous execution.
	s.Require().NoError(sut.syncStatus(ctx, nil))
	s.Require().Len(sut.radixBatch.Status.JobStatuses, 1)
	expectedPodStatuses := sut.radixBatch.Status.JobStatuses[0].RadixBatchJobPodStatuses
	s.Require().Len(expectedPodStatuses, 1)
	s.Require().Equal(pod.Name, expectedPodStatuses[0].Name)

	// A later save in the same reconcile must retain the new execution's missing pod.
	s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}))
	s.Require().NoError(sut.syncStatus(ctx, nil))
	updatedBatch, err := s.radixClient.RadixV1().RadixBatches(batch.Namespace).Get(ctx, batch.Name, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Require().Len(updatedBatch.Status.JobStatuses, 1)
	s.Require().Len(updatedBatch.Status.JobStatuses[0].RadixBatchJobPodStatuses, 1,
		"later status saves must not discard history recorded after Job recreation")
	s.Equal(expectedPodStatuses, updatedBatch.Status.JobStatuses[0].RadixBatchJobPodStatuses)
}

func (s *syncerTestSuite) Test_FailedStatusUpdateKeepsRestartMarker() {
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Spec: radixv1.RadixBatchSpec{Jobs: []radixv1.RadixBatchJob{{Name: "job1"}}},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := batch.Spec.Jobs[0]
	sut.restartedJobs[batchJob.Name] = batchJob
	s.radixClient.PrependReactor("update", "radixbatches", func(action k8stesting.Action) (bool, runtime.Object, error) {
		return true, nil, errors.New("status write failed")
	})

	s.Require().ErrorContains(sut.syncStatus(s.T().Context(), nil), "status write failed")
	s.Equal(batchJob, sut.restartedJobs[batchJob.Name], "the reset must remain pending until status is saved")
	s.Contains(sut.restartedJobs, batchJob.Name)
}

func (s *syncerTestSuite) Test_BatchRecreatesDeletedKubernetesJob() {
	ctx := s.T().Context()
	batch := &radixv1.RadixBatch{
		Name: "any-batch", Namespace: "any-ns",
		Labels: map[string]string{kube.RadixAppLabel: "any-app", kube.RadixComponentLabel: "compute"},
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: "compute"},
		},
	}
	sut := s.createSyncer(batch, config.Config{}).(*syncer)
	batchJob := &radixv1.RadixBatchJob{Name: "job1"}
	jobLabels := sut.batchJobIdentifierLabel(batchJob.Name, "any-app")

	// Emulate starting a Kubernetes job and pod as a result of the RadixBatchJob being created
	jobs := []*batchv1.Job{{
		Name: getKubeJobName(batch.Name, batchJob.Name), Labels: jobLabels,
		Status: batchv1.JobStatus{Active: 1},
	}}
	_, err := s.kubeClient.BatchV1().Jobs(batch.Namespace).Create(ctx, jobs[0], metav1.CreateOptions{})
	s.Require().NoError(err)
	pod := &corev1.Pod{
		Name: "any-pod", Labels: jobLabels,
		Status: corev1.PodStatus{Phase: corev1.PodRunning},
	}
	_, err = s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	s.Require().NoError(err)

	// Save the observed running pod status as a previous reconcile would.
	status, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{status}
	expectedPodStatuses := status.RadixBatchJobPodStatuses
	s.Require().Len(expectedPodStatuses, 1)
	s.Require().Equal(radixv1.PodRunning, expectedPodStatuses[0].Phase)

	// Simulate cascading deletion explicitly: the fake client has no garbage collector.
	s.Require().NoError(s.kubeClient.BatchV1().Jobs(batch.Namespace).Delete(ctx, jobs[0].Name, metav1.DeleteOptions{}))
	s.Require().NoError(s.kubeClient.CoreV1().Pods(batch.Namespace).Delete(ctx, pod.Name, metav1.DeleteOptions{}))
	rd := &radixv1.RadixDeployment{Name: "any-rd", Namespace: batch.Namespace, Spec: radixv1.RadixDeploymentSpec{AppName: "any-app"}}
	component := &radixv1.RadixDeployJobComponent{Name: "compute", Image: "any-image"}
	s.Require().NoError(sut.reconcileKubeJob(ctx, batchJob, rd, component, nil, nil, nil))
	jobs[0], err = s.kubeClient.BatchV1().Jobs(batch.Namespace).Get(ctx, jobs[0].Name, metav1.GetOptions{})
	s.Require().NoError(err, "the deleted Kubernetes Job must be recreated")

	// Simulate the Job controller creating a new pod and verify its name replaces the old one.
	pod.Name, pod.Labels = "replacement-pod", jobs[0].Spec.Template.Labels
	_, err = s.kubeClient.CoreV1().Pods(batch.Namespace).Create(ctx, pod, metav1.CreateOptions{})
	s.Require().NoError(err)
	updatedStatus, err := sut.buildBatchJobStatus(ctx, batchJob, jobs)
	s.Require().NoError(err)
	s.Require().Len(updatedStatus.RadixBatchJobPodStatuses, 1)
	s.Equal(pod.Name, updatedStatus.RadixBatchJobPodStatuses[0].Name)
	s.NotEqual(expectedPodStatuses[0].Name, updatedStatus.RadixBatchJobPodStatuses[0].Name)
	s.Equal(radixv1.PodRunning, updatedStatus.RadixBatchJobPodStatuses[0].Phase)
}

func (s *syncerTestSuite) Test_BatchWithCustomImages() {
	const appName, batchName, componentName, namespace, rdName = "any-app", "any-batch", "compute", "any-ns", "any-rd"
	const job1Name, job2Name, job3Name = "job1", "job2", "job3"
	const imageName1, imageName2, imageName3, imageName3new = "any-image:tag1", "any-image:tag2", "any-image:tag3", "any-image:tag3-new"
	const imageId1, imageId2, imageId3 = "image-digest1", "image-digest2", "image-digest3"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.Merge(
			radixlabels.ForJobScheduleJobType(),
			radixlabels.ForApplicationName(appName),
			radixlabels.ForComponentName(componentName),
		),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name, Image: imageName2},
				{Name: job3Name, Image: imageName3},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:                 componentName,
					Image:                imageName1,
					EnvironmentVariables: radixv1.EnvVarsMap{"VAR1": "any-val", "VAR2": "any-val"},
					Secrets:              []string{"SECRET1", "SECRET2"},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	rd, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.applyRadixDeploymentEnvVarsConfigMaps(s.kubeUtil, rd)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))

	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	kubeJob1, ok := slice.FindFirst(allJobs.Items, func(job batchv1.Job) bool { return job.Name == getKubeJobName(batchName, job1Name) })
	if s.True(ok, "Kube job1 should be created") {
		s.Equal(imageName1, kubeJob1.Spec.Template.Spec.Containers[0].Image)
	}
	kubeJob2, ok := slice.FindFirst(allJobs.Items, func(job batchv1.Job) bool { return job.Name == getKubeJobName(batchName, job2Name) })
	if s.True(ok, "Kube job2 should be created") {
		s.Equal(imageName2, kubeJob2.Spec.Template.Spec.Containers[0].Image)
	}
	kubeJob3, ok := slice.FindFirst(allJobs.Items, func(job batchv1.Job) bool { return job.Name == getKubeJobName(batchName, job3Name) })
	if s.True(ok, "Kube job3 should be created") {
		s.Equal(imageName3, kubeJob3.Spec.Template.Spec.Containers[0].Image)
	}

	err = s.createPodForJob(kubeJob1, namespace, imageName1, imageId1)
	s.Require().NoError(err, "should be able to create pod for job1")
	err = s.createPodForJob(kubeJob2, namespace, imageName2, imageId2)
	s.Require().NoError(err, "should be able to create pod for job1")
	err = s.createPodForJob(kubeJob3, namespace, imageName3new, imageId3)
	s.Require().NoError(err, "should be able to create pod for job1")

	s.Require().NoError(sut.OnSync(context.Background()))

	radixBatchList, err := s.radixClient.RadixV1().RadixBatches(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().NoError(err, "should be able to list batches")
	s.Len(radixBatchList.Items, 1, "only one batch should be created")

	radixBatchStatus := radixBatchList.Items[0].Status
	batchJobStatus1, ok := slice.FindFirst(radixBatchStatus.JobStatuses, func(jobStatus radixv1.RadixBatchJobStatus) bool { return jobStatus.Name == job1Name })
	if s.True(ok, "job1 status should be found") {
		if s.Len(batchJobStatus1.RadixBatchJobPodStatuses, 1, "job1 should have one pod status") {
			s.Equal(imageName1, batchJobStatus1.RadixBatchJobPodStatuses[0].Image, "job1 pod status should have correct image")
			s.Equal(imageId1, batchJobStatus1.RadixBatchJobPodStatuses[0].ImageID, "job1 pod status should have correct image id")
		}
	}
	batchJobStatus2, ok := slice.FindFirst(radixBatchStatus.JobStatuses, func(jobStatus radixv1.RadixBatchJobStatus) bool { return jobStatus.Name == job2Name })
	if s.True(ok, "job1 status should be found") {
		if s.Len(batchJobStatus2.RadixBatchJobPodStatuses, 1, "job2 should have one pod status") {
			s.Equal(imageName2, batchJobStatus2.RadixBatchJobPodStatuses[0].Image, "job2 pod status should have correct image")
			s.Equal(imageId2, batchJobStatus2.RadixBatchJobPodStatuses[0].ImageID, "job2 pod status should have correct image id")
		}
	}
	batchJobStatus3, ok := slice.FindFirst(radixBatchStatus.JobStatuses, func(jobStatus radixv1.RadixBatchJobStatus) bool { return jobStatus.Name == job3Name })
	if s.True(ok, "job1 status should be found") {
		if s.Len(batchJobStatus3.RadixBatchJobPodStatuses, 1, "job3 should have one pod status") {
			s.Equal(imageName3, batchJobStatus3.RadixBatchJobPodStatuses[0].Image, "job3 pod status should have new image")
			s.Equal(imageId3, batchJobStatus3.RadixBatchJobPodStatuses[0].ImageID, "job3 pod status should have correct image id")
		}
	}
}

func (s *syncerTestSuite) createPodForJob(kubeJob batchv1.Job, namespace string, statusImageName, statusImageId string) error {
	podLabels := radixlabels.Merge(
		kubeJob.GetLabels(),
	)
	pod := &corev1.Pod{
		Name:      kubeJob.Name + "-pod",
		Namespace: namespace,
		Labels:    podLabels,
		Spec:      kubeJob.Spec.Template.Spec,
		Status: corev1.PodStatus{
			ContainerStatuses: []corev1.ContainerStatus{
				{
					Name:    kubeJob.GetLabels()[kube.RadixComponentLabel],
					Image:   statusImageName,
					ImageID: statusImageId,
				},
			},
		},
	}
	_, err := s.kubeClient.CoreV1().Pods(namespace).Create(context.Background(), pod, metav1.CreateOptions{})
	return err
}

func (s *syncerTestSuite) Test_JobImage() {
	const batchName, componentName, namespace, rdName, jobName = "any-batch", "compute", "any-ns", "any-rd", "job1"

	tests := []struct {
		name              string
		jobComponentImage string
		imageTagName      string
		jobImage          string
		want              string
	}{
		{name: "image without repo and tag, no imageTagName", jobComponentImage: "alpine", want: "alpine"},
		{name: "image with repo, no tag, no imageTagName", jobComponentImage: "somerepo/alpine", want: "somerepo/alpine"},
		{name: "image with repo, org, no tag, no imageTagName", jobComponentImage: "somerepo/org/alpine", want: "somerepo/org/alpine"},
		{name: "image with repo and domain, org, no tag, no imageTagName", jobComponentImage: "somerepo.com/org/alpine", want: "somerepo.com/org/alpine"},
		{name: "image without repo and tag with tag, no imageTagName", jobComponentImage: "alpine:abc", want: "alpine:abc"},
		{name: "image with repo and tag, no imageTagName", jobComponentImage: "somerepo/alpine:abc", want: "somerepo/alpine:abc"},
		{name: "image with repo, org and tag, no imageTagName", jobComponentImage: "somerepo/org/alpine:abc", want: "somerepo/org/alpine:abc"},
		{name: "image with repo and domain, org and tag, no imageTagName", jobComponentImage: "somerepo.com/org/alpine:abc", want: "somerepo.com/org/alpine:abc"},
		{name: "image without repo and tag, with imageTagName", jobComponentImage: "alpine", imageTagName: "dfe", want: "alpine:dfe"},
		{name: "image with repo, no tag, with imageTagName", jobComponentImage: "somerepo/alpine", imageTagName: "dfe", want: "somerepo/alpine:dfe"},
		{name: "image with repo, org, no tag, with imageTagName", jobComponentImage: "somerepo/org/alpine", imageTagName: "dfe", want: "somerepo/org/alpine:dfe"},
		{name: "image with repo and domain, org, no tag, with imageTagName", jobComponentImage: "somerepo.com/org/alpine", imageTagName: "dfe", want: "somerepo.com/org/alpine:dfe"},
		{name: "image without repo and tag with tag, with imageTagName", jobComponentImage: "alpine:abc", imageTagName: "dfe", want: "alpine:dfe"},
		{name: "image with repo and tag, with imageTagName", jobComponentImage: "somerepo/alpine:abc", imageTagName: "dfe", want: "somerepo/alpine:dfe"},
		{name: "image with repo, org and tag, with imageTagName", jobComponentImage: "somerepo/org/alpine:abc", imageTagName: "dfe", want: "somerepo/org/alpine:dfe"},
		{name: "image with repo and domain, org and tag, with imageTagName", jobComponentImage: "somerepo.com/org/alpine:abc", imageTagName: "dfe", want: "somerepo.com/org/alpine:dfe"},
		{name: "image with job image, no imageTagName", jobComponentImage: "somerepo.com/org/alpine:abc", jobImage: "otherrepo.com/org/alpine:abc", want: "otherrepo.com/org/alpine:abc"},
		{name: "image with job image, with imageTagName", jobComponentImage: "somerepo.com/org/alpine:abc", jobImage: "otherrepo.com/org/alpine:abc", imageTagName: "dfe", want: "otherrepo.com/org/alpine:dfe"},
	}

	for _, tt := range tests {
		s.Run(tt.name, func() {
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  componentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: jobName, Image: tt.jobImage, ImageTagName: tt.imageTagName},
					},
				},
			}
			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					Jobs: []radixv1.RadixDeployJobComponent{
						{Name: componentName, Image: tt.jobComponentImage},
					},
				},
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(s.T().Context(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(s.T().Context()))

			jobs, err := s.kubeClient.BatchV1().Jobs(namespace).List(s.T().Context(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Require().Len(jobs.Items, 1)
			s.Equal(tt.want, jobs.Items[0].Spec.Template.Spec.Containers[0].Image)
		})
	}
}

func (s *syncerTestSuite) Test_Batch_AffinityFromRuntime() {
	const batchName, componentName, namespace, rdName, imageName, jobName = "any-batch", "compute", "any-ns", "any-rd", "any-image", "job1"
	const defaultArch, customArch, nodeType1, nodeType2 = defaults.DefaultNodeSelectorArchitecture, "customarch", "gpu-1", "gpu-2"

	nodeAffinity := func(key, value string) *corev1.Affinity {
		return &corev1.Affinity{NodeAffinity: &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
			{Key: key, Operator: corev1.NodeSelectorOpIn, Values: []string{value}},
		}}}}}}
	}

	defaultArchAffinity := nodeAffinity(corev1.LabelArchStable, defaultArch)
	defaultArchTolerations := []corev1.Toleration{{Key: kube.NodeTaintJobsKey, Operator: corev1.TolerationOpEqual, Value: defaultArch, Effect: corev1.TaintEffectNoSchedule}}

	customArchAffinity := nodeAffinity(corev1.LabelArchStable, customArch)
	customArchTolerations := []corev1.Toleration{{Key: kube.NodeTaintJobsKey, Operator: corev1.TolerationOpEqual, Value: customArch, Effect: corev1.TaintEffectNoSchedule}}

	nodeType1Affinity := nodeAffinity("radix-nodetype", nodeType1)
	nodeType1Tolerations := []corev1.Toleration{{Key: "radix-nodetype", Operator: corev1.TolerationOpEqual, Value: nodeType1, Effect: corev1.TaintEffectNoSchedule}}

	nodeType2Affinity := nodeAffinity("radix-nodetype", nodeType2)
	nodeType2Tolerations := []corev1.Toleration{{Key: "radix-nodetype", Operator: corev1.TolerationOpEqual, Value: nodeType2, Effect: corev1.TaintEffectNoSchedule}}

	cfg := config.Config{
		Runtime: config.RuntimeConfig{
			DefaultArchitecture: defaultArch,
			Architectures: map[string]config.ArchitectureSpec{
				defaultArch: {
					JobTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Affinity: defaultArchAffinity, Tolerations: defaultArchTolerations},
					},
				},
				customArch: {
					JobTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Affinity: customArchAffinity, Tolerations: customArchTolerations},
					},
				},
			},
			NodeTypes: map[string]config.NodeTypeConfig{
				nodeType1: {
					Architecture: defaultArch,
					WorkloadTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Affinity: nodeType1Affinity, Tolerations: nodeType1Tolerations},
					},
				},
				nodeType2: {
					Architecture: customArch,
					WorkloadTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{Affinity: nodeType2Affinity, Tolerations: nodeType2Tolerations},
					},
				},
			},
		},
	}

	tests := map[string]struct {
		rdRuntime           *radixv1.Runtime
		batchJobRuntime     *radixv1.Runtime
		expectedAffinity    *corev1.Affinity
		expectedTolerations []corev1.Toleration
	}{
		"default architecture": {
			expectedAffinity:    defaultArchAffinity,
			expectedTolerations: defaultArchTolerations,
		},
		"RD runtime architecture": {
			rdRuntime:           &radixv1.Runtime{Architecture: customArch},
			expectedAffinity:    customArchAffinity,
			expectedTolerations: customArchTolerations,
		},
		"RD runtime nodeType": {
			rdRuntime:           &radixv1.Runtime{NodeType: new(nodeType1)},
			expectedAffinity:    nodeType1Affinity,
			expectedTolerations: nodeType1Tolerations,
		},
		"RD runtime nodeType overrides RD runtime architecture": {
			rdRuntime:           &radixv1.Runtime{Architecture: customArch, NodeType: new(nodeType1)},
			expectedAffinity:    nodeType1Affinity,
			expectedTolerations: nodeType1Tolerations,
		},
		"BatchJob runtime architecture overrides RD runtime": {
			rdRuntime:           &radixv1.Runtime{NodeType: new(nodeType1)},
			batchJobRuntime:     &radixv1.Runtime{Architecture: customArch},
			expectedAffinity:    customArchAffinity,
			expectedTolerations: customArchTolerations,
		},
		"BatchJob runtime nodeType overrides RD runtime architecture": {
			rdRuntime:           &radixv1.Runtime{Architecture: customArch},
			batchJobRuntime:     &radixv1.Runtime{NodeType: new(nodeType1)},
			expectedAffinity:    nodeType1Affinity,
			expectedTolerations: nodeType1Tolerations,
		},
		"BatchJob runtime nodeType overrides RD runtime nodeType": {
			rdRuntime:           &radixv1.Runtime{NodeType: new(nodeType1)},
			batchJobRuntime:     &radixv1.Runtime{NodeType: new(nodeType2)},
			expectedAffinity:    nodeType2Affinity,
			expectedTolerations: nodeType2Tolerations,
		},
	}

	for name, tt := range tests {
		s.Run(name, func() {
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  componentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: jobName, Runtime: tt.batchJobRuntime},
					},
				},
			}
			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					Jobs: []radixv1.RadixDeployJobComponent{
						{Name: componentName, Image: imageName, Runtime: tt.rdRuntime},
					},
				},
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(s.T().Context(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, cfg)
			s.Require().NoError(sut.OnSync(s.T().Context()))

			allJobs, err := s.kubeClient.BatchV1().Jobs(namespace).List(s.T().Context(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Require().Len(allJobs.Items, 1)
			kubejob := allJobs.Items[0]
			s.Equal(tt.expectedAffinity, kubejob.Spec.Template.Spec.Affinity)
			s.ElementsMatch(tt.expectedTolerations, kubejob.Spec.Template.Spec.Tolerations)
		})
	}
}

func (s *syncerTestSuite) Test_Batch_ImagePullSecrets() {
	tests := map[string]struct {
		rdImagePullSecrets        []corev1.LocalObjectReference
		defaultRegistryAuthSecret string
		expectedImagePullSecrets  []corev1.LocalObjectReference
	}{
		"none defined => empty": {
			rdImagePullSecrets:        nil,
			defaultRegistryAuthSecret: "",
			expectedImagePullSecrets:  nil,
		},
		"rd defined": {
			rdImagePullSecrets:        []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
			defaultRegistryAuthSecret: "",
			expectedImagePullSecrets:  []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
		},
		"default defined": {
			rdImagePullSecrets:        nil,
			defaultRegistryAuthSecret: "default-auth",
			expectedImagePullSecrets:  []corev1.LocalObjectReference{{Name: "default-auth"}},
		},
		"both defined": {
			rdImagePullSecrets:        []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
			defaultRegistryAuthSecret: "default-auth",
			expectedImagePullSecrets:  []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}, {Name: "default-auth"}},
		},
	}

	for testName, test := range tests {
		s.Run(testName, func() {
			appName, envName, batchName, jobComponentName, rdName, jobName := "any-app", "any-env", "any-batch", "compute", "any-rd", "any-jobname"
			namespace := utils.GetEnvironmentNamespace(appName, envName)
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  jobComponentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: jobName},
					},
				},
			}

			rd := utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithDeploymentName(rdName).
				WithImagePullSecrets(test.rdImagePullSecrets).
				WithJobComponents(
					utils.NewDeployJobComponentBuilder().WithName(jobComponentName),
				).BuildRD()
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			cfg := config.Config{Common: config.CommonConfig{ExternalRegistryAuthSecret: test.defaultRegistryAuthSecret}}
			sut := s.createSyncer(batch, cfg)
			s.Require().NoError(sut.OnSync(context.Background()))
			allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
			s.Require().Len(allJobs.Items, 1)
			kubejob := allJobs.Items[0]
			s.ElementsMatch(test.expectedImagePullSecrets, kubejob.Spec.Template.Spec.ImagePullSecrets)
		})
	}
}

func (s *syncerTestSuite) Test_JobNotCreatedForJobWithPhaseDone() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: "job1"},
				{Name: "job2"},
				{Name: "job3"},
				{Name: "job4"},
				{Name: "job5"},
			},
		},
		Status: radixv1.RadixBatchStatus{
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: "job1", Phase: radixv1.BatchJobPhaseSucceeded},
				{Name: "job2", Phase: radixv1.BatchJobPhaseFailed},
				{Name: "job3", Phase: radixv1.BatchJobPhaseStopped},
				{Name: "job4", Phase: radixv1.BatchJobPhaseWaiting},
				{Name: "job5", Phase: radixv1.BatchJobPhaseActive},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.ElementsMatch([]string{getKubeJobName(batchName, "job4"), getKubeJobName(batchName, "job5")}, slice.Map(allJobs.Items, func(job batchv1.Job) string { return job.GetName() }))
}

func (s *syncerTestSuite) Test_BatchJobTimeLimitSeconds() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name, TimeLimitSeconds: new(int64(234))},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:             componentName,
					TimeLimitSeconds: new(int64(123)),
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(allJobs.Items, 2)
	job1 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job1Name) })[0]
	s.Equal(new(int64(123)), job1.Spec.Template.Spec.ActiveDeadlineSeconds)
	job2 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job2Name) })[0]
	s.Equal(new(int64(234)), job2.Spec.Template.Spec.ActiveDeadlineSeconds)
}

func (s *syncerTestSuite) Test_BatchJobBackoffLimit_WithJobComponentDefault() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name, BackoffLimit: new(int32(5))},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:         componentName,
					BackoffLimit: new(int32(4)),
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(allJobs.Items, 2)
	job1 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job1Name) })[0]
	s.Equal(new(int32(4)), job1.Spec.BackoffLimit)
	job2 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job2Name) })[0]
	s.Equal(new(int32(5)), job2.Spec.BackoffLimit)
}

func (s *syncerTestSuite) Test_BatchJobBackoffLimit_WithoutJobComponentDefault() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name, BackoffLimit: new(int32(5))},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(allJobs.Items, 2)
	job1 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job1Name) })[0]
	s.Equal(new(int32(0)), job1.Spec.BackoffLimit)
	job2 := slice.FindAll(allJobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job2Name) })[0]
	s.Equal(new(int32(5)), job2.Spec.BackoffLimit)
}

func (s *syncerTestSuite) Test_JobWithIdentity() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	jobName := "any-job"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: jobName}},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:     componentName,
					Identity: &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "a-client-id"}},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{
		Runtime: config.RuntimeConfig{
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
					},
				},
			},
		},
	})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	expectedPodLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAppIDLabel: "00000000000000000000000001", kube.RadixComponentLabel: componentName, kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule, kube.RadixBatchNameLabel: batchName, kube.RadixBatchJobNameLabel: jobName, "azure.workload.identity/use": "true"}
	s.Equal(expectedPodLabels, jobs.Items[0].Spec.Template.Labels)
	s.Equal(utils.GetComponentServiceAccountName(componentName), jobs.Items[0].Spec.Template.Spec.ServiceAccountName)
	s.Equal(new(false), jobs.Items[0].Spec.Template.Spec.AutomountServiceAccountToken)
}

func (s *syncerTestSuite) Test_JobWithPayload() {
	appName, batchName, componentName, namespace, rdName, payloadPath, secretName, secretKey := "any-app", "any-job", "compute", "any-ns", "any-rd", "/mnt/path", "any-payload-secret", "any-payload-key"
	jobName := "any-job"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{
					Name: jobName,
					PayloadSecretRef: &radixv1.PayloadSecretKeySelector{
						Name: secretName,
						Key:  secretKey,
					},
				},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:    componentName,
					Payload: &radixv1.RadixJobComponentPayload{Path: payloadPath},
				},
			},
		},
	}
	secret := corev1.Secret{
		Name: secretName,
		Labels: radixlabels.Merge(radixlabels.ForJobScheduleJobType(),
			radixlabels.ForApplicationName(appName),
			radixlabels.ForComponentName(componentName),
			radixlabels.ForRadixSecretType(kube.RadixSecretJobPayload)),
		Data: map[string][]byte{secretKey: []byte("any-payload")},
	}

	_, err := s.kubeClient.CoreV1().Secrets(namespace).Create(context.Background(), &secret, metav1.CreateOptions{})
	s.Require().NoError(err)
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	s.Equal(getKubeJobName(batchName, jobName), jobs.Items[0].Name)
	s.Require().Len(jobs.Items[0].Spec.Template.Spec.Volumes, 1)
	s.Equal(corev1.Volume{
		Name: jobPayloadVolumeName,
		Secret: &corev1.SecretVolumeSource{
			SecretName: secretName,
			Items:      []corev1.KeyToPath{{Key: secretKey, Path: "payload"}},
		},
	}, jobs.Items[0].Spec.Template.Spec.Volumes[0])
	s.Len(jobs.Items[0].Spec.Template.Spec.Containers[0].VolumeMounts, 1)
	s.Equal(corev1.VolumeMount{Name: jobPayloadVolumeName, ReadOnly: true, MountPath: payloadPath}, jobs.Items[0].Spec.Template.Spec.Containers[0].VolumeMounts[0])
}

func (s *syncerTestSuite) Test_ReadOnlyFileSystem() {
	appName, batchName, namespace, rdName := "any-app", "any-job", "any-ns", "any-rd"
	type scenarioSpec struct {
		readOnlyFileSystem         *bool
		expectedReadOnlyFileSystem *bool
	}
	tests := map[string]scenarioSpec{
		"notSet": {readOnlyFileSystem: nil, expectedReadOnlyFileSystem: nil},
		"false":  {readOnlyFileSystem: new(false), expectedReadOnlyFileSystem: new(false)},
		"true":   {readOnlyFileSystem: new(true), expectedReadOnlyFileSystem: new(true)},
	}
	for name, test := range tests {
		s.Run(name, func() {
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  "anyjob",
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: "any"},
					},
				},
			}

			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					AppName: appName,
					Jobs: []radixv1.RadixDeployJobComponent{
						{
							Name:               "anyjob",
							ReadOnlyFileSystem: test.readOnlyFileSystem,
						},
					},
				},
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(context.Background()))
			jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
			s.Require().Len(jobs.Items, 1)
			job1 := jobs.Items[0]
			s.Equal(test.expectedReadOnlyFileSystem, job1.Spec.Template.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem)
		})
	}
}

func (s *syncerTestSuite) Test_RunAsUser() {
	appName, batchName, namespace, rdName := "any-app", "any-job", "any-ns", "any-rd"
	type scenarioSpec struct {
		runAsUser         *int64
		expectedRunAsUser *int64
	}
	usr1000 := new(int64(1000))
	usr1001 := new(int64(1001))
	tests := map[string]scenarioSpec{
		"notSet": {runAsUser: nil, expectedRunAsUser: nil},
		"false":  {runAsUser: usr1001, expectedRunAsUser: usr1001},
		"true":   {runAsUser: usr1000, expectedRunAsUser: usr1000},
	}
	for name, test := range tests {
		s.Run(name, func() {
			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  "anyjob",
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: "any"},
					},
				},
			}

			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					AppName: appName,
					Jobs: []radixv1.RadixDeployJobComponent{
						{
							Name:      "anyjob",
							RunAsUser: test.runAsUser,
						},
					},
				},
			}
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(context.Background()))
			jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
			s.Require().Len(jobs.Items, 1)
			job1 := jobs.Items[0]
			s.Equal(test.expectedRunAsUser, job1.Spec.Template.Spec.Containers[0].SecurityContext.RunAsUser)
		})
	}
}

func (s *syncerTestSuite) Test_JobWithResources() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-job", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name, Resources: &radixv1.ResourceRequirements{
					Limits:   radixv1.ResourceList{"cpu": "700m", "memory": "701M"},
					Requests: radixv1.ResourceList{"cpu": "300m", "memory": "301M"},
				}},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
					Resources: radixv1.ResourceRequirements{
						Limits:   radixv1.ResourceList{"cpu": "800m", "memory": "801M"},
						Requests: radixv1.ResourceList{"cpu": "400m", "memory": "401M"},
					},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 2)
	job1 := slice.FindAll(jobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job1Name) })[0]
	s.Equal(int64(800), job1.Spec.Template.Spec.Containers[0].Resources.Limits.Cpu().MilliValue())
	s.Equal(int64(400), job1.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().MilliValue())
	s.Equal(int64(801), job1.Spec.Template.Spec.Containers[0].Resources.Limits.Memory().ScaledValue(resource.Mega))
	s.Equal(int64(401), job1.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().ScaledValue(resource.Mega))
	job2 := slice.FindAll(jobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, job2Name) })[0]
	s.Equal(int64(700), job2.Spec.Template.Spec.Containers[0].Resources.Limits.Cpu().MilliValue())
	s.Equal(int64(300), job2.Spec.Template.Spec.Containers[0].Resources.Requests.Cpu().MilliValue())
	s.Equal(int64(701), job2.Spec.Template.Spec.Containers[0].Resources.Limits.Memory().ScaledValue(resource.Mega))
	s.Equal(int64(301), job2.Spec.Template.Spec.Containers[0].Resources.Requests.Memory().ScaledValue(resource.Mega))
}

func (s *syncerTestSuite) Test_JobWithResources_MemoryLimitLiftedToBatchJobRequest() {
	const batchName, componentName, namespace, rdName, jobName = "any-batch", "compute", "any-ns", "any-rd", "job1"

	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{
					Name: jobName,
					Resources: &radixv1.ResourceRequirements{
						Requests: radixv1.ResourceList{
							"memory": "1Gi",
						},
					},
				},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:  componentName,
					Image: "alpine:latest",
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(s.T().Context(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	cfg := config.Config{
		Runtime: config.RuntimeConfig{
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name: config.WorkloadContainerName,
								Resources: corev1.ResourceRequirements{
									Limits: corev1.ResourceList{
										corev1.ResourceMemory: resource.MustParse("128Mi"),
									},
								},
							},
						},
					},
				},
			},
		},
	}

	sut := s.createSyncer(batch, cfg)
	s.Require().NoError(sut.OnSync(s.T().Context()))

	jobs, err := s.kubeClient.BatchV1().Jobs(namespace).List(s.T().Context(), metav1.ListOptions{})
	s.Require().NoError(err)
	s.Require().Len(jobs.Items, 1)
	s.Require().Len(jobs.Items[0].Spec.Template.Spec.Containers, 1)

	gotResources := jobs.Items[0].Spec.Template.Spec.Containers[0].Resources
	s.Equal(resource.MustParse("1Gi"), gotResources.Requests[corev1.ResourceMemory])
	s.Equal(resource.MustParse("1Gi"), gotResources.Limits[corev1.ResourceMemory])
}

func (s *syncerTestSuite) Test_JobWithVolumeMounts() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-job", "compute", "any-ns", "any-rd"
	jobName := "any-job"
	s.createNamespace(namespace, appName)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: jobName}},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
					VolumeMounts: []radixv1.RadixVolumeMount{
						{Name: "azureblob2name", Path: "/azureblob2path", BlobFuse2: &radixv1.RadixBlobFuse2VolumeMount{Protocol: radixv1.BlobFuse2ProtocolFuse2, Container: "azureblob2container"}},
					},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	job := slice.FindAll(jobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, jobName) })[0]
	s.Require().Len(job.Spec.Template.Spec.Volumes, 1)
	s.Require().Len(job.Spec.Template.Spec.Containers[0].VolumeMounts, 1)
	s.Equal(job.Spec.Template.Spec.Volumes[0].Name, job.Spec.Template.Spec.Containers[0].VolumeMounts[0].Name)
	s.Equal("/azureblob2path", job.Spec.Template.Spec.Containers[0].VolumeMounts[0].MountPath)
}

func (s *syncerTestSuite) Test_JobWithAzureSecretRefs() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-job", "compute", "any-app-dev", "any-rd"
	jobName := "any-job"
	s.createNamespace(namespace, appName)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: jobName}},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName:     appName,
			Environment: "dev",
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
					SecretRefs: radixv1.RadixSecretRefs{
						AzureKeyVaults: []radixv1.RadixAzureKeyVault{
							{Name: "kv1", Path: new("/mnt/kv1"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret", EnvVar: "SECRET1"}}},
							{Name: "kv2", Path: new("/mnt/kv2"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret", EnvVar: "SECRET2"}}},
						},
					},
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	rd, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	deploySyncer := deployment.NewDeploymentSyncer(s.kubeClient, s.kubeUtil, s.radixClient, s.dynamicClient, s.certClient, utils.NewRegistrationBuilder().WithName(appName).BuildRR(), rd, nil, config.Config{})
	s.Require().NoError(deploySyncer.OnSync(context.Background()))

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	job := slice.FindAll(jobs.Items, func(job batchv1.Job) bool { return job.GetName() == getKubeJobName(batchName, jobName) })[0]
	s.Require().Len(job.Spec.Template.Spec.Volumes, 2)
	s.Require().Len(job.Spec.Template.Spec.Containers[0].VolumeMounts, 2)
	s.True(slice.Any(job.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool { return env.Name == "SECRET1" && env.ValueFrom.SecretKeyRef != nil }))
	s.True(slice.Any(job.Spec.Template.Spec.Containers[0].Env, func(env corev1.EnvVar) bool { return env.Name == "SECRET2" && env.ValueFrom.SecretKeyRef != nil }))
}

func (s *syncerTestSuite) Test_StopJob() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	job1Name, job2Name := "job1", "job2"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: job1Name},
				{Name: job2Name},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	// Run initial sync to ensure k8s jobs are created
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(allJobs.Items, 2)

	// Stop first job and check that k8s job is deleted
	batch.Spec.Jobs[0].Stop = new(true)
	sut = s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	allJobs, _ = s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(allJobs.Items, 1)
	s.Equal(getKubeJobName(batchName, job2Name), allJobs.Items[0].GetName())

}

func (s *syncerTestSuite) Test_SyncErrorWhenJobMissingInRadixDeployment() {
	appName, batchName, componentName, namespace, rdName, missingComponentName := "any-app", "any-batch", "compute", "any-ns", "any-rd", "incorrect-job"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  missingComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: "any-job-name"}},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name: componentName,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	err = sut.OnSync(context.Background())
	s.Equal(err, newReconcileRadixDeploymentJobSpecNotFoundError(rdName, missingComponentName))
	var target reconcileStatus
	s.ErrorAs(err, &target)
	batch, _ = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batch.GetName(), metav1.GetOptions{})
	s.Equal(radixv1.BatchConditionTypeWaiting, batch.Status.Condition.Type)
	s.Equal(invalidDeploymentReferenceReason, batch.Status.Condition.Reason)
	s.Equal(err.Error(), batch.Status.Condition.Message)
	s.Equal(radixv1.RadixBatchReconcileFailed, batch.Status.ReconcileStatus)
}

func (s *syncerTestSuite) Test_SyncErrorWhenRadixDeploymentDoesNotExist() {
	batchName, namespace, missingRdName, anyJobComponentName := "any-batch", "any-ns", "missing-rd", "any-job"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: missingRdName},
				Job:                  anyJobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{{Name: "any-job-name"}},
		},
	}

	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	err = sut.OnSync(context.Background())
	s.Equal(err, newReconcileRadixDeploymentNotFoundError(missingRdName))
	var target reconcileStatus
	s.ErrorAs(err, &target)
	batch, _ = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batch.GetName(), metav1.GetOptions{})
	s.Equal(radixv1.BatchConditionTypeWaiting, batch.Status.Condition.Type)
	s.Equal(invalidDeploymentReferenceReason, batch.Status.Condition.Reason)
	s.Equal(radixv1.RadixBatchReconcileFailed, batch.Status.ReconcileStatus)
}

func (s *syncerTestSuite) Test_HandleJobStopWhenMissingRadixDeploymentConfig() {
	batchName, namespace, missingRdName, anyJobComponentName := "any-batch", "any-ns", "missing-rd", "any-job"
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: missingRdName},
				Job:                  anyJobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: "job1"},
				{Name: "job2"},
			},
		},
	}

	type expectedJobStatusSpec struct {
		name  string
		phase radixv1.RadixBatchJobPhase
	}
	type scenarioSpec struct {
		testName                  string
		stopStatus                map[string]bool
		expectedSyncErr           error
		expectedType              radixv1.RadixBatchConditionType
		expectedReason            string
		expectedMessage           string
		expectedJobStatuses       []expectedJobStatusSpec
		expectedCompletionTimeSet bool
	}

	scenarios := []scenarioSpec{
		{
			testName:                  "stop flag not set",
			expectedSyncErr:           newReconcileRadixDeploymentNotFoundError(missingRdName),
			expectedType:              radixv1.BatchConditionTypeWaiting,
			expectedReason:            invalidDeploymentReferenceReason,
			expectedMessage:           newReconcileRadixDeploymentNotFoundError(missingRdName).Error(),
			expectedCompletionTimeSet: false,
			expectedJobStatuses:       []expectedJobStatusSpec{{name: "job1", phase: radixv1.BatchJobPhaseWaiting}, {name: "job2", phase: radixv1.BatchJobPhaseWaiting}},
		},
		{
			testName:                  "stop flag set to false for both jobs",
			stopStatus:                map[string]bool{"job1": false, "job2": false},
			expectedSyncErr:           newReconcileRadixDeploymentNotFoundError(missingRdName),
			expectedType:              radixv1.BatchConditionTypeWaiting,
			expectedReason:            invalidDeploymentReferenceReason,
			expectedMessage:           newReconcileRadixDeploymentNotFoundError(missingRdName).Error(),
			expectedCompletionTimeSet: false,
			expectedJobStatuses:       []expectedJobStatusSpec{{name: "job1", phase: radixv1.BatchJobPhaseWaiting}, {name: "job2", phase: radixv1.BatchJobPhaseWaiting}},
		},
		{
			testName:                  "stop flag set to true for job1",
			stopStatus:                map[string]bool{"job1": true, "job2": false},
			expectedSyncErr:           newReconcileRadixDeploymentNotFoundError(missingRdName),
			expectedType:              radixv1.BatchConditionTypeWaiting,
			expectedReason:            invalidDeploymentReferenceReason,
			expectedMessage:           newReconcileRadixDeploymentNotFoundError(missingRdName).Error(),
			expectedCompletionTimeSet: false,
			expectedJobStatuses:       []expectedJobStatusSpec{{name: "job1", phase: radixv1.BatchJobPhaseStopped}, {name: "job2", phase: radixv1.BatchJobPhaseWaiting}},
		},
		{
			testName:                  "stop flag set to true for both jobs",
			stopStatus:                map[string]bool{"job1": true, "job2": true},
			expectedSyncErr:           nil,
			expectedType:              radixv1.BatchConditionTypeCompleted,
			expectedReason:            "",
			expectedMessage:           "",
			expectedCompletionTimeSet: true,
			expectedJobStatuses:       []expectedJobStatusSpec{{name: "job1", phase: radixv1.BatchJobPhaseStopped}, {name: "job2", phase: radixv1.BatchJobPhaseStopped}},
		},
	}

	for _, scenario := range scenarios {
		s.Run(scenario.testName, func() {
			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			for jobName, stop := range scenario.stopStatus {
				i := slice.FindIndex(batch.Spec.Jobs, func(j radixv1.RadixBatchJob) bool { return j.Name == jobName })
				batch.Spec.Jobs[i].Stop = new(stop)
			}
			sut := s.createSyncer(batch, config.Config{})
			err = sut.OnSync(context.Background())
			s.Equal(scenario.expectedSyncErr, err)
			batch, _ = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batch.GetName(), metav1.GetOptions{})
			s.Equal(scenario.expectedType, batch.Status.Condition.Type)
			s.Equal(scenario.expectedReason, batch.Status.Condition.Reason)
			s.Equal(scenario.expectedMessage, batch.Status.Condition.Message)
			s.Equal(scenario.expectedCompletionTimeSet, batch.Status.Condition.CompletionTime != nil)
			actualJobStatus := slice.Map(batch.Status.JobStatuses, func(s radixv1.RadixBatchJobStatus) expectedJobStatusSpec {
				return expectedJobStatusSpec{name: s.Name, phase: s.Phase}
			})
			s.ElementsMatch(scenario.expectedJobStatuses, actualJobStatus)
		})
	}

}

func (s *syncerTestSuite) Test_BatchJobStatus() {
	const (
		namespace        = "any-ns"
		appName          = "any-app"
		rdName           = "any-rd"
		jobComponentName = "any-job"
		batchName        = "any-rb"
		batchJobName     = "any-batch-job"
	)

	var (
		now time.Time = time.Date(2024, 1, 20, 8, 00, 00, 0, time.Local)
	)

	type kubeJobSpec struct {
		creationTimestamp metav1.Time
		status            batchv1.JobStatus
	}

	type jobSpec struct {
		stop             bool
		kubeJob          *kubeJobSpec
		currentJobStatus *radixv1.RadixBatchJobStatus
	}

	tests := map[string]struct {
		job            jobSpec
		expectedStatus radixv1.RadixBatchJobStatus
	}{
		"kubejob not active and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseWaiting,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Failed:       5,
			},
		},
		"kubejob not active and current status is set": {
			job: jobSpec{
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        "any-current-phase",
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Failed:       5,
				Restart:      "any-current-restart",
			},
		},

		"job stop set and no current status": {
			job: jobSpec{
				stop: true,
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:   radixv1.BatchJobPhaseStopped,
				EndTime: &metav1.Time{Time: now},
			},
		},
		"job stopped and current status is set": {
			job: jobSpec{
				stop: true,
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseStopped,
				CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
				EndTime:      &metav1.Time{Time: now},
				Restart:      "any-current-restart",
				Failed:       100,
			},
		},
		"kubejob active and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						Active:     1,
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseActive,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Failed:       5,
			},
		},
		"kubejob active and current status is set": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						Active:     1,
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}},
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseActive,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Restart:      "any-current-restart",
				Failed:       5,
			},
		},
		"kubejob active, ready and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						Active:     1,
						Ready:      new(int32(1)),
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseRunning,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Failed:       5,
			},
		},
		"kubejob active, ready and current status is set": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:     5,
						Active:     1,
						Ready:      new(int32(1)),
						StartTime:  &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{Type: "any-condition-type", Status: corev1.ConditionTrue, Reason: "any-condition-reason", Message: "any-condition-message", LastTransitionTime: metav1.Now()}},
					}},
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseRunning,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				Restart:      "any-current-restart",
				Failed:       5,
			},
		},
		"kubejob Complete condition and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobComplete,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseSucceeded,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Failed:       5,
			},
		},
		"kubejob Complete condition and current status is set": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobComplete,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}},
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseSucceeded,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Restart:      "any-current-restart",
				Failed:       5,
			},
		},
		"kubejob SuccessCriteriaMet condition and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobSuccessCriteriaMet,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseSucceeded,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Failed:       5,
			},
		},
		"kubejob SuccessCriteriaMet condition and current status is set": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobSuccessCriteriaMet,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}},
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseSucceeded,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Restart:      "any-current-restart",
				Failed:       5,
			},
		},
		"kubejob Failed condition and no current status": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobFailed,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}}},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseFailed,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Failed:       5,
			},
		},
		"kubejob Failed condition and current status is set": {
			job: jobSpec{
				kubeJob: &kubeJobSpec{
					creationTimestamp: metav1.Time{Time: now.Add(-5 * time.Hour)},
					status: batchv1.JobStatus{
						Failed:    5,
						Active:    1,
						Ready:     new(int32(1)),
						StartTime: &metav1.Time{Time: now.Add(-6 * time.Hour)},
						Conditions: []batchv1.JobCondition{{
							Type:               batchv1.JobFailed,
							Status:             corev1.ConditionTrue,
							Reason:             "any-condition-reason",
							Message:            "any-condition-message",
							LastTransitionTime: metav1.Time{Time: now.Add(-4 * time.Hour)}},
						},
					}},
				currentJobStatus: &radixv1.RadixBatchJobStatus{
					Restart:      "any-current-restart",
					CreationTime: &metav1.Time{Time: now.Add(-15 * time.Hour)},
					StartTime:    &metav1.Time{Time: now.Add(-16 * time.Hour)},
					EndTime:      &metav1.Time{Time: now.Add(-17 * time.Hour)},
					Phase:        "any-current-phase",
					Reason:       "any-current-reason",
					Message:      "any-current-message",
					Failed:       100,
				},
			},
			expectedStatus: radixv1.RadixBatchJobStatus{
				Phase:        radixv1.BatchJobPhaseFailed,
				CreationTime: &metav1.Time{Time: now.Add(-5 * time.Hour)},
				StartTime:    &metav1.Time{Time: now.Add(-6 * time.Hour)},
				EndTime:      &metav1.Time{Time: now.Add(-4 * time.Hour)},
				Reason:       "any-condition-reason",
				Message:      "any-condition-message",
				Restart:      "any-current-restart",
				Failed:       5,
			},
		},
	}

	jobLabelsFunc := func(jobName string) labels.Set {
		return radixlabels.Merge(
			radixlabels.ForApplicationName(appName),
			radixlabels.ForComponentName(jobComponentName),
			radixlabels.ForBatchName(batchName),
			radixlabels.ForJobScheduleJobType(),
			radixlabels.ForBatchJobName(jobName),
		)
	}

	for testName, test := range tests {
		s.Run(testName, func() {

			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{AppName: appName, Jobs: []radixv1.RadixDeployJobComponent{{Name: jobComponentName}}},
			}
			_, err := s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{LocalObjectReference: radixv1.LocalObjectReference{Name: rdName}, Job: jobComponentName},
					Jobs:                  []radixv1.RadixBatchJob{{Name: batchJobName, Stop: &test.job.stop}},
				},
			}
			if currentStatus := test.job.currentJobStatus; currentStatus != nil {
				batch.Status.JobStatuses = []radixv1.RadixBatchJobStatus{*currentStatus}
				batch.Status.JobStatuses[0].Name = batchJobName
			}
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)

			// Create k8s jobs required for building batch status
			if kubeJob := test.job.kubeJob; kubeJob != nil {
				j := &batchv1.Job{
					Name:              getKubeJobName(batchName, batchJobName),
					Namespace:         namespace,
					Labels:            jobLabelsFunc(batchJobName),
					CreationTimestamp: kubeJob.creationTimestamp,
					Status:            kubeJob.status,
				}
				_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), j, metav1.CreateOptions{})
				s.Require().NoError(err)
			}

			// Run test
			sut := s.createSyncer(batch, config.Config{}, WithClock(clock.NewFakeClock(now)))
			s.Require().NoError(sut.OnSync(context.Background()))
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
			s.Require().NoError(err)

			expectedStatus := test.expectedStatus
			expectedStatus.Name = batchJobName
			s.Equal([]radixv1.RadixBatchJobStatus{expectedStatus}, batch.Status.JobStatuses)
		})
	}
}

func (s *syncerTestSuite) Test_BatchStatusCondition() {
	const (
		namespace        = "any-ns"
		appName          = "any-app"
		rdName           = "any-rd"
		jobComponentName = "any-job"
		batchName        = "any-rb"
	)

	var (
		now time.Time = time.Date(2024, 1, 20, 8, 00, 00, 0, time.Local)
	)

	type jobSpec struct {
		stop          bool
		kubeJobStatus batchv1.JobStatus
	}

	type partialBatchStatus struct {
		jobPhases []radixv1.RadixBatchJobPhase
		condition radixv1.RadixBatchCondition
	}

	waitingJob := jobSpec{kubeJobStatus: batchv1.JobStatus{}}
	activeJob := jobSpec{kubeJobStatus: batchv1.JobStatus{Active: 1}}
	runningJob := jobSpec{kubeJobStatus: batchv1.JobStatus{Active: 1, Ready: new(int32(1))}}
	succeededJob := jobSpec{kubeJobStatus: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobComplete, Status: corev1.ConditionTrue}}}}
	failedJob := jobSpec{kubeJobStatus: batchv1.JobStatus{Conditions: []batchv1.JobCondition{{Type: batchv1.JobFailed, Status: corev1.ConditionTrue}}}}
	stoppedJob := jobSpec{stop: true}

	tests := map[string]struct {
		jobs           map[string]jobSpec
		expectedStatus partialBatchStatus
	}{
		"Waiting condition when all jobs Waiting": {
			jobs: map[string]jobSpec{
				"job1": waitingJob,
				"job2": waitingJob,
			},
			expectedStatus: partialBatchStatus{
				jobPhases: []radixv1.RadixBatchJobPhase{radixv1.BatchJobPhaseWaiting, radixv1.BatchJobPhaseWaiting},
				condition: radixv1.RadixBatchCondition{
					Type: radixv1.BatchConditionTypeWaiting,
				},
			},
		},
		"Completed condition when all jobs in done phase": {
			jobs: map[string]jobSpec{
				"job1": stoppedJob,
				"job2": succeededJob,
				"job3": failedJob,
			},
			expectedStatus: partialBatchStatus{
				jobPhases: []radixv1.RadixBatchJobPhase{radixv1.BatchJobPhaseStopped, radixv1.BatchJobPhaseSucceeded, radixv1.BatchJobPhaseFailed},
				condition: radixv1.RadixBatchCondition{
					Type:           radixv1.BatchConditionTypeCompleted,
					ActiveTime:     &metav1.Time{Time: now},
					CompletionTime: &metav1.Time{Time: now},
				},
			},
		},
	}

	// Build test spec for all job status phases that will lead to an Active condition
	activeJobsMap := map[radixv1.RadixBatchJobPhase]jobSpec{
		radixv1.BatchJobPhaseActive:  activeJob,
		radixv1.BatchJobPhaseRunning: runningJob,
	}
	allJobsMap := map[radixv1.RadixBatchJobPhase]jobSpec{
		radixv1.BatchJobPhaseWaiting:   waitingJob,
		radixv1.BatchJobPhaseActive:    activeJob,
		radixv1.BatchJobPhaseRunning:   runningJob,
		radixv1.BatchJobPhaseStopped:   stoppedJob,
		radixv1.BatchJobPhaseSucceeded: succeededJob,
		radixv1.BatchJobPhaseFailed:    failedJob,
	}
	for activeStatus, activeJob := range activeJobsMap {
		for anyStatus, anyJob := range allJobsMap {
			tests[fmt.Sprintf("Completed condition when jobs %s and %s", activeStatus, anyStatus)] = struct {
				jobs           map[string]jobSpec
				expectedStatus partialBatchStatus
			}{
				jobs: map[string]jobSpec{
					"job1": activeJob,
					"job2": anyJob,
				},
				expectedStatus: partialBatchStatus{
					jobPhases: []radixv1.RadixBatchJobPhase{activeStatus, anyStatus},
					condition: radixv1.RadixBatchCondition{
						Type:       radixv1.BatchConditionTypeActive,
						ActiveTime: &metav1.Time{Time: now},
					},
				},
			}
		}
	}

	jobLabelsFunc := func(jobName string) labels.Set {
		return radixlabels.Merge(
			radixlabels.ForApplicationName(appName),
			radixlabels.ForComponentName(jobComponentName),
			radixlabels.ForBatchName(batchName),
			radixlabels.ForJobScheduleJobType(),
			radixlabels.ForBatchJobName(jobName),
		)
	}

	for testName, test := range tests {
		s.Run(testName, func() {

			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{AppName: appName, Jobs: []radixv1.RadixDeployJobComponent{{Name: jobComponentName}}},
			}
			_, err := s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)

			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{LocalObjectReference: radixv1.LocalObjectReference{Name: rdName}, Job: jobComponentName},
					Jobs:                  []radixv1.RadixBatchJob{},
				},
			}
			for batchJobName, job := range test.jobs {
				batch.Spec.Jobs = append(batch.Spec.Jobs, radixv1.RadixBatchJob{Name: batchJobName, Stop: &job.stop})

				j := &batchv1.Job{
					Name:      getKubeJobName(batchName, batchJobName),
					Namespace: namespace,
					Labels:    jobLabelsFunc(batchJobName),
					Status:    job.kubeJobStatus,
				}
				_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), j, metav1.CreateOptions{})
				s.Require().NoError(err)
			}
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)

			// Run test
			sut := s.createSyncer(batch, config.Config{}, WithClock(clock.NewFakeClock(now)))
			s.Require().NoError(sut.OnSync(context.Background()))
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
			s.Require().NoError(err)

			actualJobPhases := slice.Map(batch.Status.JobStatuses, func(s radixv1.RadixBatchJobStatus) radixv1.RadixBatchJobPhase { return s.Phase })
			s.ElementsMatch(test.expectedStatus.jobPhases, actualJobPhases)
			s.Equal(test.expectedStatus.condition, batch.Status.Condition)
		})
	}
}

func (s *syncerTestSuite) Test_ShouldRestartBatchJobNotRestartedBefore() {
	const (
		appName          = "any-app"
		rdName           = "any-rd"
		namespace        = "any-ns"
		jobComponentName = "any-job"
		batchName        = "any-rb"
		batchJob1Name    = "job1"
		batchJob2Name    = "job2"
		restartTime      = "2020-01-01T08:00:00Z"
	)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  jobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: batchJob1Name, Restart: restartTime},
				{Name: batchJob2Name},
			},
		},
		Status: radixv1.RadixBatchStatus{
			Condition: radixv1.RadixBatchCondition{
				Type: radixv1.BatchConditionTypeCompleted,
			},
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: batchJob1Name, Phase: radixv1.BatchJobPhaseSucceeded},
				{Name: batchJob2Name, Phase: radixv1.BatchJobPhaseSucceeded},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs:    []radixv1.RadixDeployJobComponent{{Name: jobComponentName}},
		},
	}
	kubeJob := &batchv1.Job{
		Name:   "any-previous-job-name",
		Labels: radixlabels.Merge(radixlabels.ForBatchName(batchName), radixlabels.ForBatchJobName(batchJob1Name)),
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), kubeJob, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(restartTime, batch.Status.JobStatuses[0].Restart)
	s.Equal(radixv1.BatchJobPhaseWaiting, batch.Status.JobStatuses[0].Phase)
	s.Equal(radixv1.BatchConditionTypeActive, batch.Status.Condition.Type)
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	s.Equal(getKubeJobName(batchName, batchJob1Name), jobs.Items[0].GetName())
}

func (s *syncerTestSuite) Test_ShouldRestartBatchJobWithNewRestartTimestamp() {
	const (
		appName          = "any-app"
		rdName           = "any-rd"
		namespace        = "any-ns"
		jobComponentName = "any-job"
		batchName        = "any-rb"
		batchJob1Name    = "job1"
		batchJob2Name    = "job2"
		newRestartTime   = "2020-01-01T08:00:00Z"
		oldRestartTime   = "2020-01-01T07:00:00Z"
	)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  jobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: batchJob1Name, Restart: newRestartTime},
				{Name: batchJob2Name},
			},
		},
		Status: radixv1.RadixBatchStatus{
			Condition: radixv1.RadixBatchCondition{
				Type: radixv1.BatchConditionTypeCompleted,
			},
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: batchJob1Name, Phase: radixv1.BatchJobPhaseSucceeded, Restart: oldRestartTime},
				{Name: batchJob2Name, Phase: radixv1.BatchJobPhaseSucceeded},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs:    []radixv1.RadixDeployJobComponent{{Name: jobComponentName}},
		},
	}
	kubeJob := &batchv1.Job{
		Name:   "any-previous-job-name",
		Labels: radixlabels.Merge(radixlabels.ForBatchName(batchName), radixlabels.ForBatchJobName(batchJob1Name)),
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), kubeJob, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(newRestartTime, batch.Status.JobStatuses[0].Restart)
	s.Equal(radixv1.BatchJobPhaseWaiting, batch.Status.JobStatuses[0].Phase)
	s.Equal(radixv1.BatchConditionTypeActive, batch.Status.Condition.Type)
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	s.Equal(getKubeJobName(batchName, batchJob1Name), jobs.Items[0].GetName())
}

func (s *syncerTestSuite) Test_ShouldNotRestartBatchJobWhenAlreadyRestarted() {
	const (
		appName            = "any-app"
		rdName             = "any-rd"
		namespace          = "any-ns"
		jobComponentName   = "any-job"
		batchName          = "any-rb"
		batchJob1Name      = "job1"
		batchJob2Name      = "job2"
		restartTime        = "2020-01-01T08:00:00Z"
		exitingKubeJobName = "any-exiting-kube-job"
	)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  jobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: batchJob1Name, Restart: restartTime},
				{Name: batchJob2Name},
			},
		},
		Status: radixv1.RadixBatchStatus{
			Condition: radixv1.RadixBatchCondition{
				Type: radixv1.BatchConditionTypeCompleted,
			},
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: batchJob1Name, Phase: radixv1.BatchJobPhaseSucceeded, Restart: restartTime},
				{Name: batchJob2Name, Phase: radixv1.BatchJobPhaseSucceeded},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs:    []radixv1.RadixDeployJobComponent{{Name: jobComponentName}},
		},
	}
	kubeJob := &batchv1.Job{
		Name:   exitingKubeJobName,
		Labels: radixlabels.Merge(radixlabels.ForBatchName(batchName), radixlabels.ForBatchJobName(batchJob1Name)),
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), kubeJob, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(restartTime, batch.Status.JobStatuses[0].Restart)
	s.Equal(radixv1.BatchJobPhaseSucceeded, batch.Status.JobStatuses[0].Phase)
	s.Equal(radixv1.BatchConditionTypeCompleted, batch.Status.Condition.Type)
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	s.Equal(exitingKubeJobName, jobs.Items[0].GetName())
}

func (s *syncerTestSuite) Test_ShouldKeepRestartStatusOnSync() {
	const (
		appName            = "any-app"
		rdName             = "any-rd"
		namespace          = "any-ns"
		jobComponentName   = "any-job"
		batchName          = "any-rb"
		batchJob1Name      = "job1"
		batchJob2Name      = "job2"
		restartTime        = "2020-01-01T08:00:00Z"
		exitingKubeJobName = "any-exiting-kube-job"
	)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  jobComponentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: batchJob1Name, Restart: restartTime},
				{Name: batchJob2Name},
			},
		},
		Status: radixv1.RadixBatchStatus{
			Condition: radixv1.RadixBatchCondition{
				Type: radixv1.BatchConditionTypeActive,
			},
			JobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: batchJob1Name, Phase: radixv1.BatchJobPhaseWaiting, Restart: restartTime},
				{Name: batchJob2Name, Phase: radixv1.BatchJobPhaseSucceeded},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs:    []radixv1.RadixDeployJobComponent{{Name: jobComponentName}},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
	s.Require().NoError(err)
	s.Equal(restartTime, batch.Status.JobStatuses[0].Restart)
}

func (s *syncerTestSuite) Test_RestartCorrectlyHandledWithIntermediateStatusUpdates() {
	const (
		appName          = "any-app"
		rdName           = "any-rd"
		namespace        = "any-ns"
		jobComponentName = "any-job"
		batchName        = "any-rb"
		batchJobName     = "thejob"
		restartTime      = "2020-01-01T08:00:00Z"
	)
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  jobComponentName,
			},
			Jobs: func() []radixv1.RadixBatchJob {
				var jobs []radixv1.RadixBatchJob
				for i := range syncStatusForEveryNumberOfBatchJobsReconciled {
					jobs = append(jobs, radixv1.RadixBatchJob{Name: fmt.Sprintf("anyjob%v", i)})
				}
				jobs = append(jobs, radixv1.RadixBatchJob{Name: batchJobName, Restart: restartTime})
				return jobs
			}(),
		},
		Status: radixv1.RadixBatchStatus{
			Condition: radixv1.RadixBatchCondition{
				Type: radixv1.BatchConditionTypeCompleted,
			},
			JobStatuses: func() []radixv1.RadixBatchJobStatus {
				var jobs []radixv1.RadixBatchJobStatus
				for i := range syncStatusForEveryNumberOfBatchJobsReconciled {
					jobs = append(jobs, radixv1.RadixBatchJobStatus{Name: fmt.Sprintf("anyjob%v", i), Phase: radixv1.BatchJobPhaseSucceeded})
				}
				jobs = append(jobs, radixv1.RadixBatchJobStatus{Name: batchJobName, Phase: radixv1.BatchJobPhaseSucceeded})
				return jobs
			}(),
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs:    []radixv1.RadixDeployJobComponent{{Name: jobComponentName}},
		},
	}
	kubeJob := &batchv1.Job{
		Name:   "any-previous-job-name",
		Labels: radixlabels.Merge(radixlabels.ForBatchName(batchName), radixlabels.ForBatchJobName(batchJobName)),
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.kubeClient.BatchV1().Jobs(namespace).Create(context.Background(), kubeJob, metav1.CreateOptions{})
	s.Require().NoError(err)
	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Get(context.Background(), batchName, metav1.GetOptions{})
	s.Require().NoError(err)
	batchJobStatus, foundBatchJobStatus := slice.FindFirst(batch.Status.JobStatuses, func(s radixv1.RadixBatchJobStatus) bool { return s.Name == batchJobName })
	s.Require().True(foundBatchJobStatus)
	s.Equal(restartTime, batchJobStatus.Restart)
	s.Equal(radixv1.BatchJobPhaseWaiting, batchJobStatus.Phase)
	s.Equal(radixv1.BatchConditionTypeActive, batch.Status.Condition.Type)
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 1)
	s.Equal(getKubeJobName(batchName, batchJobName), jobs.Items[0].GetName())
}

func (s *syncerTestSuite) Test_FailurePolicy() {
	appName, batchName, componentName, namespace, rdName := "any-app", "any-batch", "compute", "any-ns", "any-rd"
	jobName1, jobName2 := "any-job1", "any-job2"
	rdFailurePolicy := &radixv1.RadixJobComponentFailurePolicy{
		Rules: []radixv1.RadixJobComponentFailurePolicyRule{
			{
				Action: radixv1.RadixJobComponentFailurePolicyActionFailJob,
				OnExitCodes: radixv1.RadixJobComponentFailurePolicyRuleOnExitCodes{
					Operator: radixv1.RadixJobComponentFailurePolicyRuleOnExitCodesOpIn,
					Values:   []int32{5, 3, 4},
				},
			},
		},
	}
	batchJobFailurePolicy := &radixv1.RadixJobComponentFailurePolicy{
		Rules: []radixv1.RadixJobComponentFailurePolicyRule{
			{
				Action: radixv1.RadixJobComponentFailurePolicyActionIgnore,
				OnExitCodes: radixv1.RadixJobComponentFailurePolicyRuleOnExitCodes{
					Operator: radixv1.RadixJobComponentFailurePolicyRuleOnExitCodesOpNotIn,
					Values:   []int32{4, 2, 3},
				},
			},
		},
	}
	batch := &radixv1.RadixBatch{
		Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
		Spec: radixv1.RadixBatchSpec{
			RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
				LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
				Job:                  componentName,
			},
			Jobs: []radixv1.RadixBatchJob{
				{Name: jobName1},
				{Name: jobName2, FailurePolicy: batchJobFailurePolicy},
			},
		},
	}
	rd := &radixv1.RadixDeployment{
		Name: rdName,
		Spec: radixv1.RadixDeploymentSpec{
			AppName: appName,
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:          componentName,
					FailurePolicy: rdFailurePolicy,
				},
			},
		},
	}
	batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
	s.Require().NoError(err)
	_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
	s.Require().NoError(err)

	sut := s.createSyncer(batch, config.Config{})
	s.Require().NoError(sut.OnSync(context.Background()))
	jobs, _ := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
	s.Require().Len(jobs.Items, 2)

	findJobByName := func(name string) func(j batchv1.Job) bool {
		return func(j batchv1.Job) bool { return j.ObjectMeta.Name == getKubeJobName(batchName, name) }
	}

	job1, found := slice.FindFirst(jobs.Items, findJobByName(jobName1))
	s.Require().True(found)
	expectedPodFailurePolicy := utils.GetPodFailurePolicy(rd.Spec.Jobs[0].FailurePolicy)
	s.Equal(expectedPodFailurePolicy, job1.Spec.PodFailurePolicy)

	job2, found := slice.FindFirst(jobs.Items, findJobByName(jobName2))
	s.Require().True(found)
	expectedPodFailurePolicy = utils.GetPodFailurePolicy(batch.Spec.Jobs[1].FailurePolicy)
	s.Equal(expectedPodFailurePolicy, job2.Spec.PodFailurePolicy)
}

func (s *syncerTestSuite) Test_CommandAndArgs() {
	const (
		appName, batchName, jobComponentName, jobName1, env1 = "any-app", "any-batch", "job1", "any-job1", "env1"
	)
	namespace := utils.GetEnvironmentNamespace(appName, env1)
	type scenario struct {
		jobCommand       *[]string
		jobArgs          *[]string
		componentCommand []string
		componentArgs    []string
		wantCommand      []string
		wantArgs         []string
	}
	scenarios := map[string]scenario{
		"command and args are not set": {
			wantCommand: nil,
			wantArgs:    nil,
		},
		"component single command is set": {
			componentCommand: []string{"bash"},
			wantCommand:      []string{"bash"},
		},
		"component command with arguments is set": {
			componentCommand: []string{"sh", "-c", "echo hello"},
			wantCommand:      []string{"sh", "-c", "echo hello"},
		},
		"component command is set and args are set": {
			componentCommand: []string{"sh", "-c"},
			componentArgs:    []string{"echo hello"},
			wantCommand:      []string{"sh", "-c"},
			wantArgs:         []string{"echo hello"},
		},
		"component only args are set": {
			componentArgs: []string{"--verbose", "--output=json"},
			wantArgs:      []string{"--verbose", "--output=json"},
		},
		"job single command is set": {
			jobCommand:  new([]string{"bash"}),
			wantCommand: []string{"bash"},
		},
		"job command with arguments is set": {
			jobCommand:  new([]string{"sh", "-c", "echo hello"}),
			wantCommand: []string{"sh", "-c", "echo hello"},
		},
		"job command is set and args are set": {
			jobCommand:  new([]string{"sh", "-c"}),
			jobArgs:     new([]string{"echo hello"}),
			wantCommand: []string{"sh", "-c"},
			wantArgs:    []string{"echo hello"},
		},
		"job only args are set": {
			jobArgs:  new([]string{"--verbose", "--output=json"}),
			wantArgs: []string{"--verbose", "--output=json"},
		},
		"job and component command and args are set, job takes precedence": {
			jobCommand:       new([]string{"job-cmd"}),
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"job-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"job command set, component args set, job command takes precedence, args from component": {
			jobCommand:    new([]string{"job-cmd"}),
			componentArgs: []string{"comp-arg1", "comp-arg2"},
			wantCommand:   []string{"job-cmd"},
			wantArgs:      []string{"comp-arg1", "comp-arg2"},
		},
		"job args set, component command set, job args take precedence, command from component": {
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			wantCommand:      []string{"comp-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"job command set, component command and args set, job command takes precedence, args from component": {
			jobCommand:       new([]string{"job-cmd"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"job-cmd"},
			wantArgs:         []string{"comp-arg1", "comp-arg2"},
		},
		"job args set, component command and args set, job args take precedence, command from component": {
			jobArgs:          new([]string{"job-arg1", "job-arg2"}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      []string{"comp-cmd"},
			wantArgs:         []string{"job-arg1", "job-arg2"},
		},
		"job command is empty array, component command set, job command overrides to empty": {
			jobCommand:       new([]string{}),
			componentCommand: []string{"comp-cmd"},
			wantCommand:      nil,
		},
		"job args is empty array, component args set, job args overrides to empty": {
			jobArgs:       new([]string{}),
			componentArgs: []string{"comp-arg1", "comp-arg2"},
			wantArgs:      nil,
		},
		"job command and args are empty arrays, component command and args set, job overrides to empty": {
			jobCommand:       new([]string{}),
			jobArgs:          new([]string{}),
			componentCommand: []string{"comp-cmd"},
			componentArgs:    []string{"comp-arg1", "comp-arg2"},
			wantCommand:      nil,
			wantArgs:         nil,
		},
	}

	for name, ts := range scenarios {
		s.Run(name, func() {
			job1Builder := utils.AnApplicationJobComponent().WithName(jobComponentName).
				WithImage("radixdev.azurecr.io/job:imagetag").WithSchedulerPort(new(int32(8080))).
				WithCommand(ts.componentCommand).WithArgs(ts.componentArgs)
			raBuilder := utils.NewRadixApplicationBuilder().WithAppName(appName).
				WithEnvironment(env1, "master").WithJobComponents(job1Builder)

			rd := utils.NewDeploymentBuilder().
				WithRadixApplication(raBuilder).
				WithAppName(appName).
				WithImageTag("imagetag").
				WithEnvironment(env1).
				WithJobComponent(utils.NewDeployJobComponentBuilder().
					WithName(jobComponentName).
					WithImage("radixdev.azurecr.io/job:imagetag").
					WithSchedulerPort(new(int32(8080))).
					WithCommand(ts.componentCommand).WithArgs(ts.componentArgs)).
				BuildRD()

			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rd.GetName()},
						Job:                  jobComponentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{Name: jobName1, Command: ts.jobCommand, Args: ts.jobArgs},
					},
				},
			}
			_, err := s.radixClient.RadixV1().RadixDeployments(namespace).Create(s.T().Context(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)
			batch, err = s.radixClient.RadixV1().RadixBatches(namespace).Create(s.T().Context(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)

			sut := s.createSyncer(batch, config.Config{})
			s.Require().NoError(sut.OnSync(s.T().Context()))

			kubeJobList, err := s.kubeClient.BatchV1().Jobs(namespace).List(s.T().Context(), metav1.ListOptions{})
			s.Require().NoError(err, "failed to list jobs")
			s.Require().Len(kubeJobList.Items, 1, "expected one job to be created")

			kubeJobContainer := kubeJobList.Items[0].Spec.Template.Spec.Containers[0]
			s.Equal(ts.wantCommand, kubeJobContainer.Command, "command in job should match expected")
			s.Equal(ts.wantArgs, kubeJobContainer.Args, "args in job should match expected")
		})
	}
}

func (s *syncerTestSuite) Test_SafeToRestartAnnotation() {
	const safeToEvictAnnotation = "cluster-autoscaler.kubernetes.io/safe-to-evict"

	tests := map[string]struct {
		componentSafeToRestart    *bool
		componentTimeLimitSeconds *int64
		batchJobSafeToRestart     *bool
		batchJobTimeLimitSeconds  *int64
		threshold                 int64
		expectedAnnotationValue   string
	}{
		"no safeToRestart, no timeLimitSeconds defaults to true": {
			threshold:               600,
			expectedAnnotationValue: "true",
		},
		"component safeToRestart true": {
			componentSafeToRestart:  new(true),
			threshold:               600,
			expectedAnnotationValue: "true",
		},
		"component safeToRestart false": {
			componentSafeToRestart:  new(false),
			threshold:               600,
			expectedAnnotationValue: "false",
		},
		"batchJob safeToRestart true overrides component false": {
			componentSafeToRestart:  new(false),
			batchJobSafeToRestart:   new(true),
			threshold:               600,
			expectedAnnotationValue: "true",
		},
		"batchJob safeToRestart false overrides component true": {
			componentSafeToRestart:  new(true),
			batchJobSafeToRestart:   new(false),
			threshold:               600,
			expectedAnnotationValue: "false",
		},
		"batchJob safeToRestart true, no component safeToRestart": {
			batchJobSafeToRestart:   new(true),
			threshold:               600,
			expectedAnnotationValue: "true",
		},
		"batchJob safeToRestart false, no component safeToRestart": {
			batchJobSafeToRestart:   new(false),
			threshold:               600,
			expectedAnnotationValue: "false",
		},
		"component timeLimitSeconds below threshold": {
			componentTimeLimitSeconds: new(int64(100)),
			threshold:                 600,
			expectedAnnotationValue:   "false",
		},
		"component timeLimitSeconds above threshold": {
			componentTimeLimitSeconds: new(int64(1000)),
			threshold:                 600,
			expectedAnnotationValue:   "true",
		},
		"component timeLimitSeconds equal to threshold": {
			componentTimeLimitSeconds: new(int64(600)),
			threshold:                 600,
			expectedAnnotationValue:   "true",
		},
		"batchJob timeLimitSeconds overrides component timeLimitSeconds, below threshold": {
			componentTimeLimitSeconds: new(int64(1000)),
			batchJobTimeLimitSeconds:  new(int64(100)),
			threshold:                 600,
			expectedAnnotationValue:   "false",
		},
		"batchJob timeLimitSeconds overrides component timeLimitSeconds, above threshold": {
			componentTimeLimitSeconds: new(int64(100)),
			batchJobTimeLimitSeconds:  new(int64(1000)),
			threshold:                 600,
			expectedAnnotationValue:   "true",
		},
		"safeToRestart takes precedence over timeLimitSeconds, component safeToRestart true with low time limit": {
			componentSafeToRestart:    new(true),
			componentTimeLimitSeconds: new(int64(100)),
			threshold:                 600,
			expectedAnnotationValue:   "true",
		},
		"safeToRestart takes precedence over timeLimitSeconds, component safeToRestart false with high time limit": {
			componentSafeToRestart:    new(false),
			componentTimeLimitSeconds: new(int64(1000)),
			threshold:                 600,
			expectedAnnotationValue:   "false",
		},
		"batchJob safeToRestart takes precedence over both timeLimitSeconds": {
			componentTimeLimitSeconds: new(int64(100)),
			batchJobTimeLimitSeconds:  new(int64(1000)),
			batchJobSafeToRestart:     new(false),
			threshold:                 600,
			expectedAnnotationValue:   "false",
		},
	}

	for testName, tt := range tests {
		s.Run(testName, func() {
			appName, envName, batchName, componentName, rdName, jobName := "any-app", "any-env", "any-batch", "compute", "any-rd", "any-job"
			namespace := utils.GetEnvironmentNamespace(appName, envName)

			batch := &radixv1.RadixBatch{
				Name: batchName, Labels: radixlabels.ForJobScheduleJobType(),
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: radixv1.LocalObjectReference{Name: rdName},
						Job:                  componentName,
					},
					Jobs: []radixv1.RadixBatchJob{
						{
							Name:             jobName,
							SafeToRestart:    tt.batchJobSafeToRestart,
							TimeLimitSeconds: tt.batchJobTimeLimitSeconds,
						},
					},
				},
			}

			rd := &radixv1.RadixDeployment{
				Name: rdName,
				Spec: radixv1.RadixDeploymentSpec{
					AppName: appName,
					Jobs: []radixv1.RadixDeployJobComponent{
						{
							Name:             componentName,
							Image:            "any-image",
							SafeToRestart:    tt.componentSafeToRestart,
							TimeLimitSeconds: tt.componentTimeLimitSeconds,
						},
					},
				},
			}

			batch, err := s.radixClient.RadixV1().RadixBatches(namespace).Create(context.Background(), batch, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments(namespace).Create(context.Background(), rd, metav1.CreateOptions{})
			s.Require().NoError(err)
			s.applyRadixDeploymentEnvVarsConfigMaps(s.kubeUtil, rd)

			cfg := config.Config{Operator: config.OperatorConfig{BatchSafeToRestartJobThreshold: tt.threshold}}
			sut := s.createSyncer(batch, cfg)
			s.Require().NoError(sut.OnSync(context.Background()))

			allJobs, err := s.kubeClient.BatchV1().Jobs(namespace).List(context.Background(), metav1.ListOptions{})
			s.Require().NoError(err)
			s.Require().Len(allJobs.Items, 1)
			kubejob := allJobs.Items[0]
			s.Equal(tt.expectedAnnotationValue, kubejob.Spec.Template.Annotations[safeToEvictAnnotation])
		})
	}
}
