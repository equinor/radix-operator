package e2e

import (
	"testing"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	policyv1 "k8s.io/api/policy/v1"
	apierrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TestPipelineJobsHavePDB runs a deploy pipeline and verifies that the pipeline Job (created by the operator)
// gets a PodDisruptionBudget in the app namespace. This also verifies the radix-pipeline RBAC for creating PDBs
// against a real API server. The fixture has no component to build, so no build Job (and no build Job PDB) is created.
// The radixconfig is in testdata/gitserver/repos/equinor/job-pdb-test.git.
func TestPipelineJobsHavePDB(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		appName = "job-pdb-test"
		envName = "dev"
		// deployToEnvironmentThroughPipeline names the RadixJob, and the operator names the kube Job after it
		pipelineJobName = "deploy-" + envName
	)

	deployToEnvironmentThroughPipeline(t, c, appName, envName)
	appNamespace := appName + "-app"

	// List all PDBs in the namespace that carry the Job PDB label
	pdbs := &policyv1.PodDisruptionBudgetList{}
	require.NoError(t, c.List(t.Context(), pdbs, client.InNamespace(appNamespace), client.MatchingLabels{kube.IsJobPodDisruptionBudgetLabel: "true"}))
	require.Len(t, pdbs.Items, 1, "only the pipeline Job should have a PDB in %s", appNamespace)
	assert.Equal(t, utils.GetJobPDBName(pipelineJobName), pdbs.Items[0].Name)

	assertJobPDB(t, c, appNamespace, pipelineJobName)
}

// TestBatchJobPDBFollowsSafeToRestart creates batch jobs through a RadixBatch and verifies that only jobs that are
// not safe to restart get a PodDisruptionBudget, and that the PDB is removed when the job is stopped.
func TestBatchJobPDBFollowsSafeToRestart(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		appName      = "job-pdb-batch-test"
		jobComponent = "compute"
		batchName    = "batch-1"
		// batchSafeToRestartJobThreshold in the operator Helm chart (72h)
		safeToRestartThresholdSeconds = 259200
	)

	// Each batch job resolves safeToRestart differently, see isSafeToRestart in pkg/apis/batch/kubejob.go
	tests := []struct {
		jobName          string
		safeToRestart    *bool
		timeLimitSeconds *int64
		expectPDB        bool
	}{
		{jobName: "not-safe", safeToRestart: new(false), expectPDB: true},
		{jobName: "safe", safeToRestart: new(true), expectPDB: false},
		{jobName: "short-limit", timeLimitSeconds: new(int64(60)), expectPDB: true},
		{jobName: "long-limit", timeLimitSeconds: new(int64(safeToRestartThresholdSeconds)), expectPDB: false},
	}

	jobs := make([]v1.RadixBatchJob, 0, len(tests))
	for _, tt := range tests {
		jobs = append(jobs, v1.RadixBatchJob{Name: tt.jobName, SafeToRestart: tt.safeToRestart, TimeLimitSeconds: tt.timeLimitSeconds})
	}
	envNamespace, batch := createBatchForJobPDBTest(t, c, appName, jobComponent, batchName, jobs)

	// The operator creates the kube Job and its PDB in the same sync, named <batch name>-<batch job name>
	for _, tt := range tests {
		kubeJobName := batchName + "-" + tt.jobName
		require.EventuallyWithT(t, func(collect *assert.CollectT) {
			assert.NoError(collect, c.Get(t.Context(), client.ObjectKey{Namespace: envNamespace, Name: kubeJobName}, &batchv1.Job{}))
		}, 2*time.Minute, time.Second, "kube Job %s should be created", kubeJobName)

		if tt.expectPDB {
			require.EventuallyWithT(t, func(collect *assert.CollectT) {
				assert.NoError(collect, c.Get(t.Context(), client.ObjectKey{Namespace: envNamespace, Name: utils.GetJobPDBName(kubeJobName)}, &policyv1.PodDisruptionBudget{}))
			}, 30*time.Second, time.Second, "PDB for %s should be created", kubeJobName)
			assertJobPDB(t, c, envNamespace, kubeJobName)
		} else {
			requireNoJobPDB(t, c, envNamespace, kubeJobName)
		}
	}

	// Stopping a job deletes its kube Job, and the PDB is garbage collected through the owner reference
	require.NoError(t, retry.RetryOnConflict(retry.DefaultRetry, func() error {
		current := &v1.RadixBatch{}
		if err := c.Get(t.Context(), client.ObjectKeyFromObject(batch), current); err != nil {
			return err
		}
		for i := range current.Spec.Jobs {
			if current.Spec.Jobs[i].Name == "not-safe" {
				current.Spec.Jobs[i].Stop = new(true)
			}
		}
		return c.Update(t.Context(), current)
	}), "should stop the batch job")
	waitForJobPDBDeleted(t, c, envNamespace, batchName+"-not-safe")
}

