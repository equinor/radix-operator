package batch

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/runtime"
	"github.com/equinor/radix-operator/pkg/apis/securitycontext"
	operatorUtils "github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/client-go/util/retry"
)

const (
	jobPayloadVolumeName = "job-payload"
)

// isSafeToRestart returns whether a batch job can be restarted without losing work. It decides both the
// cluster-autoscaler safe-to-evict annotation and whether the job gets a PodDisruptionBudget.
// If safeToRestart is explicitly set, that value is used.
// Otherwise, the value is calculated from timeLimitSeconds:
//   - false if timeLimitSeconds < safeToRestartBatchJobThreshold
//   - true if timeLimitSeconds >= safeToRestartBatchJobThreshold
//   - true if timeLimitSeconds is nil (treated as no time limit / above the threshold)
func isSafeToRestart(safeToRestart *bool, timeLimitSeconds *int64, threshold int64) bool {
	if safeToRestart != nil {
		return *safeToRestart
	}
	if timeLimitSeconds != nil {
		return *timeLimitSeconds >= threshold
	}
	return true
}

// getSafeToRestartAnnotations returns the cluster-autoscaler safe-to-evict annotation for a batch job.
func getSafeToRestartAnnotations(safeToRestart *bool, timeLimitSeconds *int64, safeToRestartBatchJobThreshold int64) map[string]string {
	return annotations.ForClusterAutoscalerSafeToEvict(isSafeToRestart(safeToRestart, timeLimitSeconds, safeToRestartBatchJobThreshold))
}

func (s *syncer) reconcileKubeJob(ctx context.Context, batchJob *radixv1.RadixBatchJob, rd *radixv1.RadixDeployment, jobComponent *radixv1.RadixDeployJobComponent, existingJobs []*batchv1.Job, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) error {
	ns := s.radixBatch.GetNamespace()
	batchJobKubeJobs := slice.FindAll(existingJobs, isKubeJobForBatchJob(batchJob))

	if isBatchJobStopRequested(batchJob) {
		// Delete existing k8s job if stop is requested for batch job
		return s.deleteJobs(ctx, batchJobKubeJobs)
	}

	if !s.kubeJobMustBeCreated(batchJob, existingJobs) {
		return nil
	}

	if s.jobRequiresRestart(*batchJob) {
		s.restartedJobs[batchJob.Name] = *batchJob
		if err := s.deleteJobs(ctx, batchJobKubeJobs); err != nil {
			return err
		}
		// The new Job gets the same name, so remove the old Job's PDB (it still has the old owner UID) now,
		// instead of waiting for garbage collection. Otherwise creating the new PDB fails with AlreadyExists.
		pdbName := operatorUtils.GetJobPDBName(getKubeJobName(s.radixBatch.GetName(), batchJob.Name))
		err := s.kubeClient.PolicyV1().PodDisruptionBudgets(ns).Delete(ctx, pdbName, metav1.DeleteOptions{})
		if err != nil && !errors.IsNotFound(err) {
			return fmt.Errorf("failed to delete PDB %s before restarting job: %w", pdbName, err)
		}
	}

	if err := s.validatePayloadSecretReference(ctx, batchJob, jobComponent); err != nil {
		return err
	}

	job, safeToRestart, err := s.buildJob(ctx, batchJob, jobComponent, rd, volumes, volumeMounts)
	if err != nil {
		return err
	}

	// Only the Job Create is retried. RetryOnConflict re-runs the whole closure, so a PDB create inside it
	// that hit a conflict would call Job Create again and fail with AlreadyExists, although the Job exists.
	// The PDB is created once after the retry, using createdJob (it has the UID needed for the owner reference).
	var createdJob *batchv1.Job
	err = retry.RetryOnConflict(retry.DefaultRetry, func() error {
		var createErr error
		createdJob, createErr = s.kubeClient.BatchV1().Jobs(ns).Create(ctx, job, metav1.CreateOptions{})
		return createErr
	})
	if err != nil {
		return err
	}
	s.restartedJobs[batchJob.Name] = *batchJob

	// Jobs that are safe to restart are not protected by a PDB
	if safeToRestart {
		return nil
	}
	_, err = s.kubeClient.PolicyV1().PodDisruptionBudgets(ns).Create(ctx, operatorUtils.GetJobPDBConfig(createdJob), metav1.CreateOptions{})
	if err != nil && !errors.IsAlreadyExists(err) {
		return fmt.Errorf("failed to create PDB for batch job %s: %w", createdJob.Name, err)
	}
	return nil
}

