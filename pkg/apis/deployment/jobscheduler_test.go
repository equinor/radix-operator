package deployment

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// syncDeploymentWithConfig persists rd in dynamicClient and runs the public DeploymentSyncer.OnSync entrypoint.
func syncDeploymentWithConfig(
	t *testing.T,
	dynamicClient client.Client,
	rr *radixv1.RadixRegistration,
	rd *radixv1.RadixDeployment,
	cfg config.Config,
) {
	t.Helper()
	ctx := t.Context()

	existing := &radixv1.RadixDeployment{}
	toSync := rd.DeepCopy()
	err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: rd.Namespace, Name: rd.Name}, existing)
	if k8serrors.IsNotFound(err) {
		err = dynamicClient.Create(ctx, toSync)
	} else if err == nil {
		toSync.ResourceVersion = existing.ResourceVersion
		err = dynamicClient.Update(ctx, toSync)
	}
	require.NoError(t, err)

	syncer := NewDeploymentSyncer(dynamicClient, rr, toSync, nil, cfg)
	require.NoError(t, syncer.OnSync(ctx))
}

func TestJobScheduler_DeploymentAndService(t *testing.T) {
	cfg := config.Config{
		Common: config.CommonConfig{ExternalRegistryAuthSecret: "reg-secret"},
		Operator: config.OperatorConfig{
			JobPerEnvironmentHistoryLimit:      15,
			DefaultRollingUpdateMaxUnavailable: "25%",
			DefaultRollingUpdateMaxSurge:       "50%",
		},
		Runtime: config.RuntimeConfig{
			JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"from-base": "yes"},
						Annotations: map[string]string{"from-base": "yes", "override-me": "from-base"},
					},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:            schedulerContainerName,
							Image:           "scheduler:base",
							ImagePullPolicy: corev1.PullAlways,
							Env:             []corev1.EnvVar{{Name: "READY_PORT", Value: "8081"}},
							Ports:           []corev1.ContainerPort{{Name: "readyz", ContainerPort: 18081}},
							ReadinessProbe: &corev1.Probe{
								HTTPGet: &corev1.HTTPGetAction{
									Path: "/readyz",
									Port: intstr.FromString("readyz"),
								},
							},
						}},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"from-overlay": "yes"},
						Annotations: map[string]string{"from-overlay": "yes", "override-me": "from-overlay"},
					},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:  schedulerContainerName,
							Image: "scheduler:overlay",
						}},
					},
				},
			},
		},
	}

	t.Run("merges base, overlay and runtime fields and creates scheduler service", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev", UID: "rd-uid", Generation: 3,
			Spec: radixv1.RadixDeploymentSpec{
				AppName:     "my-app", //nolint:staticcheck
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name:          "my-job",
					SchedulerPort: new(int32(8080)),
					Runtime:       &radixv1.Runtime{Architecture: "customarch"},
					EnvironmentVariables: radixv1.EnvVarsMap{
						defaults.RadixCommitHashEnvironmentVariable: "commit-123",
					},
				}},
			},
		}

		syncDeploymentWithConfig(t, dynamicClient, rr, rd, cfg)

		got, err := getDeployment(t, dynamicClient, rd.Namespace, "my-job")
		require.NoError(t, err)

		assert.Equal(t, "my-job", got.Name)
		assert.Equal(t, map[string]string{
			kube.RadixAppLabel:           "my-app",
			kube.RadixComponentLabel:     "my-job",
			kube.RadixComponentTypeLabel: string(radixv1.RadixComponentTypeJob),
			kube.RadixCommitLabel:        "commit-123",
		}, got.Labels)
		assert.Equal(t, map[string]string{kube.RadixDeploymentObservedGeneration: "3"}, got.Annotations)
		expectedOwnerRef := getOwnerReferenceOfDeployment(rd)
		expectedOwnerRef.BlockOwnerDeletion = new(true)
		assert.Equal(t, []metav1.OwnerReference{expectedOwnerRef}, got.OwnerReferences)
		require.NotNil(t, got.Spec.Replicas)
		assert.Equal(t, int32(1), *got.Spec.Replicas)
		assert.Equal(t, appsv1.DeploymentStrategy{
			Type: appsv1.RollingUpdateDeploymentStrategyType,
			RollingUpdate: &appsv1.RollingUpdateDeployment{
				MaxUnavailable: &intstr.IntOrString{Type: intstr.String, StrVal: "25%"},
				MaxSurge:       &intstr.IntOrString{Type: intstr.String, StrVal: "50%"},
			},
		}, got.Spec.Strategy)
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: "my-job"}, got.Spec.Selector.MatchLabels)
		assert.Nil(t, got.Spec.Template.Spec.Affinity, "job scheduler must not use job's runtime config")

		podLabels := got.Spec.Template.Labels
		assert.Equal(t, "yes", podLabels["from-base"])
		assert.Equal(t, "yes", podLabels["from-overlay"])
		assert.Equal(t, "my-app", podLabels[kube.RadixAppLabel])
		assert.Equal(t, rr.Spec.AppID.String(), podLabels[kube.RadixAppIDLabel])
		assert.Equal(t, "my-job", podLabels[kube.RadixComponentLabel])
		assert.Equal(t, "commit-123", podLabels[kube.RadixCommitLabel])
		assert.Equal(t, "true", podLabels[kube.RadixPodIsJobSchedulerLabel])

		podAnnotations := got.Spec.Template.Annotations
		assert.Equal(t, "yes", podAnnotations["from-base"])
		assert.Equal(t, "yes", podAnnotations["from-overlay"])
		assert.Equal(t, "from-overlay", podAnnotations["override-me"])

		assert.Equal(t, defaults.RadixJobSchedulerServiceAccountName, got.Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, new(true), got.Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, []corev1.LocalObjectReference{{Name: "reg-secret"}}, got.Spec.Template.Spec.ImagePullSecrets)

		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		c := got.Spec.Template.Spec.Containers[0]
		assert.Equal(t, schedulerContainerName, c.Name)
		assert.Equal(t, "scheduler:overlay", c.Image)
		assert.Equal(t, corev1.PullAlways, c.ImagePullPolicy)
		assert.Contains(t, c.Env, corev1.EnvVar{Name: "READY_PORT", Value: "8081"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixAppEnvironmentVariable, Value: "my-app"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixComponentEnvironmentVariable, Value: "my-job"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixDeploymentEnvironmentVariable, Value: "my-rd"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.EnvironmentnameEnvironmentVariable, Value: "dev"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.JobSchedulerHistoryLimit, Value: "15"})
		assert.ElementsMatch(t, []corev1.ContainerPort{
			{Name: "readyz", ContainerPort: 18081},
			{Name: defaults.RadixJobSchedulerPortName, ContainerPort: 8080, Protocol: corev1.ProtocolTCP},
		}, c.Ports)
		require.NotNil(t, c.ReadinessProbe)
		require.NotNil(t, c.ReadinessProbe.HTTPGet)
		assert.Equal(t, "/readyz", c.ReadinessProbe.HTTPGet.Path)
		assert.Equal(t, intstr.FromString("readyz"), c.ReadinessProbe.HTTPGet.Port)

		svc := &corev1.Service{}
		err = dynamicClient.Get(t.Context(), client.ObjectKey{Namespace: rd.Namespace, Name: "my-job"}, svc)
		require.NoError(t, err)
		assert.Equal(t, map[string]string{
			kube.RadixAppLabel:       "my-app",
			kube.RadixComponentLabel: "my-job",
		}, svc.Labels)
		assert.Equal(t, []metav1.OwnerReference{expectedOwnerRef}, svc.OwnerReferences)
		assert.Equal(t, corev1.ServiceTypeClusterIP, svc.Spec.Type)
		assert.Equal(t, map[string]string{
			kube.RadixComponentLabel:         "my-job",
			kube.RadixPodIsJobSchedulerLabel: "true",
		}, svc.Spec.Selector)
		require.Len(t, svc.Spec.Ports, 1)
		assert.Equal(t, defaults.RadixJobSchedulerPortName, svc.Spec.Ports[0].Name)
		assert.Equal(t, int32(8080), svc.Spec.Ports[0].Port)
	})

	t.Run("omits imagePullSecrets when ExternalRegistryAuthSecret is empty", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				Environment: "dev",
				Jobs:        []radixv1.RadixDeployJobComponent{{Name: "my-job"}},
			},
		}
		cfgNoPullSecret := cfg
		cfgNoPullSecret.Common.ExternalRegistryAuthSecret = ""

		syncDeploymentWithConfig(t, dynamicClient, rr, rd, cfgNoPullSecret)

		got, err := getDeployment(t, dynamicClient, rd.Namespace, "my-job")
		require.NoError(t, err)
		assert.Empty(t, got.Spec.Template.Spec.ImagePullSecrets)
	})

	t.Run("forwards only restart env var from job component and uses operator history limit", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name: "my-job",
					EnvironmentVariables: radixv1.EnvVarsMap{
						defaults.RadixRestartEnvironmentVariable: "2026-12-03T12:00:00Z",
						defaults.JobSchedulerHistoryLimit:        "100",
						"JOB_ONLY_VAR":                           "secret-or-job-value",
					},
				}},
			},
		}

		syncDeploymentWithConfig(t, dynamicClient, rr, rd, cfg)

		got, err := getDeployment(t, dynamicClient, rd.Namespace, "my-job")
		require.NoError(t, err)
		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		env := got.Spec.Template.Spec.Containers[0].Env
		assert.Contains(t, env, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: "2026-12-03T12:00:00Z"})
		assert.Contains(t, env, corev1.EnvVar{Name: defaults.JobSchedulerHistoryLimit, Value: "15"})
		assert.NotContains(t, env, corev1.EnvVar{Name: defaults.JobSchedulerHistoryLimit, Value: "100"})
		for _, e := range env {
			assert.NotEqual(t, "JOB_ONLY_VAR", e.Name)
		}
	})

	t.Run("does not add Azure workload identity label to scheduler pod when job has Azure identity", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name:     "my-job",
					Identity: &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "client-id"}},
				}},
			},
		}

		syncDeploymentWithConfig(t, dynamicClient, rr, rd, cfg)

		got, err := getDeployment(t, dynamicClient, rd.Namespace, "my-job")
		require.NoError(t, err)
		assert.NotContains(t, got.Spec.Template.Labels, "azure.workload.identity/use")
		assert.Equal(t, defaults.RadixJobSchedulerServiceAccountName, got.Spec.Template.Spec.ServiceAccountName)
	})

	t.Run("handles nil and zero SchedulerPort without creating service and keeps readyz probe", func(t *testing.T) {
		for _, tc := range []struct {
			name string
			port *int32
		}{
			{name: "nil", port: nil},
			{name: "zero", port: new(int32(0))},
		} {
			t.Run(tc.name, func(t *testing.T) {
				dynamicClient := test.CreateClient()
				rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
				rd := &radixv1.RadixDeployment{
					Name: "my-rd", Namespace: "my-app-dev",
					Spec: radixv1.RadixDeploymentSpec{
						Environment: "dev",
						Jobs: []radixv1.RadixDeployJobComponent{{
							Name:          "cron-only-job",
							SchedulerPort: tc.port,
						}},
					},
				}

				syncDeploymentWithConfig(t, dynamicClient, rr, rd, cfg)

				got, err := getDeployment(t, dynamicClient, rd.Namespace, "cron-only-job")
				require.NoError(t, err)
				require.Len(t, got.Spec.Template.Spec.Containers, 1)
				assert.Equal(t, []corev1.ContainerPort{{Name: "readyz", ContainerPort: 18081}}, got.Spec.Template.Spec.Containers[0].Ports)
				require.NotNil(t, got.Spec.Template.Spec.Containers[0].ReadinessProbe)
				require.NotNil(t, got.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet)
				assert.Equal(t, "/readyz", got.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path)

				err = dynamicClient.Get(t.Context(), client.ObjectKey{Namespace: rd.Namespace, Name: "cron-only-job"}, &corev1.Service{})
				assert.True(t, k8serrors.IsNotFound(err))
			})
		}
	})
}

