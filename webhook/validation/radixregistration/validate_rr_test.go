package radixregistration_test

import (
	"strings"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/webhook/validation/radixregistration"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// Test unique appId validation

var cfg = config.Config{
	Webhook: config.WebhookConfig{
		RequireGroups:            true,
		RequireConfigurationItem: true,
	},
}

func Test_valid_rr_returns_true(t *testing.T) {
	client := test.CreateClient()
	validRR := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")

	validator := radixregistration.CreateOnlineValidator(client, cfg)
	warnings, err := validator.Validate(t.Context(), validRR)

	assert.Empty(t, warnings)
	assert.Nil(t, err)
}

func TestCanRadixApplicationBeUpdated(t *testing.T) {
	testScenarios := map[string]struct {
		updateRR                 func(rr *radixv1.RadixRegistration)
		requireAdGroups          bool
		requireConfigurationItem bool
		expectedWarnings         admission.Warnings
		expectedError            error
	}{
		"optional ConfigurationItem is empty is allowed": {
			updateRR:                 func(rr *radixv1.RadixRegistration) { rr.Spec.ConfigurationItem = "" },
			requireAdGroups:          false,
			requireConfigurationItem: false,
			expectedWarnings:         nil,
			expectedError:            nil,
		},
		"registration name longer than 40 chars fails": {
			updateRR: func(rr *radixv1.RadixRegistration) {
				rr.Name = strings.Repeat("a", 41)
			},
			requireAdGroups:          false,
			requireConfigurationItem: false,
			expectedWarnings:         nil,
			expectedError:            radixregistration.ErrAppNameTooLong,
		},
		"required ConfigurationItem is empty fails": {
			updateRR:                 func(rr *radixv1.RadixRegistration) { rr.Spec.ConfigurationItem = "" },
			requireAdGroups:          false,
			requireConfigurationItem: true,
			expectedWarnings:         nil,
			expectedError:            radixregistration.ErrConfigurationItemIsRequired,
		},
		"optional groups is empty returns warning": {
			updateRR:                 func(rr *radixv1.RadixRegistration) { rr.Spec.AdGroups = nil },
			requireAdGroups:          false,
			requireConfigurationItem: false,
			expectedWarnings:         admission.Warnings{radixregistration.WarningGroupsShouldHaveAtleastOneItem},
			expectedError:            nil,
		},
		"required groups is empty fails": {
			updateRR:                 func(rr *radixv1.RadixRegistration) { rr.Spec.AdGroups = nil },
			requireAdGroups:          true,
			requireConfigurationItem: false,
			expectedWarnings:         nil,
			expectedError:            radixregistration.ErrGroupIsRequired,
		},
		"zero appID fails": {
			updateRR:                 func(rr *radixv1.RadixRegistration) { rr.Spec.AppID = radixv1.ULID{} },
			requireAdGroups:          false,
			requireConfigurationItem: false,
			expectedWarnings:         nil,
			expectedError:            radixregistration.ErrAppIdIsRequired,
		},
	}

	for name, testcase := range testScenarios {
		t.Run(name, func(t *testing.T) {
			client := test.CreateClient()
			c := cfg
			c.Webhook.RequireGroups = testcase.requireAdGroups
			c.Webhook.RequireConfigurationItem = testcase.requireConfigurationItem

			validator := radixregistration.CreateOnlineValidator(client, c)
			validRR := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
			testcase.updateRR(validRR)
			warnings, err := validator.Validate(t.Context(), validRR)

			assert.Equal(t, testcase.expectedWarnings, warnings)
			if testcase.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, testcase.expectedError)
			}
		})
	}
}

func Test_RegistrationNameLengthLimit(t *testing.T) {
	t.Run("name length 40 is valid", func(t *testing.T) {
		client := test.CreateClient()
		validRR := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
		validRR.Name = strings.Repeat("a", 40)

		validator := radixregistration.CreateOnlineValidator(client, cfg)
		warnings, err := validator.Validate(t.Context(), validRR)

		assert.NoError(t, err)
		assert.Empty(t, warnings)
	})

	t.Run("name length 41 is invalid", func(t *testing.T) {
		client := test.CreateClient()
		validRR := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
		validRR.Name = strings.Repeat("a", 41)

		validator := radixregistration.CreateOnlineValidator(client, cfg)
		_, err := validator.Validate(t.Context(), validRR)

		assert.ErrorIs(t, err, radixregistration.ErrAppNameTooLong)
	})
}

func TestDuplicateAppIDMustFail(t *testing.T) {
	validRR2 := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
	client := test.CreateClient("testdata/radixregistration.yaml")
	validRR2.Name = "duplicate-app-id"
	validator := radixregistration.CreateOnlineValidator(client, cfg)

	_, err := validator.Validate(t.Context(), validRR2)

	assert.ErrorIs(t, err, radixregistration.ErrAppIdMustBeUnique)
}

