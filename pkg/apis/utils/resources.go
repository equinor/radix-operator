package utils

import (
	"errors"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/config"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func GetResourceRequirements(cfg config.Config, deployComponent v1.RadixCommonDeployComponent) (corev1.ResourceRequirements, error) {
	return BuildResourceRequirement(cfg, deployComponent.GetResources())
}

func BuildResourceRequirement(cfg config.Config, source *v1.ResourceRequirements) (corev1.ResourceRequirements, error) {
	var errs []error
	defaultMemoryLimit := cfg.Operator.EnvNsLimitRange.DefaultMemory
	limits, err := mapResourceList(source.Limits)
	if err != nil {
		errs = append(errs, err)
	}
	requests, err := mapResourceList(source.Requests)
	if err != nil {
		errs = append(errs, err)
	}

	// LimitRanger will set a default Memory Limit of not specified
	// If the default is lower than requested, the Pod *will* break
	_, hasMemLimit := limits[corev1.ResourceMemory]
	memReq, hasMemRequest := requests[corev1.ResourceMemory]
	if hasMemRequest && !hasMemLimit && defaultMemoryLimit != nil {
		// if requested is higher than default limit, set limit
		if memReq.Cmp(*defaultMemoryLimit) == 1 {
			limits[corev1.ResourceMemory] = memReq.DeepCopy()
		}
	}

	if len(limits) <= 0 && len(requests) <= 0 {
		return corev1.ResourceRequirements{}, errors.Join(errs...)
	}

	req := corev1.ResourceRequirements{
		Limits:   limits,
		Requests: requests,
	}

	return req, errors.Join(errs...)
}

func mapResourceList(list v1.ResourceList) (corev1.ResourceList, error) {
	res := corev1.ResourceList{}
	var errs []error

	for name, quantity := range list {
		if quantity != "" {
			val, err := resource.ParseQuantity(quantity)
			if err != nil {
				errs = append(errs, fmt.Errorf("failed to parse %s value %v: %w", name, quantity, err))
				continue
			}
			res[corev1.ResourceName(name)] = val
		}
	}

	return res, errors.Join(errs...)
}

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
