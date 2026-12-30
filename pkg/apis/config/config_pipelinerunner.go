package config

type PipelineRunnerConfig struct {
	ContainerRegistry      string `json:"containerRegistry" required:"true"`
	CacheContainerRegistry string `json:"cacheContainerRegistry" required:"true"`
}
