package radixenvironment_test

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/webhook/validation/radixenvironment"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func registration(name string) *radixv1.RadixRegistration {
	rr := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
	rr.Name = name
	return rr
}

func namespace(name, appLabel string) *corev1.Namespace {
	ns := &corev1.Namespace{Name: name}
	if appLabel != "" {
		ns.Labels = map[string]string{kube.RadixAppLabel: appLabel}
	}
	return ns
}

func Test_valid_re_returns_no_error(t *testing.T) {
	c := test.CreateClient("testdata/radixregistration.yaml")
	re := test.Load[*radixv1.RadixEnvironment]("testdata/radixenvironment.yaml")

	warnings, err := radixenvironment.CreateOnlineValidator(c).Validate(t.Context(), re)

	assert.Empty(t, warnings)
	assert.NoError(t, err)
}

func TestValidateCreate(t *testing.T) {
	testScenarios := []struct {
		name          string
		objects       []client.Object
		updateRE      func(re *radixv1.RadixEnvironment)
		expectedError error
	}{
		{
			name:          "name not equal to appName-envName fails",
			objects:       []client.Object{registration("testapp")},
			updateRE:      func(re *radixv1.RadixEnvironment) { re.Name = "testapp-prod" },
			expectedError: radixenvironment.ErrNameMismatch,
		},
		{
			name:          "missing radix-app label fails",
			objects:       []client.Object{registration("testapp")},
			updateRE:      func(re *radixv1.RadixEnvironment) { re.Labels = nil },
			expectedError: radixenvironment.ErrAppLabelMismatch,
		},
		{
			name:          "radix-app label for another app fails",
			objects:       []client.Object{registration("testapp")},
			updateRE:      func(re *radixv1.RadixEnvironment) { re.Labels[kube.RadixAppLabel] = "otherapp" },
			expectedError: radixenvironment.ErrAppLabelMismatch,
		},
		{
			name:          "application not registered fails",
			objects:       nil,
			updateRE:      func(re *radixv1.RadixEnvironment) {},
			expectedError: radixenvironment.ErrApplicationNotFound,
		},
		{
			name:     "namespace owned by same app is allowed",
			objects:  []client.Object{registration("testapp"), namespace("testapp-dev", "testapp")},
			updateRE: func(re *radixv1.RadixEnvironment) {},
		},
		{
			name:          "namespace owned by another app fails",
			objects:       []client.Object{registration("testapp"), namespace("testapp-dev", "otherapp")},
			updateRE:      func(re *radixv1.RadixEnvironment) {},
			expectedError: radixenvironment.ErrEnvironmentNameIsNotAvailable,
		},
		{
			name:          "namespace without radix-app label fails",
			objects:       []client.Object{registration("testapp"), namespace("testapp-dev", "")},
			updateRE:      func(re *radixv1.RadixEnvironment) {},
			expectedError: radixenvironment.ErrEnvironmentNameIsNotAvailable,
		},
	}

	for _, testcase := range testScenarios {
		t.Run(testcase.name, func(t *testing.T) {
			objects := append([]client.Object{}, testcase.objects...)
			c := test.CreateClient(toAny(objects)...)
			re := test.Load[*radixv1.RadixEnvironment]("testdata/radixenvironment.yaml")
			testcase.updateRE(re)

			warnings, err := radixenvironment.CreateOnlineValidator(c).Validate(t.Context(), re)

			assert.Empty(t, warnings)
			if testcase.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, testcase.expectedError)
			}
		})
	}
}

