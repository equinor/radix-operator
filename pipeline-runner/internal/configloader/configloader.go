package configloader

import (
	"context"
	"fmt"
	"os"

	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/utils/configcodec"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func LoadConfig(ctx context.Context, dynamicClient client.Client, pipelineArgs model.PipelineArguments) (config.Config, error) {
	configDataReader := func() ([]byte, error) {
		return loadConfigDataFromConfigMap(ctx, dynamicClient, pipelineArgs.ConfigMapName, pipelineArgs.ConfigMapNamespace, pipelineArgs.ConfigMapKey)
	}

	configFile := os.Getenv("CONFIG_OVERRIDE_FILENAME")
	if configFile != "" {
		configDataReader = func() ([]byte, error) {
			return loadConfigDataFromFile(configFile)
		}
	}

	configYaml, err := configDataReader()
	if err != nil {
		return config.Config{}, fmt.Errorf("failed to read config data: %w", err)
	}

	var cfg config.Config
	if err := configcodec.Decode([]byte(configYaml), &cfg); err != nil {
		return config.Config{}, fmt.Errorf("failed to decode config data: %w", err)
	}
	return cfg, nil
}

func loadConfigDataFromConfigMap(ctx context.Context, dynamicClient client.Client, configMapName, configMapNamespace, configMapKey string) ([]byte, error) {
	configCm := &corev1.ConfigMap{Name: configMapName, Namespace: configMapNamespace}
	if err := dynamicClient.Get(ctx, client.ObjectKeyFromObject(configCm), configCm); err != nil {
		return nil, fmt.Errorf("failed to read configmap %s/%s: %w", configMapNamespace, configMapName, err)
	}

	configYaml, ok := configCm.Data[configMapKey]
	if !ok {
		return nil, fmt.Errorf("configmap %s/%s does not contain key '%s'", configMapNamespace, configMapName, configMapKey)
	}
	return []byte(configYaml), nil
}

func loadConfigDataFromFile(file string) ([]byte, error) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, fmt.Errorf("failed to read file %s: %w", file, err)
	}
	return data, nil
}
