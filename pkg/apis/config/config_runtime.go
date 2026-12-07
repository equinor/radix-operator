package config

import (
	corev1 "k8s.io/api/core/v1"
)

type RuntimeConfig struct {
	DefaultArchitecture string                      `json:"defaultArchitecture" validate:"self in config.runtime.architectures"`
	Architectures       map[string]ArchitectureSpec `json:"architectures"`
	NodeTypes           map[string]NodeTypeConfig   `json:"nodeTypes"`

	JobSchedulerTemplate       RuntimeBaseOverlayPodConfig `json:"jobSchedulerTemplate"`
	JobAuxTemplate             RuntimeBaseOverlayPodConfig `json:"jobAuxTemplate"`
	PipelineRunnerTemplate     RuntimeBaseOverlayPodConfig `json:"pipelineRunnerTemplate"`
	PipelineBuilderTemplate    RuntimeBaseOverlayPodConfig `json:"pipelineBuilderTemplate"`
	ComponentTemplate          RuntimeBaseOverlayPodConfig `json:"componentTemplate"`
	JobTemplate                RuntimeBaseOverlayPodConfig `json:"jobTemplate"`
	Oauth2ProxyTemplate        RuntimeBaseOverlayPodConfig `json:"oauth2ProxyTemplate"`
	Oauth2SessionStoreTemplate RuntimeBaseOverlayPodConfig `json:"oauth2SessionStoreTemplate"`
}

type RuntimeBaseOverlayPodConfig struct {
	Base    corev1.PodTemplateSpec `json:"base" required:"true"`
	Overlay corev1.PodTemplateSpec `json:"overlay"`
}

type NodeTypeConfig struct {
	Description       string                 `json:"description"`
	Architecture      string                 `json:"architecture" required:"true" validate:"self in config.runtime.architectures"`
	ComponentTemplate corev1.PodTemplateSpec `json:"componentTemplate"`
	JobTemplate       corev1.PodTemplateSpec `json:"jobTemplate"`
}

type ArchitectureSpec struct {
	BuilderTemplate   corev1.PodTemplateSpec `json:"builderTemplate"`
	ComponentTemplate corev1.PodTemplateSpec `json:"componentTemplate"`
	JobTemplate       corev1.PodTemplateSpec `json:"jobTemplate"`
}