// TestPDBBlocksEvictionOfJobPod evicts the pods of two batch jobs through the Eviction API, which is what a node drain
// does for each pod, and verifies that the pod of a job with a PDB is not evicted (429) while the other one is.
// Nodes are not cordoned or drained, so other tests running on the same cluster are not affected.
func TestPDBBlocksEvictionOfJobPod(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		appName      = "job-pdb-evict-test"
		jobComponent = "compute"
		batchName    = "batch-1"
	)

	jobs := []v1.RadixBatchJob{
		{Name: "protected", SafeToRestart: new(false)},
		{Name: "restartable", SafeToRestart: new(true)},
	}
	envNamespace, _ := createBatchForJobPDBTest(t, c, appName, jobComponent, batchName, jobs)

	protectedJob, restartableJob := batchName+"-protected", batchName+"-restartable"
	protectedPod := waitForJobPodReady(t, c, envNamespace, protectedJob)
	restartablePod := waitForJobPodReady(t, c, envNamespace, restartableJob)

	// The PDB only blocks evictions when the disruption controller has counted the healthy pod
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		pdb := &policyv1.PodDisruptionBudget{}
		if assert.NoError(collect, c.Get(t.Context(), client.ObjectKey{Namespace: envNamespace, Name: utils.GetJobPDBName(protectedJob)}, pdb)) {
			assert.EqualValues(collect, 1, pdb.Status.CurrentHealthy)
			assert.EqualValues(collect, 0, pdb.Status.DisruptionsAllowed)
		}
	}, time.Minute, time.Second, "PDB for %s should allow no disruptions", protectedJob)

	err := evictPod(t, c, protectedPod)
	require.Error(t, err, "eviction of the pod of the protected job should be rejected")
	assert.True(t, apierrors.IsTooManyRequests(err), "eviction should be rejected with 429 Too Many Requests, got: %v", err)
	stillRunning := &corev1.Pod{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(protectedPod), stillRunning))
	assert.Nil(t, stillRunning.DeletionTimestamp, "the pod of the protected job should not be terminating")

	require.NoError(t, evictPod(t, c, restartablePod), "eviction of the pod of the job without PDB should be accepted")
}

// createBatchForJobPDBTest registers appName with a job component, creates a RadixBatch with jobs, and returns
// the environment namespace and the RadixBatch. The kube Jobs of the batch are named <batchName>-<job name>.
func createBatchForJobPDBTest(t *testing.T, c client.Client, appName, jobComponent, batchName string, jobs []v1.RadixBatchJob) (string, *v1.RadixBatch) {
	t.Helper()
	envNamespace := setupVolumeTestApp(t, c, appName, "container1")
	rd := createVolumeTestRadixDeploymentWithSpec(t, c, appName, envNamespace, "rd-1", nil, []v1.RadixDeployJobComponent{{
		Name:      jobComponent,
		Image:     volumeTestImage,
		RunAsUser: new(int64(101)),
		Runtime:   volumeTestRuntime(),
		Resources: volumeTestResurces(),
		Command:   []string{"sh", "-c", "sleep 100000"},
	}})
	waitForActiveRadixDeployment(t, c, envNamespace, rd.Name)

	// Labels as set by the job scheduler; the operator only syncs RadixBatches with the radix-app label
	batch := &v1.RadixBatch{
		Name: batchName, Namespace: envNamespace,
		Labels: radixlabels.Merge(radixlabels.ForApplicationName(appName), radixlabels.ForComponentName(jobComponent), radixlabels.ForBatchType(kube.RadixBatchTypeJob)),
		Spec: v1.RadixBatchSpec{
			RadixDeploymentJobRef: v1.RadixDeploymentJobComponentSelector{LocalObjectReference: v1.LocalObjectReference{Name: rd.Name}, Job: jobComponent},
			Jobs:                  jobs,
		},
	}
	require.NoError(t, c.Create(t.Context(), batch), "should create RadixBatch")
	return envNamespace, batch
}

