package build_test

import (
	"fmt"
	"path"
	"slices"
	"strings"
	"testing"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pipeline-runner/internal/jobs/build"
	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/oklog/ulid/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func Test_BuildKit_JobSpec(t *testing.T) {
	t.Run("nocache-nopush", func(t *testing.T) { assertBuildKitJobSpec(t, false, false, false, nil, "") })
	t.Run("cache-nopush", func(t *testing.T) { assertBuildKitJobSpec(t, true, false, false, nil, "") })
	t.Run("nocache-push", func(t *testing.T) { assertBuildKitJobSpec(t, false, false, true, nil, "") })
	t.Run("cache-push", func(t *testing.T) { assertBuildKitJobSpec(t, true, false, true, nil, "") })
	t.Run("cache-refresh-build-cache", func(t *testing.T) { assertBuildKitJobSpec(t, true, true, true, nil, "") })
	t.Run("no-cache-refresh-build-cache", func(t *testing.T) { assertBuildKitJobSpec(t, false, true, true, nil, "") })
	t.Run("with buildsecrets", func(t *testing.T) { assertBuildKitJobSpec(t, true, false, true, []string{"secret1", "secret2"}, "") })
	t.Run("with buildsecrets", func(t *testing.T) { assertBuildKitJobSpec(t, true, false, true, nil, "anyexternalregsecret") })
}

func Test_BuildKit_JobSpec_UsesRuntimeBuilderTemplate(t *testing.T) {
	cfg := config.Config{
		Runtime: config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {
					BuilderTemplate: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{
							Labels: map[string]string{"template-label": "amd64"},
						},
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{corev1.LabelArchStable: "amd64"},
							Tolerations:  []corev1.Toleration{{Key: "amd64-builder", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}},
							Containers:   []corev1.Container{{Name: defaults.PipelineBuilderContainerName, Image: "amd64-builder-image"}},
						},
					},
				},
			},
		},
	}
	args := model.PipelineArguments{AppName: "anyappname", JobName: "anyjobname"}
	ci := pipeline.BuildComponentImage{
		ComponentName: "c1",
		EnvName:       "c1env",
		Runtime:       &radixv1.Runtime{Architecture: "amd64"},
	}

	sut := build.NewBuildKit(cfg, args, radixv1.RadixRegistration{})
	job, err := sut.BuildJob(ci, nil, "anycommit", "", false, false)
	require.NoError(t, err)

	podTemplate := job.Spec.Template
	assert.Equal(t, "amd64", podTemplate.Labels["template-label"])
	assert.Equal(t, map[string]string{corev1.LabelArchStable: "amd64"}, podTemplate.Spec.NodeSelector)
	assert.Equal(t, []corev1.Toleration{{Key: "amd64-builder", Operator: corev1.TolerationOpExists, Effect: corev1.TaintEffectNoSchedule}}, podTemplate.Spec.Tolerations)
	require.Len(t, podTemplate.Spec.Containers, 1)
	assert.Equal(t, defaults.PipelineBuilderContainerName, podTemplate.Spec.Containers[0].Name)
	assert.Equal(t, "amd64-builder-image", podTemplate.Spec.Containers[0].Image)
	assert.NotEmpty(t, podTemplate.Spec.Containers[0].Args, "build container from job spec should be merged with template container")
}