// Application "a" with environment "b-prod" and application "a-b" with environment "prod" both map to namespace "a-b-prod".
// The longest registered application name that prefixes the namespace owns it.
func TestValidateCreate_NameReservedByOtherApplication(t *testing.T) {
	testScenarios := []struct {
		name          string
		registrations []string
		appName       string
		envName       string
		expectedError error
	}{
		{
			name:          "shorter app squatting on longer registered app fails",
			registrations: []string{"a", "a-b"},
			appName:       "a",
			envName:       "b-prod",
			expectedError: radixenvironment.ErrEnvironmentNameReserved,
		},
		{
			name:          "shorter app squatting on app namespace of longer registered app fails",
			registrations: []string{"a", "a-b"},
			appName:       "a",
			envName:       "b-app",
			expectedError: radixenvironment.ErrEnvironmentNameReserved,
		},
		{
			name:          "longer app is allowed even if shorter app is registered",
			registrations: []string{"a", "a-b"},
			appName:       "a-b",
			envName:       "prod",
		},
		{
			name:          "shorter app is allowed when longer app is not registered",
			registrations: []string{"a", "a-c"},
			appName:       "a",
			envName:       "b-prod",
		},
		{
			name:          "environment name equal to another app name without further segments is allowed",
			registrations: []string{"a", "a-b"},
			appName:       "a",
			envName:       "b",
		},
		{
			name:          "longer app name sharing a prefix without dash boundary is allowed",
			registrations: []string{"a", "a-bc"},
			appName:       "a",
			envName:       "b-prod",
		},
	}

	for _, testcase := range testScenarios {
		t.Run(testcase.name, func(t *testing.T) {
			var objects []any
			for _, name := range testcase.registrations {
				objects = append(objects, registration(name))
			}
			c := test.CreateClient(objects...)
			re := &radixv1.RadixEnvironment{
				Name:   testcase.appName + "-" + testcase.envName,
				Labels: map[string]string{kube.RadixAppLabel: testcase.appName},
				Spec:   radixv1.RadixEnvironmentSpec{AppName: testcase.appName, EnvName: testcase.envName},
			}

			_, err := radixenvironment.CreateOnlineValidator(c).Validate(t.Context(), re)

			if testcase.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, testcase.expectedError)
			}
		})
	}
}

func TestValidateUpdate(t *testing.T) {
	testScenarios := []struct {
		name           string
		updateRE       func(re *radixv1.RadixEnvironment)
		expectedErrors []error
	}{
		{
			name:     "unchanged spec is allowed",
			updateRE: func(re *radixv1.RadixEnvironment) {},
		},
		{
			name: "changing egress is allowed",
			updateRE: func(re *radixv1.RadixEnvironment) {
				re.Spec.Egress.Rules = []radixv1.EgressRule{{Destinations: []radixv1.EgressDestination{"10.0.0.0/8"}, Ports: []radixv1.EgressPort{{Port: 443, Protocol: "TCP"}}}}
			},
		},
		{
			name:           "changing appName fails",
			updateRE:       func(re *radixv1.RadixEnvironment) { re.Spec.AppName = "otherapp" },
			expectedErrors: []error{radixenvironment.ErrAppNameImmutable},
		},
		{
			name:           "changing envName fails",
			updateRE:       func(re *radixv1.RadixEnvironment) { re.Spec.EnvName = "prod" },
			expectedErrors: []error{radixenvironment.ErrEnvNameImmutable},
		},
		{
			name: "changing both fails with both errors",
			updateRE: func(re *radixv1.RadixEnvironment) {
				re.Spec.AppName = "otherapp"
				re.Spec.EnvName = "prod"
			},
			expectedErrors: []error{radixenvironment.ErrAppNameImmutable, radixenvironment.ErrEnvNameImmutable},
		},
	}

	for _, testcase := range testScenarios {
		t.Run(testcase.name, func(t *testing.T) {
			// No RadixRegistration or namespace is created: update validation must not depend on cluster state
			c := test.CreateClient()
			oldRE := test.Load[*radixv1.RadixEnvironment]("testdata/radixenvironment.yaml")
			newRE := oldRE.DeepCopy()
			testcase.updateRE(newRE)

			warnings, err := radixenvironment.CreateOnlineValidator(c).ValidateUpdate(t.Context(), oldRE, newRE)

			assert.Empty(t, warnings)
			if len(testcase.expectedErrors) == 0 {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			for _, expected := range testcase.expectedErrors {
				assert.ErrorIs(t, err, expected)
			}
		})
	}
}

func toAny(objects []client.Object) []any {
	result := make([]any, 0, len(objects))
	for _, o := range objects {
		result = append(result, o)
	}
	return result
}