// waitForJobPodReady waits for the pod of kube Job jobName to be running and ready.
func waitForJobPodReady(t *testing.T, c client.Client, namespace, jobName string) *corev1.Pod {
	t.Helper()
	var readyPod *corev1.Pod
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		pods := &corev1.PodList{}
		if !assert.NoError(collect, c.List(t.Context(), pods, client.InNamespace(namespace), client.MatchingLabels{batchv1.JobNameLabel: jobName})) {
			return
		}
		if assert.Len(collect, pods.Items, 1) && assert.True(collect, isPodReady(&pods.Items[0])) {
			readyPod = &pods.Items[0]
		}
	}, 3*time.Minute, 2*time.Second, "the pod of Job %s should be ready", jobName)
	return readyPod
}

// evictPod evicts the pod through the Eviction API, as a node drain does, and returns the API server response.
func evictPod(t *testing.T, c client.Client, pod *corev1.Pod) error {
	t.Helper()
	eviction := &policyv1.Eviction{ObjectMeta: metav1.ObjectMeta{Name: pod.Name, Namespace: pod.Namespace}}
	return c.SubResource("eviction").Create(t.Context(), pod, eviction)
}

// assertJobPDB requires that the PDB protecting kube Job jobName exists in namespace with minAvailable 1,
// a selector on the Job name label, and the Job as controller owner.
func assertJobPDB(t *testing.T, c client.Client, namespace, jobName string) *policyv1.PodDisruptionBudget {
	t.Helper()
	pdb := &policyv1.PodDisruptionBudget{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: utils.GetJobPDBName(jobName)}, pdb), "PDB for Job %s should exist", jobName)

	require.NotNil(t, pdb.Spec.MinAvailable)
	assert.Equal(t, 1, pdb.Spec.MinAvailable.IntValue(), "minAvailable should be 1")
	require.NotNil(t, pdb.Spec.Selector)
	assert.Equal(t, map[string]string{batchv1.JobNameLabel: jobName}, pdb.Spec.Selector.MatchLabels)

	kubeJob := &batchv1.Job{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: jobName}, kubeJob))
	require.Len(t, pdb.OwnerReferences, 1)
	owner := pdb.OwnerReferences[0]
	assert.Equal(t, "Job", owner.Kind)
	assert.Equal(t, jobName, owner.Name)
	assert.Equal(t, kubeJob.UID, owner.UID, "the PDB should be owned by the current Job")
	require.NotNil(t, owner.Controller)
	assert.True(t, *owner.Controller)
	return pdb
}

// requireNoJobPDB requires that no PDB exists for kube Job jobName in namespace.
// The PDB is created right after the Job, so the check must hold for a while to be meaningful.
func requireNoJobPDB(t *testing.T, c client.Client, namespace, jobName string) {
	t.Helper()
	pdbName := utils.GetJobPDBName(jobName)
	require.Never(t, func() bool {
		err := c.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: pdbName}, &policyv1.PodDisruptionBudget{})
		return !apierrors.IsNotFound(err)
	}, 3*time.Second, 500*time.Millisecond, "PDB %s should not exist", pdbName)
}

// waitForJobPDBDeleted waits until the PDB for kube Job jobName is gone (garbage collected after the Job is deleted).
func waitForJobPDBDeleted(t *testing.T, c client.Client, namespace, jobName string) {
	t.Helper()
	pdbName := utils.GetJobPDBName(jobName)
	require.EventuallyWithT(t, func(collect *assert.CollectT) {
		err := c.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: pdbName}, &policyv1.PodDisruptionBudget{})
		assert.True(collect, apierrors.IsNotFound(err), "PDB %s should be deleted, got: %v", pdbName, err)
	}, time.Minute, time.Second, "PDB %s should be garbage collected", pdbName)
}
