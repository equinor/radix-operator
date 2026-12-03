package jobs_test

import (
	"context"
	"fmt"
	"net/http"
	"testing"
	"time"

	certclientfake "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/fake"
	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/api-server/api/applications/models"
	"github.com/equinor/radix-operator/api-server/api/jobs"
	"github.com/equinor/radix-operator/api-server/api/jobs/defaults"
	jobmodels "github.com/equinor/radix-operator/api-server/api/jobs/models"
	controllertest "github.com/equinor/radix-operator/api-server/api/test"
	authnmock "github.com/equinor/radix-operator/api-server/api/utils/token/mock"
	"github.com/equinor/radix-operator/api-server/internal/pipelineservice"
	operatorDefaults "github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	operatorpipeline "github.com/equinor/radix-operator/pkg/apis/pipeline"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	commontest "github.com/equinor/radix-operator/pkg/apis/test"
	builders "github.com/equinor/radix-operator/pkg/apis/utils"
	radixclient "github.com/equinor/radix-operator/pkg/client/clientset/versioned"
	"github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	kedav2 "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonclientfake "github.com/tektoncd/pipeline/pkg/client/clientset/versioned/fake"
	"go.uber.org/mock/gomock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubernetes "k8s.io/client-go/kubernetes"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"knative.dev/pkg/apis"
	duckv1 "knative.dev/pkg/apis/duck/v1"
	secretsstorevclient "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned"
	secretproviderfake "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned/fake"
)

const (
	anyAppName      = "any-app"
	anyCloneURL     = "git@github.com:Equinor/any-app.git"
	anyBranch       = "master"
	anyPushCommitID = "4faca8595c5283a9d0f17a623b9255a0d9866a2e"
	anyPipelineName = string(v1.BuildDeploy)
	anyUser         = "a_user@equinor.com"
)

func setupTest(t *testing.T) (*commontest.Utils, *controllertest.TestUtils, kubernetes.Interface, radixclient.Interface, kedav2.Interface, secretsstorevclient.Interface, *certclientfake.Clientset, *tektonclientfake.Clientset) {
	// Setup
	kubeclient := kubefake.NewSimpleClientset() //nolint:staticcheck
	radixclient := fake.NewSimpleClientset()    //nolint:staticcheck
	kedaClient := kedafake.NewSimpleClientset()
	secretproviderclient := secretproviderfake.NewSimpleClientset()
	certClient := certclientfake.NewSimpleClientset()
	tektonClient := tektonclientfake.NewSimpleClientset() //nolint:staticcheck

	// commonTestUtils is used for creating CRDs
	commonTestUtils := commontest.NewTestUtils(kubeclient, radixclient, kedaClient, secretproviderclient)

	// controllerTestUtils is used for issuing HTTP request and processing responses
	mockValidator := authnmock.NewMockValidatorInterface(gomock.NewController(t))
	mockValidator.EXPECT().ValidateToken(gomock.Any(), gomock.Any()).AnyTimes().Return(controllertest.NewTestPrincipal(true), nil)
	controllerTestUtils := controllertest.NewTestUtils(kubeclient, radixclient, kedaClient, secretproviderclient, certClient, tektonClient, mockValidator, jobs.NewJobController())

	return &commonTestUtils, &controllerTestUtils, kubeclient, radixclient, kedaClient, secretproviderclient, certClient, tektonClient
}

