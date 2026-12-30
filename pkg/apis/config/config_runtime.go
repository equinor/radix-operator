package config

import (
	"fmt"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	"github.com/tektoncd/pipeline/pkg/apis/pipeline/pod"
	corev1 "k8s.io/api/core/v1"
)

const (
	// WorkloadContainerName is the placeholder container name in job and component templates
	// that gets renamed to the target component/job name when resolving a template.
	WorkloadContainerName = "workload"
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

	// TektonPodTemplate configures the pods of sub-pipeline PipelineRuns.
	TektonPodTemplate RuntimeBaseOverlayTektonPodConfig `json:"tektonPodTemplate"`
}

type RuntimeBaseOverlayPodConfig struct {
	Base    corev1.PodTemplateSpec `json:"base" required:"true"`
	Overlay corev1.PodTemplateSpec `json:"overlay"`
}

type RuntimeBaseOverlayTektonPodConfig struct {
	Base    pod.Template `json:"base" required:"true"`
	Overlay pod.Template `json:"overlay"`
}

type NodeTypeConfig struct {
	Description      string                 `json:"description"`
	Architecture     string                 `json:"architecture" required:"true" validate:"self in config.runtime.architectures"`
	WorkloadTemplate corev1.PodTemplateSpec `json:"workloadTemplate"`
}

type ArchitectureSpec struct {
	BuilderTemplate   corev1.PodTemplateSpec `json:"builderTemplate"`
	ComponentTemplate corev1.PodTemplateSpec `json:"componentTemplate"`
	JobTemplate       corev1.PodTemplateSpec `json:"jobTemplate"`
}

func (r RuntimeConfig) ResolveArchitecture(runtime *radixv1.Runtime) string {
	selectedArch := r.DefaultArchitecture

	if runtime != nil {
		if runtime.NodeType != nil && *runtime.NodeType != "" {
			selectedArch = r.NodeTypes[*runtime.NodeType].Architecture

		} else if runtime.Architecture != "" {
			selectedArch = runtime.Architecture
		}
	}

	return selectedArch
}

func (r RuntimeConfig) ResolvePipelineBuilderTemplate(runtime *radixv1.Runtime) (corev1.PodTemplateSpec, error) {
	targetTemplate, err := r.resolveTargetPipelineBuilderTemplate(runtime)
	if err != nil {
		return corev1.PodTemplateSpec{}, err
	}

	merged, err := kubemerge.MergePodTemplate(r.PipelineBuilderTemplate.Base, r.PipelineBuilderTemplate.Overlay, targetTemplate)
	if err != nil {
		return corev1.PodTemplateSpec{}, fmt.Errorf("failed to merge pipeline builder pod template: %w", err)
	}

	return merged, nil
}

func (r RuntimeConfig) resolveTargetPipelineBuilderTemplate(runtime *radixv1.Runtime) (corev1.PodTemplateSpec, error) {
	selectedArch := r.DefaultArchitecture
	if runtime != nil {
		if runtime.NodeType != nil && *runtime.NodeType != "" {
			nodeType, ok := r.NodeTypes[*runtime.NodeType]
			if !ok {
				return corev1.PodTemplateSpec{}, fmt.Errorf("node type %s not found in runtime node types", *runtime.NodeType)
			}
			if nodeType.Architecture == "" {
				return corev1.PodTemplateSpec{}, fmt.Errorf("node type %s does not have an architecture specified", *runtime.NodeType)
			}
			selectedArch = nodeType.Architecture
		} else if runtime.Architecture != "" {
			selectedArch = runtime.Architecture
		}
	}

	if selectedArch == "" && len(r.Architectures) > 0 {
		return corev1.PodTemplateSpec{}, fmt.Errorf("no architecture specified and default architecture is not set")
	}

	if selectedArch == "" && len(r.Architectures) == 0 {
		return corev1.PodTemplateSpec{}, nil
	}

	archTemplate, ok := r.Architectures[selectedArch]
	if !ok {
		return corev1.PodTemplateSpec{}, fmt.Errorf("architecture %s not found in runtime architectures", selectedArch)
	}

	return archTemplate.BuilderTemplate, nil
}

