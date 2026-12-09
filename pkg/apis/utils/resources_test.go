package utils_test

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

var testCfg = config.Config{
	Operator: config.OperatorConfig{
		EnvNsLimitRange: config.LimitRangeConfig{
			DefaultMemory:        new(resource.MustParse("500M")),
			DefaultRequestCPU:    new(resource.MustParse("100m")),
			DefaultRequestMemory: new(resource.MustParse("32Mi")),
		},
	},
}

func TestGetResourceRequirements_BothProvided_BothReturned(t *testing.T) {
	request := map[string]string{
		"cpu":    "0.1",
		"memory": "32Mi",
	}

	limit := map[string]string{
		"cpu":    "0.5",
		"memory": "64Mi",
	}

	component := utils.NewDeployComponentBuilder().
		WithResource(request, limit).
		BuildComponent()
	requirements, err := utils.GetResourceRequirements(testCfg, &component)
	require.NoError(t, err)

	assert.Equal(t, 0, requirements.Requests.Cpu().Cmp(resource.MustParse("0.1")), "CPU request should be included")
	assert.Equal(t, 0, requirements.Requests.Memory().Cmp(resource.MustParse("32Mi")), "Memory request should be included")

	assert.Equal(t, 0, requirements.Limits.Cpu().Cmp(resource.MustParse("0.5")), "CPU limit should be included")
	assert.Equal(t, 0, requirements.Limits.Memory().Cmp(resource.MustParse("64Mi")), "Memory limit should be included")
}

func TestGetResourceRequirements_ProvideRequests_OnlyRequestsReturned(t *testing.T) {
	request := map[string]string{
		"cpu":    "0.2",
		"memory": "128Mi",
	}

	component := utils.NewDeployComponentBuilder().
		WithResourceRequestsOnly(request).
		BuildComponent()
	requirements, err := utils.GetResourceRequirements(testCfg, &component)
	require.NoError(t, err)

	assert.Equal(t, 0, requirements.Requests.Cpu().Cmp(resource.MustParse("0.2")), "CPU request should be included")
	assert.Equal(t, 0, requirements.Requests.Memory().Cmp(resource.MustParse("128Mi")), "Memory request should be included")

	assert.Equal(t, 0, requirements.Limits.Cpu().Cmp(resource.MustParse("0")), "Missing CPU limit should be 0")
	assert.Equal(t, 0, requirements.Limits.Memory().Cmp(resource.MustParse("0")), "Missing memory limit should be 0")
}

func TestGetResourceRequirements_ProvideRequestsCpu_OnlyRequestsCpuReturned(t *testing.T) {
	request := map[string]string{
		"cpu": "0.3",
	}

	component := utils.NewDeployComponentBuilder().
		WithResourceRequestsOnly(request).
		BuildComponent()
	requirements, err := utils.GetResourceRequirements(testCfg, &component)
	require.NoError(t, err)

	assert.Equal(t, "300m", requirements.Requests.Cpu().String(), "CPU request should be included")
	assert.Equal(t, "0", requirements.Requests.Memory().String(), "Missing memory request should be 0")

	assert.Equal(t, "0", requirements.Limits.Cpu().String(), "Missing CPU limit should be 0")
	assert.Equal(t, "0", requirements.Limits.Memory().String(), "Missing memory limit should be 0")
}

func TestGetResourceRequirements_BothProvided_OverDefaultLimits(t *testing.T) {
	request := map[string]string{
		"cpu":    "5",
		"memory": "5Gi",
	}

	component := utils.NewDeployComponentBuilder().
		WithResourceRequestsOnly(request).
		BuildComponent()
	requirements, err := utils.GetResourceRequirements(testCfg, &component)
	require.NoError(t, err)

	assert.Equal(t, 0, requirements.Requests.Cpu().Cmp(resource.MustParse("5")), "CPU request should be included")
	assert.Equal(t, 0, requirements.Requests.Memory().Cmp(resource.MustParse("5Gi")), "Memory request should be included")
	assert.True(t, requirements.Limits.Cpu().IsZero())
	assert.Equal(t, 0, requirements.Limits.Memory().Cmp(resource.MustParse("5Gi")), "Memory limit should be same as request")
}

func TestGetResourceRequirements_ProvideRequestsCpu_OverDefaultLimits(t *testing.T) {
	request := map[string]string{
		"cpu": "6",
	}

	component := utils.NewDeployComponentBuilder().
		WithResourceRequestsOnly(request).
		BuildComponent()
	requirements, err := utils.GetResourceRequirements(testCfg, &component)
	require.NoError(t, err)

	assert.Equal(t, "6", requirements.Requests.Cpu().String(), "CPU request should be included")
	assert.Equal(t, "0", requirements.Requests.Memory().String(), "Missing memory request should be 0")

	assert.True(t, requirements.Limits.Cpu().IsZero(), "Missing CPU limit should be Zero")
	assert.Equal(t, "0", requirements.Limits.Memory().String(), "Missing memory limit should be 0")
}

func TestSanitizePodResources(t *testing.T) {
	qty := func(s string) resource.Quantity {
		return resource.MustParse(s)
	}

	tests := []struct {
		name    string
		podSpec *corev1.PodSpec
		want    *corev1.PodSpec
	}{
		{
			name:    "nil pod spec",
			podSpec: nil,
			want:    nil,
		},
		{
			name: "lifts limits below requests across all resource types",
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
		{
			name: "keeps limits equal to or above requests unchanged",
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
		{
			name: "does not set limit when limit is not already configured",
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
		{
			name: "keeps limits without matching requests unchanged",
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
		{
			name: "sanitizes all containers, init containers, ephemeral containers, and pod-level resources",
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

	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			utils.SanitizePodResources(tt.podSpec)
			assert.Equal(t, tt.want, tt.podSpec)
		})
	}
}
