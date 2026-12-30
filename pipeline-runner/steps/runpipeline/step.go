package runpipeline

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	internalsubpipeline "github.com/equinor/radix-operator/pipeline-runner/internal/subpipeline"
	"github.com/equinor/radix-operator/pipeline-runner/internal/watcher"
	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pipeline-runner/model/defaults"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/labels"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/ownerreferences"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/wait"
	"github.com/equinor/radix-operator/pkg/apis/config"
	operatorDefaults "github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixclient "github.com/equinor/radix-operator/pkg/client/clientset/versioned"
	"github.com/rs/zerolog/log"
	"github.com/tektoncd/pipeline/pkg/apis/pipeline/pod"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonclient "github.com/tektoncd/pipeline/pkg/client/clientset/versioned"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// serviceAccountWaitTimeout is how long to wait for the operator to create the sub-pipeline service account
// after the RadixApplication has been applied, before giving up creating the PipelineRun.
const serviceAccountWaitTimeout = 2 * time.Minute

// RunPipelinesStepImplementation Step to run Tekton pipelines
type RunPipelinesStepImplementation struct {
	stepType pipeline.StepType
	model.DefaultStepImplementation
	waiter                wait.PipelineRunsCompletionWaiter
	serviceAccountWatcher watcher.ServiceAccountWatcher
	OwnerReferenceFactory ownerreferences.OwnerReferenceFactory
}

// NewRunPipelinesStep Constructor.
// jobWaiter and serviceAccountWatcher are optional and will be set by Init(...) function if nil.
func NewRunPipelinesStep(options ...RunPipelinesStepImplementationOption) model.Step {

	step := &RunPipelinesStepImplementation{
		stepType: pipeline.RunPipelinesStep,
	}
	for _, option := range options {
		option(step)
	}
	return step
}

func (step *RunPipelinesStepImplementation) Init(ctx context.Context, cfg config.Config, kubeClient kubernetes.Interface, radixClient radixclient.Interface, dynamicClient client.Client, tektonClient tektonclient.Interface, rr *radixv1.RadixRegistration) {
	step.DefaultStepImplementation.Init(ctx, cfg, kubeClient, radixClient, dynamicClient, tektonClient, rr)
	if step.waiter == nil {
		step.waiter = wait.NewPipelineRunsCompletionWaiter(tektonClient)
	}
	if step.serviceAccountWatcher == nil {
		step.serviceAccountWatcher = watcher.NewServiceAccountWatcher(kubeClient, serviceAccountWaitTimeout)
	}
	if step.OwnerReferenceFactory == nil {
		step.OwnerReferenceFactory = ownerreferences.NewOwnerReferenceFactory()
	}
}

// ImplementationForType Override of default step method
func (step *RunPipelinesStepImplementation) ImplementationForType() pipeline.StepType {
	return step.stepType
}

// SucceededMsg Override of default step method
func (step *RunPipelinesStepImplementation) SucceededMsg() string {
	return fmt.Sprintf("Succeeded: run pipelines step for application %s", step.GetAppName())
}

// ErrorMsg Override of default step method
func (step *RunPipelinesStepImplementation) ErrorMsg(err error) string {
	return fmt.Sprintf("Failed run pipelines for the application %s. Error: %v", step.GetAppName(), err)
}

// Run Override of default step method
func (step *RunPipelinesStepImplementation) Run(ctx context.Context, pipelineInfo *model.PipelineInfo) error {
	if len(pipelineInfo.EnvironmentSubPipelinesToRun) == 0 {
		log.Ctx(ctx).Info().Msg("There are no configured sub-pipelines. Skip the step.")
		return nil
	}
	commitID := pipelineInfo.GitCommitHash
	appName := step.GetAppName()
	log.Ctx(ctx).Info().Msgf("Run pipelines app %s for %s %s and commit %s", appName, pipelineInfo.GetGitRefTypeOrDefault(), pipelineInfo.GetGitRefOrDefault(), commitID)
	return step.RunPipelinesJob(ctx, pipelineInfo)
}

type RunPipelinesStepImplementationOption func(step *RunPipelinesStepImplementation)

// WithPipelineRunsWaiter Set pipeline runs waiter
func WithPipelineRunsWaiter(waiter wait.PipelineRunsCompletionWaiter) RunPipelinesStepImplementationOption {
	return func(step *RunPipelinesStepImplementation) {
		step.waiter = waiter
	}
}

// WithServiceAccountWatcher Set the watcher used to wait for the sub-pipeline service account
func WithServiceAccountWatcher(serviceAccountWatcher watcher.ServiceAccountWatcher) RunPipelinesStepImplementationOption {
	return func(step *RunPipelinesStepImplementation) {
		step.serviceAccountWatcher = serviceAccountWatcher
	}
}

