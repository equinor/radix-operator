package radixbatchjob

import (
	"context"
	"fmt"
	"strings"

	"github.com/equinor/radix-common/utils/slice"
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

			if isJobCompleted(radixBatch, job.Name) && !isJobRestartRequested(radixBatch, job) {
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

func findJobStatus(radixBatch *radixv1.RadixBatch, jobName string) (radixv1.RadixBatchJobStatus, bool) {
	return slice.FindFirst(radixBatch.Status.JobStatuses, func(jobStatus radixv1.RadixBatchJobStatus) bool {
		return jobStatus.Name == jobName
	})
}

func isJobCompleted(radixBatch *radixv1.RadixBatch, jobName string) bool {
	jobStatus, found := findJobStatus(radixBatch, jobName)
	if !found {
		return false
	}

	switch jobStatus.Phase {
	case radixv1.BatchJobPhaseSucceeded, radixv1.BatchJobPhaseFailed, radixv1.BatchJobPhaseStopped:
		return true
	default:
		return false
	}
}

func isJobRestartRequested(radixBatch *radixv1.RadixBatch, job radixv1.RadixBatchJob) bool {
	if job.Restart == "" {
		return false
	}

	jobStatus, found := findJobStatus(radixBatch, job.Name)
	return !found || job.Restart != jobStatus.Restart
}
