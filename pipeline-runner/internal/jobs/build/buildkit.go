package build

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"
	"time"

	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/equinor/radix-operator/pkg/apis/utils/random"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

const (
	buildKitBuildSecretsPath        = "/build-secrets"
	privateImageHubDockerAuthPath   = "/radix-private-image-hubs"
	defaultExternalRegistryAuthPath = "/radix-default-external-registry-auth"
	workspacePath                   = "/workspace"

	buildContextVolumeName         = "build-context"
	gitSSHKeyVolumeName            = "git-ssh-keys"
	privateImageHubVolumeName      = "private-image-hubs"
	externalRegistryAuthVolumeName = "external-registry-auth"
	buildSecretsVolumeName         = "build-secrets"
)

// NewBuildKit returns a JobBuilder implementation for building components and jobs using radix-buildkit-builder (https://github.com/equinor/radix-buildkit-builder)
func NewBuildKit(cfg config.Config, args model.PipelineArguments, rr radixv1.RadixRegistration) JobsBuilder {
	return &buildKit{cfg: cfg, args: args, rr: rr}
}

type buildKit struct {
	cfg  config.Config
	args model.PipelineArguments
	rr   radixv1.RadixRegistration
}

func (c *buildKit) BuildJob(componentImage pipeline.BuildComponentImage, buildSecrets []string, gitCommitHash, gitTags string, useBuildCache, refreshBuildCache bool) (batchv1.Job, error) {
	runtimeTemplate, err := c.cfg.Runtime.ResolvePipelineBuilderTemplate(componentImage.Runtime)
	if err != nil {
		return batchv1.Job{}, err
	}

	podTemplate, err := kubemerge.MergePodTemplate(runtimeTemplate, corev1.PodTemplateSpec{
		Labels: c.podLabels(),
		Spec: corev1.PodSpec{
			InitContainers: []corev1.Container{{
				Name:         defaults.PipelineBuilderCloneContainerName,
				Env:          c.cloneContainerEnv(gitCommitHash),
				VolumeMounts: c.cloneContainerVolumeMount(),
			}},
			Containers: []corev1.Container{{
				Name:         defaults.PipelineBuilderContainerName,
				Args:         c.buildContainerArgs(componentImage, gitCommitHash, gitTags, useBuildCache, refreshBuildCache, buildSecrets),
				Env:          c.buildContainerEnv(),
				VolumeMounts: c.buildContainerVolumeMount(buildSecrets),
			}},
			Volumes:          c.podVolumes(buildSecrets),
			ImagePullSecrets: c.podImagePullSecrets(),
		},
	})
	if err != nil {
		return batchv1.Job{}, err
	}

	job := batchv1.Job{
		Name:        c.jobName(componentImage),
		Labels:      c.jobLabels(componentImage),
		Annotations: c.jobAnnotations(),
		Spec: batchv1.JobSpec{
			BackoffLimit:            new(int32(0)),
			TTLSecondsAfterFinished: new(int32(86400)),
			Template:                podTemplate,
		},
	}
	return job, nil
}

func (c *buildKit) jobName(componentImage pipeline.BuildComponentImage) string {
	hash := strings.ToLower(random.RandStringStrSeed(5, fmt.Sprintf("%s-%s-%s", c.args.JobName, componentImage.EnvName, componentImage.ComponentName)))
	ts := time.Now().Format("20060102150405")
	return fmt.Sprintf("radix-builder-%s-%s-%s", ts, c.args.ImageTag, hash)
}

func (c *buildKit) jobLabels(componentImage pipeline.BuildComponentImage) map[string]string {
	return map[string]string{
		kube.RadixJobNameLabel:   c.args.JobName,
		kube.RadixAppLabel:       c.args.AppName,
		kube.RadixJobTypeLabel:   kube.RadixJobTypeBuild,
		kube.RadixEnvLabel:       componentImage.EnvName,
		kube.RadixComponentLabel: componentImage.ComponentName,
	}
}

func (c *buildKit) jobAnnotations() map[string]string {
	return map[string]string{
		kube.RadixBranchAnnotation:     c.args.Branch, //nolint:staticcheck
		kube.RadixGitRefAnnotation:     c.args.GitRef,
		kube.RadixGitRefTypeAnnotation: c.args.GitRefType,
	}
}