func TestJobScheduler_ServiceMonitor(t *testing.T) {
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
	rd := &radixv1.RadixDeployment{
		Name: "my-rd", Namespace: "my-app-dev",
		Spec: radixv1.RadixDeploymentSpec{
			Environment: "dev",
			Jobs: []radixv1.RadixDeployJobComponent{
				{
					Name:       "job-with-config",
					Monitoring: true,
					Ports: []radixv1.ComponentPort{
						{Name: "http", Port: 8080},
						{Name: "metrics", Port: 9090},
					},
					MonitoringConfig: radixv1.MonitoringConfig{
						PortName: "metrics",
						Path:     "/metrics",
					},
				},
				{
					Name:       "job-default-port",
					Monitoring: true,
					Ports: []radixv1.ComponentPort{
						{Name: "http", Port: 8080},
						{Name: "metrics", Port: 9090},
					},
				},
				{
					Name:       "job-disabled",
					Monitoring: false,
					Ports:      []radixv1.ComponentPort{{Name: "http", Port: 8080}},
					MonitoringConfig: radixv1.MonitoringConfig{
						PortName: "http",
						Path:     "/metrics",
					},
				},
			},
		},
	}

	ctx := t.Context()
	syncDeploymentWithConfig(t, dynamicClient, rr, rd, testConfig)

	serviceMonitors := &monitoringv1.ServiceMonitorList{}
	require.NoError(t, dynamicClient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	require.Len(t, serviceMonitors.Items, 2)

	smWithConfig := getServiceMonitorByName("job-with-config", serviceMonitors)
	require.NotNil(t, smWithConfig)
	assert.Equal(t, "my-app-dev-job-with-config", smWithConfig.Spec.JobLabel)
	assert.Equal(t, []string{rd.Namespace}, smWithConfig.Spec.NamespaceSelector.MatchNames)
	assert.Equal(t, map[string]string{kube.RadixComponentLabel: "job-with-config"}, smWithConfig.Spec.Selector.MatchLabels)
	require.Len(t, smWithConfig.Spec.Endpoints, 1)
	assert.Equal(t, "metrics", smWithConfig.Spec.Endpoints[0].Port)
	assert.Equal(t, "/metrics", smWithConfig.Spec.Endpoints[0].Path)

	smDefaultPort := getServiceMonitorByName("job-default-port", serviceMonitors)
	require.NotNil(t, smDefaultPort)
	require.Len(t, smDefaultPort.Spec.Endpoints, 1)
	assert.Equal(t, "http", smDefaultPort.Spec.Endpoints[0].Port)
	assert.Equal(t, "", smDefaultPort.Spec.Endpoints[0].Path)

	assert.Nil(t, getServiceMonitorByName("job-disabled", serviceMonitors))

	// Update monitoring config and verify existing ServiceMonitor is updated
	rd.Spec.Jobs[0].MonitoringConfig.Path = "/custom-metrics"
	syncDeploymentWithConfig(t, dynamicClient, rr, rd, testConfig)

	serviceMonitors = &monitoringv1.ServiceMonitorList{}
	require.NoError(t, dynamicClient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	smWithConfig = getServiceMonitorByName("job-with-config", serviceMonitors)
	require.NotNil(t, smWithConfig)
	assert.Equal(t, "/custom-metrics", smWithConfig.Spec.Endpoints[0].Path)

	// Disable monitoring on job-with-config and remove job-default-port from spec
	rd.Spec.Jobs = []radixv1.RadixDeployJobComponent{
		{
			Name:       "job-with-config",
			Monitoring: false,
			Ports:      []radixv1.ComponentPort{{Name: "metrics", Port: 9090}},
		},
	}
	syncDeploymentWithConfig(t, dynamicClient, rr, rd, testConfig)

	serviceMonitors = &monitoringv1.ServiceMonitorList{}
	require.NoError(t, dynamicClient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	assert.Empty(t, serviceMonitors.Items)
}

func TestJobScheduler_MultiJob_ContainsAllElements(t *testing.T) {
	commitId := string(uuid.NewUUID())
	adminGroups, readerGroups := []string{"adm1", "adm2"}, []string{"rdr1", "rdr2"}
	adminUsers, readerUsers := []string{"admUsr1", "admUsr2"}, []string{"rdrUsr1", "rdrUsr2"}

	for _, jobsExist := range []bool{false, true} {
		testScenario := "Creating deployment"
		if jobsExist {
			testScenario = "Updating deployment"
		}

		dynamicClient := test.CreateClient()

		t.Run(testScenario, func(t *testing.T) {
			aRadixRegistrationBuilder := utils.ARadixRegistration().WithAdGroups(adminGroups).WithAdUsers(adminUsers).WithReaderAdGroups(readerGroups).WithReaderAdUsers(readerUsers)
			aRadixApplicationBuilder := utils.ARadixApplication().
				WithRadixRegistration(aRadixRegistrationBuilder)
			environment := "test"
			appName := "edcradix"
			jobName := "job"
			jobName2 := "job2"
			outdatedSecret := "outdatedSecret"
			remainingSecret := "remainingSecret"
			addingSecret := "addingSecret"
			blobCsiAzureVolumeName := "blobCsiAzure_volume_1"
			payloadPath := "payloadpath"
			if jobsExist {
				existingRadixDeploymentBuilder := utils.ARadixDeployment().
					WithDeploymentName("deploy-update").
					WithRadixApplication(aRadixApplicationBuilder).
					WithAppName(appName).
					WithImageTag("old_axmz8").
					WithEnvironment(environment).
					WithJobComponents(
						utils.NewDeployJobComponentBuilder().
							WithName(jobName).
							WithImage("job:latest").
							WithPorts([]radixv1.ComponentPort{{Name: "http", Port: 3002}}).
							WithEnvironmentVariable("a_variable", "a_value").
							WithMonitoring(true).
							WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, commitId).
							WithResource(map[string]string{
								"memory": "65Mi",
								"cpu":    "251m",
							}, map[string]string{
								"memory": "129Mi",
								"cpu":    "501m",
							}).
							WithSchedulerPort(new(int32(9000))).
							WithPayloadPath(&payloadPath).
							WithSecrets([]string{remainingSecret, addingSecret}).
							WithAlwaysPullImageOnDeploy(false).
							WithRuntime(&radixv1.Runtime{Architecture: "customarch"}),
					).
					WithComponents()
				_, err := ApplyDeploymentWithSync(dynamicClient, existingRadixDeploymentBuilder)
				require.NoError(t, err)
			} else {
				aRadixDeploymentBuilder := utils.ARadixDeployment().
					WithDeploymentName("deploy-create").
					WithRadixApplication(aRadixApplicationBuilder).
					WithAppName(appName).
					WithImageTag("axmz8").
					WithEnvironment(environment).
					WithJobComponents(
						utils.NewDeployJobComponentBuilder().
							WithName(jobName).
							WithImage("job:latest").
							WithPorts([]radixv1.ComponentPort{{Name: "http", Port: 3002}}).
							WithEnvironmentVariable("a_variable", "a_value").
							WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, commitId).
							WithMonitoring(true).
							WithResource(map[string]string{
								"memory": "65Mi",
								"cpu":    "251m",
							}, map[string]string{
								"memory": "129Mi",
								"cpu":    "501m",
							}).
							WithVolumeMounts(
								radixv1.RadixVolumeMount{
									Name:      blobCsiAzureVolumeName,
									Path:      "some-path",
									BlobFuse2: &radixv1.RadixBlobFuse2VolumeMount{Container: "some-storage"},
								}).
							WithSchedulerPort(new(int32(8000))).
							WithPayloadPath(&payloadPath).
							WithSecrets([]string{outdatedSecret, remainingSecret}).
							WithAlwaysPullImageOnDeploy(false).
							WithRuntime(&radixv1.Runtime{Architecture: "customarch"}),
						utils.NewDeployJobComponentBuilder().
							WithName(jobName2).WithSchedulerPort(new(int32(8000))).WithRuntime(&radixv1.Runtime{Architecture: "customarch"}),
					).
					WithComponents()

				_, err := ApplyDeploymentWithSync(dynamicClient, aRadixDeploymentBuilder)
				require.NoError(t, err)
			}

			envNamespace := utils.GetEnvironmentNamespace(appName, environment)

			t.Run("validate deploy", func(t *testing.T) {
				allDeployments, err := listDeployments(t, dynamicClient, envNamespace)
				require.NoError(t, err)
				deployments := getDeploymentsForRadixComponents(allDeployments.Items)
				jobAuxDeployments := getDeploymentsForRadixJobAux(allDeployments.Items)
				if jobsExist {
					assert.Equal(t, 1, len(deployments), "Number of deployments wasn't as expected")
					assert.Equal(t, 1, len(jobAuxDeployments), "Unexpected job aux deployments component amount")
				} else {
					assert.Equal(t, 2, len(deployments), "Number of deployments wasn't as expected")
					assert.Equal(t, 2, len(jobAuxDeployments), "Unexpected job aux deployments component amount")
				}

				assert.Equal(t, jobName, getDeploymentByName(jobName, deployments).Name, "app deployment not there")
				assert.Equal(t, int32(1), *getDeploymentByName(jobName, deployments).Spec.Replicas, "number of replicas was unexpected")
				jobContainer := getContainerByName(schedulerContainerName, getDeploymentByName(jobName, deployments).Spec.Template.Spec.Containers)
				require.NotNil(t, jobContainer)
				assert.Equal(t, "docker.io/radix-job-scheduler:main-latest", jobContainer.Image)
				envVars := jobContainer.Env
				assert.Len(t, envVars, 5, "number of environment variables was unexpected for job scheduler")
				assert.Equal(t, appName, getEnvVariableByName(defaults.RadixAppEnvironmentVariable, envVars, nil))
				assert.Equal(t, jobName, getEnvVariableByName(defaults.RadixComponentEnvironmentVariable, envVars, nil))
				assert.Equal(t, environment, getEnvVariableByName(defaults.EnvironmentnameEnvironmentVariable, envVars, nil))
				assert.Equal(t, "10", getEnvVariableByName(defaults.JobSchedulerHistoryLimit, envVars, nil))

				if jobsExist {
					assert.Equal(t, "deploy-update", getEnvVariableByName(defaults.RadixDeploymentEnvironmentVariable, envVars, nil))
					assert.Equal(t, []corev1.ContainerPort{{Name: defaults.RadixJobSchedulerPortName, ContainerPort: 9000, Protocol: corev1.ProtocolTCP}}, jobContainer.Ports)
				} else {
					assert.Equal(t, "deploy-create", getEnvVariableByName(defaults.RadixDeploymentEnvironmentVariable, envVars, nil))
					assert.Equal(t, []corev1.ContainerPort{{Name: defaults.RadixJobSchedulerPortName, ContainerPort: 8000, Protocol: corev1.ProtocolTCP}}, jobContainer.Ports)
				}
			})

			t.Run("validate hpa", func(t *testing.T) {
				hpas := &autoscalingv2.HorizontalPodAutoscalerList{}
				require.NoError(t, dynamicClient.List(context.Background(), hpas, client.InNamespace(envNamespace)))
				assert.Equal(t, 0, len(hpas.Items), "Number of horizontal pod autoscaler wasn't as expected")
			})

			t.Run("validate service", func(t *testing.T) {
				services := &corev1.ServiceList{}
				require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
				expectedServices := getServicesForRadixComponents(&services.Items)
				var jobNames []string
				if jobsExist {
					jobNames = []string{jobName}
					assert.Equal(t, 1, len(expectedServices), "Number of services wasn't as expected")
				} else {
					jobNames = []string{jobName, jobName2}
					assert.Equal(t, 2, len(expectedServices), "Number of services wasn't as expected")
				}

				for _, job := range jobNames {
					svc := getServiceByName(job, services)
					assert.NotNil(t, svc, "job service does not exist")
					assert.Equal(t, map[string]string{kube.RadixComponentLabel: job, kube.RadixPodIsJobSchedulerLabel: "true"}, svc.Spec.Selector)
				}
			})

			t.Run("validate secrets", func(t *testing.T) {
				secrets := &corev1.SecretList{}
				require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))

				if !jobsExist {
					assert.Equal(t, 2, len(secrets.Items), "Number of secrets was not according to spec")
				} else {
					assert.Equal(t, 1, len(secrets.Items), "Number of secrets was not according to spec")
				}

				jobSecretName := utils.GetComponentSecretName(jobName)
				assert.True(t, secretByNameExists(jobSecretName, secrets), "Job secret is not as expected")

				blobCsiAzureFuseSecretExists := secretByNameExists(defaults.GetCsiAzureVolumeMountCredsSecretName(jobName, blobCsiAzureVolumeName), secrets)
				if !jobsExist {
					assert.True(t, blobCsiAzureFuseSecretExists, "expected blob CSI Azure volume mount secret")
				} else {
					assert.False(t, blobCsiAzureFuseSecretExists, "unexpected volume mount secrets")
				}
			})

			t.Run("validate service accounts", func(t *testing.T) {
				serviceAccounts := &corev1.ServiceAccountList{}
				require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNamespace)))
				assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
			})

			t.Run("validate roles and rolebindings", func(t *testing.T) {
				roles := &rbacv1.RoleList{}
				require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(envNamespace)))
				assert.Subset(t, getRoleNames(roles), []string{"radix-app-adm-job", "radix-app-reader-job"})

				rolebindings := &rbacv1.RoleBindingList{}
				require.NoError(t, dynamicClient.List(context.Background(), rolebindings, client.InNamespace(envNamespace)))
				assert.Subset(t, getRoleBindingNames(rolebindings), []string{"radix-app-adm-job", "radix-app-reader-job", defaults.RadixJobSchedulerRoleName})
				assert.ElementsMatch(t, slices.Concat(adminGroups, adminUsers), slice.Map(getRoleBindingByName("radix-app-adm-job", rolebindings).Subjects, func(s rbacv1.Subject) string { return s.Name }))
				assert.ElementsMatch(t, slices.Concat(readerGroups, readerUsers), slice.Map(getRoleBindingByName("radix-app-reader-job", rolebindings).Subjects, func(s rbacv1.Subject) string { return s.Name }))
			})

			t.Run("validate networkpolicy", func(t *testing.T) {
				np := &networkingv1.NetworkPolicyList{}
				require.NoError(t, dynamicClient.List(context.Background(), np, client.InNamespace(envNamespace)))
				assert.Equal(t, 3, len(np.Items), "Number of networkpolicy was not expected")
			})
		})
	}
}

