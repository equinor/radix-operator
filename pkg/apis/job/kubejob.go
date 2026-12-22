package job

import (
	"context"
	"fmt"
	"strings"

	"github.com/equinor/radix-operator/pipeline-runner/flags"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	pipelineJob "github.com/equinor/radix-operator/pkg/apis/pipeline"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

const (
	gitSSHKeyVolumeName    = "git-ssh-keys"
	buildContextVolumeName = "build-context"
	podLabelsVolumeName    = "pod-labels"
	podLabelsFileName      = "labels"
	workspaceDirectory     = "/workspace"
)

func (job *Job) createPipelineJob(ctx context.Context) error {
	namespace := job.radixJob.Namespace

	jobConfig, err := job.getPipelineJobConfig()
	if err != nil {
		return err
	}

	_, err = job.kubeclient.BatchV1().Jobs(namespace).Create(ctx, jobConfig, metav1.CreateOptions{})
	return err
}

func (job *Job) getPipelineJobConfig() (*batchv1.Job, error) {
	radixConfigFullName := getRadixConfigFullName(job.registration)

	var imagePullSecrets []corev1.LocalObjectReference

	if job.cfg.Common.ExternalRegistryAuthSecret != "" {
		imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: job.cfg.Common.ExternalRegistryAuthSecret})
	}

	appName := job.radixJob.Spec.AppName
	jobName := job.radixJob.Name

	pipeline, err := pipelineJob.GetPipelineFromName(string(job.radixJob.Spec.PipeLineType))
	if err != nil {
		return nil, err
	}

	containerArguments := job.getPipelineJobArguments(appName, jobName, radixConfigFullName, job.radixJob.Spec, pipeline)
	// initContainers := job.getInitContainersForRadixConfig(workspace)

	podTemplate, err := kubemerge.MergePodTemplate(job.cfg.Runtime.PipelineRunnerTemplate.Base, job.cfg.Runtime.PipelineRunnerTemplate.Overlay, corev1.PodTemplateSpec{
		Labels: getPipelineJobPodLabels(jobName, appName, job.registration.Spec.AppID),
		Spec: corev1.PodSpec{
			ImagePullSecrets:             imagePullSecrets,
			ServiceAccountName:           defaults.PipelineServiceAccountName,
			AutomountServiceAccountToken: new(true),
			InitContainers: []corev1.Container{
				{
					Name: defaults.CloneConfigContainerName,
					Env: []corev1.EnvVar{
						{Name: "RADIX_CLONE_REPO", Value: job.registration.Spec.CloneURL},
						{Name: "RADIX_CLONE_BRANCH", Value: job.registration.Spec.ConfigBranch},
						{Name: "RADIX_CLONE_DIR", Value: workspaceDirectory},
					},
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      buildContextVolumeName,
							MountPath: workspaceDirectory,
						},
						{
							Name:      gitSSHKeyVolumeName,
							MountPath: "/.ssh",
							ReadOnly:  true,
						},
					},
				},
			},
			Containers: []corev1.Container{
				{
					Name: defaults.RadixPipelineJobPipelineContainerName,
					VolumeMounts: []corev1.VolumeMount{
						{
							Name:      buildContextVolumeName,
							MountPath: workspaceDirectory,
						},
						{
							Name:      podLabelsVolumeName,
							MountPath: fmt.Sprintf("/%s", podLabelsVolumeName),
						},
					},
					Args: containerArguments,
				},
			},
			Volumes: []corev1.Volume{
				{
					Name: buildContextVolumeName,
				},
				{
					Name: gitSSHKeyVolumeName,
					Secret: &corev1.SecretVolumeSource{
						SecretName:  defaults.GitPrivateKeySecretName,
						DefaultMode: new(int32(256)),
					},
				},
				{
					Name: podLabelsVolumeName,
					DownwardAPI: &corev1.DownwardAPIVolumeSource{
						Items: []corev1.DownwardAPIVolumeFile{
							{
								Path:     podLabelsFileName,
								FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.labels"},
							},
						},
					},
				},
			},
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to merge pod spec for pipeline runner: %w", err)
	}

	jobCfg := batchv1.Job{
		Name:   jobName,
		Labels: getPipelineJobLabels(appName, jobName, job.radixJob.Spec, pipeline),
		Annotations: map[string]string{
			kube.RadixBranchAnnotation:     job.radixJob.Spec.Build.Branch, //nolint:staticcheck
			kube.RadixGitRefAnnotation:     job.radixJob.Spec.Build.GitRef,
			kube.RadixGitRefTypeAnnotation: string(job.radixJob.Spec.Build.GitRefType),
		},
		OwnerReferences: GetOwnerReference(job.radixJob),
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(0)),
			TTLSecondsAfterFinished: new(int32(86400)),
			Template:                podTemplate,
		},
	}

	return &jobCfg, nil
}

func getRadixConfigFullName(radixRegistration *radixv1.RadixRegistration) string {
	radixConfigFullName := radixRegistration.Spec.RadixConfigFullName
	if len(radixConfigFullName) == 0 {
		radixConfigFullName = defaults.DefaultRadixConfigFileName
	}
	return radixConfigFullName
}

