package utils

import (
	corev1 "k8s.io/api/core/v1"
)

// SanitizePodResources ensures that for every container and pod-level resource
// requirement, any configured limit that is lower than its corresponding
// request is raised to match the request.
func SanitizePodResources(podSpec *corev1.PodSpec) {
	if podSpec == nil {
		return
	}
	for i := range podSpec.Containers {
		sanitizeResourceRequirements(&podSpec.Containers[i].Resources)
	}
	for i := range podSpec.InitContainers {
		sanitizeResourceRequirements(&podSpec.InitContainers[i].Resources)
	}
	for i := range podSpec.EphemeralContainers {
		sanitizeResourceRequirements(&podSpec.EphemeralContainers[i].Resources)
	}
	sanitizeResourceRequirements(podSpec.Resources)
}

func sanitizeResourceRequirements(resources *corev1.ResourceRequirements) {
	if resources == nil || len(resources.Limits) == 0 || len(resources.Requests) == 0 {
		return
	}
	for name, request := range resources.Requests {
		limit, hasLimit := resources.Limits[name]
		if hasLimit && limit.Cmp(request) < 0 {
			resources.Limits[name] = request.DeepCopy()
		}
	}
}
