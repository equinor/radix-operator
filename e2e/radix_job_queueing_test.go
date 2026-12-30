package e2e

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/oklog/ulid/v2"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"k8s.io/client-go/util/retry"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	queueTestTimeout         = 60 * time.Second
	queueTestPollInterval    = 200 * time.Millisecond
	queueTestCreationSpacing = 1100 * time.Millisecond
)

// TestRadixJobQueueingOrder verifies the operator's job queueing and execution order:
//   - An apply-config job conflicts with every other job, so build-deploy jobs created while it is
//     active are queued behind it.
//   - Once the apply-config job finishes, build-deploy jobs are released and executed in creation
//     order, with jobs targeting the same environment running one at a time while jobs targeting
//     different environments are independent.
func TestRadixJobQueueingOrder(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	appName := "queue-order-test"

	readyCtx, cancelReady := context.WithTimeout(t.Context(), queueTestTimeout)
	defer cancelReady()
	require.NoError(t, WaitForDeploymentReady(readyCtx, c, "radix-system", "radix-operator"), "radix-operator deployment should be ready")

	appNamespace := createRadixRegistrationAndNamespaceForTest(t, c, appName)
	require.NoError(t, waitForSecret(t.Context(), c, appNamespace, defaults.GitPrivateKeySecretName, queueTestTimeout),
		"registration secret %s should be created in %s", defaults.GitPrivateKeySecretName, appNamespace)

	// RadixApplication mapping branch "dev" -> environment "dev" and branch "prod" -> environment "prod".
	ra := &v1.RadixApplication{
		Name: appName, Namespace: appNamespace,
		Spec: v1.RadixApplicationSpec{
			Environments: []v1.Environment{
				{Name: "dev", Build: v1.EnvBuild{From: "dev"}},
				{Name: "prod", Build: v1.EnvBuild{From: "prod"}},
			},
		},
	}
	require.NoError(t, c.Create(t.Context(), ra), "should create RadixApplication")

	// Wait for pipeline RBAC before creating jobs. Without this RoleBinding, the pipeline service
	// account may fail fast with forbidden errors and the job might never leave the initial state.
	require.NoError(t, waitForPipelineRBAC(t.Context(), c, appNamespace, queueTestTimeout), "pipeline RBAC should be provisioned in %s", appNamespace)

	const (
		applyJob = "j-apply-config"
		devJob1  = "j-dev-1"
		prodJob1 = "j-prod-1"
		devJob2  = "j-dev-2"
	)

	createApplyConfigJob := func(name string) {
		rj := &v1.RadixJob{
			Name: name, Namespace: appNamespace,
			Spec: v1.RadixJobSpec{AppName: appName, PipeLineType: v1.ApplyConfig},
		}
		require.NoError(t, c.Create(t.Context(), rj), "should create apply-config job %s", name)
	}
	createBuildDeployJob := func(name, branch string) {
		rj := &v1.RadixJob{
			Name: name, Namespace: appNamespace,
			Spec: v1.RadixJobSpec{
				AppName:      appName,
				PipeLineType: v1.BuildDeploy,
				Build:        v1.RadixBuildSpec{Branch: branch, GitRef: branch, GitRefType: v1.GitRefBranch}, //nolint:staticcheck
			},
		}
		require.NoError(t, c.Create(t.Context(), rj), "should create build-deploy job %s", name)
	}

	// --- Phase 1: create the apply-config job, then the build-deploy jobs ---

	// Create the apply-config job and wait until the operator has started processing it (it has
	// left the empty/queued state). An apply-config job conflicts with every other job, so
	// build-deploy jobs created afterwards run after it. We accept any started state (including an
	// already-finished one) because the apply-config pipeline can complete very quickly.
	createApplyConfigJob(applyJob)
	require.NoError(t, waitForJobCount(t.Context(), c, appNamespace, 1, queueTestTimeout),
		"apply-config RadixJob object should be created in %s", appNamespace)

	// Create build-deploy jobs across both environments while the apply-config job is active.
	// Space creations > 1s apart so the jobs get distinct (second-precision) CreationTimestamps,
	// which the operator uses to determine execution order. We don't assert the transient queued
	// state here (the apply-config job may finish quickly); the execution order is verified below.
	createBuildDeployJob(devJob1, "dev")
	time.Sleep(queueTestCreationSpacing)
	createBuildDeployJob(prodJob1, "prod")
	time.Sleep(queueTestCreationSpacing)
	createBuildDeployJob(devJob2, "dev")

	require.NoError(t, waitForJobCount(t.Context(), c, appNamespace, 4, queueTestTimeout),
		"all RadixJob objects should be created in %s", appNamespace)

	cond, err := waitForJobCondition(t.Context(), c, appNamespace, applyJob, hasStartedCondition, queueTestTimeout)
	require.NoError(t, err, "apply-config job should start, last condition: %s", cond)

	// --- Phase 2: jobs are released and executed in the correct order ---

	// Drain the queue: stop whichever job is active to advance to the next one, recording the order
	// in which jobs leave the queued state. This is robust regardless of whether the underlying
	// pipeline pods run to completion or are stopped.
	buildJobs := map[string]bool{devJob1: true, prodJob1: true, devJob2: true}
	activationOrder := []string{applyJob}
	activated := map[string]bool{applyJob: true}

	drainErr := wait.PollUntilContextTimeout(t.Context(), queueTestPollInterval, queueTestTimeout, true, func(ctx context.Context) (bool, error) {
		jobs := &v1.RadixJobList{}
		if err := c.List(ctx, jobs, client.InNamespace(appNamespace)); err != nil {
			return false, nil
		}

		for i := range jobs.Items {
			j := &jobs.Items[i]
			// A job has been activated once it leaves the empty/queued state.
			if buildJobs[j.Name] && !activated[j.Name] && j.Status.Condition != "" && j.Status.Condition != v1.JobQueued {
				activated[j.Name] = true
				activationOrder = append(activationOrder, j.Name)
				t.Logf("job %s activated (condition %s)", j.Name, j.Status.Condition)
			}
		}

		// Stop any active job so the next queued job is promoted.
		for i := range jobs.Items {
			j := &jobs.Items[i]
			if isActiveCondition(j.Status.Condition) && !j.Spec.Stop {
				if err := setJobStop(ctx, c, appNamespace, j.Name); err != nil {
					return false, nil
				}
			}
		}

		return len(activated) == len(buildJobs)+1, nil
	})
	require.NoError(t, drainErr, "all build-deploy jobs should be activated, order so far: %v", activationOrder)

	// The apply-config job runs before all build-deploy jobs.
	require.Equal(t, applyJob, activationOrder[0], "apply-config job should run first, order: %v", activationOrder)

	// All build-deploy jobs were eventually executed.
	assert.Contains(t, activationOrder, devJob1, "order: %v", activationOrder)
	assert.Contains(t, activationOrder, prodJob1, "order: %v", activationOrder)
	assert.Contains(t, activationOrder, devJob2, "order: %v", activationOrder)

	// Jobs targeting the same environment run in creation order: the older "dev" job runs before
	// the newer "dev" job.
	assert.Less(t, indexOf(activationOrder, devJob1), indexOf(activationOrder, devJob2),
		"the older dev job (%s) should run before the newer dev job (%s), order: %v", devJob1, devJob2, activationOrder)
}

