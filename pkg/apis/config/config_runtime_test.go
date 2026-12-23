package config_test

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestRuntimeConfig_ResolvePipelineBuilderTemplate(t *testing.T) {
	newRuntimeConfig := func() config.RuntimeConfig {
		return config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			PipelineBuilderTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"base": "true", "precedence": "base"},
						Annotations: map[string]string{"base": "true"},
					},
					Spec: corev1.PodSpec{
						NodeSelector: map[string]string{"base": "true"},
						Containers: []corev1.Container{{
							Name:  "builder",
							Image: "base",
							Env:   []corev1.EnvVar{{Name: "BASE", Value: "true"}},
						}},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"overlay": "true", "precedence": "overlay"},
						Annotations: map[string]string{"overlay": "true"},
					},
					Spec: corev1.PodSpec{
						NodeSelector: map[string]string{"overlay": "true"},
						Containers: []corev1.Container{{
							Name:  "builder",
							Image: "overlay",
							Env:   []corev1.EnvVar{{Name: "OVERLAY", Value: "true"}},
						}},
					},
				},
			},
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {
					BuilderTemplate: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{
							Labels: map[string]string{"architecture": "amd64"},
						},
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{"architecture": "amd64"},
							Containers: []corev1.Container{{
								Name:  "builder",
								Image: "amd64",
								Env:   []corev1.EnvVar{{Name: "ARCHITECTURE", Value: "amd64"}},
							}},
						},
					},
				},
				"arm64": {
					BuilderTemplate: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{
							Labels: map[string]string{"architecture": "arm64"},
						},
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{"architecture": "arm64"},
							Containers: []corev1.Container{{
								Name:  "builder",
								Image: "arm64",
								Env:   []corev1.EnvVar{{Name: "ARCHITECTURE", Value: "arm64"}},
							}},
						},
					},
				},
			},
			NodeTypes: map[string]config.NodeTypeConfig{
				"gpu": {
					Architecture: "arm64",
					WorkloadTemplate: corev1.PodTemplateSpec{
						ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"workload-only": "true"}},
					},
				},
				"missing-arch": {},
				"unknown-arch": {Architecture: "s390x"},
			},
		}
	}

	baseAndOverlay := corev1.PodTemplateSpec{
		Labels:      map[string]string{"base": "true", "overlay": "true", "precedence": "overlay"},
		Annotations: map[string]string{"base": "true", "overlay": "true"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"base": "true", "overlay": "true"},
			Containers: []corev1.Container{{
				Name:  "builder",
				Image: "overlay",
				Env:   []corev1.EnvVar{{Name: "OVERLAY", Value: "true"}, {Name: "BASE", Value: "true"}},
			}},
		},
	}
	amd64Template := corev1.PodTemplateSpec{
		Labels:      map[string]string{"base": "true", "overlay": "true", "precedence": "overlay", "architecture": "amd64"},
		Annotations: map[string]string{"base": "true", "overlay": "true"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"base": "true", "overlay": "true", "architecture": "amd64"},
			Containers: []corev1.Container{{
				Name:  "builder",
				Image: "amd64",
				Env:   []corev1.EnvVar{{Name: "ARCHITECTURE", Value: "amd64"}, {Name: "OVERLAY", Value: "true"}, {Name: "BASE", Value: "true"}},
			}},
		},
	}
	arm64Template := corev1.PodTemplateSpec{
		Labels:      map[string]string{"base": "true", "overlay": "true", "precedence": "overlay", "architecture": "arm64"},
		Annotations: map[string]string{"base": "true", "overlay": "true"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"base": "true", "overlay": "true", "architecture": "arm64"},
			Containers: []corev1.Container{{
				Name:  "builder",
				Image: "arm64",
				Env:   []corev1.EnvVar{{Name: "ARCHITECTURE", Value: "arm64"}, {Name: "OVERLAY", Value: "true"}, {Name: "BASE", Value: "true"}},
			}},
		},
	}
	tests := map[string]struct {
		runtime     *radixv1.Runtime
		configure   func(*config.RuntimeConfig)
		expected    corev1.PodTemplateSpec
		expectedErr string
	}{
		"nil runtime selects default architecture": {
			expected: amd64Template,
		},
		"runtime without architecture or node type selects default architecture": {
			runtime:  &radixv1.Runtime{},
			expected: amd64Template,
		},
		"explicit architecture selects matching builder template": {
			runtime:  &radixv1.Runtime{Architecture: "arm64"},
			expected: arm64Template,
		},
		"node type selects builder template for its architecture": {
			runtime:  &radixv1.Runtime{NodeType: new("gpu")},
			expected: arm64Template,
		},
		"node type takes precedence over explicit architecture": {
			runtime:  &radixv1.Runtime{Architecture: "amd64", NodeType: new("gpu")},
			expected: arm64Template,
		},
		"node type takes precedence over unknown explicit architecture": {
			runtime:  &radixv1.Runtime{Architecture: "s390x", NodeType: new("gpu")},
			expected: arm64Template,
		},
		"unknown node type returns error despite explicit architecture": {
			runtime:     &radixv1.Runtime{Architecture: "amd64", NodeType: new("unknown")},
			expectedErr: "node type unknown not found in runtime node types",
		},
		"node type without architecture returns error despite explicit architecture": {
			runtime:     &radixv1.Runtime{Architecture: "amd64", NodeType: new("missing-arch")},
			expectedErr: "node type missing-arch does not have an architecture specified",
		},
		"node type with unknown architecture returns error despite explicit architecture": {
			runtime:     &radixv1.Runtime{Architecture: "amd64", NodeType: new("unknown-arch")},
			expectedErr: "architecture s390x not found in runtime architectures",
		},
		"empty node type falls back to explicit architecture": {
			runtime:  &radixv1.Runtime{Architecture: "arm64", NodeType: new("")},
			expected: arm64Template,
		},
		"empty node type falls back to default architecture": {
			runtime:  &radixv1.Runtime{NodeType: new("")},
			expected: amd64Template,
		},
		"no architectures configured merges base and overlay": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
				cfg.Architectures = map[string]config.ArchitectureSpec{}
			},
			expected: baseAndOverlay,
		},
		"nil architectures merges base and overlay": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
				cfg.Architectures = nil
			},
			expected: baseAndOverlay,
		},
		"explicit architecture works without a default": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
			},
			runtime:  &radixv1.Runtime{Architecture: "arm64"},
			expected: arm64Template,
		},
		"node type works without a default": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
			},
			runtime:  &radixv1.Runtime{NodeType: new("gpu")},
			expected: arm64Template,
		},
		"missing default architecture returns error": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
			},
			expectedErr: "no architecture specified and default architecture is not set",
		},
		"unknown explicit architecture returns error": {
			runtime:     &radixv1.Runtime{Architecture: "s390x"},
			expectedErr: "architecture s390x not found in runtime architectures",
		},
		"unknown default architecture returns error": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = "s390x"
			},
			expectedErr: "architecture s390x not found in runtime architectures",
		},
		"explicit architecture with no configured architectures returns error": {
			configure: func(cfg *config.RuntimeConfig) {
				cfg.DefaultArchitecture = ""
				cfg.Architectures = nil
			},
			runtime:     &radixv1.Runtime{Architecture: "arm64"},
			expectedErr: "architecture arm64 not found in runtime architectures",
		},
		"unknown node type returns error": {
			runtime:     &radixv1.Runtime{NodeType: new("unknown")},
			expectedErr: "node type unknown not found in runtime node types",
		},
		"node type without architecture returns error": {
			runtime:     &radixv1.Runtime{NodeType: new("missing-arch")},
			expectedErr: "node type missing-arch does not have an architecture specified",
		},
		"node type with unknown architecture returns error": {
			runtime:     &radixv1.Runtime{NodeType: new("unknown-arch")},
			expectedErr: "architecture s390x not found in runtime architectures",
		},
		"architecture without builder template returns empty target": {
			configure: func(cfg *config.RuntimeConfig) {
				arch := cfg.Architectures["amd64"]
				arch.BuilderTemplate = corev1.PodTemplateSpec{}
				cfg.Architectures["amd64"] = arch
			},
			expected: baseAndOverlay,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			cfg := newRuntimeConfig()
			if tc.configure != nil {
				tc.configure(&cfg)
			}

			actual, err := cfg.ResolvePipelineBuilderTemplate(tc.runtime)
			if tc.expectedErr != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedErr)
				assert.Equal(t, corev1.PodTemplateSpec{}, actual)
				return
			}

			require.NoError(t, err)
			assert.Equal(t, tc.expected, actual)
		})
	}

	t.Run("returned template and source templates do not share state", func(t *testing.T) {
		cfg := newRuntimeConfig()
		base := cfg.PipelineBuilderTemplate.Base.DeepCopy()
		overlay := cfg.PipelineBuilderTemplate.Overlay.DeepCopy()
		architectureTemplate := cfg.Architectures["amd64"].BuilderTemplate
		architecture := architectureTemplate.DeepCopy()

		actual, err := cfg.ResolvePipelineBuilderTemplate(nil)
		require.NoError(t, err)
		assert.Equal(t, *base, cfg.PipelineBuilderTemplate.Base)
		assert.Equal(t, *overlay, cfg.PipelineBuilderTemplate.Overlay)
		assert.Equal(t, *architecture, cfg.Architectures["amd64"].BuilderTemplate)

		actual.Labels["base"] = "changed"
		actual.Labels["overlay"] = "changed"
		actual.Labels["architecture"] = "changed"
		actual.Spec.Containers[0].Env[0].Value = "changed"
		assert.Equal(t, *base, cfg.PipelineBuilderTemplate.Base)
		assert.Equal(t, *overlay, cfg.PipelineBuilderTemplate.Overlay)
		assert.Equal(t, *architecture, cfg.Architectures["amd64"].BuilderTemplate)
	})
}

