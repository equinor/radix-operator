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
}

// TestRadixBatchWebhookSmokeTest tests that the resource requirements validator is
// registered for RadixBatch admission.
func TestRadixBatchWebhookSmokeTest(t *testing.T) {
	t.Parallel()
	c := getClient(t)

	newBatch := func(resources *v1.ResourceRequirements) *v1.RadixBatch {
		return &v1.RadixBatch{
			Name:      "test-batch-validation",
			Namespace: "default",
			Spec: v1.RadixBatchSpec{
				RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: v1.LocalObjectReference{Name: "any-rd"},
					Job:                  "compute",
				},
				Jobs: []v1.RadixBatchJob{
					{Name: "job-1", Resources: resources},
				},
			},
		}
	}

	t.Run("accepts job with valid resource requirements", func(t *testing.T) {
		t.Parallel()
		rb := newBatch(&v1.ResourceRequirements{
			Requests: v1.ResourceList{"cpu": "250m", "memory": "256Mi"},
			Limits:   v1.ResourceList{"cpu": "1", "memory": "1Gi"},
		})

		err := c.Create(t.Context(), rb, client.DryRunAll)
		assert.NoError(t, err, "Should accept job with valid resource requirements")
	})

	t.Run("rejects job with a text quantity", func(t *testing.T) {
		t.Parallel()
		rb := newBatch(&v1.ResourceRequirements{
			Requests: v1.ResourceList{"cpu": "one"},
		})

		err := c.Create(t.Context(), rb, client.DryRunAll)
		assert.ErrorContains(t, err, "invalid quantity")
	})
}