// TestRadixJobDeletionPromotesQueuedJob verifies that deleting a running RadixJob wakes up the
// next queued job targeting the same environment.
func TestRadixJobDeletionPromotesQueuedJob(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	appName := "queue-delete-" + strings.ToLower(ulid.Make().String()[:8])

	appNamespace := createRadixRegistrationAndNamespaceForTest(t, c, appName)
	require.NoError(t, waitForSecret(t.Context(), c, appNamespace, defaults.GitPrivateKeySecretName, queueTestTimeout),
		"registration secret %s should be created in %s", defaults.GitPrivateKeySecretName, appNamespace)

	ra := &v1.RadixApplication{
		Name: appName, Namespace: appNamespace,
		Spec: v1.RadixApplicationSpec{
			Environments: []v1.Environment{{Name: "dev", Build: v1.EnvBuild{From: "main"}}},
		},
	}
	require.NoError(t, c.Create(t.Context(), ra), "should create RadixApplication")
	require.NoError(t, waitForPipelineRBAC(t.Context(), c, appNamespace, queueTestTimeout),
		"pipeline RBAC should be provisioned in %s", appNamespace)

	const blockerJobName = "stuck-first"
	blockerKubeJob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      blockerJobName,
			Namespace: appNamespace,
			Labels:    map[string]string{kube.RadixJobNameLabel: blockerJobName},
		},
		Spec: batchv1.JobSpec{
			Template: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					RestartPolicy: corev1.RestartPolicyNever,
					Containers: []corev1.Container{{
						Name:  "pause",
						Image: "registry.k8s.io/pause:3.10",
					}},
				},
			},
		},
	}
	require.NoError(t, c.Create(t.Context(), blockerKubeJob), "should create the running blocker Kubernetes Job")
	require.NoError(t, wait.PollUntilContextTimeout(t.Context(), queueTestPollInterval, queueTestTimeout, true, func(ctx context.Context) (bool, error) {
		job := &batchv1.Job{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: appNamespace, Name: blockerJobName}, job); err != nil {
			return false, nil
		}
		return job.Status.Active > 0, nil
	}), "blocker Kubernetes Job should have an active pod")

	createBuildDeployJob := func(name string) *v1.RadixJob {
		rj := &v1.RadixJob{
			ObjectMeta: metav1.ObjectMeta{Name: name, Namespace: appNamespace},
			Spec: v1.RadixJobSpec{
				AppName:      appName,
				PipeLineType: v1.BuildDeploy,
				Build:        v1.RadixBuildSpec{Branch: "main", GitRef: "main", GitRefType: v1.GitRefBranch}, //nolint:staticcheck
			},
		}
		require.NoError(t, c.Create(t.Context(), rj), "should create build-deploy job %s", name)
		return rj
	}

	blockerRadixJob := createBuildDeployJob(blockerJobName)
	blockerCondition, err := waitForJobCondition(t.Context(), c, appNamespace, blockerJobName, func(condition v1.RadixJobCondition) bool {
		return condition == v1.JobRunning
	}, queueTestTimeout)
	require.NoError(t, err, "blocker RadixJob should be running, last condition: %s", blockerCondition)

	// Make the test Job behave like the pipeline Job created by the operator. Deleting its
	// RadixJob should then also garbage-collect the associated Kubernetes Job.
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: appNamespace, Name: blockerJobName}, blockerKubeJob))
	blockerKubeJob.OwnerReferences = []metav1.OwnerReference{{
		APIVersion: v1.SchemeGroupVersion.Identifier(),
		Kind:       v1.KindRadixJob,
		Name:       blockerRadixJob.Name,
		UID:        blockerRadixJob.UID,
		Controller: new(true),
	}}
	require.NoError(t, c.Update(t.Context(), blockerKubeJob), "should associate Kubernetes Job with blocker RadixJob")

	const queuedJobName = "queued-second"
	createBuildDeployJob(queuedJobName)
	queuedCondition, err := waitForJobCondition(t.Context(), c, appNamespace, queuedJobName, func(condition v1.RadixJobCondition) bool {
		return condition == v1.JobQueued
	}, queueTestTimeout)
	require.NoError(t, err, "second RadixJob should be queued behind the running blocker, last condition: %s", queuedCondition)

	// Let reconciliation of the queued state settle so an already-enqueued retry cannot mask a
	// missing wake-up on the RadixJob delete event.
	time.Sleep(queueTestCreationSpacing)
	require.NoError(t, c.Delete(t.Context(), blockerRadixJob), "should delete the running blocker RadixJob")
	condition, err := waitForJobCondition(t.Context(), c, appNamespace, queuedJobName, hasStartedCondition, queueTestTimeout)
	require.NoError(t, err, "queued RadixJob should be promoted after blocker deletion, last condition: %s", condition)

	require.NoError(t, wait.PollUntilContextTimeout(t.Context(), queueTestPollInterval, queueTestTimeout, true, func(ctx context.Context) (bool, error) {
		job := &batchv1.Job{}
		err := c.Get(ctx, client.ObjectKey{Namespace: appNamespace, Name: queuedJobName}, job)
		return err == nil, nil
	}), "promoted RadixJob should create its Kubernetes pipeline Job")
}

