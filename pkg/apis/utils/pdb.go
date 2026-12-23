package utils

import (
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	batchv1 "k8s.io/api/batch/v1"
	v1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

// GetPDBName returns a PodDisruptionBudget name
func GetPDBName(componentName string) string {
	return fmt.Sprintf("%s-pdb", componentName)
}

// GetJobPDBName returns the name of the PodDisruptionBudget protecting a kube Job.
func GetJobPDBName(jobName string) string {
	return fmt.Sprintf("%s-job-pdb", jobName)
}

// GetJobPDBConfig returns a PodDisruptionBudget (minAvailable 1) protecting the pods of a kube Job.
func GetJobPDBConfig(job *batchv1.Job) *v1.PodDisruptionBudget {
	pdb := &v1.PodDisruptionBudget{
		Kind:       "PodDisruptionBudget",
		APIVersion: "policy/v1",
		Name:       GetJobPDBName(job.Name),
		Namespace:  job.Namespace,
		Labels:     map[string]string{kube.IsJobPodDisruptionBudgetLabel: "true"},
		Spec: v1.PodDisruptionBudgetSpec{
			MinAvailable: &intstr.IntOrString{
				IntVal: 1,
			},
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{batchv1.JobNameLabel: job.Name},
			},
		},
		OwnerReferences: []metav1.OwnerReference{
			*metav1.NewControllerRef(job, batchv1.SchemeGroupVersion.WithKind("Job")),
		},
	}
	return pdb
}

// GetPDBConfig returns a standard PodDisruptionBudget configuration
func GetPDBConfig(componentName string, namespace string) *v1.PodDisruptionBudget {
	pdb := &v1.PodDisruptionBudget{
		Kind:       "PodDisruptionBudget",
		APIVersion: "policy/v1",
		Name:       GetPDBName(componentName),
		Namespace:  namespace,
		Labels:     map[string]string{kube.RadixComponentLabel: componentName},
		Spec: v1.PodDisruptionBudgetSpec{
			MinAvailable: &intstr.IntOrString{
				IntVal: 1,
			},
			Selector: &metav1.LabelSelector{
				MatchLabels: map[string]string{kube.RadixComponentLabel: componentName},
			},
		},
	}
	return pdb
}