func TestJobScheduler_GarbageCollectDeployments(t *testing.T) {
	const (
		appName = "any-app"
		envName = "any-env"
	)

	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()
	job1 := utils.NewDeployJobComponentBuilder().WithName("job1").WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "any"}})
	job2 := utils.NewDeployJobComponentBuilder().WithName("job2").WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "any"}})
	deploymentBuilder := utils.NewDeploymentBuilder().
		WithRadixApplication(utils.NewRadixApplicationBuilder().WithAppName(appName).WithRadixRegistration(utils.NewRegistrationBuilder().WithName(appName))).
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents().
		WithJobComponents(job1, job2)

	_, err := ApplyDeploymentWithSync(dynamicClient, deploymentBuilder)
	require.NoError(t, err)

	deploymentBuilder.WithJobComponents(job1)
	_, err = ApplyDeploymentWithSync(dynamicClient, deploymentBuilder)
	require.NoError(t, err)
	deployments, err := listDeployments(t, dynamicClient, ns)
	require.NoError(t, err)
	actualDeploymentNames := slice.Map(deployments.Items, func(o appsv1.Deployment) string { return o.Name })
	assert.ElementsMatch(t, []string{"job1", "job1-aux"}, actualDeploymentNames)
}

func TestJobScheduler_ObjectsGarbageCollected(t *testing.T) {
	type theoryData struct {
		name             string
		builder          utils.DeploymentBuilder
		expectedJobs     []string
		expectedSecrets  []string
		expectedServices []string
	}

	testTheory := func(theory *theoryData) {
		addJob := func(c client.Client, name, namespace, componentName string, isJobSchedulerJob bool) {
			lbls := map[string]string{"item-in-test": "true"}
			if strings.TrimSpace(componentName) != "" {
				lbls[kube.RadixComponentLabel] = componentName
			}
			if isJobSchedulerJob {
				lbls[kube.RadixJobTypeLabel] = kube.RadixJobTypeJobSchedule
			}
			require.NoError(t, c.Create(context.Background(), &batchv1.Job{
				Name:      name,
				Namespace: namespace,
				Labels:    lbls,
			}))
		}

		addSecret := func(c client.Client, name, namespace, componentName string) {
			lbls := map[string]string{"item-in-test": "true", kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule}
			if strings.TrimSpace(componentName) != "" {
				lbls[kube.RadixComponentLabel] = componentName
			}
			require.NoError(t, c.Create(context.Background(), &corev1.Secret{
				Name:      name,
				Namespace: namespace,
				Labels:    lbls,
			}))
		}

		addService := func(c client.Client, name, namespace, componentName string) {
			lbls := map[string]string{"item-in-test": "true", kube.RadixJobTypeLabel: kube.RadixJobTypeJobSchedule}
			if strings.TrimSpace(componentName) != "" {
				lbls[kube.RadixComponentLabel] = componentName
			}
			require.NoError(t, c.Create(context.Background(), &corev1.Service{
				Name:      name,
				Namespace: namespace,
				Labels:    lbls,
			}))
		}

		t.Run(theory.name, func(t *testing.T) {
			t.Parallel()
			dynamicClient := test.CreateClient()

			addJob(dynamicClient, "dev-job-job1", "app-dev", "job", true)
			addJob(dynamicClient, "dev-job-job2", "app-dev", "job", true)
			addJob(dynamicClient, "dev-nonscheduler-job", "app-dev", "job", false)
			addJob(dynamicClient, "dev-compute-job1", "app-dev", "compute", true)
			addJob(dynamicClient, "dev-nonscheduler-compute", "app-dev", "compute", false)
			addJob(dynamicClient, "prod-job-job1", "app-prod", "job", true)

			addSecret(dynamicClient, "dev-job-secret1", "app-dev", "job")
			addSecret(dynamicClient, "dev-job-secret2", "app-dev", "job")
			addSecret(dynamicClient, "dev-compute-secret1", "app-dev", "compute")
			addSecret(dynamicClient, "non-job-secret1", "app-dev", "")
			addSecret(dynamicClient, "prod-job-secret1", "app-prod", "job")

			addService(dynamicClient, "dev-job-service1", "app-dev", "job")
			addService(dynamicClient, "dev-job-service2", "app-dev", "job")
			addService(dynamicClient, "dev-compute-service1", "app-dev", "compute")
			addService(dynamicClient, "non-job-service1", "app-dev", "")
			addService(dynamicClient, "prod-job-service1", "app-prod", "job")

			_, err := ApplyDeploymentWithSync(dynamicClient, theory.builder)
			require.NoError(t, err)

			kubeJobs := &batchv1.JobList{}
			require.NoError(t, dynamicClient.List(context.Background(), kubeJobs, client.MatchingLabels{"item-in-test": "true"}))
			assert.ElementsMatch(t, theory.expectedJobs, slice.Map(kubeJobs.Items, func(j batchv1.Job) string { return j.Name }))

			kubeSecrets := &corev1.SecretList{}
			require.NoError(t, dynamicClient.List(context.Background(), kubeSecrets, client.MatchingLabels{"item-in-test": "true"}))
			assert.ElementsMatch(t, theory.expectedSecrets, slice.Map(kubeSecrets.Items, func(s corev1.Secret) string { return s.Name }))

			kubeServices := &corev1.ServiceList{}
			require.NoError(t, dynamicClient.List(context.Background(), kubeServices, client.MatchingLabels{"item-in-test": "true"}))
			assert.ElementsMatch(t, theory.expectedServices, slice.Map(kubeServices.Items, func(s corev1.Service) string { return s.Name }))
		})
	}

	testTheory(&theoryData{
		name: "deployment in dev with no jobs or components",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("dev").
			WithJobComponents().
			WithComponents(),
		expectedJobs:     []string{"dev-nonscheduler-job", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"prod-job-service1", "non-job-service1"},
	})

	testTheory(&theoryData{
		name: "deployment in dev with job named 'other' and no components",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("dev").
			WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("other")).
			WithComponents(),
		expectedJobs:     []string{"dev-nonscheduler-job", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"prod-job-service1", "non-job-service1"},
	})

	testTheory(&theoryData{
		name: "deployment in dev with no jobs and component named 'job'",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("dev").
			WithJobComponents().
			WithComponents(utils.NewDeployComponentBuilder().WithName("job").WithPorts([]radixv1.ComponentPort{{Name: "http", Port: 8000}})),
		expectedJobs:     []string{"dev-nonscheduler-job", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"prod-job-service1", "non-job-service1"},
	})

	testTheory(&theoryData{
		name: "deployment in dev with job named 'job' and no components",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("dev").
			WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job").WithSchedulerPort(new(int32(8000)))).
			WithComponents(),
		expectedJobs:     []string{"dev-job-job1", "dev-job-job2", "dev-nonscheduler-job", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"dev-job-secret1", "dev-job-secret2", "prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"dev-job-service1", "dev-job-service2", "prod-job-service1", "non-job-service1"},
	})

	testTheory(&theoryData{
		name: "deployment in dev with job named 'compute' and no components",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("dev").
			WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("compute").WithSchedulerPort(new(int32(8000)))).
			WithComponents(),
		expectedJobs:     []string{"dev-compute-job1", "dev-nonscheduler-job", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"dev-compute-secret1", "prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"dev-compute-service1", "prod-job-service1", "non-job-service1"},
	})

	testTheory(&theoryData{
		name: "deployment in prod with jobs named 'compute' and 'job' and no components",
		builder: utils.ARadixDeployment().
			WithAppName("app").
			WithEnvironment("prod").
			WithJobComponents(
				utils.NewDeployJobComponentBuilder().WithName("job").WithSchedulerPort(new(int32(8000))),
				utils.NewDeployJobComponentBuilder().WithName("compute").WithSchedulerPort(new(int32(8000))),
			).
			WithComponents(),
		expectedJobs:     []string{"dev-job-job1", "dev-job-job2", "dev-nonscheduler-job", "dev-compute-job1", "dev-nonscheduler-compute", "prod-job-job1"},
		expectedSecrets:  []string{"dev-job-secret1", "dev-job-secret2", "dev-compute-secret1", "prod-job-secret1", "non-job-secret1"},
		expectedServices: []string{"dev-job-service1", "dev-job-service2", "dev-compute-service1", "prod-job-service1", "non-job-service1"},
	})
}

