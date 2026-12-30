package internal

import (
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/pointers"
)

// GetRuntimeForEnvironment Returns Runtime configuration by combining Runtime from the
// specified environment with Runtime configuration on the component level.
// When neither Architecture nor NodeType is set, Architecture defaults to defaultArchitecture.
func GetRuntimeForEnvironment(radixComponent v1.RadixCommonComponent, environment string, defaultArchitecture string) *v1.Runtime {
	var runtime *v1.Runtime
	environmentSpecificConfig := radixComponent.GetEnvironmentConfigByName(environment)
	if !pointers.IsNil(environmentSpecificConfig) {
		runtime = environmentSpecificConfig.GetRuntime()
	}
	if runtime == nil {
		runtime = radixComponent.GetRuntime()
	}
	if runtime == nil || (runtime.Architecture == "" && (runtime.NodeType == nil || *runtime.NodeType == "")) {
		if defaultArchitecture != "" {
			return &v1.Runtime{
				Architecture: defaultArchitecture,
			}
		}
		return runtime
	}
	return runtime
}
