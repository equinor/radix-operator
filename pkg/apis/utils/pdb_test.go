package utils

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func TestGetJobPDBConfig(t *testing.T) {
	job := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: "any-job", Namespace: "any-ns", UID: types.UID("any-uid"), Labels: map[string]string{"some-label": "some-label-value"}},
	}
	pdb := GetJobPDBConfig(job)
	assert.Equal(t, GetJobPDBName(job.Name), pdb.Name)
	assert.Equal(t, job.Namespace, pdb.Namespace)

	// pdb tests
	require.NotNil(t, pdb.Spec.MinAvailable)
	assert.Equal(t, intstr.FromInt32(1), *pdb.Spec.MinAvailable)

	// The selector targets the Job's pods through the label Kubernetes puts on them
	require.NotNil(t, pdb.Spec.Selector)
	assert.Equal(t, map[string]string{batchv1.JobNameLabel: job.Name}, pdb.Spec.Selector.MatchLabels)

	// The PDB's own labels must be exactly the marker label. The Job has the label "some-label",
	// so an exact match also proves the Job's labels are not copied to the PDB.
	assert.Equal(t, map[string]string{kube.IsJobPodDisruptionBudgetLabel: "true"}, pdb.Labels)

	// The Job must be the PDB's only owner, so the PDB is garbage collected with the Job
	require.Len(t, pdb.OwnerReferences, 1)
	assert.Equal(t, metav1.OwnerReference{
		APIVersion:         "batch/v1",
		Kind:               "Job",
		Name:               job.Name,
		UID:                job.UID,
		Controller:         new(true),
		BlockOwnerDeletion: new(true),
	}, pdb.OwnerReferences[0])
}
