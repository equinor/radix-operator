package defaults

const (
	// PipelineRunnerCloneConfigContainerName Name of container for clone in the outer pipeline
	PipelineRunnerCloneConfigContainerName = "clone-config"

	// PipelineRunnerOrchestratorContainerName The container name of the Radix pipeline orchestration job
	PipelineRunnerOrchestratorContainerName = "radix-pipeline"

	// PipelineBuilderCloneContainerName Name of container
	PipelineBuilderCloneContainerName = "clone"

	// PipelineBuilderContainerName The container name of the Radix pipeline build job
	PipelineBuilderContainerName = "build"

	// DefaultRadixConfigFileName Default name for the radix configuration file
	DefaultRadixConfigFileName = "radixconfig.yaml"

	//SubPipelineNameAnnotation Original pipeline name, overridden by unique generated name
	SubPipelineNameAnnotation = "radix.equinor.com/tekton-pipeline-name"

	//SubPipelineTaskNameAnnotation Original pipeline task name, overridden by unique generated name
	SubPipelineTaskNameAnnotation = "radix.equinor.com/tekton-pipeline-task-name"
)
