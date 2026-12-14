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
			actual, err := tc.cfg.ResolveTemplate(tc.runtime, config.JobTemplateSelector(), "my-job")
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

		actual, err := cfg.ResolveTemplate(nil, config.JobTemplateSelector(), "dbmigration")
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

		actual, err := cfg.ResolveTemplate(nil, config.JobTemplateSelector(), "backend")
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

		archTmpl, err := cfg.ResolveTemplate(nil, config.JobTemplateSelector(), "my-job")
		require.NoError(t, err)
		archTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.JobTemplate.Base.Labels, "mutated")
		assert.NotContains(t, cfg.JobTemplate.Overlay.Labels, "mutated")
		assert.NotContains(t, cfg.Architectures["amd64"].JobTemplate.Labels, "mutated")

		nodeTmpl, err := cfg.ResolveTemplate(&radixv1.Runtime{NodeType: new("gpu-nvidia-1-v1")}, config.JobTemplateSelector(), "my-job")
		require.NoError(t, err)
		nodeTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.NodeTypes["gpu-nvidia-1-v1"].WorkloadTemplate.Labels, "mutated")
	})
}
