package job

import (
	"context"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func (s *RadixJobTestSuite) TestCreatePipelineJob_CreatesPDBOwnedByJob() {
	ctx := context.Background()

	// sync job
	rj, _, err := s.applyJobWithSync(utils.ARadixRegistration(), utils.ARadixBuildDeployJob().WithJobName("any-name").WithGitRef("master").WithGitRefType(string(radixv1.GitRefBranch)), s.cfg)
	s.Require().NoError(err)

	pdb, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(rj.Namespace).Get(ctx, utils.GetJobPDBName(rj.Name), metav1.GetOptions{})
	s.Require().NoError(err)

	// assert selector targets the jobs pods
	s.Require().NotNil(pdb.Spec.Selector)
	s.Equal(map[string]string{batchv1.JobNameLabel: rj.Name}, pdb.Spec.Selector.MatchLabels)
	s.Equal(map[string]string{kube.IsJobPodDisruptionBudgetLabel: "true"}, pdb.Labels)

	s.Require().NotNil(pdb.Spec.MinAvailable)
	s.Equal(intstr.FromInt32(1), *pdb.Spec.MinAvailable)

	// The job owns the pdb. UID not assigned by fake client, and is not compared
	s.Require().Len(pdb.OwnerReferences, 1)
	s.Equal(metav1.OwnerReference{
		APIVersion:         "batch/v1",
		Kind:               "Job",
		Name:               rj.Name,
		Controller:         new(true),
		BlockOwnerDeletion: new(true),
	}, pdb.OwnerReferences[0])

}

func (s *RadixJobTestSuite) TestCreatePipelineJob_PDBAlreadyExists_ReturnsNoError() {
	ctx := context.Background()

	appName := "any-app"
	jobName := "any-job"
	nameSpace := utils.GetAppNamespace(appName)

	// The pipeline Job gets the RadixJob's name, so the PDB created for it has the same name as this one
	existingJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{Name: jobName, Namespace: nameSpace},
	}
	_, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(nameSpace).Create(ctx, utils.GetJobPDBConfig(existingJob), metav1.CreateOptions{})
	s.Require().NoError(err)

	// The sync creates the Job and hits AlreadyExists when creating its PDB. That must not fail the sync
	_, _, err = s.applyJobWithSync(utils.ARadixRegistration(), utils.ARadixBuildDeployJob().WithAppName(appName).WithJobName(jobName).WithGitRef("master").WithGitRefType(string(radixv1.GitRefBranch)), s.cfg)
	s.Require().NoError(err)

	// Still exactly one PDB, so no second one was created
	pdbs, err := s.kubeClient.PolicyV1().PodDisruptionBudgets(nameSpace).List(ctx, metav1.ListOptions{})
	s.Require().NoError(err)
	s.Require().Len(pdbs.Items, 1)
	s.Equal(utils.GetJobPDBName(jobName), pdbs.Items[0].Name)
}
