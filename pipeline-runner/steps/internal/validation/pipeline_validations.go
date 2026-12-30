package validation

import (
	"errors"
	"fmt"
	"slices"

	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

// ValidatePipeline Validate Pipeline
func ValidatePipeline(pipeline *pipelinev1.Pipeline) error {
	return errors.Join(validatePipelineTasks(pipeline)...)
}

// validatePipelineTasks requires each task in tasks and finally to have a name and a plain taskRef name,
// which refers to a task in the pipeline folder. Inline taskSpecs are hoisted to taskRefs before validation.
// It rejects resolvers, which can fetch tasks from outside the repository, and nested pipelines.
func validatePipelineTasks(pipeline *pipelinev1.Pipeline) []error {
	var errs []error
	if len(pipeline.Spec.Tasks) == 0 {
		errs = append(errs, fmt.Errorf("pipeline %s: %w", pipeline.Name, ErrMissingPipelineTasks))
	}
	for _, task := range slices.Concat(pipeline.Spec.Tasks, pipeline.Spec.Finally) {
		if len(task.Name) == 0 {
			errs = append(errs, fmt.Errorf("pipeline task without a name: %w", ErrInvalidPipelineTask))
		}
		if task.PipelineRef != nil || task.PipelineSpec != nil {
			errs = append(errs, fmt.Errorf("pipeline task %s: %w", task.Name, ErrPipelineInPipelineNotAllowed))
		}
		if task.TaskSpec != nil {
			errs = append(errs, fmt.Errorf("pipeline task %s has an inline taskSpec, which must be hoisted to a taskRef: %w", task.Name, ErrInvalidPipelineTask))
		}
		taskRef := task.TaskRef
		if taskRef == nil {
			errs = append(errs, fmt.Errorf("pipeline task %s has no taskRef: %w", task.Name, ErrInvalidPipelineTask))
			continue
		}
		if taskRef.Resolver != "" {
			errs = append(errs, fmt.Errorf("pipeline task %s uses a resolver in the taskRef: %w", task.Name, ErrTaskRefNotAllowed))
		} else if taskRef.Name == "" {
			errs = append(errs, fmt.Errorf("pipeline task %s has a taskRef without a name: %w", task.Name, ErrTaskRefNotAllowed))
		}
		if taskRef.APIVersion != "" {
			errs = append(errs, fmt.Errorf("pipeline task %s sets apiVersion %q in the taskRef: %w", task.Name, taskRef.APIVersion, ErrTaskRefNotAllowed))
		}
		if taskRef.Kind != "" && taskRef.Kind != pipelinev1.NamespacedTaskKind {
			errs = append(errs, fmt.Errorf("pipeline task %s sets kind %q in the taskRef: %w", task.Name, taskRef.Kind, ErrTaskRefNotAllowed))
		}
	}
	return errs
}
