package wait

import (
	"context"
	"testing"
	"time"

	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonfake "github.com/tektoncd/pipeline/pkg/client/clientset/versioned/fake"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	knativeApis "knative.dev/pkg/apis"
	duckv1 "knative.dev/pkg/apis/duck/v1"
)

func Test_PipelineRunsCompletionWaiter_SucceededAndFailedConditions(t *testing.T) {
	const appName = "any-app"
	namespace := utils.GetAppNamespace(appName)

	tests := map[string]struct {
		conditionStatus corev1.ConditionStatus
		message         string
		expectError     bool
	}{
		"succeeded condition returns no error": {
			conditionStatus: corev1.ConditionTrue,
			message:         "all tasks completed",
			expectError:     false,
		},
		"failed condition returns error": {
			conditionStatus: corev1.ConditionFalse,
			message:         "task build failed",
			expectError:     true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			run := &pipelinev1.PipelineRun{Name: "run1", Namespace: namespace}
			tektonClient := tektonfake.NewSimpleClientset(run.DeepCopy())
			pipelineInfo := &model.PipelineInfo{PipelineArguments: model.PipelineArguments{AppName: appName}}

			done := make(chan error, 1)
			go func() {
				done <- NewPipelineRunsCompletionWaiter(tektonClient).Wait(map[string]*pipelinev1.PipelineRun{run.Name: run}, pipelineInfo)
			}()

			completedRun := run.DeepCopy()
			completedRun.Status.CompletionTime = &metav1.Time{Time: time.Now()}
			completedRun.Status.Status = duckv1.Status{Conditions: duckv1.Conditions{
				{Type: knativeApis.ConditionSucceeded, Status: test.conditionStatus, Message: test.message},
			}}

			// Update repeatedly since the informer may not have started watching when the first update is sent
			ticker := time.NewTicker(50 * time.Millisecond)
			defer ticker.Stop()
			timeout := time.After(10 * time.Second)
			for {
				select {
				case err := <-done:
					if test.expectError {
						assert.ErrorContains(t, err, "PipelineRun failed: "+test.message)
					} else {
						assert.NoError(t, err)
					}
					return
				case <-ticker.C:
					_, err := tektonClient.TektonV1().PipelineRuns(namespace).UpdateStatus(context.Background(), completedRun, metav1.UpdateOptions{})
					require.NoError(t, err)
				case <-timeout:
					require.FailNow(t, "timed out waiting for pipeline run completion")
				}
			}
		})
	}
}