// RunPipelinesJob Run the job, which creates Tekton PipelineRun-s for each preliminary prepared pipelines of the specified branch
func (step *RunPipelinesStepImplementation) RunPipelinesJob(ctx context.Context, pipelineInfo *model.PipelineInfo) error {
	if pipelineInfo.GetRadixPipelineType() == radixv1.Build {
		log.Info().Msg("Pipeline type is build, skip Tekton pipeline run.")
		return nil
	}
	namespace := utils.GetAppNamespace(step.GetAppName())
	labelSelector := fmt.Sprintf("%s=%s", kube.RadixJobNameLabel, pipelineInfo.GetRadixPipelineJobName())
	pipelineList, err := step.GetTektonClient().TektonV1().Pipelines(namespace).List(ctx, v1.ListOptions{
		LabelSelector: labelSelector,
	})
	if err != nil {
		return err
	}
	if len(pipelineList.Items) == 0 {
		log.Info().Msg("no pipelines exist, skip Tekton pipeline run.")
		return nil
	}

	log.Info().Msg("Run sub-pipelines.")

	pipelineRunMap, err := step.runPipelines(ctx, pipelineList.Items, namespace, pipelineInfo)

	if err != nil {
		return fmt.Errorf("failed to run pipelines: %w", err)
	}

	if err = step.waiter.Wait(pipelineRunMap, pipelineInfo); err != nil {
		return fmt.Errorf("failed tekton pipelines for application %s: %w", pipelineInfo.GetAppName(), err)
	}
	return nil
}

func (step *RunPipelinesStepImplementation) runPipelines(ctx context.Context, pipelines []pipelinev1.Pipeline, namespace string, pipelineInfo *model.PipelineInfo) (map[string]*pipelinev1.PipelineRun, error) {
	timestamp := time.Now().Format("20060102150405")
	pipelineRunMap := make(map[string]*pipelinev1.PipelineRun)
	var errs []error
	for _, pl := range pipelines {
		createdPipelineRun, err := step.createPipelineRun(ctx, namespace, &pl, timestamp, pipelineInfo)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		pipelineRunMap[createdPipelineRun.GetName()] = createdPipelineRun
	}
	return pipelineRunMap, errors.Join(errs...)
}

func (step *RunPipelinesStepImplementation) createPipelineRun(ctx context.Context, namespace string, pipeline *pipelinev1.Pipeline, timestamp string, pipelineInfo *model.PipelineInfo) (*pipelinev1.PipelineRun, error) {
	targetEnv, pipelineTargetEnvDefined := pipeline.ObjectMeta.Labels[kube.RadixEnvLabel]
	if !pipelineTargetEnvDefined {
		return nil, fmt.Errorf("missing target environment in labels of the pipeline %s", pipeline.Name)
	}

	log.Debug().Msgf("run pipelinerun for the target environment %s", targetEnv)
	pipelineRun, err := step.buildPipelineRun(pipeline, targetEnv, timestamp, pipelineInfo)
	if err != nil {
		return nil, fmt.Errorf("failed to build pipelinerun for environment %s: %w", targetEnv, err)
	}
	// The service account is created asynchronously by the operator when it reconciles the RadixApplication applied
	// in the previous step. Tekton marks a TaskRun as permanently failed if the service account does not exist when
	// the pod is created, so make sure it exists before creating the PipelineRun.
	if err := step.serviceAccountWatcher.WaitFor(ctx, namespace, pipelineRun.Spec.TaskRunTemplate.ServiceAccountName); err != nil {
		return nil, fmt.Errorf("failed to create pipelinerun for environment %s: %w", targetEnv, err)
	}
	return step.GetTektonClient().TektonV1().PipelineRuns(namespace).Create(ctx, &pipelineRun, v1.CreateOptions{})
}