func TestGetApplicationJob(t *testing.T) {
	scenarios := map[string]struct {
		useBuildCache         *bool
		overrideBuildCache    *bool
		refreshBuildCache     *bool
		pipelineRunStatus     *v1.RadixJobPipelineRunStatus
		expectedUseBuildCache *bool
		expectedCommitID      string
	}{
		"NoPipelineRunStatus": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(false),
			refreshBuildCache:     new(false),
			expectedUseBuildCache: nil,
			expectedCommitID:      anyPushCommitID,
		},
		"OverrideCacheEnabled": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(true),
			refreshBuildCache:     new(false),
			expectedUseBuildCache: nil,
			expectedCommitID:      anyPushCommitID,
		},
		"RefreshCacheEnabled": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(false),
			refreshBuildCache:     new(true),
			expectedUseBuildCache: nil,
			expectedCommitID:      anyPushCommitID,
		},
		"PipelineRunUsedBuildCache": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(false),
			refreshBuildCache:     new(false),
			pipelineRunStatus:     &v1.RadixJobPipelineRunStatus{UsedBuildCache: true},
			expectedUseBuildCache: new(true),
			expectedCommitID:      anyPushCommitID,
		},
		"PipelineRunNotUsedBuildCache": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(false),
			refreshBuildCache:     new(false),
			pipelineRunStatus:     &v1.RadixJobPipelineRunStatus{UsedBuildCache: false},
			expectedUseBuildCache: new(false),
			expectedCommitID:      anyPushCommitID,
		},
		"PipelineRunWithResolvedCommitID": {
			useBuildCache:         new(true),
			overrideBuildCache:    new(false),
			refreshBuildCache:     new(false),
			pipelineRunStatus:     &v1.RadixJobPipelineRunStatus{UsedBuildCache: true, ResolvedCommitID: "abc123def456"},
			expectedUseBuildCache: new(true),
			expectedCommitID:      "abc123def456",
		},
	}

	for name, ts := range scenarios {
		t.Run(name, func(t *testing.T) {
			// Setup
			commonTestUtils, controllerTestUtils, client, radixclient, _, _, _, _ := setupTest(t)

			_, err := commonTestUtils.ApplyRegistration(builders.ARadixRegistration().
				WithName(anyAppName).
				WithCloneURL(anyCloneURL))
			require.NoError(t, err)

			_, err = commonTestUtils.ApplyApplication(builders.
				NewRadixApplicationBuilder().
				WithAppName(anyAppName).
				WithEnvironment("dev", "master").
				WithBuildCache(ts.useBuildCache))
			require.NoError(t, err)

			anyPipeline, err := operatorpipeline.GetPipelineFromName(anyPipelineName)
			require.NoError(t, err, "Failed to get pipeline")
			svc := pipelineservice.PipelineService{RadixClient: radixclient}
			jobSummary, err := svc.TriggerPipelineBuildDeploy(context.Background(), anyAppName, false, models.PipelineParametersBuild{
				OverrideUseBuildCache: ts.overrideBuildCache,
				RefreshBuildCache:     ts.refreshBuildCache,
				CommitID:              anyPushCommitID,
				PushImage:             "true",
				TriggeredBy:           anyUser,
				Branch:                anyBranch, //nolint:staticcheck
				GitRef:                anyBranch,
			})

			require.NoError(t, err, "failed to start a pipeline job")
			_, err = createPipelinePod(client, builders.GetAppNamespace(anyAppName), jobSummary.Name)
			require.NoError(t, err, "failed to create a pipeline pod")

			if ts.pipelineRunStatus != nil {
				rj, err := radixclient.RadixV1().RadixJobs(builders.GetAppNamespace(anyAppName)).Get(context.Background(), jobSummary.Name, metav1.GetOptions{})
				require.NoError(t, err)
				rj.Status.PipelineRunStatus = ts.pipelineRunStatus
				_, err = radixclient.RadixV1().RadixJobs(builders.GetAppNamespace(anyAppName)).UpdateStatus(context.Background(), rj, metav1.UpdateOptions{})
				require.NoError(t, err)
			}

			// Test
			responseChannel := controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s", anyAppName, jobSummary.Name))
			response := <-responseChannel
			require.Equal(t, http.StatusOK, response.Code, "Expected status OK")

			job := jobmodels.Job{}
			err = controllertest.GetResponseBody(response, &job)
			require.NoError(t, err)
			assert.Equal(t, jobSummary.Name, job.Name)
			assert.Equal(t, anyBranch, job.GitRef)
			assert.Equal(t, ts.expectedCommitID, job.CommitID)
			assert.Equal(t, anyUser, job.TriggeredBy)
			assert.Equal(t, string(anyPipeline.Type), job.Pipeline)

			// UseBuildCache is derived from PipelineRunStatus, nil when pipeline has not reported status
			assert.Equal(t, ts.expectedUseBuildCache, job.UseBuildCache, "Invalid UseBuildCache")
			assert.Equal(t, ts.overrideBuildCache, job.OverrideUseBuildCache, "Invalid OverrideUseBuildCache")
			assert.Equal(t, ts.refreshBuildCache, job.RefreshBuildCache, "Invalid RefreshBuildCache")
		})
	}
}

