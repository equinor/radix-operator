package v1_test

import (
	"testing"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/resource"
)

func Test_ResourceRequirements_GetCoreResourceRequirements(t *testing.T) {
	tests := map[string]struct {
		input     *v1.ResourceRequirements
		expected  corev1.ResourceRequirements
		expectErr string
	}{
		"nil receiver": {
			input:    nil,
			expected: corev1.ResourceRequirements{},
		},
		"empty requirements": {
			input:    &v1.ResourceRequirements{},
			expected: corev1.ResourceRequirements{},
		},
		"empty maps": {
			input: &v1.ResourceRequirements{
				Limits:   v1.ResourceList{},
				Requests: v1.ResourceList{},
			},
			expected: corev1.ResourceRequirements{},
		},
		"valid limits and requests": {
			input: &v1.ResourceRequirements{
				Limits: v1.ResourceList{
					"cpu":    "500m",
					"memory": "128Mi",
				},
				Requests: v1.ResourceList{
					"cpu":    "250m",
					"memory": "64Mi",
				},
			},
			expected: corev1.ResourceRequirements{
				Limits: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("500m"),
					corev1.ResourceMemory: resource.MustParse("128Mi"),
				},
				Requests: corev1.ResourceList{
					corev1.ResourceCPU:    resource.MustParse("250m"),
					corev1.ResourceMemory: resource.MustParse("64Mi"),
				},
			},
		},
		"skips empty quantity values": {
			input: &v1.ResourceRequirements{
				Limits: v1.ResourceList{
					"cpu":    "",
					"memory": "128Mi",
				},
				Requests: v1.ResourceList{
					"cpu": "",
				},
			},
			expected: corev1.ResourceRequirements{
				Limits: corev1.ResourceList{
					corev1.ResourceMemory: resource.MustParse("128Mi"),
				},
			},
		},
		"invalid limit quantity": {
			input: &v1.ResourceRequirements{
				Limits: v1.ResourceList{
					"cpu": "invalid",
				},
			},
			expectErr: "invalid resource limits",
		},
		"invalid request quantity": {
			input: &v1.ResourceRequirements{
				Requests: v1.ResourceList{
					"memory": "not-a-quantity",
				},
			},
			expectErr: "invalid resource requests",
		},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			actual, err := tc.input.ToCoreV1()
			if tc.expectErr != "" {
				require.Error(t, err)
				assert.Contains(t, err.Error(), tc.expectErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tc.expected, actual)
		})
	}
}
