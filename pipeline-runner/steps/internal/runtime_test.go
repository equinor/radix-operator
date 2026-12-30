package internal_test

import (
	"testing"

	"github.com/equinor/radix-operator/pipeline-runner/steps/internal"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/assert"
)

func Test_GetRuntimeForEnvironment(t *testing.T) {
	tests := map[string]struct {
		runtime             *v1.Runtime
		env                 []v1.RadixEnvironmentConfig
		getEnv              string
		defaultArchitecture string
		expected            *v1.Runtime
	}{
		"all nil without default architecture": {
			runtime:  nil,
			env:      nil,
			getEnv:   "dev",
			expected: nil,
		},
		"all nil with default architecture": {
			runtime:             nil,
			env:                 nil,
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"common empty, env nil without default architecture": {
			runtime:  &v1.Runtime{Architecture: ""},
			env:      nil,
			getEnv:   "dev",
			expected: &v1.Runtime{},
		},
		"common empty, env nil with default architecture": {
			runtime:             &v1.Runtime{Architecture: ""},
			env:                 nil,
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"common empty nodeType pointer with default architecture": {
			runtime:             &v1.Runtime{NodeType: new("")},
			env:                 nil,
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"common set, env nil": {
			runtime:             &v1.Runtime{Architecture: "commonarch"},
			env:                 nil,
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "commonarch"},
		},
		"common set, env empty - clears architecture and applies default": {
			runtime:             &v1.Runtime{Architecture: "commonarch"},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{Architecture: ""}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"common nil, env set": {
			runtime:             nil,
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{Architecture: "devarch"}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "devarch"},
		},
		"common empty, env set": {
			runtime:             &v1.Runtime{Architecture: ""},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{Architecture: "devarch"}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "devarch"},
		},
		"common set, env set": {
			runtime:             &v1.Runtime{Architecture: "commonarch"},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{Architecture: "devarch"}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "devarch"},
		},
		"common set, other env set": {
			runtime:             &v1.Runtime{Architecture: "commonarch"},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "other", Runtime: &v1.Runtime{Architecture: "devarch"}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "commonarch"},
		},
		"preserves existing NodeType without setting default architecture": {
			runtime: &v1.Runtime{
				Architecture: "amd64",
			},
			env: []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{
				NodeType: new("gpu-nodes"),
			}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				NodeType: new("gpu-nodes"),
			},
		},
		"preserves component NodeType without setting default architecture": {
			runtime: &v1.Runtime{
				NodeType: new("gpu-nodes"),
			},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				NodeType: new("gpu-nodes"),
			},
		},
		"preserves existing Architecture if NodeType not set": {
			runtime: &v1.Runtime{},
			env: []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{
				Architecture: "arm64",
			}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				Architecture: "arm64",
			},
		},
		"preserves job Architecture if NodeType not set": {
			runtime: &v1.Runtime{
				Architecture: "amd64",
			},
			env: []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{
				Architecture: "arm64",
			}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				Architecture: "arm64",
			},
		},
		"clears Architecture if NodeType set in environmentConfig": {
			runtime: &v1.Runtime{
				Architecture: "amd64",
			},
			env: []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{
				NodeType: new("edge-nodes"),
			}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				NodeType: new("edge-nodes"),
			},
		},
		"overrides nodeType with architecture from environmentConfig": {
			runtime: &v1.Runtime{
				NodeType: new("edge-nodes"),
			},
			env: []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{
				Architecture: "arm64",
			}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected: &v1.Runtime{
				Architecture: "arm64",
			},
		},
		"removed nodeType when environmentConfig has empty Runtime falls back to default architecture": {
			runtime: &v1.Runtime{
				NodeType: new("edge-nodes"),
			},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"removed architecture when environmentConfig has empty Runtime falls back to default architecture": {
			runtime: &v1.Runtime{
				Architecture: "arm64",
			},
			env:                 []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{}}},
			getEnv:              "dev",
			defaultArchitecture: "defaultarch",
			expected:            &v1.Runtime{Architecture: "defaultarch"},
		},
		"removed nodeType when environmentConfig has empty Runtime without default architecture": {
			runtime: &v1.Runtime{
				NodeType: new("edge-nodes"),
			},
			env:      []v1.RadixEnvironmentConfig{{Environment: "dev", Runtime: &v1.Runtime{}}},
			getEnv:   "dev",
			expected: &v1.Runtime{},
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			comp := v1.RadixComponent{Runtime: test.runtime, EnvironmentConfig: test.env}
			actual := internal.GetRuntimeForEnvironment(&comp, test.getEnv, test.defaultArchitecture)
			if test.expected == nil {
				assert.Nil(t, actual)
			} else {
				assert.Equal(t, test.expected, actual)
			}
		})
	}

}