func (job *Job) getPipelineJobArguments(appName, jobName, radixConfigFullName string, jobSpec radixv1.RadixJobSpec, pipeline *pipelineJob.Definition) []string {

	// Base arguments for all types of pipeline
	args := []string{
		fmt.Sprintf("--%s=%s", flags.AppName, appName),
		fmt.Sprintf("--%s=%s", flags.JobName, jobName),
		fmt.Sprintf("--%s=%s", flags.PipelineType, pipeline.Type),

		// Used for tagging source of image
		fmt.Sprintf("--%s=%s", flags.GitWorkspace, workspaceDirectory),
		fmt.Sprintf("--%s=%s", flags.RadixConfigFile, radixConfigFullName),
		fmt.Sprintf("--%s=%v", flags.TriggeredFromWebhook, job.radixJob.Spec.TriggeredFromWebhook),

		// Pipeline config flags
		fmt.Sprintf("--%s=%s", flags.ConfigMapName, job.getPipelineConfigMapName()),
		fmt.Sprintf("--%s=%s", flags.ConfigMapNamespace, job.radixJob.Namespace),
		fmt.Sprintf("--%s=%s", flags.ConfigMapKey, configMapKeyLabel),
	}

	switch pipeline.Type {
	case radixv1.BuildDeploy, radixv1.Build:
		args = append(args, fmt.Sprintf("--%s=%s", flags.ImageTag, jobSpec.Build.ImageTag))
		args = append(args, fmt.Sprintf("--%s=%s", flags.Branch, jobSpec.Build.Branch)) //nolint:staticcheck
		args = append(args, fmt.Sprintf("--%s=%s", flags.GitRef, jobSpec.Build.GitRef))
		args = append(args, fmt.Sprintf("--%s=%s", flags.GitRefType, jobSpec.Build.GitRefType))
		args = append(args, fmt.Sprintf("--%s=%s", flags.ToEnvironment, jobSpec.Build.ToEnvironment))
		args = append(args, fmt.Sprintf("--%s=%s", flags.CommitID, jobSpec.Build.CommitID))
		args = append(args, fmt.Sprintf("--%s=%s", flags.PushImage, getPushImageTag(jobSpec.Build.PushImage)))
		if jobSpec.Build.OverrideUseBuildCache != nil {
			args = append(args, fmt.Sprintf("--%s=%v", flags.OverrideUseBuildCache, *jobSpec.Build.OverrideUseBuildCache))
		}
		if jobSpec.Build.RefreshBuildCache != nil {
			args = append(args, fmt.Sprintf("--%s=%v", flags.RefreshBuildCache, *jobSpec.Build.RefreshBuildCache))
		}
	case radixv1.Promote:
		args = append(args, fmt.Sprintf("--%s=%s", flags.PromoteDeploymentName, jobSpec.Promote.DeploymentName))
		args = append(args, fmt.Sprintf("--%s=%s", flags.PromoteFromEnvironment, jobSpec.Promote.FromEnvironment))
		args = append(args, fmt.Sprintf("--%s=%s", flags.ToEnvironment, jobSpec.Promote.ToEnvironment))
	case radixv1.Deploy:
		args = append(args, fmt.Sprintf("--%s=%s", flags.ToEnvironment, jobSpec.Deploy.ToEnvironment))
		args = append(args, fmt.Sprintf("--%s=%s", flags.CommitID, jobSpec.Deploy.CommitID))
		for componentName, imageTagName := range jobSpec.Deploy.ImageTagNames {
			args = append(args, fmt.Sprintf("--%s=%s=%s", flags.ComponentsImageTagName, componentName, imageTagName))
		}
		args = append(args, fmt.Sprintf("--%s=%s", flags.ComponentsToDeploy, strings.Join(jobSpec.Deploy.ComponentsToDeploy, ",")))
	case radixv1.ApplyConfig:
		args = append(args, fmt.Sprintf("--%s=%v", flags.ApplyConfigDeployExternalDNS, jobSpec.ApplyConfig.DeployExternalDNS))
	}

	return args
}

func getPipelineJobLabels(appName, jobName string, jobSpec radixv1.RadixJobSpec, pipeline *pipelineJob.Definition) map[string]string {
	// Base labels for all types of pipeline
	labels := radixlabels.Merge(
		radixlabels.ForApplicationName(appName),
		radixlabels.ForPipelineJobName(jobName),
		radixlabels.ForPipelineJobType(),
		radixlabels.ForPipelineJobPipelineType(pipeline.Type),
	)

	switch pipeline.Type {
	case radixv1.BuildDeploy, radixv1.Build:
		labels = radixlabels.Merge(
			labels,
			radixlabels.ForCommitId(jobSpec.Build.CommitID),
			radixlabels.ForRadixImageTag(jobSpec.Build.ImageTag),
		)
	}

	return labels
}

func getPipelineJobPodLabels(jobName string, appName string, appID radixv1.ULID) map[string]string {
	return radixlabels.Merge(
		radixlabels.ForApplicationName(appName),
		radixlabels.ForApplicationID(appID),
		radixlabels.ForPipelineJobName(jobName),
	)
}

func getPushImageTag(pushImage bool) string {
	if pushImage {
		return "1"
	}

	return "0"
}

func (job *Job) findJobCondition(jobStatus batchv1.JobStatus) radixv1.RadixJobCondition {
	switch {
	case kube.IsJobFailed(jobStatus):
		return radixv1.JobFailed
	case kube.IsJobSucceeded(jobStatus):
		if job.radixJob != nil && job.radixJob.Status.PipelineRunStatus != nil && job.radixJob.Status.PipelineRunStatus.Status != "" {
			return job.radixJob.Status.PipelineRunStatus.Status
		}
		return radixv1.JobSucceeded
	case kube.IsJobRunning(jobStatus):
		return radixv1.JobRunning
	default:
		return radixv1.JobWaiting
	}
}
