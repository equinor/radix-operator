package radixenvironment

import (
	"context"
	"errors"
	"strings"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/webhook/validation/genericvalidator"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/webhook/admission"
)

// validatorFunc defines a validator function for a RadixEnvironment
type validatorFunc func(ctx context.Context, re *radixv1.RadixEnvironment) (string, error)

// Validator validates RadixEnvironment objects.
// Validate is used for CREATE and checks that the environment name is consistent and not claimed by another application.
// ValidateUpdate is used for UPDATE and only enforces immutable fields, so existing environments are not affected by new CREATE rules.
type Validator struct {
	createValidators []validatorFunc
}

var _ genericvalidator.Validator[*radixv1.RadixEnvironment] = &Validator{}
var _ genericvalidator.UpdateValidator[*radixv1.RadixEnvironment] = &Validator{}

// CreateOnlineValidator creates a validator that also checks cluster state. apiReader must read directly from the
// API server (not from an informer cache): the checks decide ownership of a namespace name, and a RadixRegistration
// created just before could otherwise be missing from the cache and let another application claim the name.
func CreateOnlineValidator(apiReader client.Reader) *Validator {
	return &Validator{
		createValidators: []validatorFunc{
			nameValidator,
			appLabelValidator,
			createApplicationExistsValidator(apiReader),
			createNameNotReservedByOtherApplicationValidator(apiReader),
			createNamespaceUsableValidator(apiReader),
		},
	}
}

func (validator *Validator) Validate(ctx context.Context, re *radixv1.RadixEnvironment) (admission.Warnings, error) {
	var errs []error
	var wrns admission.Warnings
	for _, v := range validator.createValidators {
		wrn, err := v(ctx, re)
		if err != nil {
			errs = append(errs, err)
		}
		if wrn != "" {
			wrns = append(wrns, wrn)
		}
	}

	return wrns, errors.Join(errs...)
}

func (validator *Validator) ValidateUpdate(_ context.Context, oldRE, newRE *radixv1.RadixEnvironment) (admission.Warnings, error) {
	var errs []error
	if oldRE.Labels[kube.RadixAppLabel] != newRE.Labels[kube.RadixAppLabel] && newRE.Labels[kube.RadixAppLabel] != newRE.Spec.AppName {
		errs = append(errs, ErrAppLabelMismatch)
	}
	if oldRE.Spec.AppName != newRE.Spec.AppName {
		errs = append(errs, ErrAppNameImmutable)
	}
	if oldRE.Spec.EnvName != newRE.Spec.EnvName {
		errs = append(errs, ErrEnvNameImmutable)
	}
	return nil, errors.Join(errs...)
}

// nameValidator requires metadata.name to equal the environment namespace name,
// which is what both the operator and the API server use to look up the RadixEnvironment
func nameValidator(_ context.Context, re *radixv1.RadixEnvironment) (string, error) {
	if re.Name != utils.GetEnvironmentNamespace(re.Spec.AppName, re.Spec.EnvName) {
		return "", ErrNameMismatch
	}
	return "", nil
}

func appLabelValidator(_ context.Context, re *radixv1.RadixEnvironment) (string, error) {
	if re.Labels[kube.RadixAppLabel] != re.Spec.AppName {
		return "", ErrAppLabelMismatch
	}
	return "", nil
}

func createApplicationExistsValidator(apiReader client.Reader) validatorFunc {
	return func(ctx context.Context, re *radixv1.RadixEnvironment) (string, error) {
		rr := &radixv1.RadixRegistration{}
		if err := apiReader.Get(ctx, client.ObjectKey{Name: re.Spec.AppName}, rr); err != nil {
			if k8sErrors.IsNotFound(err) {
				return "", ErrApplicationNotFound
			}
			log.Ctx(ctx).Error().Err(err).Msg("failed to get RadixRegistration")
			return "", ErrInternalError
		}
		return "", nil
	}
}

// createNameNotReservedByOtherApplicationValidator rejects environments whose namespace name <appName>-<envName>
// falls under the namespace prefix of a different registered application. Since application "a" with environment "b-prod"
// and application "a-b" with environment "prod" both resolve to namespace "a-b-prod", the longest registered application
// name that prefixes the namespace is considered its owner.
func createNameNotReservedByOtherApplicationValidator(apiReader client.Reader) validatorFunc {
	return func(ctx context.Context, re *radixv1.RadixEnvironment) (string, error) {
		rrList := &radixv1.RadixRegistrationList{}
		if err := apiReader.List(ctx, rrList); err != nil {
			log.Ctx(ctx).Error().Err(err).Msg("failed to list RadixRegistrations")
			return "", ErrInternalError
		}

		namespace := utils.GetEnvironmentNamespace(re.Spec.AppName, re.Spec.EnvName)
		for _, rr := range rrList.Items {
			if rr.Name == re.Spec.AppName || !strings.HasPrefix(rr.Name, re.Spec.AppName+"-") {
				continue
			}
			if strings.HasPrefix(namespace, rr.Name+"-") {
				return "", ErrEnvironmentNameReserved
			}
		}
		return "", nil
	}
}

func createNamespaceUsableValidator(apiReader client.Reader) validatorFunc {
	return func(ctx context.Context, re *radixv1.RadixEnvironment) (string, error) {
		namespace := &corev1.Namespace{}
		if err := apiReader.Get(ctx, client.ObjectKey{Name: utils.GetEnvironmentNamespace(re.Spec.AppName, re.Spec.EnvName)}, namespace); err != nil {
			if k8sErrors.IsNotFound(err) {
				return "", nil
			}
			log.Ctx(ctx).Error().Err(err).Msg("failed to get namespace")
			return "", ErrInternalError
		}

		if val, exist := namespace.Labels[kube.RadixAppLabel]; !exist || val != re.Spec.AppName {
			return "", ErrEnvironmentNameIsNotAvailable
		}
		return "", nil
	}
}
