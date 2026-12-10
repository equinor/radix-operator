package radixbatchjob

import (
	"context"
	"fmt"
	"strings"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	kubelabels "k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var (
	ErrInvalidPayloadSecret = fmt.Errorf("payload secret reference is invalid or unavailable")
	ErrSecretKeyNotFound    = fmt.Errorf("secret key not found")
)

func createPayloadSecretValidator(reader client.Reader) validatorFunc {
	return func(ctx context.Context, radixBatch *radixv1.RadixBatch) ([]string, []error) {
		if radixBatch == nil {
			return nil, nil
		}

		var errs []error
		var secretRefs = make(map[string]map[string][]string)

		for _, job := range radixBatch.Spec.Jobs {
			if job.Stop != nil && *job.Stop {
				continue
			}

			if job.PayloadSecretRef == nil || job.PayloadSecretRef.Name == "" || job.PayloadSecretRef.Key == "" {
				continue
			}

			if _, ok := secretRefs[job.PayloadSecretRef.Name]; !ok {
				secretRefs[job.PayloadSecretRef.Name] = make(map[string][]string)
			}
			secretRefs[job.PayloadSecretRef.Name][job.PayloadSecretRef.Key] = append(secretRefs[job.PayloadSecretRef.Name][job.PayloadSecretRef.Key], job.Name)
		}

		for secretName, keys := range secretRefs {
			secret := corev1.Secret{Name: secretName, Namespace: radixBatch.Namespace}

			err := reader.Get(ctx, client.ObjectKeyFromObject(&secret), &secret)
			if err != nil {
				if k8serrors.IsNotFound(err) {
					errs = append(errs, fmt.Errorf("secret %s: %w", secretName, ErrInvalidPayloadSecret))
				} else {
					errs = append(errs, fmt.Errorf("failed to get secret %s: %w", secretName, err))
				}

				continue
			}

			if !labels.BatchPayloadSecretSelector(radixBatch.Spec.RadixDeploymentJobRef.Job).Matches(kubelabels.Set(secret.Labels)) {
				errs = append(errs, fmt.Errorf("secret %s: %w", secretName, ErrInvalidPayloadSecret))
				continue
			}

			for key, jobs := range keys {
				if _, ok := secret.Data[key]; !ok {
					errs = append(errs, fmt.Errorf("key %s in secret %s used by job(s) %s: %w", key, secretName, strings.Join(jobs, ", "), ErrSecretKeyNotFound))
				}
			}
		}

		return nil, errs
	}
}