func TestGetApplicationJob_RadixJobSpecExists(t *testing.T) {
	anyAppName := "any-app"
	anyJobName := "any-job"

	// Setup
	commonTestUtils, controllerTestUtils, _, _, _, _, _, _ := setupTest(t)
	job, _ := commonTestUtils.ApplyJob(builders.AStartedBuildDeployJob().WithAppName(anyAppName).WithJobName(anyJobName))

	// Test
	responseChannel := controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s", anyAppName, anyJobName))
	response := <-responseChannel

	jobSummary := jobmodels.Job{}
	err := controllertest.GetResponseBody(response, &jobSummary)
	require.NoError(t, err)
	assert.Equal(t, job.Name, jobSummary.Name)
	assert.Equal(t, job.Spec.Build.Branch, jobSummary.Branch) //nolint:staticcheck
	assert.Equal(t, string(job.Spec.PipeLineType), jobSummary.Pipeline)
	assert.Equal(t, len(job.Status.Steps), len(jobSummary.Steps))

}

func TestGetPipelineJobLogsError(t *testing.T) {
	commonTestUtils, controllerTestUtils, _, _, _, _, _, _ := setupTest(t)

	t.Run("job doesn't exist", func(t *testing.T) {
		aJobName := "aJobName"
		cloneConfigStepName := "clone-config"
		responseChannel := controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s/logs/%s", anyAppName, aJobName, cloneConfigStepName))
		response := <-responseChannel

		httpErr, err := controllertest.GetErrorResponse(response)
		require.NoError(t, err)
		assert.NotNil(t, httpErr)
		assert.Equal(t, controllertest.AppNotFoundErrorMsg(anyAppName), httpErr.Message)

		_, err = commonTestUtils.ApplyApplication(builders.ARadixApplication().
			WithAppName(anyAppName))
		require.NoError(t, err)

		responseChannel = controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s/logs/%s", anyAppName, aJobName, cloneConfigStepName))
		response = <-responseChannel

		pipelineNotFoundError := jobmodels.PipelineNotFoundError(anyAppName, aJobName)
		err, _ = controllertest.GetErrorResponse(response)
		assert.NotNil(t, err)
		assert.Equal(t, pipelineNotFoundError.Error(), err.Error())
	})
}

func createPipelinePod(kubeclient kubernetes.Interface, namespace, jobName string) (*corev1.Pod, error) {
	podSpec := getPodSpecForAPipelineJob(jobName)
	return kubeclient.CoreV1().Pods(namespace).Create(context.Background(), podSpec, metav1.CreateOptions{})
}

func getPodSpecForAPipelineJob(jobName string) *corev1.Pod {
	return &corev1.Pod{
		Name: jobName,
		Labels: map[string]string{
			"job-name": jobName,
		},
	}
}

