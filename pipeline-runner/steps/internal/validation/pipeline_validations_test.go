package validation_test

import (
	"testing"

	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/validation"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
)

func TestValidatePipeline(t *testing.T) {
	specs := map[string]struct {
		tasks           []pipelinev1.PipelineTask
		finally         []pipelinev1.PipelineTask
		expectedError   string
		expectedErrorIs error
	}{
		"task with a taskRef name is accepted": {
			tasks: []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
		},
		"task with an inline taskSpec that was not hoisted is rejected": {
			tasks: []pipelinev1.PipelineTask{{
				Name:     "task1",
				TaskSpec: &pipelinev1.EmbeddedTask{Steps: []pipelinev1.Step{{Name: "step1", Image: "alpine"}}},
			}},
			expectedError: "invalid task #1 task1: each Task within a Pipeline must have a valid name and a taskRef",
		},
		"finally task with an inline taskSpec is accepted": {
			tasks: []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally: []pipelinev1.PipelineTask{{
				Name:     "finally1",
				TaskSpec: &pipelinev1.EmbeddedTask{Steps: []pipelinev1.Step{{Name: "step1", Image: "alpine"}}},
			}},
		},
		"finally task with a taskRef is accepted": {
			tasks:   []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally: []pipelinev1.PipelineTask{{Name: "finally1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
		},
		"pipeline without tasks is rejected": {
			expectedError: "missing tasks in the pipeline",
		},
		"task with neither taskRef nor taskSpec is rejected": {
			tasks:         []pipelinev1.PipelineTask{{Name: "task1"}},
			expectedError: "invalid task #1 task1: each Task within a Pipeline must have a valid name and a taskRef",
		},
		"task without a name is rejected": {
			tasks:         []pipelinev1.PipelineTask{{TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			expectedError: "each Task within a Pipeline must have a valid name and a taskRef",
		},
		"finally task with neither taskRef nor taskSpec is rejected": {
			tasks:         []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally:       []pipelinev1.PipelineTask{{Name: "finally1"}},
			expectedError: "invalid finally task #1 'finally1'",
		},
		"task with both taskRef and taskSpec is rejected": {
			tasks: []pipelinev1.PipelineTask{{
				Name:     "task1",
				TaskRef:  &pipelinev1.TaskRef{Name: "hello"},
				TaskSpec: &pipelinev1.EmbeddedTask{Steps: []pipelinev1.Step{{Name: "step1", Image: "alpine"}}},
			}},
			expectedError: "must have either a taskRef or a taskSpec, not both",
		},
		"finally task with both taskRef and taskSpec is rejected": {
			tasks: []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally: []pipelinev1.PipelineTask{{
				Name:     "finally1",
				TaskRef:  &pipelinev1.TaskRef{Name: "hello"},
				TaskSpec: &pipelinev1.EmbeddedTask{Steps: []pipelinev1.Step{{Name: "step1", Image: "alpine"}}},
			}},
			expectedError: "must have either a taskRef or a taskSpec, not both",
		},
		"taskRef with kind Task is accepted": {
			tasks: []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello", Kind: pipelinev1.NamespacedTaskKind}}},
		},
		"taskRef with a resolver is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Resolver: "git"}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"finally task with a taskRef resolver is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally:         []pipelinev1.PipelineTask{{Name: "finally1", TaskRef: &pipelinev1.TaskRef{Resolver: "git"}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"taskRef with both a name and a resolver is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello", Resolver: "http"}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"taskRef with resolver params is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello", Params: pipelinev1.Params{{Name: "url"}}}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"taskRef with a custom kind is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello", Kind: "Custom"}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"taskRef with an apiVersion is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello", APIVersion: "example.com/v1"}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"taskRef without a name is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{}}},
			expectedErrorIs: validation.ErrTaskRefNotAllowed,
		},
		"task with a pipelineRef is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", PipelineRef: &pipelinev1.PipelineRef{Name: "other"}}},
			expectedErrorIs: validation.ErrPipelineInPipelineNotAllowed,
		},
		"finally task with a pipelineSpec is rejected": {
			tasks:           []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "hello"}}},
			finally:         []pipelinev1.PipelineTask{{Name: "finally1", PipelineSpec: &pipelinev1.PipelineSpec{}}},
			expectedErrorIs: validation.ErrPipelineInPipelineNotAllowed,
		},
	}

	for name, spec := range specs {
		t.Run(name, func(t *testing.T) {
			pipeline := pipelinev1.Pipeline{
				Spec: pipelinev1.PipelineSpec{Tasks: spec.tasks, Finally: spec.finally},
			}

			err := validation.ValidatePipeline(&pipeline)

			if spec.expectedError == "" && spec.expectedErrorIs == nil {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			if spec.expectedError != "" {
				assert.Contains(t, err.Error(), spec.expectedError)
			}
			if spec.expectedErrorIs != nil {
				assert.ErrorIs(t, err, spec.expectedErrorIs)
			}
		})
	}
}
