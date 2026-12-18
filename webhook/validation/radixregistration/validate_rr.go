package radixregistration

import (
	"context"
	"errors"
	"strings"

	"github.com/equinor/radix-operator/pkg/apis/config"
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

// validatorFunc defines a validatorFunc function for a RadixRegistration
type validatorFunc func(ctx context.Context, radixRegistration *radixv1.RadixRegistration) (string, error)

type Validator struct {
	validators []validatorFunc
}

var _ genericvalidator.Validator[*radixv1.RadixRegistration] = &Validator{}

func CreateOnlineValidator(client client.Client, cfg config.Config) *Validator {
	return &Validator{
		validators: []validatorFunc{
			createAppNameLengthValidator(),
			createRequireUniqueAppIdValidator(client),
			createRequireGroupsValidator(cfg.Webhook.RequireGroups),
			CreateRequireConfigurationItemValidator(cfg.Webhook.RequireConfigurationItem),
			createNamespaceUsableValidator(client),
			createAllowedCloneURLsValidator(cfg.Webhook.AllowedCloneURLs),
		},
	}
}

func (validator *Validator) Validate(ctx context.Context, rr *radixv1.RadixRegistration) (admission.Warnings, error) {
	var errs []error
	var wrns admission.Warnings
	for _, v := range validator.validators {
		wrn, err := v(ctx, rr)
		if err != nil {
			errs = append(errs, err)
		}
		if wrn != "" {
			wrns = append(wrns, wrn)
		}
	}

	return wrns, errors.Join(errs...)
}

func createAppNameLengthValidator() validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		const maxApplicationNameLength = 40
		if len(rr.Name) > maxApplicationNameLength {
			return "", ErrAppNameTooLong
		}

		return "", nil
	}
}

func createRequireGroupsValidator(required bool) validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		if len(rr.Spec.AdGroups) == 0 && required {
			return "", ErrGroupIsRequired
		}

		if len(rr.Spec.AdGroups) == 0 && !required {
			return WarningGroupsShouldHaveAtleastOneItem, nil
		}

		return "", nil
	}
}

func CreateRequireConfigurationItemValidator(required bool) validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		if rr.Spec.ConfigurationItem == "" && required {
			return "", ErrConfigurationItemIsRequired
		}

		return "", nil
	}
}

func createRequireUniqueAppIdValidator(client client.Client) validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		if rr.Spec.AppID.IsZero() {
			return "", nil // AppID is not required
		}

		existingRRs := radixv1.RadixRegistrationList{}
		err := client.List(ctx, &existingRRs)
		if err != nil {
			log.Ctx(ctx).Error().Err(err).Msg("failed to list existing RadixRegistrations")
			return "", ErrInternalError // Something went wrong while listing existing RadixRegistrations, let the user try again
		}

		for _, existingRR := range existingRRs.Items {
			if existingRR.Spec.AppID == rr.Spec.AppID && existingRR.Name != rr.Name {
				return "", ErrAppIdMustBeUnique
			}
		}

		return "", nil
	}
}

func createNamespaceUsableValidator(kubeClient client.Client) validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		envNs := utils.GetEnvironmentNamespace(rr.Name, "app")
		existingNamespace := &corev1.Namespace{Name: envNs}
		if err := kubeClient.Get(ctx, client.ObjectKeyFromObject(existingNamespace), existingNamespace); err != nil {
			if k8sErrors.IsNotFound(err) {
				return "", nil // Namespace does not exist, so it is usable
			}

			log.Ctx(ctx).Error().Err(err).Msg("failed to list existing namespaces")
			return "", ErrInternalError
		}

		// Namespace with the same name exists, check if it has the correct ownership label
		if val, exist := existingNamespace.Labels[kube.RadixAppLabel]; !exist || val != rr.Name {
			return "", ErrEnvironmentNameIsNotAvailable
		}
		return "", nil
	}
}

func createAllowedCloneURLsValidator(allowedCloneURLs []string) validatorFunc {
	return func(ctx context.Context, rr *radixv1.RadixRegistration) (string, error) {
		if len(allowedCloneURLs) == 0 {
			return "", nil // no allowlist configured, check is disabled
		}

		if !isCloneURLAllowed(rr.Spec.CloneURL, allowedCloneURLs) {
			return "", ErrCloneUrlNotAllowed
		}

		return "", nil
	}
}

func isCloneURLAllowed(cloneURL string, allowedCloneURLs []string) bool {
	cloneURL = strings.ToLower(cloneURL)
	for _, allowed := range allowedCloneURLs {
		allowed = strings.ToLower(allowed)
		if strings.HasSuffix(allowed, "/") && strings.HasPrefix(cloneURL, allowed) {
			return true
		}
		if cloneURL == allowed {
			return true
		}
	}
	return false
}
