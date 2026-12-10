package radixbatchjob_test

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	apitest "github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/equinor/radix-operator/webhook/validation/radixbatchjob"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func TestPayloadSecretValidator(t *testing.T) {
	const (
		namespace         = "test-namespace"
		jobComponent      = "compute"
		otherJobComponent = "other-compute"
	)

	newSecret := func(name string, secretLabels map[string]string, data map[string][]byte) *corev1.Secret {
		return &corev1.Secret{
			Name: name, Namespace: namespace, Labels: secretLabels,
			Data: data,
		}
	}
	payloadSecretLabels := func(componentName string) map[string]string {
		return labels.Merge(labels.ForJobScheduleJobType(), labels.ForComponentName(componentName), labels.ForRadixSecretType(kube.RadixSecretJobPayload))
	}
	payloadSecret := newSecret(
		"payload",
		payloadSecretLabels(jobComponent),
		map[string][]byte{"first": []byte("one"), "second": []byte("two")},
	)
	wrongTypeSecret := newSecret(
		"wrong-type",
		labels.Merge(labels.ForJobScheduleJobType(), labels.ForComponentName(jobComponent), labels.ForRadixSecretType("other")),
		map[string][]byte{"value": []byte("value")},
	)
	otherComponentSecret := newSecret(
		"other-component",
		payloadSecretLabels(otherJobComponent),
		map[string][]byte{"value": []byte("value")},
	)

	job := func(name, secretName, key string) radixv1.RadixBatchJob {
		return radixv1.RadixBatchJob{
			Name: name,
			PayloadSecretRef: &radixv1.PayloadSecretKeySelector{
				Name: secretName,
				Key:  key,
			},
		}
	}
	stoppedJob := func(name, secretName, key string, stop bool) radixv1.RadixBatchJob {
		j := job(name, secretName, key)
		j.Stop = &stop
		return j
	}

	restartJob := func(name, secretName, key, restart string) radixv1.RadixBatchJob {
		j := job(name, secretName, key)
		j.Restart = restart
		return j
	}

	tests := map[string]struct {
		jobs             []radixv1.RadixBatchJob
		jobStatuses      []radixv1.RadixBatchJobStatus
		secrets          []*corev1.Secret
		expectedErrors   []error
		expectedMessages []string
	}{
		"no payload references": {
			jobs: []radixv1.RadixBatchJob{
				{Name: "job-1"},
				{Name: "job-2", PayloadSecretRef: &radixv1.PayloadSecretKeySelector{}},
				{Name: "job-3", PayloadSecretRef: &radixv1.PayloadSecretKeySelector{
					Name: "payload",
				}},
			},
		},
		"multiple jobs use valid keys in the same secret": {
			jobs: []radixv1.RadixBatchJob{
				job("job-1", "payload", "first"),
				job("job-2", "payload", "first"),
				job("job-3", "payload", "second"),
			},
			secrets: []*corev1.Secret{payloadSecret},
		},
		"secret not found": {
			jobs: []radixv1.RadixBatchJob{job("job-1", "missing", "value")},
			expectedErrors: []error{
				radixbatchjob.ErrInvalidPayloadSecret,
			},
			expectedMessages: []string{"secret missing: payload secret reference is invalid or unavailable"},
		},
		"secret is not a job payload secret": {
			jobs:           []radixv1.RadixBatchJob{job("job-1", "wrong-type", "value")},
			secrets:        []*corev1.Secret{wrongTypeSecret},
			expectedErrors: []error{radixbatchjob.ErrInvalidPayloadSecret},
			expectedMessages: []string{
				"secret wrong-type: payload secret reference is invalid or unavailable",
			},
		},
		"secret belongs to another job component": {
			jobs:           []radixv1.RadixBatchJob{job("job-1", "other-component", "value")},
			secrets:        []*corev1.Secret{otherComponentSecret},
			expectedErrors: []error{radixbatchjob.ErrInvalidPayloadSecret},
			expectedMessages: []string{
				"secret other-component: payload secret reference is invalid or unavailable",
			},
		},
		"missing key reports every referencing job": {
			jobs: []radixv1.RadixBatchJob{
				job("job-1", "payload", "missing"),
				job("job-2", "payload", "missing"),
			},
			secrets:        []*corev1.Secret{payloadSecret},
			expectedErrors: []error{radixbatchjob.ErrSecretKeyNotFound},
			expectedMessages: []string{
				"key missing in secret payload used by job(s) job-1, job-2: secret key not found",
			},
		},
		"stopped jobs are not validated": {
			jobs: []radixv1.RadixBatchJob{
				stoppedJob("job-1", "missing", "value", true),
				stoppedJob("job-2", "wrong-type", "value", true),
				stoppedJob("job-3", "payload", "missing", true),
			},
			secrets: []*corev1.Secret{wrongTypeSecret, payloadSecret},
		},
		"jobs with stop false are validated": {
			jobs:           []radixv1.RadixBatchJob{stoppedJob("job-1", "missing", "value", false)},
			expectedErrors: []error{radixbatchjob.ErrInvalidPayloadSecret},
			expectedMessages: []string{
				"secret missing: payload secret reference is invalid or unavailable",
			},
		},
		"missing key reports only jobs that are not stopped": {
			jobs: []radixv1.RadixBatchJob{
				stoppedJob("job-1", "payload", "missing", true),
				job("job-2", "payload", "missing"),
			},
			secrets:        []*corev1.Secret{payloadSecret},
			expectedErrors: []error{radixbatchjob.ErrSecretKeyNotFound},
			expectedMessages: []string{
				"key missing in secret payload used by job(s) job-2: secret key not found",
			},
		},
		"completed jobs are not validated": {
			jobs: []radixv1.RadixBatchJob{
				job("job-1", "missing", "value"),
				job("job-2", "wrong-type", "value"),
				restartJob("job-3", "payload", "missing", "2026-01-01T00:00:00Z"),
			},
			jobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: "job-1", Phase: radixv1.BatchJobPhaseSucceeded},
				{Name: "job-2", Phase: radixv1.BatchJobPhaseFailed},
				{Name: "job-3", Phase: radixv1.BatchJobPhaseStopped, Restart: "2026-01-01T00:00:00Z"},
			},
			secrets: []*corev1.Secret{wrongTypeSecret, payloadSecret},
		},
		"jobs in non-completed phases are validated": {
			jobs: []radixv1.RadixBatchJob{
				job("job-1", "payload", "missing"),
				job("job-2", "payload", "missing"),
				job("job-3", "payload", "missing"),
			},
			jobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: "job-1", Phase: radixv1.BatchJobPhaseWaiting},
				{Name: "job-2", Phase: radixv1.BatchJobPhaseRunning},
				{Name: "job-3", Phase: radixv1.BatchJobPhaseActive},
			},
			secrets:        []*corev1.Secret{payloadSecret},
			expectedErrors: []error{radixbatchjob.ErrSecretKeyNotFound},
			expectedMessages: []string{
				"key missing in secret payload used by job(s) job-1, job-2, job-3: secret key not found",
			},
		},
		"completed jobs scheduled for restart are validated": {
			jobs: []radixv1.RadixBatchJob{
				restartJob("job-1", "payload", "missing", "2026-01-02T00:00:00Z"),
				restartJob("job-2", "payload", "missing", "2026-01-02T00:00:00Z"),
			},
			jobStatuses: []radixv1.RadixBatchJobStatus{
				{Name: "job-1", Phase: radixv1.BatchJobPhaseFailed, Restart: "2026-01-01T00:00:00Z"},
				{Name: "job-2", Phase: radixv1.BatchJobPhaseSucceeded},
			},
			secrets:        []*corev1.Secret{payloadSecret},
			expectedErrors: []error{radixbatchjob.ErrSecretKeyNotFound},
			expectedMessages: []string{
				"key missing in secret payload used by job(s) job-1, job-2: secret key not found",
			},
		},
		"aggregates errors across secrets and jobs": {
			jobs: []radixv1.RadixBatchJob{
				job("job-1", "missing", "value"),
				job("job-2", "wrong-type", "value"),
				job("job-3", "payload", "missing-first"),
				job("job-4", "payload", "missing-second"),
			},
			secrets: []*corev1.Secret{wrongTypeSecret, payloadSecret},
			expectedErrors: []error{
				radixbatchjob.ErrInvalidPayloadSecret,
				radixbatchjob.ErrSecretKeyNotFound,
			},
			expectedMessages: []string{
				"secret missing: payload secret reference is invalid or unavailable",
				"secret wrong-type: payload secret reference is invalid or unavailable",
				"key missing-first in secret payload used by job(s) job-3: secret key not found",
				"key missing-second in secret payload used by job(s) job-4: secret key not found",
			},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			objects := make([]any, 0, len(test.secrets))
			for _, secret := range test.secrets {
				objects = append(objects, secret)
			}
			radixBatch := &radixv1.RadixBatch{
				Namespace: namespace,
				Spec: radixv1.RadixBatchSpec{
					RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{Job: jobComponent},
					Jobs:                  test.jobs,
				},
				Status: radixv1.RadixBatchStatus{JobStatuses: test.jobStatuses},
			}
			warnings, err := radixbatchjob.CreateOnlineValidator(apitest.CreateClient(objects...)).Validate(context.Background(), radixBatch)

			assert.Empty(t, warnings)
			if len(test.expectedErrors) == 0 {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			for _, expectedErr := range test.expectedErrors {
				assert.ErrorIs(t, err, expectedErr)
			}
			for _, expectedMessage := range test.expectedMessages {
				assert.Contains(t, err.Error(), expectedMessage)
			}
		})
	}
}

