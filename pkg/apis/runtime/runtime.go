package runtime

import (
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	corev1 "k8s.io/api/core/v1"
)

// Deprecated: Remove after migration to the new config
// NodeType holds information about a node type attributes
type NodeType struct {
	// Architecture is the architecture of the node type
	Architecture radixv1.RuntimeArchitecture `json:"architecture,omitempty"`
}

const (
	// Deprecated: Remove after migration to the new config
	// NodeTypeAffinityKey is the label key for the custom node type
	NodeTypeAffinityKey = "radix-nodetype"
	// Deprecated: Remove after migration to the new config
	// NodeTypeTolerationKey is the taint key for the custom node type
	NodeTypeTolerationKey = "radix-nodetype"
)

// Node types and their attributes supported by Radix
var nodeTypes = map[string]NodeType{
	"memory-optimized-2-v1": {Architecture: radixv1.RuntimeArchitectureAmd64},
	"gpu-nvidia-1-v1":       {Architecture: radixv1.RuntimeArchitectureAmd64},
}

// ResolveJobTemplate resolves the target PodTemplateSpec for a job from runtime config.
// If runtime.NodeType is set, it takes precedence over Architecture and returns the matching
// node type's WorkloadTemplate. Otherwise it resolves the architecture (falling back to
// cfg.DefaultArchitecture) and returns its JobTemplate.
func ResolveJobTemplate(runtimeCfg config.RuntimeConfig, runtime *radixv1.Runtime) (corev1.PodTemplateSpec, error) {
	selectedArch := runtimeCfg.DefaultArchitecture
	if runtime != nil {
		if runtime.NodeType != nil && *runtime.NodeType != "" {
			nodeType, ok := runtimeCfg.NodeTypes[*runtime.NodeType]
			if !ok {
				return corev1.PodTemplateSpec{}, fmt.Errorf("node type %s not found in runtime node types", *runtime.NodeType)
			}
			return *nodeType.WorkloadTemplate.DeepCopy(), nil
		}

		if runtime.Architecture != "" {
			selectedArch = string(runtime.Architecture)
		}
	}

	if selectedArch == "" && len(runtimeCfg.Architectures) > 0 {
		return corev1.PodTemplateSpec{}, fmt.Errorf("no architecture specified and default architecture is not set")
	}

	if selectedArch == "" && len(runtimeCfg.Architectures) == 0 {
		// No architecture overrides
		return corev1.PodTemplateSpec{}, nil
	}

	archTemplate, ok := runtimeCfg.Architectures[selectedArch]
	if !ok {
		return corev1.PodTemplateSpec{}, fmt.Errorf("architecture %s not found in runtime architectures", selectedArch)
	}

	return *archTemplate.JobTemplate.DeepCopy(), nil
}

// Deprecated: Remove after migration to the new config
// GetArchitectureFromRuntime returns architecture from Runtime.
// If Runtime is nil or Runtime.Architecture is empty then defaults.DefaultNodeSelectorArchitecture is returned with false flag
func GetArchitectureFromRuntime(runtime *radixv1.Runtime) (string, bool) {
	if nodeType := runtime.GetNodeType(); nodeType != nil {
		if attrs, ok := nodeTypes[*nodeType]; ok {
			return string(attrs.Architecture), true
		}
	}
	if runtime != nil && len(runtime.Architecture) > 0 {
		return string(runtime.Architecture), true
	}
	return defaults.DefaultNodeSelectorArchitecture, false

}

// Deprecated: Remove after migration to the new config
// GetArchitectureFromRuntimeOrDefault returns architecture from Runtime.
func GetArchitectureFromRuntimeOrDefault(runtime *radixv1.Runtime) string {
	architecture, _ := GetArchitectureFromRuntime(runtime)
	return architecture
}