func (step *RunPipelinesStepImplementation) buildPipelineRun(pipeline *pipelinev1.Pipeline, targetEnv, timestamp string, pipelineInfo *model.PipelineInfo) (pipelinev1.PipelineRun, error) {
	originalPipelineName := pipeline.ObjectMeta.Annotations[operatorDefaults.SubPipelineNameAnnotation]
	pipelineRunName := fmt.Sprintf("radix-pipelinerun-%s-%s-%s", internal.GetShortName(targetEnv), timestamp, internal.GetJobNameHash(pipelineInfo))
	pipelineParams, err := step.getPipelineParams(pipeline, targetEnv, pipelineInfo)
	if err != nil {
		return pipelinev1.PipelineRun{}, fmt.Errorf("failed to build params for pipeline: %w", err)
	}
	podTemplate, err := step.buildPipelineRunPodTemplate(pipelineInfo)
	if err != nil {
		return pipelinev1.PipelineRun{}, fmt.Errorf("failed to build pod template for pipeline: %w", err)
	}

	pipelineRun := pipelinev1.PipelineRun{
		Name:   pipelineRunName,
		Labels: labels.GetSubPipelineLabelsForEnvironment(pipelineInfo, targetEnv, step.GetAppID()),
		Annotations: map[string]string{
			kube.RadixBranchAnnotation:                 pipelineInfo.PipelineArguments.Branch, //nolint:staticcheck
			kube.RadixGitRefAnnotation:                 pipelineInfo.PipelineArguments.GitRef,
			kube.RadixGitRefTypeAnnotation:             pipelineInfo.PipelineArguments.GitRefType,
			operatorDefaults.SubPipelineNameAnnotation: originalPipelineName,
		},
		Spec: pipelinev1.PipelineRunSpec{
			PipelineRef: &pipelinev1.PipelineRef{Name: pipeline.GetName()},
			Params:      pipelineParams,
			TaskRunTemplate: pipelinev1.PipelineTaskRunTemplate{
				PodTemplate:        podTemplate,
				ServiceAccountName: utils.GetSubPipelineServiceAccountName(targetEnv),
			},
		},
	}
	ownerReference := step.OwnerReferenceFactory.Create()
	if ownerReference != nil {
		pipelineRun.ObjectMeta.OwnerReferences = []v1.OwnerReference{*ownerReference}
	}
	var taskRunSpecs []pipelinev1.PipelineTaskRunSpec
	for _, task := range pipeline.Spec.Tasks {
		taskRunSpecs = append(taskRunSpecs, pipelineRun.GetTaskRunSpec(task.Name))
	}
	pipelineRun.Spec.TaskRunSpecs = taskRunSpecs

	return pipelineRun, nil
}

func (step *RunPipelinesStepImplementation) buildPipelineRunPodTemplate(pipelineInfo *model.PipelineInfo) (*pod.Template, error) {
	podTemplate, err := kubemerge.MergeTektonPodTemplate(step.Cfg.Runtime.TektonPodTemplate.Base, step.Cfg.Runtime.TektonPodTemplate.Overlay)
	if err != nil {
		return nil, fmt.Errorf("failed to merge tekton pod template: %w", err)
	}

	var imagePullSecrets []corev1.LocalObjectReference
	ra := pipelineInfo.GetRadixApplication()
	if ra != nil && len(ra.Spec.PrivateImageHubs) > 0 {
		imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: operatorDefaults.PrivateImageHubSecretName})
	}
	if step.Cfg.Common.ExternalRegistryAuthSecret != "" {
		imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: step.Cfg.Common.ExternalRegistryAuthSecret})
	}
	for _, secret := range imagePullSecrets {
		if !slices.Contains(podTemplate.ImagePullSecrets, secret) {
			podTemplate.ImagePullSecrets = append(podTemplate.ImagePullSecrets, secret)
		}
	}

	return &podTemplate, nil
}

func (step *RunPipelinesStepImplementation) getPipelineParams(pipeline *pipelinev1.Pipeline, targetEnv string, pipelineInfo *model.PipelineInfo) ([]pipelinev1.Param, error) {
	envVars := internalsubpipeline.GetEnvVars(pipelineInfo.GetRadixApplication(), targetEnv)
	pipelineParamsMap := getPipelineParamSpecsMap(pipeline)
	var pipelineParams []pipelinev1.Param

	for envVarName, envVarValue := range envVars {
		paramSpec, envVarExistInParamSpecs := getPipelineParamSpec(pipelineParamsMap, envVarName)
		if !envVarExistInParamSpecs {
			continue // Add to pipelineRun params only env-vars, existing in the pipeline paramSpecs or Azure identity clientId
		}

		param := pipelinev1.Param{Name: envVarName, Value: pipelinev1.ParamValue{Type: paramSpec.Type}}
		if param.Value.Type == pipelinev1.ParamTypeArray { // Param can contain a string value or a comma-separated values array
			param.Value.ArrayVal = strings.Split(envVarValue, ",")
		} else {
			param.Value.StringVal = envVarValue
		}
		pipelineParams = append(pipelineParams, param)
	}

	paramValues, err := pipelineInfo.GetSubPipelineParamValuesForEnvironment(targetEnv)
	if err != nil {
		return nil, fmt.Errorf("failed to get sub-pipeline param values for environment %s: %w", targetEnv, err)
	}
	pipelineParams = append(pipelineParams, paramValues...)

	return pipelineParams, nil
}

func getPipelineParamSpec(pipelineParamsMap map[string]pipelinev1.ParamSpec, envVarName string) (pipelinev1.ParamSpec, bool) {
	if envVarName == defaults.AzureClientIdEnvironmentVariable {
		return pipelinev1.ParamSpec{Name: envVarName, Type: pipelinev1.ParamTypeString}, true
	}
	paramSpec, ok := pipelineParamsMap[envVarName]
	return paramSpec, ok
}

func getPipelineParamSpecsMap(pipeline *pipelinev1.Pipeline) map[string]pipelinev1.ParamSpec {
	paramSpecMap := make(map[string]pipelinev1.ParamSpec)
	for _, paramSpec := range pipeline.PipelineSpec().Params {
		paramSpecMap[paramSpec.Name] = paramSpec
	}
	return paramSpecMap
}