func isActiveCondition(cond v1.RadixJobCondition) bool {
	return cond == v1.JobWaiting || cond == v1.JobRunning
}

// hasStartedCondition reports whether the operator has started processing a job, i.e. it has left
// the initial empty or queued state (it is active or has already reached a terminal state).
func hasStartedCondition(cond v1.RadixJobCondition) bool {
	return cond != "" && cond != v1.JobQueued
}

func indexOf(s []string, v string) int {
	for i := range s {
		if s[i] == v {
			return i
		}
	}
	return -1
}

// waitForPipelineRBAC polls until the operator has created the radix-pipeline-app RoleBinding in
// the app namespace, which grants the radix-pipeline service account access to read
// RadixApplication and RadixJob resources during the pipeline run.
func waitForPipelineRBAC(ctx context.Context, c client.Client, namespace string, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(ctx, queueTestPollInterval, timeout, true, func(ctx context.Context) (bool, error) {
		rb := &rbacv1.RoleBinding{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: defaults.PipelineAppRoleName}, rb); err != nil {
			return false, nil
		}
		return true, nil
	})
}

// waitForJobCondition polls the RadixJob until its condition satisfies pred or the timeout elapses.
func waitForJobCondition(ctx context.Context, c client.Client, namespace, name string, pred func(v1.RadixJobCondition) bool, timeout time.Duration) (v1.RadixJobCondition, error) {
	var last v1.RadixJobCondition
	err := wait.PollUntilContextTimeout(ctx, queueTestPollInterval, timeout, true, func(ctx context.Context) (bool, error) {
		rj := &v1.RadixJob{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, rj); err != nil {
			return false, nil
		}
		last = rj.Status.Condition
		return pred(last), nil
	})
	return last, err
}