func TestNamespaceUsableValidator(t *testing.T) {
	var testScenarios = []struct {
		name          string
		namespaces    []client.Object
		expectedError error
	}{
		{
			name:          "no conflicting namespace returns no error",
			namespaces:    nil,
			expectedError: nil,
		},
		{
			name: "namespace with same name owned by same app returns no error",
			namespaces: []client.Object{
				&corev1.Namespace{
					Name:   "testapp-app",
					Labels: map[string]string{kube.RadixAppLabel: "testapp"},
				},
			},
			expectedError: nil,
		},
		{
			name: "namespace with same name owned by different app returns error",
			namespaces: []client.Object{
				&corev1.Namespace{
					Name:   "testapp-app",
					Labels: map[string]string{kube.RadixAppLabel: "otherapp"},
				},
			},
			expectedError: radixregistration.ErrEnvironmentNameIsNotAvailable,
		},
		{
			name: "namespace with same name without radix-app label returns error",
			namespaces: []client.Object{
				&corev1.Namespace{
					Name: "testapp-app",
				},
			},
			expectedError: radixregistration.ErrEnvironmentNameIsNotAvailable,
		},
		{
			name: "namespace with different name returns no error",
			namespaces: []client.Object{
				&corev1.Namespace{
					Name:   "otherapp-app",
					Labels: map[string]string{kube.RadixAppLabel: "otherapp"},
				},
			},
			expectedError: nil,
		},
	}

	for _, ts := range testScenarios {
		t.Run(ts.name, func(t *testing.T) {
			client := test.CreateClient()
			for _, ns := range ts.namespaces {
				require.NoError(t, client.Create(t.Context(), ns))
			}
			validRR := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
			validator := radixregistration.CreateOnlineValidator(client, cfg)

			warnings, err := validator.Validate(t.Context(), validRR)

			if ts.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, ts.expectedError)
			}
			assert.Empty(t, warnings)
		})
	}
}

func TestAllowedCloneURLsValidator(t *testing.T) {
	const (
		allowedOwner      = "git@github.com:equinor/"
		allowedRepository = "git@github.com:someone/some-repo.git"
	)

	testScenarios := []struct {
		name             string
		allowedCloneURLs []string
		cloneURL         string
		expectedError    error
	}{
		{
			name:             "empty allowlist disables the check",
			allowedCloneURLs: nil,
			cloneURL:         "git@github.com:anyone/app.git",
			expectedError:    nil,
		},
		{
			name:             "repository of allowed owner is allowed",
			allowedCloneURLs: []string{allowedOwner},
			cloneURL:         "git@github.com:equinor/app.git",
			expectedError:    nil,
		},
		{
			name:             "owner is matched case-insensitively",
			allowedCloneURLs: []string{allowedOwner},
			cloneURL:         "git@github.com:Equinor/app.git",
			expectedError:    nil,
		},
		{
			name:             "owner that only starts with an allowed owner is rejected",
			allowedCloneURLs: []string{allowedOwner},
			cloneURL:         "git@github.com:equinor-evil/app.git",
			expectedError:    radixregistration.ErrCloneUrlNotAllowed,
		},
		{
			name:             "entry without trailing slash is not matched as a prefix",
			allowedCloneURLs: []string{"git@github.com:equinor"},
			cloneURL:         "git@github.com:equinor-evil/app.git",
			expectedError:    radixregistration.ErrCloneUrlNotAllowed,
		},
		{
			name:             "empty entry matches nothing",
			allowedCloneURLs: []string{""},
			cloneURL:         "git@github.com:anyone/app.git",
			expectedError:    radixregistration.ErrCloneUrlNotAllowed,
		},
		{
			name:             "allowed repository is allowed",
			allowedCloneURLs: []string{allowedOwner, allowedRepository},
			cloneURL:         allowedRepository,
			expectedError:    nil,
		},
		{
			name:             "repository is matched case-insensitively",
			allowedCloneURLs: []string{allowedOwner, allowedRepository},
			cloneURL:         "git@github.com:Someone/Some-Repo.git",
			expectedError:    nil,
		},
		{
			name:             "other repository of the same owner as an allowed repository is rejected",
			allowedCloneURLs: []string{allowedOwner, allowedRepository},
			cloneURL:         "git@github.com:someone/other-repo.git",
			expectedError:    radixregistration.ErrCloneUrlNotAllowed,
		},
	}

	for _, ts := range testScenarios {
		t.Run(ts.name, func(t *testing.T) {
			c := cfg
			c.Webhook.AllowedCloneURLs = ts.allowedCloneURLs
			validator := radixregistration.CreateOnlineValidator(test.CreateClient(), c)
			rr := test.Load[*radixv1.RadixRegistration]("testdata/radixregistration.yaml")
			rr.Spec.CloneURL = ts.cloneURL

			_, err := validator.Validate(t.Context(), rr)

			if ts.expectedError == nil {
				assert.NoError(t, err)
			} else {
				assert.ErrorIs(t, err, ts.expectedError)
			}
		})
	}
}
