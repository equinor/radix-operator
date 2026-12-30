package runner

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pipeline-runner/steps/applyconfig"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	commonTest "github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	radix "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
)

func TestPrepareRun_NoRegistration_ReturnsError(t *testing.T) {
	radixclient := radix.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	pipelineDefinition, _ := pipeline.GetPipelineFromName(string(v1.BuildDeploy))
	cli := NewRunner(config.Config{}, nil, radixclient, nil, nil, pipelineDefinition, "any-app")

	err := cli.PrepareRun(context.Background(), model.PipelineArguments{})
	assert.ErrorContains(t, err, "failed to get RadixRegistration for app")
}

func TestPrepareRun_PassesConfigToSteps(t *testing.T) {
	const appName = "any-app"
	expectedConfig := config.Config{
		Common: config.CommonConfig{ClusterName: "test-cluster"},
		Runtime: config.RuntimeConfig{
			DefaultArchitecture: "arm64",
		},
	}

	radixClient := radix.NewSimpleClientset(&v1.RadixRegistration{Name: appName}) // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	pipelineDefinition, err := pipeline.GetPipelineFromName(string(v1.BuildDeploy))
	require.NoError(t, err)
	cli := NewRunner(expectedConfig, nil, radixClient, commonTest.CreateClient(), nil, pipelineDefinition, appName)

	err = cli.PrepareRun(context.Background(), model.PipelineArguments{})

	require.NoError(t, err)
	require.NotNil(t, cli.pipelineInfo)
	assert.Equal(t, expectedConfig, cli.cfg)

	var applyStep *applyconfig.ApplyConfigStepImplementation
	for _, step := range cli.pipelineInfo.Steps {
		if s, ok := step.(*applyconfig.ApplyConfigStepImplementation); ok {
			applyStep = s
			break
		}
	}
	require.NotNil(t, applyStep)
	assert.Equal(t, expectedConfig, applyStep.Cfg)
}
