package runtime_test

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/runtime"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func Test_GetJobTemplate(t *testing.T) {
	amd64JobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"arch": "amd64"},
		Spec:   corev1.PodSpec{NodeSelector: map[string]string{"kubernetes.io/arch": "amd64"}},
	}
	arm64JobTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"arch": "arm64"},
		Spec:   corev1.PodSpec{NodeSelector: map[string]string{"kubernetes.io/arch": "arm64"}},
	}
	gpuWorkloadTemplate := corev1.PodTemplateSpec{
		Labels: map[string]string{"nodetype": "gpu"},
		Spec:   corev1.PodSpec{NodeSelector: map[string]string{"radix-nodetype": "gpu-nvidia-1-v1"}},
	}

	baseCfg := config.RuntimeConfig{
		DefaultArchitecture: "amd64",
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
		runtimeCfg    config.RuntimeConfig
		runtime       *v1.Runtime
		expected      corev1.PodTemplateSpec
		expectedError string
	}{
		"empty architectures and nil runtime returns empty template": {
			runtimeCfg: config.RuntimeConfig{},
			runtime:    nil,
			expected:   corev1.PodTemplateSpec{},
		},
		"empty architectures and explicit architecture returns error": {
			runtimeCfg:    config.RuntimeConfig{},
			runtime:       &v1.Runtime{Architecture: "amd64"},
			expectedError: "architecture amd64 not found in runtime architectures",
		},
		"non-empty architectures without default and nil runtime returns error": {
			runtimeCfg: config.RuntimeConfig{
				Architectures: baseCfg.Architectures,
			},
			runtime:       nil,
			expectedError: "no architecture specified and default architecture is not set",
		},
		"nil runtime uses default architecture": {
			runtimeCfg: baseCfg,
			runtime:    nil,
			expected:   amd64JobTemplate,
		},
		"explicit architecture returns matching template": {
			runtimeCfg: baseCfg,
			runtime:    &v1.Runtime{Architecture: "arm64"},
			expected:   arm64JobTemplate,
		},
		"unknown architecture returns error": {
			runtimeCfg:    baseCfg,
			runtime:       &v1.Runtime{Architecture: "s390x"},
			expectedError: "architecture s390x not found in runtime architectures",
		},
		"matching nodeType returns workload template": {
			runtimeCfg: baseCfg,
			runtime:    &v1.Runtime{NodeType: new("gpu-nvidia-1-v1")},
			expected:   gpuWorkloadTemplate,
		},
		"nodeType overrides architecture": {
			runtimeCfg: baseCfg,
			runtime: &v1.Runtime{
				Architecture: "arm64",
				NodeType:     new("gpu-nvidia-1-v1"),
			},
			expected: gpuWorkloadTemplate,
		},
		"unknown nodeType returns error": {
			runtimeCfg:    baseCfg,
			runtime:       &v1.Runtime{NodeType: new("unknown-node")},
			expectedError: "node type unknown-node not found in runtime node types",
		},
		"empty nodeType pointer falls back to architecture": {
			runtimeCfg: baseCfg,
			runtime: &v1.Runtime{
				Architecture: "arm64",
				NodeType:     new(""),
			},
			expected: arm64JobTemplate,
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			actual, err := runtime.ResolveJobTemplate(tc.runtimeCfg, tc.runtime)
			if tc.expectedError != "" {
				require.Error(t, err)
				assert.ErrorContains(t, err, tc.expectedError)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.expected, actual)
		})
	}

	t.Run("returned template is a deep copy", func(t *testing.T) {
		cfg := config.RuntimeConfig{
			DefaultArchitecture: "amd64",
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

		archTmpl, err := runtime.ResolveJobTemplate(cfg, nil)
		require.NoError(t, err)
		archTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.Architectures["amd64"].JobTemplate.Labels, "mutated")

		nodeTmpl, err := runtime.ResolveJobTemplate(cfg, &v1.Runtime{NodeType: new("gpu-nvidia-1-v1")})
		require.NoError(t, err)
		nodeTmpl.Labels["mutated"] = "true"
		assert.NotContains(t, cfg.NodeTypes["gpu-nvidia-1-v1"].WorkloadTemplate.Labels, "mutated")
	})
}

func Test_GetArchitectureFromRuntime(t *testing.T) {
	nodeArch, ok := runtime.GetArchitectureFromRuntime(nil)
	assert.Equal(t, defaults.DefaultNodeSelectorArchitecture, nodeArch, "use default architecture when runtime is nil")
	assert.False(t, ok, "use default architecture when runtime is nil")
	nodeArch, ok = runtime.GetArchitectureFromRuntime(&v1.Runtime{Architecture: ""})
	assert.Equal(t, defaults.DefaultNodeSelectorArchitecture, nodeArch, "use default architecture when runtime.architecture is empty")
	assert.False(t, ok, "use default architecture when runtime.architecture is empty")
	nodeArch, ok = runtime.GetArchitectureFromRuntime(&v1.Runtime{Architecture: "customarch"})
	assert.Equal(t, "customarch", nodeArch, "use when runtime.architecture set")
	assert.Truef(t, ok, "use when runtime.architecture set")
	nodeArch, ok = runtime.GetArchitectureFromRuntime(&v1.Runtime{NodeType: new("memory-optimized-2-v1")})
	assert.Equal(t, string(v1.RuntimeArchitectureAmd64), nodeArch, "use when runtime.nodeType set")
	assert.True(t, ok, "use when runtime.nodeType set")
	nodeArch, ok = runtime.GetArchitectureFromRuntime(&v1.Runtime{NodeType: new("gpu-nvidia-1-v1")})
	assert.Equal(t, string(v1.RuntimeArchitectureAmd64), nodeArch, "use when runtime.nodeType set")
	assert.True(t, ok, "use when runtime.nodeType set")
}
