package e2e

import (
	"context"
	"fmt"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestRadixBatchDeploymentJobRefValidation(t *testing.T) {
	t.Parallel()
	c := getClient(t)

	tests := []struct {
		name      string
		ref       v1.RadixDeploymentJobComponentSelector
		wantError string
	}{
		{name: "valid", ref: v1.RadixDeploymentJobComponentSelector{LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"}, Job: "compute"}},
		{name: "empty deployment name", ref: v1.RadixDeploymentJobComponentSelector{Job: "compute"}, wantError: "spec.radixDeploymentJobRef.name"},
		{name: "empty job", ref: v1.RadixDeploymentJobComponentSelector{LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"}}, wantError: "spec.radixDeploymentJobRef.job"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := &v1.RadixBatch{
				Name: "test-batch-deployment-ref", Namespace: "default",
				Spec: v1.RadixBatchSpec{
					RadixDeploymentJobRef: tt.ref,
					Jobs:                  []v1.RadixBatchJob{{Name: "job-1"}},
				},
			}
			err := c.Create(t.Context(), rb, client.DryRunAll)
			if tt.wantError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantError)
			}
		})
	}
}

func TestRadixBatchPayloadSecretRefValidation(t *testing.T) {
	t.Parallel()
	c := getClient(t)

	createSecret := func(secretLabels map[string]string) *corev1.Secret {
		secret := &corev1.Secret{
			GenerateName: "test-batch-payload-",
			Namespace:    "default",
			Labels:       secretLabels,
			Data:         map[string][]byte{"payload": []byte("value")},
		}
		require.NoError(t, c.Create(t.Context(), secret))
		t.Cleanup(func() {
			assert.NoError(t, c.Delete(context.Background(), secret))
		})
		return secret
	}
	const jobComponent = "compute"
	payloadSecretLabels := func(componentName string, secretType kube.RadixSecretType) map[string]string {
		return labels.Merge(labels.ForJobScheduleJobType(), labels.ForComponentName(componentName), labels.ForRadixSecretType(secretType))
	}
	labeledSecret := createSecret(payloadSecretLabels(jobComponent, kube.RadixSecretJobPayload))
	unlabeledSecret := createSecret(nil)
	wrongLabelSecret := createSecret(payloadSecretLabels(jobComponent, "other"))
	otherComponentSecret := createSecret(payloadSecretLabels("other-compute", kube.RadixSecretJobPayload))

	ref := func(name, key string) *v1.PayloadSecretKeySelector {
		return &v1.PayloadSecretKeySelector{Name: name, Key: key}
	}
	validRef := ref(labeledSecret.Name, "payload")
	missingName := ref("", "payload")
	missingKey := ref(labeledSecret.Name, "")
	unlabeledRef := ref(unlabeledSecret.Name, "payload")
	missingSecretKey := ref(labeledSecret.Name, "missing")

	tests := []struct {
		name      string
		refs      []*v1.PayloadSecretKeySelector
		stopped   []bool
		wantError string
	}{
		{name: "nil payload secret reference", refs: []*v1.PayloadSecretKeySelector{nil}},
		{name: "empty secret name", refs: []*v1.PayloadSecretKeySelector{missingName}, wantError: "spec.jobs[0].payloadSecretRef.name"},
		{name: "empty key", refs: []*v1.PayloadSecretKeySelector{missingKey}, wantError: "spec.jobs[0].payloadSecretRef.key"},
		{name: "valid secret reference", refs: []*v1.PayloadSecretKeySelector{validRef}},
		{name: "secret without label", refs: []*v1.PayloadSecretKeySelector{unlabeledRef}, wantError: fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", unlabeledSecret.Name)},
		{name: "secret with incorrect label", refs: []*v1.PayloadSecretKeySelector{ref(wrongLabelSecret.Name, "payload")}, wantError: fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", wrongLabelSecret.Name)},
		{name: "secret for another job component", refs: []*v1.PayloadSecretKeySelector{ref(otherComponentSecret.Name, "payload")}, wantError: fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", otherComponentSecret.Name)},
		{name: "missing secret", refs: []*v1.PayloadSecretKeySelector{ref(labeledSecret.Name+"-missing", "payload")}, wantError: fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", labeledSecret.Name+"-missing")},
		{name: "missing secret key", refs: []*v1.PayloadSecretKeySelector{missingSecretKey}, wantError: fmt.Sprintf("key missing in secret %s used by job(s) job-1: secret key not found", labeledSecret.Name)},
		{name: "multiple jobs with empty name", refs: []*v1.PayloadSecretKeySelector{validRef, missingName}, wantError: "spec.jobs[1].payloadSecretRef.name"},
		{name: "multiple jobs with empty key", refs: []*v1.PayloadSecretKeySelector{validRef, missingKey}, wantError: "spec.jobs[1].payloadSecretRef.key"},
		{name: "multiple jobs with unlabeled secret", refs: []*v1.PayloadSecretKeySelector{validRef, unlabeledRef}, wantError: fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", unlabeledSecret.Name)},
		{name: "multiple jobs with missing secret key", refs: []*v1.PayloadSecretKeySelector{validRef, missingSecretKey}, wantError: fmt.Sprintf("key missing in secret %s used by job(s) job-2: secret key not found", labeledSecret.Name)},
		{name: "multiple jobs with valid references", refs: []*v1.PayloadSecretKeySelector{validRef, validRef}},
		{name: "multiple jobs with same missing key", refs: []*v1.PayloadSecretKeySelector{missingSecretKey, missingSecretKey}, wantError: fmt.Sprintf("key missing in secret %s used by job(s) job-1, job-2: secret key not found", labeledSecret.Name)},
		{name: "stopped job with unlabeled secret", refs: []*v1.PayloadSecretKeySelector{unlabeledRef}, stopped: []bool{true}},
		{name: "stopped job with missing secret", refs: []*v1.PayloadSecretKeySelector{ref(labeledSecret.Name+"-missing", "payload")}, stopped: []bool{true}},
		{name: "stopped job with missing secret key", refs: []*v1.PayloadSecretKeySelector{missingSecretKey}, stopped: []bool{true}},
		{name: "job with stop false and missing secret key", refs: []*v1.PayloadSecretKeySelector{missingSecretKey}, stopped: []bool{false}, wantError: fmt.Sprintf("key missing in secret %s used by job(s) job-1: secret key not found", labeledSecret.Name)},
		{name: "multiple jobs with same missing key, one stopped", refs: []*v1.PayloadSecretKeySelector{missingSecretKey, missingSecretKey}, stopped: []bool{true, false}, wantError: fmt.Sprintf("key missing in secret %s used by job(s) job-2: secret key not found", labeledSecret.Name)},
		{name: "stopped job with empty secret name", refs: []*v1.PayloadSecretKeySelector{missingName}, stopped: []bool{true}, wantError: "spec.jobs[0].payloadSecretRef.name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rb := &v1.RadixBatch{
				Name: "test-batch-payload-ref", Namespace: "default",
				Spec: v1.RadixBatchSpec{
					RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
						Job:                  jobComponent,
					},
				},
			}
			for i, secretRef := range tt.refs {
				job := v1.RadixBatchJob{Name: fmt.Sprintf("job-%d", i+1), PayloadSecretRef: secretRef}
				if i < len(tt.stopped) {
					job.Stop = new(tt.stopped[i])
				}
				rb.Spec.Jobs = append(rb.Spec.Jobs, job)
			}
			err := c.Create(t.Context(), rb, client.DryRunAll)
			if tt.wantError == "" {
				assert.NoError(t, err)
			} else {
				assert.ErrorContains(t, err, tt.wantError)
			}
		})
	}

	t.Run("disallowed secret existence is not revealed", func(t *testing.T) {
		secret := &corev1.Secret{Name: labeledSecret.Name + "-comparison", Namespace: "default"}
		rb := &v1.RadixBatch{
			Name: "test-batch-payload-ref", Namespace: "default",
			Spec: v1.RadixBatchSpec{
				RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
					Job:                  jobComponent,
				},
				Jobs: []v1.RadixBatchJob{{Name: "job-1", PayloadSecretRef: ref(secret.Name, "payload")}},
			},
		}

		missingErr := c.Create(t.Context(), rb, client.DryRunAll)
		require.Error(t, missingErr)
		require.NoError(t, c.Create(t.Context(), secret))
		t.Cleanup(func() {
			assert.NoError(t, c.Delete(context.Background(), secret))
		})
		disallowedErr := c.Create(t.Context(), rb, client.DryRunAll)
		require.Error(t, disallowedErr)
		assert.Equal(t, missingErr.Error(), disallowedErr.Error())
		assert.ErrorContains(t, missingErr, "payload secret reference is invalid or unavailable")
	})

	t.Run("update payload secret reference", func(t *testing.T) {
		rb := &v1.RadixBatch{
			GenerateName: "test-batch-nil-payload-", Namespace: "default",
			Spec: v1.RadixBatchSpec{
				RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
					Job:                  jobComponent,
				},
				Jobs: []v1.RadixBatchJob{{Name: "job-1"}},
			},
		}
		require.NoError(t, c.Create(t.Context(), rb))
		t.Cleanup(func() {
			assert.NoError(t, c.Delete(context.Background(), rb))
		})

		original := rb.DeepCopy()
		rb.Spec.Jobs[0].JobId = "updated"
		assert.NoError(t, c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll))

		rb = original.DeepCopy()
		rb.Spec.Jobs[0].PayloadSecretRef = missingSecretKey
		err := c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll)
		assert.ErrorContains(t, err, fmt.Sprintf("key missing in secret %s used by job(s) job-1: secret key not found", labeledSecret.Name))

		for _, secretRef := range []*v1.PayloadSecretKeySelector{unlabeledRef, ref(labeledSecret.Name+"-missing", "payload")} {
			rb = original.DeepCopy()
			rb.Spec.Jobs[0].PayloadSecretRef = secretRef
			err := c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll)
			assert.ErrorContains(t, err, fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", secretRef.Name))
		}
	})

	t.Run("stop job after payload secret is deleted", func(t *testing.T) {
		secret := &corev1.Secret{
			GenerateName: "test-batch-stop-payload-",
			Namespace:    "default",
			Labels:       payloadSecretLabels(jobComponent, kube.RadixSecretJobPayload),
			Data:         map[string][]byte{"payload": []byte("value")},
		}
		require.NoError(t, c.Create(t.Context(), secret))
		t.Cleanup(func() {
			assert.NoError(t, client.IgnoreNotFound(c.Delete(context.Background(), secret)))
		})
		rb := &v1.RadixBatch{
			GenerateName: "test-batch-stop-payload-", Namespace: "default",
			Spec: v1.RadixBatchSpec{
				RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
					Job:                  jobComponent,
				},
				Jobs: []v1.RadixBatchJob{{Name: "job-1", PayloadSecretRef: ref(secret.Name, "payload")}},
			},
		}
		require.NoError(t, c.Create(t.Context(), rb))
		t.Cleanup(func() {
			assert.NoError(t, c.Delete(context.Background(), rb))
		})
		require.NoError(t, c.Delete(t.Context(), secret))

		original := rb.DeepCopy()
		rb.Spec.Jobs[0].JobId = "updated"
		err := c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll)
		assert.ErrorContains(t, err, fmt.Sprintf("secret %s: payload secret reference is invalid or unavailable", secret.Name))

		rb = original.DeepCopy()
		rb.Spec.Jobs[0].Stop = new(true)
		assert.NoError(t, c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll))
	})

	t.Run("job status and restart", func(t *testing.T) {
		statusTests := []struct {
			name          string
			phase         v1.RadixBatchJobPhase
			statusRestart string
			specRestart   string
			wantError     bool
		}{
			{name: "waiting job is validated", phase: v1.BatchJobPhaseWaiting, wantError: true},
			{name: "active job is validated", phase: v1.BatchJobPhaseActive, wantError: true},
			{name: "running job is validated", phase: v1.BatchJobPhaseRunning, wantError: true},
			{name: "succeeded job is not validated", phase: v1.BatchJobPhaseSucceeded},
			{name: "failed job is not validated", phase: v1.BatchJobPhaseFailed},
			{name: "stopped job is not validated", phase: v1.BatchJobPhaseStopped},
			{name: "completed job with applied restart is not validated", phase: v1.BatchJobPhaseSucceeded, statusRestart: "restart-1", specRestart: "restart-1"},
			{name: "completed job with new restart is validated", phase: v1.BatchJobPhaseSucceeded, specRestart: "restart-1", wantError: true},
			{name: "completed job with changed restart is validated", phase: v1.BatchJobPhaseFailed, statusRestart: "restart-1", specRestart: "restart-2", wantError: true},
		}
		for _, tt := range statusTests {
			t.Run(tt.name, func(t *testing.T) {
				rb := &v1.RadixBatch{
					GenerateName: "test-batch-job-status-", Namespace: "default",
					Spec: v1.RadixBatchSpec{
						RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
							LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
							Job:                  jobComponent,
						},
						Jobs: []v1.RadixBatchJob{{Name: "job-1", PayloadSecretRef: validRef}},
					},
				}
				require.NoError(t, c.Create(t.Context(), rb))
				t.Cleanup(func() {
					assert.NoError(t, c.Delete(context.Background(), rb))
				})
				// The operator ignores RadixBatches without an app label, so the status set here is not overwritten.
				rb.Status.JobStatuses = []v1.RadixBatchJobStatus{{Name: "job-1", Phase: tt.phase, Restart: tt.statusRestart}}
				require.NoError(t, c.Status().Update(t.Context(), rb))

				original := rb.DeepCopy()
				rb.Spec.Jobs[0].PayloadSecretRef = missingSecretKey
				rb.Spec.Jobs[0].Restart = tt.specRestart
				err := c.Patch(t.Context(), rb, client.MergeFrom(original), client.DryRunAll)
				if tt.wantError {
					assert.ErrorContains(t, err, fmt.Sprintf("key missing in secret %s used by job(s) job-1: secret key not found", labeledSecret.Name))
				} else {
					assert.NoError(t, err)
				}
			})
		}
	})

	t.Run("errors from all validators are reported", func(t *testing.T) {
		rb := &v1.RadixBatch{
			Name: "test-batch-payload-ref", Namespace: "default",
			Spec: v1.RadixBatchSpec{
				RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
					Job:                  jobComponent,
				},
				Jobs: []v1.RadixBatchJob{{
					Name:             "job-1",
					PayloadSecretRef: missingSecretKey,
					Resources:        &v1.ResourceRequirements{Requests: v1.ResourceList{"cpu": "one"}},
				}},
			},
		}
		err := c.Create(t.Context(), rb, client.DryRunAll)
		assert.ErrorContains(t, err, `job "job-1" at index 0 resources.requests.cpu has invalid quantity "one"`)
		assert.ErrorContains(t, err, fmt.Sprintf("key missing in secret %s used by job(s) job-1: secret key not found", labeledSecret.Name))
	})
}

