package kube

import (
	"github.com/equinor/radix-common/utils/slice"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
)

// IsJobSucceeded returns true if the job has a Complete or SuccessCriteriaMet condition with status True.
func IsJobSucceeded(jobStatus batchv1.JobStatus) bool {
	_, ok := slice.FindFirst(jobStatus.Conditions, JobHasOneOfConditionTypes(batchv1.JobComplete, batchv1.JobSuccessCriteriaMet))
	return ok
}

// IsJobFailed returns true if the job has a Failed condition with status True.
func IsJobFailed(jobStatus batchv1.JobStatus) bool {
	_, ok := slice.FindFirst(jobStatus.Conditions, JobHasOneOfConditionTypes(batchv1.JobFailed))
	return ok
}

// IsJobRunning returns true if the job has active pods.
func IsJobRunning(jobStatus batchv1.JobStatus) bool {
	return jobStatus.Active > 0
}

// JobHasOneOfConditionTypes returns a predicate that checks if a job condition matches any of the given types with status True.
func JobHasOneOfConditionTypes(conditionTypes ...batchv1.JobConditionType) func(batchv1.JobCondition) bool {
	return func(condition batchv1.JobCondition) bool {
		return slice.Any(conditionTypes, func(c batchv1.JobConditionType) bool {
			return condition.Type == c && condition.Status == corev1.ConditionTrue
		})
	}
}