func Test_BuildKit_JobSpec_ContextArgIsNormalizedAndConfinedToWorkspace(t *testing.T) {
	tests := map[string]struct {
		context         string
		expectedContext string
	}{
		"empty":                                 {context: "", expectedContext: "/workspace/"},
		"dot":                                   {context: ".", expectedContext: "/workspace/"},
		"dot slash":                             {context: "./", expectedContext: "/workspace/"},
		"slash":                                 {context: "/", expectedContext: "/workspace/"},
		"relative dir":                          {context: "app", expectedContext: "/workspace/app/"},
		"relative dir with dot prefix":          {context: "./app", expectedContext: "/workspace/app/"},
		"absolute dir":                          {context: "/app", expectedContext: "/workspace/app/"},
		"trailing slash":                        {context: "app/", expectedContext: "/workspace/app/"},
		"nested dir":                            {context: "app/src", expectedContext: "/workspace/app/src/"},
		"duplicate slashes":                     {context: "//app//src//", expectedContext: "/workspace/app/src/"},
		"dot segments":                          {context: "./app/./src/.", expectedContext: "/workspace/app/src/"},
		"parent segment inside workspace":       {context: "app/../src", expectedContext: "/workspace/src/"},
		"parent dir":                            {context: "..", expectedContext: "/workspace/"},
		"parent dir with slash":                 {context: "../", expectedContext: "/workspace/"},
		"multiple parent dirs":                  {context: "../../..", expectedContext: "/workspace/"},
		"parent dir escape to sibling":          {context: "../etc", expectedContext: "/workspace/etc/"},
		"absolute parent dir escape":            {context: "/../etc", expectedContext: "/workspace/etc/"},
		"nested parent dir escape":              {context: "app/../../etc", expectedContext: "/workspace/etc/"},
		"deep parent dir escape":                {context: "app/src/../../../../../etc/passwd", expectedContext: "/workspace/etc/passwd/"},
		"parent dir escape to workspace prefix": {context: "../workspace-other", expectedContext: "/workspace/workspace-other/"},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			ci := pipeline.BuildComponentImage{ComponentName: "c1", EnvName: "c1env", Context: test.context}
			sut := build.NewBuildKit(config.Config{}, model.PipelineArguments{AppName: "anyappname", JobName: "anyjobname"}, radixv1.RadixRegistration{})
			job, err := sut.BuildJob(ci, nil, "anycommit", "", false, false)
			require.NoError(t, err)
			require.Len(t, job.Spec.Template.Spec.Containers, 1)

			args := job.Spec.Template.Spec.Containers[0].Args
			contextIdx := slices.Index(args, "--context")
			require.GreaterOrEqual(t, contextIdx, 0, "missing --context arg")
			require.Less(t, contextIdx+1, len(args), "missing value for --context arg")
			actualContext := args[contextIdx+1]

			assert.Equal(t, test.expectedContext, actualContext)
			assert.True(t, strings.HasPrefix(actualContext, "/workspace/"), "--context %q must be inside /workspace/", actualContext)
			assert.Equal(t, path.Clean(actualContext)+"/", actualContext, "--context %q must be normalized", actualContext)
		})
	}
}

func Test_BuildKit_JobSpec_EscapesEnvVarReferencesInArgs(t *testing.T) {
	const injection = "$(BUILDAH_PASSWORD)"
	const escaped = "$$(BUILDAH_PASSWORD)"

	cfg := config.Config{PipelineRunner: config.PipelineRunnerConfig{ContainerRegistry: "reg" + injection, CacheContainerRegistry: "cachereg" + injection}}
	args := model.PipelineArguments{AppName: "anyappname", JobName: "anyjobname", GitRef: "feature/" + injection}
	ci := pipeline.BuildComponentImage{
		ComponentName:        "c1",
		EnvName:              "env" + injection,
		Context:              "ctx" + injection,
		Dockerfile:           "Dockerfile" + injection,
		ImagePath:            "image" + injection,
		ClusterTypeImagePath: "clustertypeimage" + injection,
		ClusterNameImagePath: "clusternameimage" + injection,
	}

	sut := build.NewBuildKit(cfg, args, radixv1.RadixRegistration{})
	job, err := sut.BuildJob(ci, []string{"secret" + injection}, "commit"+injection, "tag"+injection, false, false)
	require.NoError(t, err)
	require.Len(t, job.Spec.Template.Spec.Containers, 1)
	actualArgs := job.Spec.Template.Spec.Containers[0].Args

	argValue := func(name string) string {
		idx := slices.Index(actualArgs, name)
		require.GreaterOrEqual(t, idx, 0, "missing %s arg", name)
		require.Less(t, idx+1, len(actualArgs), "missing value for %s arg", name)
		return actualArgs[idx+1]
	}

	expected := map[string]string{
		"--registry":            "reg" + escaped,
		"--cache-registry":      "cachereg" + escaped,
		"--cache-repository":    utils.GetImageCachePath("cachereg"+escaped, args.AppName),
		"--tag":                 "image" + escaped,
		"--cluster-type-tag":    "clustertypeimage" + escaped,
		"--cluster-name-tag":    "clusternameimage" + escaped,
		"--dockerfile":          "Dockerfile" + escaped,
		"--context":             "/workspace/ctx" + escaped + "/",
		"--branch":              "feature/" + escaped,
		"--git-commit-hash":     "commit" + escaped,
		"--git-tags":            "tag" + escaped,
		"--target-environments": "env" + escaped,
		"--secret":              "secret" + escaped,
	}
	for name, expectedValue := range expected {
		assert.Equal(t, expectedValue, argValue(name), "arg %s", name)
	}

	assert.Equal(t, "$(BUILDAH_USERNAME)", argValue("--registry-username"))
	assert.Equal(t, "$(BUILDAH_PASSWORD)", argValue("--registry-password"))
	assert.Equal(t, "$(BUILDAH_CACHE_USERNAME)", argValue("--cache-registry-username"))
	assert.Equal(t, "$(BUILDAH_CACHE_PASSWORD)", argValue("--cache-registry-password"))
}