func TestRadixBatchResourceRequirementsValidation(t *testing.T) {
	t.Parallel()
	c := getClient(t)

	resources := func(requests, limits v1.ResourceList) *v1.ResourceRequirements {
		return &v1.ResourceRequirements{Requests: requests, Limits: limits}
	}

	tests := []struct {
		name       string
		resources  []*v1.ResourceRequirements
		wantErrors []string
	}{
		{name: "nil resources", resources: []*v1.ResourceRequirements{nil}},
		{name: "valid resources", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"cpu": "250m", "memory": "256Mi"}, v1.ResourceList{"cpu": "1", "memory": "1Gi"})}},
		{name: "request equal to limit", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"cpu": "1k", "memory": "1Gi"}, v1.ResourceList{"cpu": "1k", "memory": "1Gi"})}},
		{name: "text quantity", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"cpu": "one"}, nil)}, wantErrors: []string{`job "job-1" at index 0 resources.requests.cpu has invalid quantity "one"`}},
		{name: "unsupported resource type", resources: []*v1.ResourceRequirements{resources(nil, v1.ResourceList{"nvidia.com/gpu": "1"})}, wantErrors: []string{`job "job-1" at index 0 resources.limits contains unsupported resource "nvidia.com/gpu"`}},
		{name: "zero quantity", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"memory": "0"}, nil)}, wantErrors: []string{`job "job-1" at index 0 resources.requests.memory has zero or negative quantity "0"`}},
		{name: "negative quantity", resources: []*v1.ResourceRequirements{resources(nil, v1.ResourceList{"cpu": "-1"})}, wantErrors: []string{`job "job-1" at index 0 resources.limits.cpu has zero or negative quantity "-1"`}},
		{name: "cpu request too high", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"cpu": "1001"}, nil)}, wantErrors: []string{`job "job-1" at index 0 resources.requests.cpu quantity "1001" is too high`}},
		{name: "cpu limit too high", resources: []*v1.ResourceRequirements{resources(nil, v1.ResourceList{"cpu": "2k"})}, wantErrors: []string{`job "job-1" at index 0 resources.limits.cpu quantity "2k" is too high`}},
		{name: "request exceeds limit", resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"memory": "2Gi"}, v1.ResourceList{"memory": "1Gi"})}, wantErrors: []string{`job "job-1" at index 0 resource memory request 2Gi exceeds limit 1Gi`}},
		{name: "invalid resources in second job", resources: []*v1.ResourceRequirements{nil, resources(v1.ResourceList{"cpu": "one"}, nil)}, wantErrors: []string{`job "job-2" at index 1 resources.requests.cpu has invalid quantity "one"`}},
		{
			name:      "multiple errors are reported",
			resources: []*v1.ResourceRequirements{resources(v1.ResourceList{"cpu": "0"}, v1.ResourceList{"gpu": "1"})},
			wantErrors: []string{
				`job "job-1" at index 0 resources.requests.cpu has zero or negative quantity "0"`,
				`job "job-1" at index 0 resources.limits contains unsupported resource "gpu"`,
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			rb := &v1.RadixBatch{
				Name: "test-batch-resources", Namespace: "default",
				Spec: v1.RadixBatchSpec{
					RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
						LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
						Job:                  "compute",
					},
				},
			}
			for i, jobResources := range tt.resources {
				rb.Spec.Jobs = append(rb.Spec.Jobs, v1.RadixBatchJob{Name: fmt.Sprintf("job-%d", i+1), Resources: jobResources})
			}
			err := c.Create(t.Context(), rb, client.DryRunAll)
			if len(tt.wantErrors) == 0 {
				assert.NoError(t, err)
				return
			}
			for _, wantError := range tt.wantErrors {
				assert.ErrorContains(t, err, wantError)
			}
		})
	}
}