// kubeJobMustBeCreated returns true if reconciling the batch job will create a new Kubernetes Job
func (s *syncer) kubeJobMustBeCreated(batchJob *radixv1.RadixBatchJob, existingJobs []*batchv1.Job) bool {
	if isBatchJobStopRequested(batchJob) {
		return false
	}
	if s.jobRequiresRestart(*batchJob) {
		return true
	}
	return !s.isBatchJobDone(batchJob.Name) && !slice.Any(existingJobs, isKubeJobForBatchJob(batchJob))
}

func (s *syncer) validatePayloadSecretReference(ctx context.Context, batchJob *radixv1.RadixBatchJob, jobComponent *radixv1.RadixDeployJobComponent) error {
	if batchJob.PayloadSecretRef == nil {
		return nil
	}
	payloadSecret, err := s.kubeClient.CoreV1().Secrets(s.radixBatch.GetNamespace()).Get(ctx, batchJob.PayloadSecretRef.Name, metav1.GetOptions{})
	if err != nil {
		return err
	}
	if !radixlabels.GetRadixBatchDescendantsSelector(jobComponent.GetName()).Matches(labels.Set(payloadSecret.GetLabels())) {
		return fmt.Errorf("secret %s, referenced in the job %s of the batch %s is not valid payload secret", batchJob.PayloadSecretRef.Name, batchJob.Name, s.radixBatch.GetName())
	}
	if len(payloadSecret.Data) == 0 {
		return fmt.Errorf("payload secret %s, in the job %s of the batch %s is empty", batchJob.PayloadSecretRef.Name, batchJob.Name, s.radixBatch.GetName())
	}
	if _, ok := payloadSecret.Data[batchJob.PayloadSecretRef.Key]; !ok {
		return fmt.Errorf("payload secret %s, in the job %s of the batch %s has no entry %s for the job", batchJob.PayloadSecretRef.Name, batchJob.Name, s.radixBatch.GetName(), batchJob.PayloadSecretRef.Key)
	}
	return nil
}

func (s *syncer) deleteJobs(ctx context.Context, jobsToDelete []*batchv1.Job) error {
	for _, jobToDelete := range jobsToDelete {
		err := s.kubeClient.BatchV1().Jobs(jobToDelete.GetNamespace()).Delete(ctx, jobToDelete.GetName(), metav1.DeleteOptions{PropagationPolicy: new(metav1.DeletePropagationBackground)})
		if err != nil && !errors.IsNotFound(err) {
			return err
		}
	}
	return nil
}

func (s *syncer) buildJob(ctx context.Context, batchJob *radixv1.RadixBatchJob, jobComponent *radixv1.RadixDeployJobComponent, rd *radixv1.RadixDeployment, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) (*batchv1.Job, bool, error) {
	jobLabels := s.batchJobIdentifierLabel(batchJob.Name, rd.Spec.AppName) //nolint:staticcheck
	podLabels := radixlabels.Merge(
		jobLabels,
		radixlabels.ForPodWithRadixIdentity(jobComponent.Identity),
	)

	kubeJobName := getKubeJobName(s.radixBatch.GetName(), batchJob.Name)
	containers, err := s.getContainers(ctx, rd, jobComponent, batchJob, kubeJobName, volumeMounts)
	if err != nil {
		return nil, false, err
	}

	timeLimitSeconds := jobComponent.TimeLimitSeconds
	if batchJob.TimeLimitSeconds != nil {
		timeLimitSeconds = batchJob.TimeLimitSeconds
	}

	safeToRestart := jobComponent.SafeToRestart
	if batchJob.SafeToRestart != nil {
		safeToRestart = batchJob.SafeToRestart
	}
	// Both use isSafeToRestart, so the annotation and the PDB decision can never disagree
	resolvedSafeToRestart := isSafeToRestart(safeToRestart, timeLimitSeconds, s.config.Operator.BatchSafeToRestartJobThreshold)
	podAnnotations := getSafeToRestartAnnotations(safeToRestart, timeLimitSeconds, s.config.Operator.BatchSafeToRestartJobThreshold)

	node := jobComponent.GetNode()
	if batchJob.Node != nil { // nolint:staticcheck // SA1019: Ignore linting deprecated fields
		node = batchJob.Node // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	}
	jobRuntime := jobComponent.GetRuntime()
	if batchJob.Runtime != nil {
		jobRuntime = batchJob.Runtime
	}
	nodeType := jobRuntime.GetNodeType()
	nodeArch := runtime.GetArchitectureFromRuntimeOrDefault(jobRuntime)

	backoffLimit := jobComponent.BackoffLimit
	if batchJob.BackoffLimit != nil {
		backoffLimit = batchJob.BackoffLimit
	}
	if backoffLimit == nil {
		backoffLimit = new(int32(0))
	}

	failurePolicy := operatorUtils.GetPodFailurePolicy(jobComponent.FailurePolicy)
	if batchJob.FailurePolicy != nil {
		failurePolicy = operatorUtils.GetPodFailurePolicy(batchJob.FailurePolicy)
	}

	volumes = s.appendPayloadSecretVolumes(batchJob, jobComponent, slices.Clone(volumes))

	job := &batchv1.Job{
		Name:            kubeJobName,
		Labels:          jobLabels,
		OwnerReferences: ownerReference(s.radixBatch),
		Annotations:     annotations.ForKubernetesDeploymentObservedGeneration(rd),
		Spec: batchv1.JobSpec{
			BackoffLimit:            backoffLimit,
			TTLSecondsAfterFinished: new(int32(86400)),
			PodFailurePolicy:        failurePolicy,
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels:      podLabels,
					Annotations: podAnnotations,
				},
				Spec: corev1.PodSpec{
					Containers:                   containers,
					Volumes:                      volumes,
					SecurityContext:              securitycontext.Pod(securitycontext.WithPodSeccompProfile(corev1.SeccompProfileTypeRuntimeDefault)),
					RestartPolicy:                corev1.RestartPolicyNever,
					ImagePullSecrets:             s.getJobPodImagePullSecrets(rd),
					Affinity:                     operatorUtils.GetAffinityForBatchJob(ctx, node, nodeType, nodeArch),
					Tolerations:                  operatorUtils.GetScheduledJobPodSpecTolerations(node, nodeType),
					ActiveDeadlineSeconds:        timeLimitSeconds,
					ServiceAccountName:           deployment.GetComponentServiceAccountName(jobComponent),
					AutomountServiceAccountToken: new(false),
				},
			},
		},
	}
	return job, resolvedSafeToRestart, nil
}

