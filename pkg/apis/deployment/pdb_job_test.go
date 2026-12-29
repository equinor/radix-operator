package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
)

func TestObjectSynced_JobPDB_IsNotGarbageCollected(t *testing.T) {
	tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, _, certClient := SetupTest(t)

	anyAppName := "anyappname"
	anyEnvironmentName := "test"
	componentOneName := "componentOneName"
	envNamespace := utils.GetEnvironmentNamespace(anyAppName, anyEnvironmentName)

	batchJobName := "batchJobName"
	batchJobUID := types.UID("batchJobUID")

	// Sync an RD so the environment namespace and the component's own PDB exist
	_, err := ApplyDeploymentWithSync(tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(componentOneName).
				WithPort("http", 8080).
				WithPublicPort("http").
				WithDNSAppAlias(true).
				WithReplicas(new(10)),
		))
	assert.NoError(t, err)

	// Add a Job PDB to the env namespace. It has no radix-component label, like the ones the batch syncer will create
	batchJob := &batchv1.Job{ObjectMeta: metav1.ObjectMeta{
		Name:      batchJobName,
		Namespace: envNamespace,
		UID:       types.UID(batchJobUID),
	}}
	batchJobPdb := utils.GetJobPDBConfig(batchJob)

	_, err = client.PolicyV1().PodDisruptionBudgets(envNamespace).Create(context.Background(), batchJobPdb, metav1.CreateOptions{})
	assert.NoError(t, err)

	// Sync again. The PDB cleanup runs here and must neither fail on nor delete the Job PDB
	_, err = ApplyDeploymentWithSync(tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(componentOneName).
				WithPort("http", 8080).
				WithPublicPort("http").
				WithDNSAppAlias(true).
				WithReplicas(new(10)),
		))
	require.NoError(t, err)

	// The Job PDB still exists
	_, err = client.PolicyV1().PodDisruptionBudgets(envNamespace).Get(context.Background(), utils.GetJobPDBName(batchJobName), metav1.GetOptions{})
	assert.NoError(t, err)
}

func TestObjectSynced_ComponentPDBWithoutComponent_IsStillGarbageCollected(t *testing.T) {
	tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, _, certClient := SetupTest(t)

	anyAppName := "anyappname"
	anyEnvironmentName := "test"
	componentOneName := "componentOneName"
	componentTwoName := "componentTwoName"
	envNamespace := utils.GetEnvironmentNamespace(anyAppName, anyEnvironmentName)

	componentOne := utils.NewDeployComponentBuilder().WithName(componentOneName).WithPort("http", 8080).WithReplicas(new(10))
	componentTwo := utils.NewDeployComponentBuilder().WithName(componentTwoName).WithPort("http", 8080).WithReplicas(new(10))

	// Guards that the Job PDB skip in pdb.go is not too broad: normal component PDBs are still cleaned up.
	// Both components get a component PDB
	_, err := ApplyDeploymentWithSync(tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(componentOne, componentTwo))
	require.NoError(t, err)
	pdbs, err := client.PolicyV1().PodDisruptionBudgets(envNamespace).List(context.Background(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, pdbs.Items, 2)

	// Remove component one from the RD
	_, err = ApplyDeploymentWithSync(tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(componentTwo))
	require.NoError(t, err)

	// Only component two's PDB remains
	pdbs, err = client.PolicyV1().PodDisruptionBudgets(envNamespace).List(context.Background(), metav1.ListOptions{})
	require.NoError(t, err)
	require.Len(t, pdbs.Items, 1)
	assert.Equal(t, utils.GetPDBName(componentTwoName), pdbs.Items[0].Name)
}
