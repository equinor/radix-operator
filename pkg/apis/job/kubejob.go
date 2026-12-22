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

	jobConfig, err := job.buildPipelineJob()
	if err != nil {
		return err
	}

	_, err = job.kubeclient.BatchV1().Jobs(namespace).Create(ctx, jobConfig, metav1.CreateOptions{})
	return err
}

func (job *Job) buildPipelineJob() (*batchv1.Job, error) {
	radixConfigFullName := getRadixConfigFullName(job.registration)

	appName := job.radixJob.Spec.AppName
	jobName := job.radixJob.Name

	pipeline, err := pipelineJob.GetPipelineFromName(string(job.radixJob.Spec.PipeLineType))
	if err != nil {
		return nil, err
	}

	podTemplate, err := kubemerge.MergePodTemplate(job.cfg.Runtime.PipelineRunnerTemplate.Base, job.cfg.Runtime.PipelineRunnerTemplate.Overlay, corev1.PodTemplateSpec{
		Labels: job.podLabels(jobName, appName),
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{
				Name:         defaults.PipelineRunnerCloneConfigContainerName,
				Env:          job.cloneConfigContainerEnv(),
				VolumeMounts: job.cloneConfigContainerVolumeMounts(),
			}},
			Containers: []corev1.Container{{
				Name:         defaults.PipelineRunnerOrchestratorContainerName,
				VolumeMounts: job.pipelineContainerVolumeMounts(),
				Args:         job.pipelineContainerArgs(appName, jobName, radixConfigFullName, job.radixJob.Spec, pipeline),
			}},
			Volumes:                      job.podVolumes(),
			ImagePullSecrets:             job.podImagePullSecrets(),
			ServiceAccountName:           defaults.PipelineServiceAccountName,
			AutomountServiceAccountToken: new(true),
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to merge pod spec for pipeline runner: %w", err)
	}

	jobCfg := batchv1.Job{
		Name:   jobName,
		Labels: job.jobLabels(appName, jobName, pipeline.Type),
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

func (job *Job) jobLabels(appName, jobName string, pipelineType radixv1.RadixPipelineType) map[string]string {
	// Base labels for all types of pipeline
	labels := radixlabels.Merge(
		radixlabels.ForApplicationName(appName),
		radixlabels.ForPipelineJobName(jobName),
		radixlabels.ForPipelineJobType(),
		radixlabels.ForPipelineJobPipelineType(pipelineType),
	)

	switch pipelineType {
	case radixv1.BuildDeploy, radixv1.Build:
		labels = radixlabels.Merge(
			labels,
			radixlabels.ForCommitId(job.radixJob.Spec.Build.CommitID),
			radixlabels.ForRadixImageTag(job.radixJob.Spec.Build.ImageTag),
		)
	}

	return labels
}

func (job *Job) podLabels(jobName string, appName string) map[string]string {
	return radixlabels.Merge(
		radixlabels.ForApplicationName(appName),
		radixlabels.ForApplicationID(job.registration.Spec.AppID),
		radixlabels.ForPipelineJobName(jobName),
	)
}

func (job *Job) podImagePullSecrets() []corev1.LocalObjectReference {
	var imagePullSecrets []corev1.LocalObjectReference

	if job.cfg.Common.ExternalRegistryAuthSecret != "" {
		imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: job.cfg.Common.ExternalRegistryAuthSecret})
	}

	return imagePullSecrets
}

func (*Job) podVolumes() []corev1.Volume {
	return []corev1.Volume{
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
	}
}

func (job *Job) cloneConfigContainerEnv() []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "RADIX_CLONE_REPO", Value: job.registration.Spec.CloneURL},
		{Name: "RADIX_CLONE_BRANCH", Value: job.registration.Spec.ConfigBranch},
		{Name: "RADIX_CLONE_DIR", Value: workspaceDirectory},
	}
}

func (*Job) cloneConfigContainerVolumeMounts() []corev1.VolumeMount {
	return []corev1.VolumeMount{
		{
			Name:      buildContextVolumeName,
			MountPath: workspaceDirectory,
		},
		{
			Name:      gitSSHKeyVolumeName,
			MountPath: "/.ssh",
			ReadOnly:  true,
		},
	}
}

func (*Job) pipelineContainerVolumeMounts() []corev1.VolumeMount {
	return []corev1.VolumeMount{
		{
			Name:      buildContextVolumeName,
			MountPath: workspaceDirectory,
		},
		{
			Name:      podLabelsVolumeName,
			MountPath: fmt.Sprintf("/%s", podLabelsVolumeName),
		},
	}
}

func (job *Job) pipelineContainerArgs(appName, jobName, radixConfigFullName string, jobSpec radixv1.RadixJobSpec, pipeline *pipelineJob.Definition) []string {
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
		if jobSpec.Build.PushImage {
			args = append(args, fmt.Sprintf("--%s=1", flags.PushImage))
		}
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

func getRadixConfigFullName(radixRegistration *radixv1.RadixRegistration) string {
	radixConfigFullName := radixRegistration.Spec.RadixConfigFullName
	if len(radixConfigFullName) == 0 {
		radixConfigFullName = defaults.DefaultRadixConfigFileName
	}
	return radixConfigFullName
}
