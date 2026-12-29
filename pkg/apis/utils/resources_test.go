package utils_test

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func TestSanitizePodResources(t *testing.T) {
	qty := func(s string) resource.Quantity {
		return resource.MustParse(s)
	}

	tests := map[string]struct {
		podSpec *corev1.PodSpec
		want    *corev1.PodSpec
	}{
		"nil pod spec": {
			podSpec: nil,
			want:    nil,
		},
		"lifts limits below requests across all resource types": {
			podSpec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:              qty("500m"),
								corev1.ResourceMemory:           qty("512Mi"),
								corev1.ResourceEphemeralStorage: qty("2Gi"),
								"nvidia.com/gpu":                qty("2"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:              qty("200m"),
								corev1.ResourceMemory:           qty("256Mi"),
								corev1.ResourceEphemeralStorage: qty("1Gi"),
								"nvidia.com/gpu":                qty("1"),
							},
						},
					},
				},
			},
			want: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:              qty("500m"),
								corev1.ResourceMemory:           qty("512Mi"),
								corev1.ResourceEphemeralStorage: qty("2Gi"),
								"nvidia.com/gpu":                qty("2"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:              qty("500m"),
								corev1.ResourceMemory:           qty("512Mi"),
								corev1.ResourceEphemeralStorage: qty("2Gi"),
								"nvidia.com/gpu":                qty("2"),
							},
						},
					},
				},
			},
		},
		"keeps limits equal to or above requests unchanged": {
			podSpec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("512Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("1Gi"),
							},
						},
					},
				},
			},
			want: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("512Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("1Gi"),
							},
						},
					},
				},
			},
		},
		"does not set limit when limit is not already configured": {
			podSpec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("512Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceMemory: qty("256Mi"),
							},
						},
					},
					{
						Name: "no-limits",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU: qty("500m"),
							},
						},
					},
				},
			},
			want: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU:    qty("500m"),
								corev1.ResourceMemory: qty("512Mi"),
							},
							Limits: corev1.ResourceList{
								corev1.ResourceMemory: qty("512Mi"),
							},
						},
					},
					{
						Name: "no-limits",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{
								corev1.ResourceCPU: qty("500m"),
							},
						},
					},
				},
			},
		},
		"keeps limits without matching requests unchanged": {
			podSpec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Limits: corev1.ResourceList{
								corev1.ResourceMemory: qty("256Mi"),
							},
						},
					},
				},
			},
			want: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "app",
						Resources: corev1.ResourceRequirements{
							Limits: corev1.ResourceList{
								corev1.ResourceMemory: qty("256Mi"),
							},
						},
					},
				},
			},
		},
		"sanitizes all containers, init containers, ephemeral containers, and pod-level resources": {
			podSpec: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "main",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: qty("1Gi")},
							Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("512Mi")},
						},
					},
					{
						Name: "sidecar",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: qty("300m")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: qty("100m")},
						},
					},
				},
				InitContainers: []corev1.Container{
					{
						Name: "init",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: qty("256Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("128Mi")},
						},
					},
				},
				EphemeralContainers: []corev1.EphemeralContainer{
					{
						Name: "debug",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: qty("200m")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: qty("50m")},
						},
					},
				},
				Resources: &corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceMemory: qty("2Gi")},
					Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("1Gi")},
				},
			},
			want: &corev1.PodSpec{
				Containers: []corev1.Container{
					{
						Name: "main",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: qty("1Gi")},
							Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("1Gi")},
						},
					},
					{
						Name: "sidecar",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: qty("300m")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: qty("300m")},
						},
					},
				},
				InitContainers: []corev1.Container{
					{
						Name: "init",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceMemory: qty("256Mi")},
							Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("256Mi")},
						},
					},
				},
				EphemeralContainers: []corev1.EphemeralContainer{
					{
						Name: "debug",
						Resources: corev1.ResourceRequirements{
							Requests: corev1.ResourceList{corev1.ResourceCPU: qty("200m")},
							Limits:   corev1.ResourceList{corev1.ResourceCPU: qty("200m")},
						},
					},
				},
				Resources: &corev1.ResourceRequirements{
					Requests: corev1.ResourceList{corev1.ResourceMemory: qty("2Gi")},
					Limits:   corev1.ResourceList{corev1.ResourceMemory: qty("2Gi")},
				},
			},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			utils.SanitizePodResources(tt.podSpec)
			assert.Equal(t, tt.want, tt.podSpec)
		})
	}
}
