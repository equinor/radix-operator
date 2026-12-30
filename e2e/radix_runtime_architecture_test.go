package e2e

import (
	"context"
	"runtime"
	"testing"
	"time"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/util/wait"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// TestRuntimeArchitectureResolution deploys components and jobs exercising defaultArchitecture,
// explicit amd64/arm64 architecture selection, and environmentConfig runtime overrides, and verifies
// that the RadixDeployment records the resolved Runtime.Architecture, each resulting Kubernetes
// Deployment receives the matching architecture template's nodeSelector, and host-architecture pods
// start and become ready.
func TestRuntimeArchitectureResolution(t *testing.T) {
	t.Parallel()
	c := getClient(t)
	const (
		appName        = "runtime-architecture-test"
		envName        = "dev"
		startupTimeout = 5 * time.Minute
	)

	activeRD := deployToEnvironmentThroughPipeline(t, c, appName, envName)
	envNamespace := activeRD.Namespace

	componentScenarios := map[string]struct {
		componentName string
		expectedArch  string
		expectPodUp   bool
	}{
		"default architecture resolves to host architecture": {
			componentName: "comp-default",
			expectedArch:  runtime.GOARCH,
			expectPodUp:   true,
		},
		"explicit host architecture schedules and runs": {
			componentName: "comp-explicit-host",
			expectedArch:  runtime.GOARCH,
			expectPodUp:   true,
		},
		"explicit amd64 architecture uses amd64 template": {
			componentName: "comp-amd64",
			expectedArch:  "amd64",
		},
		"explicit arm64 architecture uses arm64 template": {
			componentName: "comp-arm64",
			expectedArch:  "arm64",
		},
		"environmentConfig runtime architecture overrides component architecture": {
			componentName: "comp-env-override",
			expectedArch:  "arm64",
		},
	}

	for name, sc := range componentScenarios {
		t.Run(name, func(t *testing.T) {
			rdComp := activeRD.GetComponentByName(sc.componentName)
			require.NotNil(t, rdComp, "component %s should exist on active RadixDeployment", sc.componentName)
			assert.Equal(t, &radixv1.Runtime{Architecture: sc.expectedArch}, rdComp.Runtime)

			depl := &appsv1.Deployment{}
			require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: envNamespace, Name: sc.componentName}, depl))

			assert.Equal(t, map[string]string{
				corev1.LabelArchStable: sc.expectedArch,
				corev1.LabelOSStable:   "linux",
			}, depl.Spec.Template.Spec.NodeSelector)

			if sc.expectPodUp {
				require.NoError(t, wait.PollUntilContextTimeout(t.Context(), 2*time.Second, startupTimeout, true, func(ctx context.Context) (bool, error) {
					ok, _ := checkDeploymentPods(ctx, c, envNamespace, sc.componentName, -1)
					return ok, nil
				}), "pods for %s should be running and ready: %s", sc.componentName, describeDeploymentPods(t.Context(), c, envNamespace, sc.componentName))
			}
		})
	}

	jobScenarios := map[string]struct {
		jobName      string
		expectedArch string
	}{
		"job without runtime gets default architecture on RadixDeployment": {
			jobName:      "job-default",
			expectedArch: runtime.GOARCH,
		},
		"job with explicit arm64 architecture keeps it on RadixDeployment": {
			jobName:      "job-arm64",
			expectedArch: "arm64",
		},
	}

	for name, sc := range jobScenarios {
		t.Run(name, func(t *testing.T) {
			rdJob := activeRD.GetJobComponentByName(sc.jobName)
			require.NotNil(t, rdJob, "job %s should exist on active RadixDeployment", sc.jobName)
			assert.Equal(t, &radixv1.Runtime{Architecture: sc.expectedArch}, rdJob.Runtime)
		})
	}
}