// waitForJobCount polls RadixJobs in a namespace until at least expected jobs exist.
func waitForJobCount(ctx context.Context, c client.Client, namespace string, expected int, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(ctx, queueTestPollInterval, timeout, true, func(ctx context.Context) (bool, error) {
		jobs := &v1.RadixJobList{}
		if err := c.List(ctx, jobs, client.InNamespace(namespace)); err != nil {
			return false, nil
		}
		return len(jobs.Items) >= expected, nil
	})
}

// waitForSecret polls until a Secret exists in the namespace.
func waitForSecret(ctx context.Context, c client.Client, namespace, name string, timeout time.Duration) error {
	return wait.PollUntilContextTimeout(ctx, queueTestPollInterval, timeout, true, func(ctx context.Context) (bool, error) {
		secret := &corev1.Secret{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, secret); err == nil {
			return true, nil
		}
		return false, nil
	})
}

// setJobStop sets the Stop flag on a RadixJob, retrying on conflict.
func setJobStop(ctx context.Context, c client.Client, namespace, name string) error {
	return retry.RetryOnConflict(retry.DefaultRetry, func() error {
		rj := &v1.RadixJob{}
		if err := c.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, rj); err != nil {
			return err
		}
		if rj.Spec.Stop {
			return nil
		}
		rj.Spec.Stop = true
		return c.Update(ctx, rj)
	})
}