func TestJobScheduler_RadixBatchGarbageCollected(t *testing.T) {
	dynamicClient := test.CreateClient()

	appName := "app"
	anyEnvironment := "test"
	namespace := utils.GetEnvironmentNamespace(appName, anyEnvironment)

	batchFactory := func(ns, name, componentName string) *radixv1.RadixBatch {
		var lbl labels.Set
		if len(componentName) > 0 {
			lbl = radixlabels.ForComponentName(componentName)
		}
		return &radixv1.RadixBatch{
			Name:      name,
			Namespace: ns,
			Labels:    lbl,
		}
	}

	for _, b := range []struct{ ns, name, comp string }{
		{namespace, "batch1", "job1"},
		{namespace, "batch2", "job1"},
		{namespace, "batch3", "job2"},
		{namespace, "batch4", "job2"},
		{namespace, "batch5", "job3"},
		{namespace, "batch6", "job4"},
		{namespace, "batch7", ""},
		{"other-ns", "batch8", "job1"},
	} {
		require.NoError(t, dynamicClient.Create(context.Background(), batchFactory(b.ns, b.name, b.comp)))
	}

	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(anyEnvironment).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName("job1"),
			utils.NewDeployJobComponentBuilder().WithName("job2"),
		),
	)
	require.NoError(t, err)

	actualBatches := &radixv1.RadixBatchList{}
	require.NoError(t, dynamicClient.List(context.Background(), actualBatches))
	actualBatchNames := slice.Map(actualBatches.Items, func(batch radixv1.RadixBatch) string { return batch.GetName() })
	assert.ElementsMatch(t, []string{"batch1", "batch2", "batch3", "batch4", "batch7", "batch8"}, actualBatchNames)
}
