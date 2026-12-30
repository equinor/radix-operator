package configloader

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pkg/apis/config"
	commonTest "github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils/configcodec"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
)

func getValidConfig(t *testing.T) config.Config {
	t.Helper()

	_, testFile, _, ok := runtime.Caller(0)
	require.True(t, ok)
	configYaml, err := os.ReadFile(filepath.Join(filepath.Dir(testFile), "../../../pkg/apis/config/testdata/config-happypath.yaml"))
	require.NoError(t, err)

	var cfg config.Config
	require.NoError(t, configcodec.Decode(configYaml, &cfg))
	return cfg
}

func TestLoadConfig_LoadsConfigFromConfigMap(t *testing.T) {
	const configMapName, configMapNamespace, configMapKey = "pipeline-config", "pipeline-namespace", "configYaml"
	expectedConfig := getValidConfig(t)
	expectedConfig.Common.ClusterName = "config-map-cluster"
	configYaml, err := configcodec.Encode(expectedConfig)
	require.NoError(t, err)
	require.NoError(t, configcodec.Decode(configYaml, &expectedConfig))

	dynamicClient := commonTest.CreateClient(&corev1.ConfigMap{
		Name:      configMapName,
		Namespace: configMapNamespace,
		Data:      map[string]string{configMapKey: string(configYaml)},
	})

	actualConfig, err := LoadConfig(context.Background(), dynamicClient, model.PipelineArguments{
		ConfigMapName:      configMapName,
		ConfigMapNamespace: configMapNamespace,
		ConfigMapKey:       configMapKey,
	})

	require.NoError(t, err)
	assert.Equal(t, expectedConfig, actualConfig)
}

func TestLoadConfig_ConfigMapErrors(t *testing.T) {
	const configMapName, configMapNamespace, configMapKey = "pipeline-config", "pipeline-namespace", "configYaml"
	tests := map[string]struct {
		configMap     *corev1.ConfigMap
		expectedError string
	}{
		"config map does not exist": {
			expectedError: "failed to read configmap pipeline-namespace/pipeline-config",
		},
		"config map does not contain configYaml": {
			configMap: &corev1.ConfigMap{
				Name:      configMapName,
				Namespace: configMapNamespace,
				Data: map[string]string{
					"incorrectKey": "{}",
				},
			},
			expectedError: "does not contain key 'configYaml'",
		},
		"config is invalid": {
			configMap: &corev1.ConfigMap{
				Name:      configMapName,
				Namespace: configMapNamespace,
				Data:      map[string]string{"configYaml": "{"},
			},
			expectedError: "failed to decode config data",
		},
	}

	for name, testCase := range tests {
		t.Run(name, func(t *testing.T) {
			dynamicClient := commonTest.CreateClient()
			if testCase.configMap != nil {
				dynamicClient = commonTest.CreateClient(testCase.configMap)
			}

			_, err := LoadConfig(context.Background(), dynamicClient, model.PipelineArguments{
				ConfigMapName:      configMapName,
				ConfigMapNamespace: configMapNamespace,
				ConfigMapKey:       configMapKey,
			})

			assert.ErrorContains(t, err, testCase.expectedError)
		})
	}
}

func TestLoadConfig_ConfigOverrideFileTakesPrecedence(t *testing.T) {
	expectedConfig := getValidConfig(t)
	expectedConfig.Common.ClusterName = "override-file-cluster"
	configYaml, err := configcodec.Encode(expectedConfig)
	require.NoError(t, err)
	require.NoError(t, configcodec.Decode(configYaml, &expectedConfig))
	configFile := filepath.Join(t.TempDir(), "config.yaml")
	require.NoError(t, os.WriteFile(configFile, configYaml, 0o600))
	t.Setenv("CONFIG_OVERRIDE_FILENAME", configFile)

	actualConfig, err := LoadConfig(context.Background(), commonTest.CreateClient(), model.PipelineArguments{
		ConfigMapName:      "missing-config-map",
		ConfigMapNamespace: "missing-namespace",
	})

	require.NoError(t, err)
	assert.Equal(t, expectedConfig, actualConfig)
}