func (c *buildKit) podLabels() map[string]string {
	return radixlabels.Merge(
		radixlabels.ForApplicationName(c.args.AppName),
		radixlabels.ForPipelineJobName(c.args.JobName),
		radixlabels.ForApplicationID(c.rr.Spec.AppID),
	)
}

func (c *buildKit) podImagePullSecrets() []corev1.LocalObjectReference {
	var pullSecrets []corev1.LocalObjectReference

	if c.cfg.Common.ExternalRegistryAuthSecret != "" {
		pullSecrets = append(pullSecrets, corev1.LocalObjectReference{Name: c.cfg.Common.ExternalRegistryAuthSecret})
	}

	return pullSecrets
}

func (c *buildKit) podVolumes(buildSecrets []string) []corev1.Volume {
	volumes := []corev1.Volume{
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
			Name: privateImageHubVolumeName,
			Secret: &corev1.SecretVolumeSource{
				SecretName: defaults.PrivateImageHubSecretName,
			},
		},
	}

	if len(c.cfg.Common.ExternalRegistryAuthSecret) > 0 {
		volumes = append(volumes,
			corev1.Volume{
				Name: externalRegistryAuthVolumeName,
				Secret: &corev1.SecretVolumeSource{
					SecretName: c.cfg.Common.ExternalRegistryAuthSecret,
				},
			},
		)
	}

	if len(buildSecrets) > 0 {
		volumes = append(volumes,
			corev1.Volume{
				Name: buildSecretsVolumeName,
				Secret: &corev1.SecretVolumeSource{
					SecretName: defaults.BuildSecretsName,
				},
			},
		)
	}

	return volumes
}

func (c *buildKit) buildContainerArgs(componentImage pipeline.BuildComponentImage, gitCommitHash, gitTags string, useBuildCache, refreshBuildCache bool, buildSecrets []string) []string {
	// Only the credential args may contain $(VAR_NAME) references.
	// All other values must be escaped to prevent them from expanding env vars holding secrets.
	args := []string{
		"--registry", escapeEnvVarReferences(c.cfg.PipelineRunner.ContainerRegistry),
		"--registry-username", "$(BUILDAH_USERNAME)",
		"--registry-password", "$(BUILDAH_PASSWORD)",
		"--cache-registry", escapeEnvVarReferences(c.cfg.PipelineRunner.CacheContainerRegistry),
		"--cache-registry-username", "$(BUILDAH_CACHE_USERNAME)",
		"--cache-registry-password", "$(BUILDAH_CACHE_PASSWORD)",
		"--cache-repository", escapeEnvVarReferences(utils.GetImageCachePath(c.cfg.PipelineRunner.CacheContainerRegistry, c.args.AppName)),
		"--tag", escapeEnvVarReferences(componentImage.ImagePath),
		"--cluster-type-tag", escapeEnvVarReferences(componentImage.ClusterTypeImagePath),
		"--cluster-name-tag", escapeEnvVarReferences(componentImage.ClusterNameImagePath),
		"--secrets-path", buildKitBuildSecretsPath,
		"--dockerfile", escapeEnvVarReferences(componentImage.Dockerfile),
		"--context", escapeEnvVarReferences(getBuildContext(componentImage)),
		"--branch", escapeEnvVarReferences(c.args.GetGitRefOrDefault()),
		"--git-commit-hash", escapeEnvVarReferences(gitCommitHash),
		"--git-tags", escapeEnvVarReferences(gitTags),
		"--target-environments", escapeEnvVarReferences(componentImage.EnvName),
	}

	if useBuildCache {
		args = append(args, "--use-cache")
	}

	if refreshBuildCache {
		args = append(args, "--refresh-cache")
	}

	if c.args.PushImage {
		args = append(args, "--push")
	}

	for _, secret := range buildSecrets {
		args = append(args, "--secret", escapeEnvVarReferences(secret))
	}

	// The order of auth-files matters when multiple are defined:
	// When multiple files contains credentials for the same registry (e.g. docker.io), credentials from the last file is used
	var authFiles []string
	if len(c.cfg.Common.ExternalRegistryAuthSecret) > 0 {
		authFiles = append(authFiles, path.Join(defaultExternalRegistryAuthPath, corev1.DockerConfigJsonKey))
	}
	authFiles = append(authFiles, path.Join(privateImageHubDockerAuthPath, corev1.DockerConfigJsonKey))
	for _, authFile := range authFiles {
		args = append(args, "--auth-file", authFile)
	}

	return args
}

