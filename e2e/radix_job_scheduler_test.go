package e2e

import (
	"context"
	"testing"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TestJobSchedulerAndAuxStartup deploys a job component through the pipeline runner using the
// jobSchedulerTemplate and jobAuxTemplate overlays from the Helm values, and verifies that both
// the job-scheduler and job-aux pods start, become ready, and stay stable without crash looping.
func TestJobSchedulerAndAuxStartup(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		appName         = "job-scheduler-test"
		envName         = "dev"
		jobName         = "compute"
		startupTimeout  = 5 * time.Minute
		stabilityPeriod = 15 * time.Second
	)

	activeRD := deployToEnvironmentThroughPipeline(t, c, appName, envName)
	envNamespace := activeRD.Namespace

	jobAuxName := defaults.GetJobAuxKubeDeployName(jobName)
	deployments := []string{jobName, jobAuxName}

	for _, name := range deployments {
		require.NoError(t, wait.PollUntilContextTimeout(t.Context(), 2*time.Second, startupTimeout, true, func(ctx context.Context) (bool, error) {
			ok, _ := checkDeploymentPods(ctx, c, envNamespace, name, -1)
			return ok, nil
		}), "pods for %s should be running and ready: %s", name, describeDeploymentPods(t.Context(), c, envNamespace, name))
	}

	svc := &corev1.Service{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: envNamespace, Name: jobName}, svc), "job-scheduler service should exist")
	assert.Equal(t, map[string]string{
		kube.RadixComponentLabel:         jobName,
		kube.RadixPodIsJobSchedulerLabel: "true",
	}, svc.Spec.Selector)

	// Make sure both pods stay up and do not end up in CrashLoopBackOff.
	time.Sleep(stabilityPeriod)
	for _, name := range deployments {
		ok, msg := checkDeploymentPods(t.Context(), c, envNamespace, name, 0)
		assert.True(t, ok, "pods for %s should be stable: %s", name, msg)
	}
}