func TestRuntimeConfig_ResolveJobTemplate(t *testing.T) {
	baseJobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{
			"from-base":  "true",
			"overridden": "base",
			"target":     "base",
		},
		Spec: corev1.PodSpec{
			RestartPolicy: corev1.RestartPolicyNever,
			NodeSelector: map[string]string{
				"base-key": "base-val",
			},
		},
	}
	overlayJobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{
			"from-overlay": "true",
			"overridden":   "overlay",
			"target":       "overlay",
		},
	}
	amd64JobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"target": "amd64"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"kubernetes.io/arch": "amd64"},
		},
	}
	arm64JobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"target": "arm64"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"kubernetes.io/arch": "arm64"},
		},
	}
	gpuWorkloadTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"target": "gpu"},
		Spec: corev1.PodSpec{
			NodeSelector: map[string]string{"radix-nodetype": "gpu-nvidia-1-v1"},
		},
	}

	baseCfg := config.RuntimeConfig{
		DefaultArchitecture: "amd64",
		JobTemplate: config.RuntimeBaseOverlayPodConfig{
			Base:    baseJobTemplate,
			Overlay: overlayJobTemplate,
		},
		Architectures: map[string]config.ArchitectureSpec{
			"amd64": {JobTemplate: amd64JobTemplate},
			"arm64": {JobTemplate: arm64JobTemplate},
		},
		NodeTypes: map[string]config.NodeTypeConfig{
			"gpu-nvidia-1-v1": {
				Architecture:     "amd64",
				WorkloadTemplate: gpuWorkloadTemplate,
			},
		},
	}

	tests := map[string]struct {
		cfg           config.RuntimeConfig
		runtime       *radixv1.Runtime
		expected      corev1.PodTemplateSpec
		expectedError string
	}{
		"empty architectures and nil runtime merges base and overlay": {
			cfg: config.RuntimeConfig{
				JobTemplate: baseCfg.JobTemplate,
			},
			runtime: nil,
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "overlay",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key": "base-val",
					},
				},
			},
		},
		"empty architectures and explicit architecture returns error": {
			cfg: config.RuntimeConfig{
				JobTemplate: baseCfg.JobTemplate,
			},
			runtime:       &radixv1.Runtime{Architecture: "amd64"},
			expectedError: "architecture amd64 not found in runtime architectures",
		},
		"non-empty architectures without default and nil runtime returns error": {
			cfg: config.RuntimeConfig{
				JobTemplate:   baseCfg.JobTemplate,
				Architectures: baseCfg.Architectures,
			},
			runtime:       nil,
			expectedError: "no architecture specified and default architecture is not set",
		},
		"nil runtime merges base, overlay, and default architecture": {
			cfg:     baseCfg,
			runtime: nil,
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "amd64",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key":           "base-val",
						"kubernetes.io/arch": "amd64",
					},
				},
			},
		},
		"explicit architecture merges base, overlay, and matching architecture": {
			cfg:     baseCfg,
			runtime: &radixv1.Runtime{Architecture: "arm64"},
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "arm64",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key":           "base-val",
						"kubernetes.io/arch": "arm64",
					},
				},
			},
		},
		"unknown architecture returns error": {
			cfg:           baseCfg,
			runtime:       &radixv1.Runtime{Architecture: "s390x"},
			expectedError: "architecture s390x not found in runtime architectures",
		},
		"matching nodeType merges base, overlay, and workload template": {
			cfg:     baseCfg,
			runtime: &radixv1.Runtime{NodeType: new("gpu-nvidia-1-v1")},
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "gpu",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key":       "base-val",
						"radix-nodetype": "gpu-nvidia-1-v1",
					},
				},
			},
		},
		"nodeType overrides architecture": {
			cfg: baseCfg,
			runtime: &radixv1.Runtime{
				Architecture: "arm64",
				NodeType:     new("gpu-nvidia-1-v1"),
			},
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "gpu",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key":       "base-val",
						"radix-nodetype": "gpu-nvidia-1-v1",
					},
				},
			},
		},
		"unknown nodeType returns error": {
			cfg:           baseCfg,
			runtime:       &radixv1.Runtime{NodeType: new("unknown-node")},
			expectedError: "node type unknown-node not found in runtime node types",
		},
		"empty nodeType pointer falls back to architecture": {
			cfg: baseCfg,
			runtime: &radixv1.Runtime{
				Architecture: "arm64",
				NodeType:     new(""),
			},
			expected: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{
					Labels: map[string]string{
						"from-base":    "true",
						"from-overlay": "true",
						"overridden":   "overlay",
						"target":       "arm64",
					},
				},
				Spec: corev1.PodSpec{
					Containers:    []corev1.Container{},
					RestartPolicy: corev1.RestartPolicyNever,
					NodeSelector: map[string]string{
						"base-key":           "base-val",
						"kubernetes.io/arch": "arm64",
					},
				},
			},
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			actual, err := tc.cfg.ResolveJobTemplate(tc.runtime, "my-job")
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.expected, actual)
		})
	}

	t.Run("renames merged workload container to target containerName", func(t *testing.T) {
		cfg := config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name: config.WorkloadContainerName,
								Env:  []corev1.EnvVar{{Name: "FROM_BASE", Value: "1"}},
							},
							{
								Name:  "sidecar",
								Image: "sidecar:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name: config.WorkloadContainerName,
								Env:  []corev1.EnvVar{{Name: "FROM_OVERLAY", Value: "2"}},
							},
						},
					},
				},
			},
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {
					JobTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{
								{
									Name: config.WorkloadContainerName,
									Env:  []corev1.EnvVar{{Name: "FROM_ARCH", Value: "3"}},
								},
							},
						},
					},
				},
			},
		}

		actual, err := cfg.ResolveJobTemplate(nil, "dbmigration")
		require.NoError(t, err)
		require.Len(t, actual.Spec.Containers, 2)
		assert.Equal(t, "dbmigration", actual.Spec.Containers[0].Name)
		assert.ElementsMatch(t, []corev1.EnvVar{
			{Name: "FROM_BASE", Value: "1"},
			{Name: "FROM_OVERLAY", Value: "2"},
			{Name: "FROM_ARCH", Value: "3"},
		}, actual.Spec.Containers[0].Env)
		assert.Equal(t, "sidecar", actual.Spec.Containers[1].Name)

		// Original config is not mutated
		assert.Equal(t, config.WorkloadContainerName, cfg.JobTemplate.Base.Spec.Containers[0].Name)
	})

	t.Run("job base template with workload and sidecar container preserves sidecar and renames workload", func(t *testing.T) {
		cfg := config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name: config.WorkloadContainerName,
								Env:  []corev1.EnvVar{{Name: "WORKLOAD_ENV", Value: "from-base"}},
							},
							{
								Name:  "sidecar",
								Image: "sidecar:v1",
								Env:   []corev1.EnvVar{{Name: "SIDECAR_ENV", Value: "from-base"}},
							},
						},
					},
				},
			},
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {},
			},
		}

		actual, err := cfg.ResolveJobTemplate(nil, "backend")
		require.NoError(t, err)
		require.Len(t, actual.Spec.Containers, 2)
		assert.Equal(t, corev1.Container{
			Name: "backend",
			Env:  []corev1.EnvVar{{Name: "WORKLOAD_ENV", Value: "from-base"}},
		}, actual.Spec.Containers[0])
		assert.Equal(t, corev1.Container{
			Name:  "sidecar",
			Image: "sidecar:v1",
			Env:   []corev1.EnvVar{{Name: "SIDECAR_ENV", Value: "from-base"}},
		}, actual.Spec.Containers[1])
	})

	t.Run("returned template does not share state with config", func(t *testing.T) {
		cfg := config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base:    *baseJobTemplate.DeepCopy(),
				Overlay: *overlayJobTemplate.DeepCopy(),
			},
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {JobTemplate: *amd64JobTemplate.DeepCopy()},
			},
			NodeTypes: map[string]config.NodeTypeConfig{
				"gpu-nvidia-1-v1": {
					Architecture:     "amd64",
					WorkloadTemplate: *gpuWorkloadTemplate.DeepCopy(),
				},
			},
		}

		archTmpl, err := cfg.ResolveJobTemplate(nil, "my-job")
		require.NoError(t, err)
		archTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.JobTemplate.Base.Labels, "mutated")
		assert.NotContains(t, cfg.JobTemplate.Overlay.Labels, "mutated")
		assert.NotContains(t, cfg.Architectures["amd64"].JobTemplate.Labels, "mutated")

		nodeTmpl, err := cfg.ResolveJobTemplate(&radixv1.Runtime{NodeType: new("gpu-nvidia-1-v1")}, "my-job")
		require.NoError(t, err)
		nodeTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.NodeTypes["gpu-nvidia-1-v1"].WorkloadTemplate.Labels, "mutated")
	})
}