// escapeEnvVarReferences escapes "$" as "$$" so that Kubernetes does not expand $(VAR_NAME) references in container args.
// https://kubernetes.io/docs/tasks/inject-data-application/define-interdependent-environment-variables/
func escapeEnvVarReferences(value string) string {
	return strings.ReplaceAll(value, "$", "$$")
}

func getBuildContext(componentImage pipeline.BuildComponentImage) string {
	componentContextRoot := filepath.Join("/", componentImage.Context)
	commandArgContext := filepath.Join(workspacePath, componentContextRoot)

	if commandArgContext == "/" {
		return commandArgContext
	}
	return fmt.Sprintf("%s/", commandArgContext)
}

func (c *buildKit) buildContainerEnv() []corev1.EnvVar {
	return []corev1.EnvVar{
		{
			Name: "BUILDAH_USERNAME",
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					Name: defaults.AzureACRServicePrincipleBuildahSecretName,
					Key:  "username",
				},
			},
		},
		{
			Name: "BUILDAH_PASSWORD",
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					Name: defaults.AzureACRServicePrincipleBuildahSecretName,
					Key:  "password",
				},
			},
		},
		{
			Name: "BUILDAH_CACHE_USERNAME",
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					Name: defaults.AzureACRTokenPasswordAppRegistrySecretName,
					Key:  "username",
				},
			},
		},
		{
			Name: "BUILDAH_CACHE_PASSWORD",
			ValueFrom: &corev1.EnvVarSource{
				SecretKeyRef: &corev1.SecretKeySelector{
					Name: defaults.AzureACRTokenPasswordAppRegistrySecretName,
					Key:  "password",
				},
			},
		},
	}
}

func (c *buildKit) buildContainerVolumeMount(buildSecrets []string) []corev1.VolumeMount {
	containerVolumeMount := []corev1.VolumeMount{
		{
			Name:      buildContextVolumeName,
			MountPath: workspacePath,
		},
		{
			Name:      privateImageHubVolumeName,
			MountPath: privateImageHubDockerAuthPath,
			ReadOnly:  true,
		},
	}

	if len(c.cfg.Common.ExternalRegistryAuthSecret) > 0 {
		containerVolumeMount = append(containerVolumeMount,
			corev1.VolumeMount{
				Name:      externalRegistryAuthVolumeName,
				MountPath: defaultExternalRegistryAuthPath,
				ReadOnly:  true,
			},
		)
	}

	if len(buildSecrets) > 0 {
		containerVolumeMount = append(containerVolumeMount,
			corev1.VolumeMount{
				Name:      buildSecretsVolumeName,
				MountPath: buildKitBuildSecretsPath,
				ReadOnly:  true,
			},
		)
	}
	return containerVolumeMount
}

func (c *buildKit) cloneContainerVolumeMount() []corev1.VolumeMount {
	return []corev1.VolumeMount{
		{
			Name:      buildContextVolumeName,
			MountPath: workspacePath,
		},
		{
			Name:      gitSSHKeyVolumeName,
			MountPath: "/.ssh",
			ReadOnly:  true,
		},
	}
}

func (c *buildKit) cloneContainerEnv(gitCommitHash string) []corev1.EnvVar {
	return []corev1.EnvVar{
		{Name: "RADIX_CLONE_REPO", Value: c.rr.Spec.CloneURL},
		{Name: "RADIX_CLONE_BRANCH", Value: c.args.GetGitRefOrDefault()},
		{Name: "RADIX_CLONE_DIR", Value: workspacePath},
		{Name: "RADIX_CLONE_COMMIT", Value: gitCommitHash},
	}
}