func assertBuildKitJobSpec(t *testing.T, useBuildCache, refreshBuildCache, pushImage bool, buildSecrets []string, externalRegistrySecret string) {
	const (
		cloneURL      = "git_url_to_clone"
		gitCommitHash = "commit_hash_to_checkout"
		gitTags       = "tag1 tag2"
		gitWorkspace  = "/workspace"
		gitRefName    = "git-branch-to-clone"
		appID         = "01F8Z5V9G1D3H4J5K6Q7R8S9T0"
	)

	args := model.PipelineArguments{
		AppName:      "anyappname",
		PipelineType: "anypipelinetype",
		JobName:      "anyjobname",
		GitRef:       gitRefName,
		GitRefType:   "tag",
		CommitID:     "anycommitid",
		ImageTag:     "anyimagetag",
		PushImage:    pushImage,
	}
	cfg := config.Config{
		Common: config.CommonConfig{
			ExternalRegistryAuthSecret: externalRegistrySecret,
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry:      "anycontainerregistry",
			CacheContainerRegistry: "anyappcontainerregistry",
		},
	}
	require.Equal(t, pushImage, args.PushImage)
	require.Equal(t, externalRegistrySecret, cfg.Common.ExternalRegistryAuthSecret)
	rr := radixv1.RadixRegistration{Spec: radixv1.RadixRegistrationSpec{
		CloneURL: cloneURL,
		AppID:    radixv1.ULID{ULID: ulid.MustParse(appID)},
	}}
	ci := pipeline.BuildComponentImage{ComponentName: "c1", EnvName: "c1env", Context: "c1ctx", Dockerfile: "c1dockerfile", ImageName: "c1imagename", ImagePath: "c1image", ClusterTypeImagePath: "c1clustertypeimage", ClusterNameImagePath: "c1clusternameimage"}

	sut := build.NewBuildKit(cfg, args, rr)
	job, err := sut.BuildJob(ci, buildSecrets, gitCommitHash, gitTags, useBuildCache, refreshBuildCache)
	require.NoError(t, err)

	// Check job
	expectedJobLabels := map[string]string{
		kube.RadixJobNameLabel:   args.JobName,
		kube.RadixAppLabel:       args.AppName,
		kube.RadixJobTypeLabel:   kube.RadixJobTypeBuild,
		kube.RadixEnvLabel:       ci.EnvName,
		kube.RadixComponentLabel: ci.ComponentName,
	}
	assert.Equal(t, expectedJobLabels, job.Labels)

	expectedJobAnnotations := map[string]string{
		kube.RadixBranchAnnotation:     args.Branch, //nolint:staticcheck
		kube.RadixGitRefAnnotation:     args.GitRef,
		kube.RadixGitRefTypeAnnotation: args.GitRefType,
	}
	assert.Equal(t, expectedJobAnnotations, job.Annotations)

	assert.Equal(t, new(int32(0)), job.Spec.BackoffLimit)
	assert.Equal(t, new(int32(86400)), job.Spec.TTLSecondsAfterFinished)

	// Check pod template
	expectedPodLabels := map[string]string{
		kube.RadixAppLabel:     args.AppName,
		kube.RadixJobNameLabel: args.JobName,
		kube.RadixAppIDLabel:   appID,
	}
	assert.Equal(t, expectedPodLabels, job.Spec.Template.Labels)

	expectedImagePullSecrets := []corev1.LocalObjectReference{}
	if externalRegistrySecret != "" {
		expectedImagePullSecrets = append(expectedImagePullSecrets, corev1.LocalObjectReference{Name: externalRegistrySecret})
	}
	assert.ElementsMatch(t, expectedImagePullSecrets, job.Spec.Template.Spec.ImagePullSecrets)

	expectedVolumes := []corev1.Volume{
		{Name: "build-context"},
		{Name: "git-ssh-keys", Secret: &corev1.SecretVolumeSource{SecretName: defaults.GitPrivateKeySecretName, DefaultMode: new(int32(256))}},
		{Name: "private-image-hubs", Secret: &corev1.SecretVolumeSource{SecretName: defaults.PrivateImageHubSecretName}},
	}
	if len(cfg.Common.ExternalRegistryAuthSecret) > 0 {
		expectedVolumes = append(expectedVolumes, corev1.Volume{
			Name: "external-registry-auth", Secret: &corev1.SecretVolumeSource{SecretName: cfg.Common.ExternalRegistryAuthSecret},
		})
	}
	if len(buildSecrets) > 0 {
		expectedVolumes = append(expectedVolumes, corev1.Volume{
			Name: "build-secrets", Secret: &corev1.SecretVolumeSource{SecretName: defaults.BuildSecretsName},
		})
	}
	assert.ElementsMatch(t, expectedVolumes, job.Spec.Template.Spec.Volumes)

	// Check init containers
	assert.ElementsMatch(t, []string{defaults.PipelineBuilderCloneContainerName}, slice.Map(job.Spec.Template.Spec.InitContainers, func(c corev1.Container) string { return c.Name }))
	cloneContainer, _ := slice.FindFirst(job.Spec.Template.Spec.InitContainers, func(c corev1.Container) bool { return c.Name == defaults.PipelineBuilderCloneContainerName })

	assert.ElementsMatch(t, []corev1.EnvVar{
		{Name: "RADIX_CLONE_REPO", Value: cloneURL},
		{Name: "RADIX_CLONE_BRANCH", Value: gitRefName},
		{Name: "RADIX_CLONE_DIR", Value: gitWorkspace},
		{Name: "RADIX_CLONE_COMMIT", Value: gitCommitHash},
	}, cloneContainer.Env)

	expectedCloneVolumeMounts := []corev1.VolumeMount{
		{Name: "build-context", MountPath: gitWorkspace},
		{Name: "git-ssh-keys", MountPath: "/.ssh", ReadOnly: true},
	}
	assert.ElementsMatch(t, expectedCloneVolumeMounts, cloneContainer.VolumeMounts)

	// Check container
	require.Len(t, job.Spec.Template.Spec.Containers, 1)
	c := job.Spec.Template.Spec.Containers[0]
	assert.Equal(t, "build", c.Name)

	expectedEnvVars := []corev1.EnvVar{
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
	assert.ElementsMatch(t, expectedEnvVars, c.Env)

	expectedVolumeMounts := []corev1.VolumeMount{
		{Name: "build-context", MountPath: gitWorkspace},
		{Name: "private-image-hubs", MountPath: "/radix-private-image-hubs", ReadOnly: true},
	}
	if len(cfg.Common.ExternalRegistryAuthSecret) > 0 {
		expectedVolumeMounts = append(expectedVolumeMounts, corev1.VolumeMount{Name: "external-registry-auth", MountPath: "/radix-default-external-registry-auth", ReadOnly: true})
	}
	if len(buildSecrets) > 0 {
		expectedVolumeMounts = append(expectedVolumeMounts, corev1.VolumeMount{Name: "build-secrets", MountPath: "/build-secrets", ReadOnly: true})
	}
	assert.ElementsMatch(t, expectedVolumeMounts, c.VolumeMounts)

	expectedArgs := []string{
		"--registry", cfg.PipelineRunner.ContainerRegistry,
		"--registry-username", "$(BUILDAH_USERNAME)",
		"--registry-password", "$(BUILDAH_PASSWORD)",
		"--cache-registry", cfg.PipelineRunner.CacheContainerRegistry,
		"--cache-registry-username", "$(BUILDAH_CACHE_USERNAME)",
		"--cache-registry-password", "$(BUILDAH_CACHE_PASSWORD)",
		"--cache-repository", utils.GetImageCachePath(cfg.PipelineRunner.CacheContainerRegistry, args.AppName),
		"--tag", ci.ImagePath,
		"--cluster-type-tag", ci.ClusterTypeImagePath,
		"--cluster-name-tag", ci.ClusterNameImagePath,
		"--secrets-path", "/build-secrets",
		"--dockerfile", ci.Dockerfile,
		"--context", fmt.Sprintf("/workspace/%s/", ci.Context),
		"--branch", args.GetGitRefOrDefault(),
		"--git-commit-hash", gitCommitHash,
		"--git-tags", gitTags,
		"--target-environments", ci.EnvName,
	}
	if useBuildCache {
		expectedArgs = append(expectedArgs, "--use-cache")
	}
	if refreshBuildCache {
		expectedArgs = append(expectedArgs, "--refresh-cache")
	}
	if args.PushImage {
		expectedArgs = append(expectedArgs, "--push")
	}
	for _, secret := range buildSecrets {
		expectedArgs = append(expectedArgs, "--secret", secret)
	}
	if len(cfg.Common.ExternalRegistryAuthSecret) > 0 {
		expectedArgs = append(expectedArgs, "--auth-file", path.Join("/radix-default-external-registry-auth", corev1.DockerConfigJsonKey))
	}
	expectedArgs = append(expectedArgs, "--auth-file", path.Join("/radix-private-image-hubs", corev1.DockerConfigJsonKey))
	assert.Equal(t, expectedArgs, c.Args)
}
