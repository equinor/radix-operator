package config

import (
	"k8s.io/apimachinery/pkg/api/resource"
)

type PipelineRunnerConfig struct {
	ContainerRegistry      string `json:"containerRegistry" required:"true"`
	CacheContainerRegistry string `json:"cacheContainerRegistry" required:"true"`

	// Deprecated: Use runtime.pipelineBuilderTemplate instead
	Builder BuilderConfig `json:"builder"`

	// Deprecated: Use runtime.pipelineBuilderTemplate instead
	GitCloneImage ContainerImage `json:"gitCloneImage"`
}

// Deprecated: Use runtime.pipelineBuilderTemplate instead
type BuilderConfig struct {
	Image                          ContainerImage `json:"image"`
	SeccompProfileLocalhostProfile string         `json:"seccompProfileLocalhostProfile"`
	Resources                      Resources      `json:"resources"`
}

// Deprecated: Use runtime.pipelineBuilderTemplate instead
type Resources struct {
	Requests ResourceRequirements `json:"requests"`
	Limits   ResourceRequirements `json:"limits"`
}

// Deprecated: Use runtime.pipelineBuilderTemplate instead
type ResourceRequirements struct {
	Memory resource.Quantity `json:"memory"`
	CPU    resource.Quantity `json:"cpu"`
}
