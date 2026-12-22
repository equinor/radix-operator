package utils

import (
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/runtime"
	corev1 "k8s.io/api/core/v1"
)

// Deprecated: Remove after migration to the new config
// GetDeploymentPodSpecTolerations returns tolerations required to schedule the component pod on specific nodes
func GetDeploymentPodSpecTolerations(deployComponent v1.RadixCommonDeployComponent) []corev1.Toleration {
	if tolerations, done := getNodeTypeTolerations(deployComponent.GetRuntime().GetNodeType()); done {
		return tolerations
	}
	return nil
}

func getNodeTypeTolerations(nodeType *string) ([]corev1.Toleration, bool) {
	if nodeType == nil {
		return nil, false
	}
	if len(*nodeType) > 0 {
		return []corev1.Toleration{{
			Key:      runtime.NodeTypeTolerationKey,
			Operator: corev1.TolerationOpEqual,
			Value:    *nodeType,
			Effect:   corev1.TaintEffectNoSchedule,
		}}, true
	}
	return nil, true
}