func TestGetApplicationJob_SubPipelineSteps(t *testing.T) {
	const jobName = "any-sub-pipeline-job"

	scenarios := map[string]struct {
		taskRuns      []pipelinev1.TaskRun
		expectedSteps []jobmodels.Step
	}{
		"TaskRun without Succeeded condition returns no steps": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionReady, Status: corev1.ConditionTrue}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1"},
						}},
					},
				},
			},
			expectedSteps: nil,
		},
		"Step properties are set from TaskRun labels and annotations": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1",
					Labels: map[string]string{
						kube.RadixJobNameLabel:         jobName,
						kube.RadixEnvLabel:             "dev",
						defaults.TektonPipelineRunName: "pipeline-run1",
						defaults.TektonTaskName:        "task1",
						defaults.TektonTaskKubeName:    "task-kube1",
					},
					Annotations: map[string]string{operatorDefaults.PipelineNameAnnotation: "pipeline1"},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning)}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "step2"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusRunning, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1", PipelineName: "pipeline1", Environment: "dev", PipelineRunName: "pipeline-run1", TaskName: "task1", KubeName: "task-kube1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step2", PipelineName: "pipeline1", Environment: "dev", PipelineRunName: "pipeline-run1", TaskName: "task1", KubeName: "task-kube1"}},
			},
		},
		"Steps from all TaskRuns for the job, excluding TaskRuns for other jobs": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning)}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "task-run1-step1"},
						}},
					},
				},
				{
					Name: "task-run2", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning)}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "task-run2-step1"},
							{Name: "task-run2-step2"},
						}},
					},
				},
				{
					Name: "task-run3", Labels: map[string]string{kube.RadixJobNameLabel: "other-job"},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning)}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "task-run3-step1"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "task-run1-step1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "task-run2-step1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "task-run2-step2"}},
			},
		},
		"Condition True resolves steps from step state": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionTrue, Reason: "any-reason", Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "terminated-exit-code-0", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "terminated-exit-code-2", Terminated: &corev1.ContainerStateTerminated{ExitCode: 2, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}},
							{Name: "running", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}},
							{Name: "waiting", Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason", Message: "any waiting message"}},
							{Name: "no-state"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusSucceeded, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-exit-code-0"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-exit-code-2", StatusReason: "Failed with exit code 2"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusRunning, Started: new(time.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "running"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "no-state"}},
			},
		},
		"Condition False with reason StepFailed resolves first step from step state": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonStepFailed), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1", StatusReason: "Failed with exit code 1"}},
			},
		},
		"Condition False with reason StepFailed resolves step from step state when previous step completed": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonStepFailed), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "step2", Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusSucceeded, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step2", StatusReason: "Failed with exit code 1"}},
			},
		},
		"Condition False with reason StepFailed sets step to Stopped when previous step not completed": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonStepFailed), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "after-terminated-with-error", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "after-running"},
							{Name: "after-no-state", Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason"}},
							{Name: "after-waiting", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1", StatusReason: "Failed with exit code 1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-terminated-with-error"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-running"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-no-state"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-waiting"}},
			},
		},
		"Condition False with reason CreateContainerConfigError uses waiting message or condition message": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonCreateContainerConfigError), Message: "any condition message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "waiting-with-message", Waiting: &corev1.ContainerStateWaiting{Reason: "CreateContainerConfigError", Message: "any waiting message"}},
							{Name: "waiting-without-message", Waiting: &corev1.ContainerStateWaiting{Reason: "CreateContainerConfigError"}},
							{Name: "running", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "terminated", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "no-state"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting-with-message", StatusReason: "any waiting message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting-without-message", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "running", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "no-state", StatusReason: "any condition message"}},
			},
		},
		"Condition False with reason TaskRunCancelled resolves terminated steps from step state and sets other steps to Stopped": {
			taskRuns: []pipelinev1.TaskRun{
				{
					ObjectMeta: metav1.ObjectMeta{Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName}},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonCancelled), Message: "any condition message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "terminated-completed", ContainerState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}}},
							{Name: "terminated-error", ContainerState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}}},
							{Name: "terminated-cancelled", ContainerState: corev1.ContainerState{Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: string(pipelinev1.TaskRunReasonCancelled), StartedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 3, 0, 0, time.UTC)}}},
							{Name: "running", ContainerState: corev1.ContainerState{Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}}},
							{Name: "waiting", ContainerState: corev1.ContainerState{Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason", Message: "any waiting message"}}},
							{Name: "no-state"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusSucceeded, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-completed"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-error", StatusReason: "Failed with exit code 1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-cancelled", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "running", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "no-state", StatusReason: "any condition message"}},
			},
		},
		"Condition False with unhandled reason sets steps to Failed with condition message": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: "any-unhandled-reason", Message: "any condition message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "waiting", Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason", Message: "any waiting message"}},
							{Name: "running", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "terminated", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "no-state"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "running", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated", StatusReason: "any condition message"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "no-state", StatusReason: "any condition message"}},
			},
		},
		"Condition Unknown with reason Running resolves first step from step state": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusRunning, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1"}},
			},
		},
		"Condition Unknown with reason Running resolves step from step state when previous step completed": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "step2", Terminated: &corev1.ContainerStateTerminated{ExitCode: 3, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)}},
							{Name: "step3", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusSucceeded, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusFailed, Started: new(time.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)), Ended: new(time.Date(2026, time.December, 1, 10, 2, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step2", StatusReason: "Failed with exit code 3"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusRunning, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step3"}},
			},
		},
		"Condition Unknown with reason Running sets step to Waiting when previous step not completed": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "after-running", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "terminated-with-error", Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "after-terminated-with-error", Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason"}},
							{Name: "after-waiting"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusRunning, Started: new(time.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)),
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step1"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-running"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated-with-error"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-terminated-with-error"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "after-waiting"}},
			},
		},
		"Condition Unknown with unhandled reason sets steps to Waiting with waiting reason or condition reason": {
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: "any-unhandled-reason", Message: "any condition message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "waiting-with-reason", Waiting: &corev1.ContainerStateWaiting{Reason: "any-waiting-reason", Message: "any waiting message"}},
							{Name: "waiting-without-reason", Waiting: &corev1.ContainerStateWaiting{Message: "any waiting message"}},
							{Name: "running", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
							{Name: "terminated", Terminated: &corev1.ContainerStateTerminated{ExitCode: 0, Reason: "Completed", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "no-state"},
						}},
					},
				},
			},
			expectedSteps: []jobmodels.Step{
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting-with-reason", StatusReason: "any-waiting-reason"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "waiting-without-reason", StatusReason: "any-unhandled-reason"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "running", StatusReason: "any-unhandled-reason"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "terminated", StatusReason: "any-unhandled-reason"}},
				{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusWaiting,
					SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "no-state", StatusReason: "any-unhandled-reason"}},
			},
		},
	}

	for name, ts := range scenarios {
		t.Run(name, func(t *testing.T) {
			commonTestUtils, controllerTestUtils, _, _, _, _, _, tektonClient := setupTest(t)
			_, err := commonTestUtils.ApplyJob(builders.AStartedBuildDeployJob().WithAppName(anyAppName).WithJobName(jobName))
			require.NoError(t, err)
			for _, taskRun := range ts.taskRuns {
				_, err := tektonClient.TektonV1().TaskRuns(builders.GetAppNamespace(anyAppName)).Create(context.Background(), &taskRun, metav1.CreateOptions{})
				require.NoError(t, err)
			}

			response := <-controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s", anyAppName, jobName))
			require.Equal(t, http.StatusOK, response.Code)
			job := jobmodels.Job{}
			require.NoError(t, controllertest.GetResponseBody(response, &job))

			actualSteps := slice.FindAll(job.Steps, func(step jobmodels.Step) bool { return step.Type == jobmodels.StepTypeSubPipelineStep })
			if len(ts.expectedSteps) == 0 {
				assert.Empty(t, actualSteps)
			} else {
				assert.Equal(t, ts.expectedSteps, actualSteps)
			}
		})
	}
}

