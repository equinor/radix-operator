package utils

import (
	"slices"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	corev1 "k8s.io/api/core/v1"
)

// Deprecated: Remove after migration to the new config
// GetAffinityForPipelineJob Gets pipeline job pod specific affinity
func GetAffinityForPipelineJob(nodeArch string) *corev1.Affinity {
	return &corev1.Affinity{
		NodeAffinity: getNodeAffinityForPipelineJob(nodeArch),
	}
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