func TestPayloadSecretValidatorDoesNotRevealDisallowedSecretExistence(t *testing.T) {
	const secretName = "referenced-secret"
	radixBatch := &radixv1.RadixBatch{
		Namespace: "test-namespace",
		Spec: radixv1.RadixBatchSpec{
			Jobs: []radixv1.RadixBatchJob{{
				Name:             "job-1",
				PayloadSecretRef: &radixv1.PayloadSecretKeySelector{Name: secretName, Key: "payload"},
			}},
		},
	}
	disallowedSecret := &corev1.Secret{Name: secretName, Namespace: radixBatch.Namespace}

	_, missingErr := radixbatchjob.CreateOnlineValidator(apitest.CreateClient()).Validate(context.Background(), radixBatch)
	_, disallowedErr := radixbatchjob.CreateOnlineValidator(apitest.CreateClient(disallowedSecret)).Validate(context.Background(), radixBatch)

	require.Error(t, missingErr)
	require.Error(t, disallowedErr)
	assert.Equal(t, missingErr.Error(), disallowedErr.Error())
	assert.Contains(t, missingErr.Error(), "payload secret reference is invalid or unavailable")
}

func TestResourceRequirementsValidator(t *testing.T) {
	tests := map[string]struct {
		resources   *radixv1.ResourceRequirements
		expectedErr error
	}{
		"resources omitted": {},
		"valid CPU and memory quantities": {
			resources: &radixv1.ResourceRequirements{
				Requests: radixv1.ResourceList{"cpu": "250m", "memory": "256Mi"},
				Limits:   radixv1.ResourceList{"cpu": "1", "memory": "1Gi"},
			},
		},
		"CPU exactly at maximum": {
			resources: &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"cpu": "1k"}},
		},
		"request equal to limit": {
			resources: &radixv1.ResourceRequirements{
				Requests: radixv1.ResourceList{"cpu": "500m", "memory": "512Mi"},
				Limits:   radixv1.ResourceList{"cpu": "500m", "memory": "512Mi"},
			},
		},
		"empty resource lists": {
			resources: &radixv1.ResourceRequirements{},
		},
		"zero quantities": {
			resources:   &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"cpu": "0", "memory": "0"}},
			expectedErr: radixbatchjob.ErrZeroOrNegativeResourceQuantity,
		},
		"invalid memory limit syntax": {
			resources:   &radixv1.ResourceRequirements{Limits: radixv1.ResourceList{"memory": "abc"}},
			expectedErr: radixbatchjob.ErrInvalidResourceFormat,
		},
		"invalid request syntax": {
			resources:   &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"memory": "256MB"}},
			expectedErr: radixbatchjob.ErrInvalidResourceFormat,
		},
		"invalid CPU limit syntax": {
			resources:   &radixv1.ResourceRequirements{Limits: radixv1.ResourceList{"cpu": "one"}},
			expectedErr: radixbatchjob.ErrInvalidResourceFormat,
		},
		"unsupported resource type": {
			resources:   &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"storage": "1Gi"}},
			expectedErr: radixbatchjob.ErrInvalidResourceType,
		},
		"negative quantity": {
			resources:   &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"memory": "-1Mi"}},
			expectedErr: radixbatchjob.ErrZeroOrNegativeResourceQuantity,
		},
		"CPU request above maximum": {
			resources:   &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"cpu": "1001"}},
			expectedErr: radixbatchjob.ErrCPUResourceRequirementTooHigh,
		},
		"CPU request exceeds limit": {
			resources: &radixv1.ResourceRequirements{
				Requests: radixv1.ResourceList{"cpu": "500m"},
				Limits:   radixv1.ResourceList{"cpu": "250m"},
			},
			expectedErr: radixbatchjob.ErrRequestedResourceExceedsLimit,
		},
		"memory request exceeds limit": {
			resources: &radixv1.ResourceRequirements{
				Requests: radixv1.ResourceList{"memory": "1Gi"},
				Limits:   radixv1.ResourceList{"memory": "512Mi"},
			},
			expectedErr: radixbatchjob.ErrRequestedResourceExceedsLimit,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			radixBatch := &radixv1.RadixBatch{
				Spec: radixv1.RadixBatchSpec{
					Jobs: []radixv1.RadixBatchJob{{Name: "job-1", Resources: test.resources}},
				},
			}
			warnings, err := radixbatchjob.CreateOnlineValidator(apitest.CreateClient()).Validate(context.Background(), radixBatch)
			assert.Empty(t, warnings)
			if test.expectedErr == nil {
				require.NoError(t, err)
				return
			}
			assert.ErrorIs(t, err, test.expectedErr)
		})
	}
}

func TestResourceRequirementsValidatorAggregatesErrorsAcrossJobs(t *testing.T) {
	radixBatch := &radixv1.RadixBatch{
		Spec: radixv1.RadixBatchSpec{
			Jobs: []radixv1.RadixBatchJob{
				{Name: "job-1", Resources: &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"cpu": "invalid"}}},
				{Name: "job-2", Resources: &radixv1.ResourceRequirements{Requests: radixv1.ResourceList{"memory": "-1Mi"}}},
			},
		},
	}

	_, err := radixbatchjob.CreateOnlineValidator(apitest.CreateClient()).Validate(context.Background(), radixBatch)
	require.Error(t, err)
	assert.ErrorIs(t, err, radixbatchjob.ErrInvalidResourceFormat)
	assert.ErrorIs(t, err, radixbatchjob.ErrZeroOrNegativeResourceQuantity)
	assert.Contains(t, err.Error(), `job "job-1" at index 0`)
	assert.Contains(t, err.Error(), `job "job-2" at index 1`)
}