func (s *syncer) getJobPodImagePullSecrets(rd *radixv1.RadixDeployment) []corev1.LocalObjectReference {
	if s.config.Common.ExternalRegistryAuthSecret == "" {
		return rd.Spec.ImagePullSecrets
	}

	return append(
		rd.Spec.ImagePullSecrets,
		corev1.LocalObjectReference{Name: s.config.Common.ExternalRegistryAuthSecret},
	)
}

func (s *syncer) appendPayloadSecretVolumes(batchJob *radixv1.RadixBatchJob, radixJobComponent *radixv1.RadixDeployJobComponent, volumes []corev1.Volume) []corev1.Volume {
	if radixJobComponent.Payload == nil || batchJob.PayloadSecretRef == nil {
		return volumes
	}
	return append(volumes, corev1.Volume{
		Name: jobPayloadVolumeName,
		Secret: &corev1.SecretVolumeSource{
			SecretName: batchJob.PayloadSecretRef.Name,
			Items: []corev1.KeyToPath{
				{Key: batchJob.PayloadSecretRef.Key, Path: "payload"},
			},
		},
	})
}

func (s *syncer) getContainers(ctx context.Context, rd *radixv1.RadixDeployment, jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob, kubeJobName string, componentVolumeMounts []corev1.VolumeMount) ([]corev1.Container, error) {
	volumeMounts := getContainerVolumeMounts(batchJob, jobComponent, componentVolumeMounts)

	environmentVariables, err := s.getContainerEnvironmentVariables(ctx, rd, jobComponent, batchJob, kubeJobName)
	if err != nil {
		return nil, err
	}
	ports := getContainerPorts(jobComponent)
	resources, err := s.getContainerResources(batchJob, jobComponent)
	if err != nil {
		return nil, err
	}

	options := []securitycontext.ContainerOption{
		securitycontext.WithContainerSeccompProfileType(corev1.SeccompProfileTypeRuntimeDefault),
		securitycontext.WithReadOnlyRootFileSystem(jobComponent.GetReadOnlyFileSystem()),
	}

	if runAsUser := getJobRunAsUser(jobComponent, batchJob); runAsUser != nil {
		options = append(options, securitycontext.WithContainerRunAsUser(*runAsUser))
	}

	image := getJobImage(jobComponent, batchJob)
	securityContext := securitycontext.Container(options...)
	container := corev1.Container{
		Name:            jobComponent.Name,
		Image:           image,
		ImagePullPolicy: corev1.PullAlways,
		Env:             environmentVariables,
		Ports:           ports,
		VolumeMounts:    volumeMounts,
		SecurityContext: securityContext,
		Resources:       resources,
		Command:         getJobCommand(jobComponent, batchJob),
		Args:            getJobArgs(jobComponent, batchJob),
	}

	return []corev1.Container{container}, nil
}