func TestGetTektonPipelineRunTaskStep(t *testing.T) {
	const jobName = "any-sub-pipeline-job"

	scenarios := map[string]struct {
		pipelineRuns       []pipelinev1.PipelineRun
		taskRuns           []pipelinev1.TaskRun
		stepName           string
		expectedStatusCode int
		expectedStep       *jobmodels.Step
		expectedError      string
	}{
		"Returns step": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Spec: pipelinev1.PipelineRunSpec{PipelineRef: &pipelinev1.PipelineRef{Name: "pipeline1"}},
				},
			},
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1",
					Labels: map[string]string{
						kube.RadixJobNameLabel:         jobName,
						kube.RadixEnvLabel:             "dev",
						defaults.TektonPipelineRunName: "pipeline-run1",
						defaults.TektonTaskName:        "task1",
						defaults.TektonTaskKubeName:    "task-kube1",
					},
					Annotations: map[string]string{operatorDefaults.PipelineNameAnnotation: "pipeline1"},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionFalse, Reason: string(pipelinev1.TaskRunReasonStepFailed), Message: "any message"}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1", Terminated: &corev1.ContainerStateTerminated{ExitCode: 1, Reason: "Error", StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC), FinishedAt: metav1.Date(2026, time.December, 1, 10, 1, 0, 0, time.UTC)}},
							{Name: "step2", Running: &corev1.ContainerStateRunning{StartedAt: metav1.Date(2026, time.December, 1, 10, 0, 0, 0, time.UTC)}},
						}},
					},
				},
			},
			stepName:           "step2",
			expectedStatusCode: http.StatusOK,
			expectedStep: &jobmodels.Step{Name: "sub-pipeline-step", Type: jobmodels.StepTypeSubPipelineStep, Status: jobmodels.StepStatusStopped,
				SubPipelineTaskStep: &jobmodels.SubPipelineTaskStep{Name: "step2", PipelineName: "pipeline1", Environment: "dev", PipelineRunName: "pipeline-run1", TaskName: "task1", KubeName: "task-kube1"}},
		},
		"Step not found in task": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Spec: pipelinev1.PipelineRunSpec{PipelineRef: &pipelinev1.PipelineRef{Name: "pipeline1"}},
				},
			},
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1",
					Labels: map[string]string{
						kube.RadixJobNameLabel:         jobName,
						defaults.TektonPipelineRunName: "pipeline-run1",
						defaults.TektonTaskName:        "task1",
					},
					Status: pipelinev1.TaskRunStatus{
						Status: duckv1.Status{Conditions: duckv1.Conditions{{Type: apis.ConditionSucceeded, Status: corev1.ConditionUnknown, Reason: string(pipelinev1.TaskRunReasonRunning)}}},
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1"},
						}},
					},
				},
			},
			stepName:           "missing-step",
			expectedStatusCode: http.StatusBadRequest,
			expectedError:      "step missing-step not found in the task task1",
		},
		"Step not found when TaskRun has no Succeeded condition": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Spec: pipelinev1.PipelineRunSpec{PipelineRef: &pipelinev1.PipelineRef{Name: "pipeline1"}},
				},
			},
			taskRuns: []pipelinev1.TaskRun{
				{
					Name: "task-run1",
					Labels: map[string]string{
						kube.RadixJobNameLabel:         jobName,
						defaults.TektonPipelineRunName: "pipeline-run1",
						defaults.TektonTaskName:        "task1",
					},
					Status: pipelinev1.TaskRunStatus{
						TaskRunStatusFields: pipelinev1.TaskRunStatusFields{Steps: []pipelinev1.StepState{
							{Name: "step1"},
						}},
					},
				},
			},
			stepName:           "step1",
			expectedStatusCode: http.StatusBadRequest,
			expectedError:      "step step1 not found in the task task1",
		},
		"TaskRun not found": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
					Spec: pipelinev1.PipelineRunSpec{PipelineRef: &pipelinev1.PipelineRef{Name: "pipeline1"}},
				},
			},
			stepName:           "step1",
			expectedStatusCode: http.StatusBadRequest,
			expectedError:      "task run task1 not found",
		},
		"PipelineRun without PipelineRef": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: jobName},
				},
			},
			stepName:           "step1",
			expectedStatusCode: http.StatusBadRequest,
			expectedError:      "the Pipeline Run pipeline-run1 does not have reference to the Pipeline",
		},
		"PipelineRun belongs to other job": {
			pipelineRuns: []pipelinev1.PipelineRun{
				{
					Name: "pipeline-run1", Labels: map[string]string{kube.RadixJobNameLabel: "other-job"},
					Spec: pipelinev1.PipelineRunSpec{PipelineRef: &pipelinev1.PipelineRef{Name: "pipeline1"}},
				},
			},
			stepName:           "step1",
			expectedStatusCode: http.StatusBadRequest,
			expectedError:      "pipeline run pipeline-run1 belongs to different pipeline job than requested any-sub-pipeline-job",
		},
		"PipelineRun not found": {
			stepName:           "step1",
			expectedStatusCode: http.StatusNotFound,
			expectedError:      `pipelineruns.tekton.dev "pipeline-run1" not found`,
		},
	}

	for name, ts := range scenarios {
		t.Run(name, func(t *testing.T) {
			commonTestUtils, controllerTestUtils, _, _, _, _, _, tektonClient := setupTest(t)
			_, err := commonTestUtils.ApplyJob(builders.AStartedBuildDeployJob().WithAppName(anyAppName).WithJobName(jobName))
			require.NoError(t, err)
			for _, pipelineRun := range ts.pipelineRuns {
				_, err := tektonClient.TektonV1().PipelineRuns(builders.GetAppNamespace(anyAppName)).Create(context.Background(), &pipelineRun, metav1.CreateOptions{})
				require.NoError(t, err)
			}
			for _, taskRun := range ts.taskRuns {
				_, err := tektonClient.TektonV1().TaskRuns(builders.GetAppNamespace(anyAppName)).Create(context.Background(), &taskRun, metav1.CreateOptions{})
				require.NoError(t, err)
			}

			response := <-controllerTestUtils.ExecuteRequest("GET", fmt.Sprintf("/api/v1/applications/%s/jobs/%s/pipelineruns/%s/tasks/%s/step/%s", anyAppName, jobName, "pipeline-run1", "task1", ts.stepName))
			require.Equal(t, ts.expectedStatusCode, response.Code)

			if ts.expectedStep != nil {
				actualStep := jobmodels.Step{}
				require.NoError(t, controllertest.GetResponseBody(response, &actualStep))
				assert.Equal(t, *ts.expectedStep, actualStep)
			}
			if ts.expectedError != "" {
				httpErr, err := controllertest.GetErrorResponse(response)
				require.NoError(t, err)
				require.NotNil(t, httpErr)
				assert.Contains(t, httpErr.Error(), ts.expectedError)
			}
		})
	}
}
