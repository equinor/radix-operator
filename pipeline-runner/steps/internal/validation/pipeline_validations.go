package validation

import (
	"errors"
	"fmt"
	"slices"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

// ValidatePipeline Validate Pipeline
func ValidatePipeline(pipeline *pipelinev1.Pipeline) error {
	var validationErrors []error

	validationErrors = append(validationErrors, validatePipelineTasks(pipeline)...)
	validationErrors = append(validationErrors, validatePipelineTaskReferences(pipeline)...)

	return errors.Join(validationErrors...)
}

// validatePipelineTaskReferences allows only a plain taskRef name, which refers to a task in the pipeline folder.
// It rejects resolvers, which can fetch tasks from outside the repository, and nested pipelines.
func validatePipelineTaskReferences(pipeline *pipelinev1.Pipeline) []error {
	var errs []error
	for _, pipelineSpecTask := range slices.Concat(pipeline.Spec.Tasks, pipeline.Spec.Finally) {
		if pipelineSpecTask.PipelineRef != nil || pipelineSpecTask.PipelineSpec != nil {
			errs = append(errs, fmt.Errorf("pipeline task %s: %w", pipelineSpecTask.Name, ErrPipelineInPipelineNotAllowed))
		}
		taskRef := pipelineSpecTask.TaskRef
		if taskRef == nil {
			continue
		}
		if taskRef.Resolver != "" || len(taskRef.Params) > 0 {
			errs = append(errs, fmt.Errorf("pipeline task %s uses a resolver in the taskRef: %w", pipelineSpecTask.Name, ErrTaskRefNotAllowed))
		}
		if taskRef.APIVersion != "" || (taskRef.Kind != "" && taskRef.Kind != pipelinev1.NamespacedTaskKind) {
			errs = append(errs, fmt.Errorf("pipeline task %s sets apiVersion %q and kind %q in the taskRef, only the name is allowed: %w", pipelineSpecTask.Name, taskRef.APIVersion, taskRef.Kind, ErrTaskRefNotAllowed))
		}
		if taskRef.Name == "" && taskRef.Resolver == "" {
			errs = append(errs, fmt.Errorf("pipeline task %s has a taskRef without a name: %w", pipelineSpecTask.Name, ErrTaskRefNotAllowed))
		}
	}
	return errs
}

func validatePipelineTasks(pipeline *pipelinev1.Pipeline) []error {
	var validationErrors []error
	if len(pipeline.Spec.Tasks) == 0 {
		validationErrors = append(validationErrors, fmt.Errorf("missing tasks in the pipeline %s", pipeline.Name))
	}
	for i, pipelineSpecTask := range pipeline.Spec.Tasks {
		if len(pipelineSpecTask.Name) == 0 || pipelineSpecTask.TaskRef == nil {
			validationErrors = append(validationErrors,
				fmt.Errorf("invalid task #%d %s: each Task within a Pipeline must have a valid name and a taskRef.\n"+
					"https://tekton.dev/docs/pipelines/pipelines/#adding-tasks-to-the-pipeline",
					i+1, pipelineSpecTask.Name))
		}
		if pipelineSpecTask.TaskRef != nil && pipelineSpecTask.TaskSpec != nil {
			validationErrors = append(validationErrors,
				fmt.Errorf("invalid task #%d '%s': a Task within a Pipeline must have either a taskRef or a taskSpec, not both\n"+
					"https://tekton.dev/docs/pipelines/pipelines/#adding-tasks-to-the-pipeline",
					i+1, pipelineSpecTask.Name))
		}
	}
	for i, pipelineSpecTask := range pipeline.Spec.Finally {
		if len(pipelineSpecTask.Name) == 0 || (pipelineSpecTask.TaskRef == nil && pipelineSpecTask.TaskSpec == nil) {
			validationErrors = append(validationErrors,
				fmt.Errorf("invalid finally task #%d '%s': each Task within a Pipeline must have a valid name and a taskRef or a taskSpec\n"+
					"https://tekton.dev/docs/pipelines/pipelines/#adding-tasks-to-the-pipeline",
					i+1, pipelineSpecTask.Name))
		}
		if pipelineSpecTask.TaskRef != nil && pipelineSpecTask.TaskSpec != nil {
			validationErrors = append(validationErrors,
				fmt.Errorf("invalid finally task #%d '%s': a Task within a Pipeline must have either a taskRef or a taskSpec, not both\n"+
					"https://tekton.dev/docs/pipelines/pipelines/#adding-tasks-to-the-pipeline",
					i+1, pipelineSpecTask.Name))
		}
	}
	return validationErrors
}