// ResolveComponentTemplate resolves the complete PodTemplateSpec for a component by merging
// ComponentTemplate.Base, ComponentTemplate.Overlay, and the target node type or architecture template.
// Any container named WorkloadContainerName ("workload") is renamed to containerName.
func (r RuntimeConfig) ResolveComponentTemplate(runtime *radixv1.Runtime, containerName string) (corev1.PodTemplateSpec, error) {
	targetTemplate, err := r.resolveTargetTemplate(runtime, func(arch ArchitectureSpec) corev1.PodTemplateSpec {
		return arch.ComponentTemplate
	})
	if err != nil {
		return corev1.PodTemplateSpec{}, err
	}

	merged, err := kubemerge.MergePodTemplate(r.ComponentTemplate.Base, r.ComponentTemplate.Overlay, targetTemplate)
	if err != nil {
		return corev1.PodTemplateSpec{}, fmt.Errorf("failed to merge job pod template: %w", err)
	}

	for i := range merged.Spec.Containers {
		if merged.Spec.Containers[i].Name == WorkloadContainerName {
			merged.Spec.Containers[i].Name = containerName
		}
	}

	return merged, nil
}

// ResolveJobTemplate resolves the complete PodTemplateSpec for a job by merging
// JobTemplate.Base, JobTemplate.Overlay, and the target node type or architecture template.
// Any container named WorkloadContainerName ("workload") is renamed to containerName.
func (r RuntimeConfig) ResolveJobTemplate(runtime *radixv1.Runtime, containerName string) (corev1.PodTemplateSpec, error) {
	targetTemplate, err := r.resolveTargetTemplate(runtime, func(arch ArchitectureSpec) corev1.PodTemplateSpec {
		return arch.JobTemplate
	})
	if err != nil {
		return corev1.PodTemplateSpec{}, err
	}

	merged, err := kubemerge.MergePodTemplate(r.JobTemplate.Base, r.JobTemplate.Overlay, targetTemplate)
	if err != nil {
		return corev1.PodTemplateSpec{}, fmt.Errorf("failed to merge job pod template: %w", err)
	}

	for i := range merged.Spec.Containers {
		if merged.Spec.Containers[i].Name == WorkloadContainerName {
			merged.Spec.Containers[i].Name = containerName
		}
	}

	return merged, nil
}

func (r RuntimeConfig) resolveTargetTemplate(runtime *radixv1.Runtime, archFunc func(arch ArchitectureSpec) corev1.PodTemplateSpec) (corev1.PodTemplateSpec, error) {
	selectedArch := r.DefaultArchitecture
	if runtime != nil {
		if runtime.NodeType != nil && *runtime.NodeType != "" {
			nodeType, ok := r.NodeTypes[*runtime.NodeType]
			if !ok {
				return corev1.PodTemplateSpec{}, fmt.Errorf("node type %s not found in runtime node types", *runtime.NodeType)
			}
			return nodeType.WorkloadTemplate, nil
		}

		if runtime.Architecture != "" {
			selectedArch = string(runtime.Architecture)
		}
	}

	if selectedArch == "" && len(r.Architectures) > 0 {
		return corev1.PodTemplateSpec{}, fmt.Errorf("no architecture specified and default architecture is not set")
	}

	if selectedArch == "" && len(r.Architectures) == 0 {
		return corev1.PodTemplateSpec{}, nil
	}

	archTemplate, ok := r.Architectures[selectedArch]
	if !ok {
		return corev1.PodTemplateSpec{}, fmt.Errorf("architecture %s not found in runtime architectures", selectedArch)
	}

	return archFunc(archTemplate), nil
}