func getJobArgs(jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob) []string {
	if batchJob.Args != nil {
		return *batchJob.Args
	}
	return jobComponent.Args
}

func getJobCommand(jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob) []string {
	if batchJob.Command != nil {
		return *batchJob.Command
	}
	return jobComponent.Command
}

func getJobRunAsUser(jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob) *int64 {
	if batchJob.RunAsUser != nil {
		return batchJob.RunAsUser
	}
	return jobComponent.RunAsUser
}

func getJobImage(jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob) string {
	image := jobComponent.Image
	if batchJob.Image != "" {
		image = batchJob.Image
	}
	if batchJob.ImageTagName == "" {
		return image
	}
	tagSeparatorIndex := strings.LastIndex(image, ":")
	lastSlashIndex := strings.LastIndex(image, "/")
	if tagSeparatorIndex > 0 && (lastSlashIndex < 0 || lastSlashIndex < tagSeparatorIndex) {
		image = image[:tagSeparatorIndex]
	}
	return fmt.Sprintf("%s:%s", image, batchJob.ImageTagName)
}

func (s *syncer) getContainerEnvironmentVariables(ctx context.Context, rd *radixv1.RadixDeployment, jobComponent *radixv1.RadixDeployJobComponent, batchJob *radixv1.RadixBatchJob, kubeJobName string) ([]corev1.EnvVar, error) {
	environmentVariables, err := deployment.GetEnvironmentVariablesForRadixOperator(ctx, s.kubeUtil, s.config, rd.Spec.AppName, rd, jobComponent) //nolint:staticcheck
	if err != nil {
		return nil, err
	}
	environmentVariables = append(environmentVariables, corev1.EnvVar{Name: defaults.RadixScheduleJobNameEnvironmentVariable, Value: kubeJobName})
	environmentVariables = applyBatchJobEnvironmentVariables(batchJob, environmentVariables)
	return environmentVariables, nil
}

func applyBatchJobEnvironmentVariables(batchJob *radixv1.RadixBatchJob, componentEnvVars []corev1.EnvVar) []corev1.EnvVar {
	if len(batchJob.Variables) == 0 {
		return componentEnvVars
	}
	appliedJobEnvVarNames := make(map[string]struct{})
	for i, componentEnvVar := range componentEnvVars {
		if jobEnvVarValue, ok := batchJob.Variables[componentEnvVar.Name]; ok {
			componentEnvVars[i].Value = jobEnvVarValue
			componentEnvVars[i].ValueFrom = nil
			appliedJobEnvVarNames[componentEnvVar.Name] = struct{}{}
		}
	}
	for varName, varValue := range batchJob.Variables {
		if _, ok := appliedJobEnvVarNames[varName]; !ok {
			componentEnvVars = append(componentEnvVars, corev1.EnvVar{Name: varName, Value: varValue})
		}
	}
	return componentEnvVars
}

func (s *syncer) getContainerResources(batchJob *radixv1.RadixBatchJob, jobComponent *radixv1.RadixDeployJobComponent) (corev1.ResourceRequirements, error) {
	if batchJob.Resources != nil {
		return operatorUtils.BuildResourceRequirement(s.config, batchJob.Resources)
	}

	return operatorUtils.GetResourceRequirements(s.config, jobComponent)
}

func getContainerPorts(radixJobComponent *radixv1.RadixDeployJobComponent) []corev1.ContainerPort {
	var ports []corev1.ContainerPort
	for _, v := range radixJobComponent.Ports {
		containerPort := corev1.ContainerPort{
			Name:          v.Name,
			ContainerPort: v.Port,
		}
		ports = append(ports, containerPort)
	}
	return ports
}

func getContainerVolumeMounts(batchJob *radixv1.RadixBatchJob, radixJobComponent *radixv1.RadixDeployJobComponent, componentVolumeMounts []corev1.VolumeMount) []corev1.VolumeMount {
	volumeMounts := slices.Clone(componentVolumeMounts)
	if radixJobComponent.Payload != nil && batchJob.PayloadSecretRef != nil {
		volumeMounts = append(volumeMounts, corev1.VolumeMount{
			Name:      jobPayloadVolumeName,
			ReadOnly:  true,
			MountPath: radixJobComponent.Payload.Path,
		})
	}

	return volumeMounts
}
