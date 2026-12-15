package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/utils/ptr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// The RadixEnvironment webhook validates against an informer cache, so a RadixRegistration created just before can briefly be missing
const radixEnvironmentWebhookRRNotSyncedMessage = "application does not exist"

func newRadixEnvironment(appName, envName string) *v1.RadixEnvironment {
	return &v1.RadixEnvironment{
		Name:   utils.GetEnvironmentNamespace(appName, envName),
		Labels: map[string]string{kube.RadixAppLabel: appName},
		Spec: v1.RadixEnvironmentSpec{
			AppName: appName,
			EnvName: envName,
		},
	}
}

func createRadixEnvironmentWhenWebhookCacheIsSynced(t *testing.T, c client.Client, re *v1.RadixEnvironment, opts ...client.CreateOption) error {
	t.Helper()
	return createWhenWebhookCacheIsSynced(t, radixEnvironmentWebhookRRNotSyncedMessage, func(ctx context.Context) error {
		return c.Create(ctx, re.DeepCopy(), opts...)
	})
}

// TestRadixEnvironmentEnvNameValidation tests the CEL validation rule on RadixEnvironmentSpec.EnvName
func TestRadixEnvironmentEnvNameValidation(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const appName = "test-envname-validation"
	createRadixRegistrationAndNamespaceForTest(t, c, appName)

	testCases := []struct {
		name        string
		envName     string
		shouldError bool
	}{
		{
			name:        "valid - normal env name",
			envName:     "dev",
			shouldError: false,
		},
		{
			name:        "valid - prod env name",
			envName:     "prod",
			shouldError: false,
		},
		{
			name:        "valid - env name with hyphen",
			envName:     "my-env",
			shouldError: false,
		},
		{
			name:        "invalid - empty env name",
			envName:     "",
			shouldError: true,
		},
		{
			name:        "invalid - env name is 'app'",
			envName:     "app",
			shouldError: true,
		},
		{
			name:        "invalid - leading dash",
			envName:     "-my-env",
			shouldError: true,
		},
		{
			name:        "invalid - trailing dash",
			envName:     "my-env-",
			shouldError: true,
		},
		{
			name:        "invalid - uppercase",
			envName:     "MyEnv",
			shouldError: true,
		},
		{
			name:        "invalid - longer than 63 characters",
			envName:     strings.Repeat("a", 64),
			shouldError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			re := newRadixEnvironment(appName, tc.envName)

			err := createRadixEnvironmentWhenWebhookCacheIsSynced(t, c, re, client.DryRunAll)

			if tc.shouldError {
				assert.Error(t, err, "Expected validation error for envName: %q", tc.envName)
				if err != nil {
					t.Logf("Got expected error: %v", err)
				}
			} else {
				assert.NoError(t, err, "Should accept valid envName: %q", tc.envName)
			}
		})
	}
}

// TestRadixEnvironmentWebhookValidation tests the RadixEnvironment admission webhook CREATE rules
func TestRadixEnvironmentWebhookValidation(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	// "test-re-squat" with environment "victim-prod" and "test-re-squat-victim" with environment "prod" both map to namespace "test-re-squat-victim-prod"
	const appName = "test-re-squat"
	const longerAppName = "test-re-squat-victim"
	createRadixRegistrationAndNamespaceForTest(t, c, appName)
	createRadixRegistrationAndNamespaceForTest(t, c, longerAppName)

	foreignNamespace := &corev1.Namespace{Name: utils.GetEnvironmentNamespace(appName, "foreign"), Labels: map[string]string{kube.RadixAppLabel: "another-app"}}
	require.NoError(t, c.Create(t.Context(), foreignNamespace))
	t.Cleanup(func() { _ = c.Delete(context.Background(), foreignNamespace) })

	testCases := []struct {
		name          string
		re            *v1.RadixEnvironment
		expectedError string
	}{
		{
			name: "valid environment is accepted",
			re:   newRadixEnvironment(appName, "dev"),
		},
		{
			name: "longer application name owns the shared namespace prefix",
			re:   newRadixEnvironment(longerAppName, "prod"),
		},
		{
			name: "name not equal to appName-envName is rejected",
			re: func() *v1.RadixEnvironment {
				re := newRadixEnvironment(appName, "dev")
				re.Name = appName + "-other"
				return re
			}(),
			expectedError: "metadata.name must be",
		},
		{
			name: "missing radix-app label is rejected",
			re: func() *v1.RadixEnvironment {
				re := newRadixEnvironment(appName, "dev")
				re.Labels = nil
				return re
			}(),
			expectedError: "label radix-app must equal",
		},
		{
			name:          "unregistered application is rejected",
			re:            newRadixEnvironment("test-re-unregistered", "dev"),
			expectedError: radixEnvironmentWebhookRRNotSyncedMessage,
		},
		{
			name:          "namespace owned by another application is rejected",
			re:            newRadixEnvironment(appName, "foreign"),
			expectedError: "environment name is not available",
		},
		{
			name:          "namespace under prefix of another registered application is rejected",
			re:            newRadixEnvironment(appName, "victim-prod"),
			expectedError: "reserved for another application",
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			err := createRadixEnvironmentWhenWebhookCacheIsSynced(t, c, tc.re, client.DryRunAll)

			if tc.expectedError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tc.expectedError)
			}
		})
	}
}

// TestRadixEnvironmentImmutableFields tests that appName and envName cannot be changed on an existing RadixEnvironment
func TestRadixEnvironmentImmutableFields(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const appName = "test-re-immutable"
	createRadixRegistrationAndNamespaceForTest(t, c, appName)

	re := newRadixEnvironment(appName, "dev")
	require.NoError(t, createRadixEnvironmentWhenWebhookCacheIsSynced(t, c, re))
	t.Cleanup(func() { _ = c.Delete(context.Background(), re) })

	testCases := []struct {
		name        string
		update      func(re *v1.RadixEnvironment)
		shouldError bool
	}{
		{
			name:   "egress can be changed",
			update: func(re *v1.RadixEnvironment) { re.Spec.Egress.AllowRadix = ptr.To(true) },
		},
		{
			name:        "appName cannot be changed",
			update:      func(re *v1.RadixEnvironment) { re.Spec.AppName = "other-app" },
			shouldError: true,
		},
		{
			name:        "envName cannot be changed",
			update:      func(re *v1.RadixEnvironment) { re.Spec.EnvName = "prod" },
			shouldError: true,
		},
	}

	for _, tc := range testCases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			current := &v1.RadixEnvironment{}
			require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(re), current))
			tc.update(current)

			err := c.Update(t.Context(), current, client.DryRunAll)

			if tc.shouldError {
				assert.ErrorContains(t, err, "immutable")
			} else {
				assert.NoError(t, err)
			}
		})
	}
}
