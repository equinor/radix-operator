package utils

import (
	"context"
	"slices"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/runtime"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// Deprecated: Remove after migration to the new config
// GetAffinityForDeployComponent  Gets component pod specific affinity
func GetAffinityForDeployComponent(ctx context.Context, component radixv1.RadixCommonDeployComponent, appName string, componentName string) *corev1.Affinity {
	nodeAffinity := getNodeAffinityForDeployComponent(ctx, component)
	return &corev1.Affinity{
		PodAntiAffinity: getPodAntiAffinity(appName, componentName),
		NodeAffinity:    nodeAffinity,
	}

}

// Deprecated: Remove after migration to the new config
// GetAffinityForPipelineJob Gets pipeline job pod specific affinity
func GetAffinityForPipelineJob(nodeArch string) *corev1.Affinity {
	return &corev1.Affinity{
		NodeAffinity: getNodeAffinityForPipelineJob(nodeArch),
	}
}

func getNodeAffinityForDeployComponent(_ context.Context, component radixv1.RadixCommonDeployComponent) *corev1.NodeAffinity {
	var nodeSelectorRequirements []corev1.NodeSelectorRequirement

	if requirements := getNodeTypeAffinityNodeSelectorRequirement(component.GetRuntime().GetNodeType()); len(requirements) > 0 {
		nodeSelectorRequirements = append(nodeSelectorRequirements, requirements...)
	}

	nodeSelectorRequirements = append(nodeSelectorRequirements, getRuntimeAffinityNodeSelectorRequirement(component)...)

	return &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{
				{MatchExpressions: nodeSelectorRequirements},
			},
		},
	}
}

func getRuntimeAffinityNodeSelectorRequirement(component radixv1.RadixCommonDeployComponent) []corev1.NodeSelectorRequirement {
	nodeArch := runtime.GetArchitectureFromRuntimeOrDefault(component.GetRuntime())
	return getNodeSelectorRequirementsForRuntimeEnvironment(nodeArch)
}

func getNodeAffinityForPipelineJob(nodeArch string) *corev1.NodeAffinity {
	return &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{
				{
					MatchExpressions: slices.Concat(getNodeSelectorRequirementsForJobNodePool(), getNodeSelectorRequirementsForRuntimeEnvironment(nodeArch)),
				},
			},
		},
	}
}

func getPodAntiAffinity(appName string, componentName string) *corev1.PodAntiAffinity {
	return &corev1.PodAntiAffinity{
		PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{
			{
				Weight:          1,
				PodAffinityTerm: getPodAffinityTerm(appName, componentName),
			},
		},
	}
}

func getPodAffinityTerm(appName string, componentName string) corev1.PodAffinityTerm {
	matchExpressions := []metav1.LabelSelectorRequirement{
		{
			Key:      kube.RadixAppLabel,
			Operator: metav1.LabelSelectorOpIn,
			Values:   []string{appName},
		},
	}
	if len(componentName) > 0 {
		matchExpressions = append(matchExpressions, metav1.LabelSelectorRequirement{
			Key:      kube.RadixComponentLabel,
			Operator: metav1.LabelSelectorOpIn,
			Values:   []string{componentName},
		})
	}
	return corev1.PodAffinityTerm{
		LabelSelector: &metav1.LabelSelector{
			MatchExpressions: matchExpressions,
		},
		TopologyKey: corev1.LabelHostname,
	}
}

func getNodeSelectorRequirementsForRuntimeEnvironment(nodeArch string) []corev1.NodeSelectorRequirement {
	return []corev1.NodeSelectorRequirement{
		{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
		{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{nodeArch}},
	}
}

func getNodeSelectorRequirementsForJobNodePool() []corev1.NodeSelectorRequirement {
	return []corev1.NodeSelectorRequirement{
		{Key: kube.RadixJobNodeLabel, Operator: corev1.NodeSelectorOpExists},
	}
}

func getNodeTypeAffinityNodeSelectorRequirement(nodeType *string) []corev1.NodeSelectorRequirement {
	if nodeType == nil || len(*nodeType) == 0 {
		return nil
	}
	return []corev1.NodeSelectorRequirement{{Key: runtime.NodeTypeAffinityKey, Operator: corev1.NodeSelectorOpIn, Values: []string{*nodeType}}}
}
