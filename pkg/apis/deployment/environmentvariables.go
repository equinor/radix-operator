package deployment

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/envvars"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

// GetEnvironmentVariables builds the effective container environment variables for a component.
// It does not read or modify the env-vars config-map, which is created and updated by createOrUpdateVariablesConfigMap.
func GetEnvironmentVariables(cfg config.Config, appName string, radixDeployment *v1.RadixDeployment, deployComponent v1.RadixCommonDeployComponent) []corev1.EnvVar {
	var (
		namespace          = radixDeployment.Namespace
		currentEnvironment = radixDeployment.Spec.Environment
	)

	var envVars = getComponentEnvVars(kube.GetEnvVarsConfigMapName(deployComponent.GetName()), deployComponent.GetEnvironmentVariables())

	envVars = appendDefaultEnvVars(envVars, cfg, currentEnvironment, namespace, appName, deployComponent)

	envVars = append(envVars, utils.GetEnvVarsFromSecrets(deployComponent.GetName(), deployComponent.GetSecrets())...)
	envVars = append(envVars, utils.GetEnvVarsFromAzureKeyVaultSecretRefs(radixDeployment.GetName(), deployComponent.GetName(), deployComponent.GetSecretRefs())...)

	// Sorting envVars to prevent unneccessary restart of deployment due to change in the order of envvars
	// range over maps are not guaranteed to be the same from one iteration to the next. https://go.dev/ref/spec#For_statements
	sort.Slice(envVars, func(i, j int) bool { return envVars[i].Name < envVars[j].Name })

	return envVars
}

// getComponentEnvVars references every non-Radix env-var from the env-vars config-map, since they can be changed in Radix console.
// A missing config-map key is intentionally not handled here: Kubernetes will not start the container until it is set.
func getComponentEnvVars(envVarConfigMapName string, deployComponentEnvVars v1.EnvVarsMap) []corev1.EnvVar {
	var resultEnvVars []corev1.EnvVar
	// maps must be sorted to prevent random order of env variable in deployment
	// during stop/start/restart of a single component to prevent restart of other components
	for _, envVarName := range slices.Sorted(maps.Keys(deployComponentEnvVars)) {
		// RADIX_* env-vars are never stored in the config-map
		if utils.IsRadixEnvVar(envVarName) {
			resultEnvVars = append(resultEnvVars, corev1.EnvVar{Name: envVarName, Value: deployComponentEnvVars[envVarName]})
			continue
		}
		resultEnvVars = append(resultEnvVars, createEnvVarWithConfigMapRef(envVarConfigMapName, envVarName))
	}
	return resultEnvVars
}

func createEnvVarWithConfigMapRef(envVarConfigMapName, envVarName string) corev1.EnvVar {
	return corev1.EnvVar{
		Name: envVarName,
		ValueFrom: &corev1.EnvVarSource{
			ConfigMapKeyRef: &corev1.ConfigMapKeySelector{
				Name: envVarConfigMapName,
				Key:  envVarName,
			},
		},
	}
}

func appendDefaultEnvVars(envVars []corev1.EnvVar, cfg config.Config, currentEnvironment, namespace, appName string, deployComponent v1.RadixCommonDeployComponent) []corev1.EnvVar {
	envVarSet := utils.NewEnvironmentVariablesSet().Init(envVars)

	envVarSet.Add(envvars.ComponentClusterType, cfg.Common.ClusterType)
	envVarSet.Add(envvars.ComponentContainerRegistry, cfg.PipelineRunner.ContainerRegistry)
	envVarSet.Add(envvars.ComponentDNSZone, cfg.Common.DNSZone)
	envVarSet.Add(envvars.ComponentClusterName, cfg.Common.ClusterName)
	envVarSet.Add(defaults.EnvironmentnameEnvironmentVariable, currentEnvironment)
	envVarSet.Add(defaults.RadixAppEnvironmentVariable, appName)
	envVarSet.Add(defaults.RadixComponentEnvironmentVariable, deployComponent.GetName())

	isPortPublic := deployComponent.GetPublicPort() != "" || deployComponent.IsPublic()
	if isPortPublic {
		canonicalHostName := getHostName(deployComponent.GetName(), namespace, cfg.Common.ClusterName, cfg.Common.DNSZone)
		publicHostName := getActiveClusterHostName(deployComponent.GetName(), namespace, cfg.Common.DNSZone)
		envVarSet.Add(defaults.PublicEndpointEnvironmentVariable, publicHostName)
		envVarSet.Add(defaults.CanonicalEndpointEnvironmentVariable, canonicalHostName)
	}

	ports := deployComponent.GetPorts()
	if len(ports) > 0 {
		portNumbers, portNames := getPortNumbersAndNamesString(ports)
		envVarSet.Add(defaults.RadixPortsEnvironmentVariable, portNumbers)
		envVarSet.Add(defaults.RadixPortNamesEnvironmentVariable, portNames)
	}

	return envVarSet.Items()
}

func getPortNumbersAndNamesString(ports []v1.ComponentPort) (string, string) {
	var portNumbers strings.Builder
	var portNames strings.Builder
	portNumbers.WriteString("(")
	portNames.WriteString("(")

	portsSize := len(ports)
	for i, portObj := range ports {
		portNumbers.WriteString(strconv.FormatInt(int64(portObj.Port), 10))
		portNames.WriteString(portObj.Name)

		if i < portsSize-1 {
			portNumbers.WriteString(" ")
			portNames.WriteString(" ")
		}
	}

	portNumbers.WriteString(")")
	portNames.WriteString(")")
	return portNumbers.String(), portNames.String()
}

// createOrUpdateVariablesAndMetadataConfigMaps creates or updates the env-vars-metadata and env-vars config-maps for the component.
// Metadata is updated first, as it decides which variables keep the value changed in Radix console.
func (deploy *Deployment) createOrUpdateVariablesAndMetadataConfigMaps(ctx context.Context, deployComponent v1.RadixCommonDeployComponent) error {
	metadata, err := deploy.createOrUpdateVariablesMetadataConfigMap(ctx, deployComponent)
	if err != nil {
		return err
	}
	return deploy.createOrUpdateVariablesConfigMap(ctx, deployComponent, metadata)
}

// createOrUpdateVariablesMetadataConfigMap creates or updates the env-vars-metadata config-map for the component.
// It must be called before createOrUpdateVariablesConfigMap, which needs the returned metadata to keep values changed in Radix console.
func (deploy *Deployment) createOrUpdateVariablesMetadataConfigMap(ctx context.Context, deployComponent v1.RadixCommonDeployComponent) (map[string]kube.EnvVarMetadata, error) {
	namespace := deploy.radixDeployment.GetNamespace()
	appName := deploy.radixDeployment.Spec.AppName //nolint:staticcheck
	componentName := deployComponent.GetName()

	currentVarsConfigMap := &corev1.ConfigMap{}
	if err := deploy.dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: kube.GetEnvVarsConfigMapName(componentName)}, currentVarsConfigMap); client.IgnoreNotFound(err) != nil {
		return nil, fmt.Errorf("failed to get environment variables config-map for component %s: %w", componentName, err)
	}

	var desiredMetadata map[string]kube.EnvVarMetadata
	metadataConfigMap := &corev1.ConfigMap{Name: kube.GetEnvVarsMetadataConfigMapName(componentName), Namespace: namespace}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, metadataConfigMap, func() error {

		metadataConfigMap.Labels = radixlabels.Merge(metadataConfigMap.Labels, map[string]string{
			kube.RadixAppLabel:           appName,
			kube.RadixComponentLabel:     componentName,
			kube.RadixConfigMapTypeLabel: string(kube.EnvVarsMetadataConfigMap),
		})

		currentMetadata, err := kube.GetEnvVarsMetadataFromConfigMap(metadataConfigMap)
		if err != nil {
			return err
		}
		componentVars := deployComponent.GetEnvironmentVariables()
		if componentVars == nil {
			desiredMetadata = currentMetadata
			return kube.SetEnvVarsMetadataMapToConfigMap(metadataConfigMap, desiredMetadata)
		}
		// metadata holds the RadixDeployment value for variables changed in Radix console
		desiredMetadata = make(map[string]kube.EnvVarMetadata)
		for name, value := range componentVars {
			if !utils.IsRadixEnvVar(name) && isChangedInRadixConsole(name, currentVarsConfigMap.Data, currentMetadata) {
				desiredMetadata[name] = kube.EnvVarMetadata{RadixConfigValue: value}
			}
		}
		return kube.SetEnvVarsMetadataMapToConfigMap(metadataConfigMap, desiredMetadata)
	})
	if err != nil {
		return nil, fmt.Errorf("failed to create or update environment variables metadata config-map for component %s: %w", componentName, err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", namespace).Str("configmap", metadataConfigMap.Name).Str("op", string(op)).Msg("reconcile environment variables metadata ConfigMap")
	}
	return desiredMetadata, nil
}

// createOrUpdateVariablesConfigMap creates or updates the env-vars config-map for the component with the variables from the RadixDeployment.
// Values changed in Radix console, as recorded in metadata, are kept.
func (deploy *Deployment) createOrUpdateVariablesConfigMap(ctx context.Context, deployComponent v1.RadixCommonDeployComponent, metadata map[string]kube.EnvVarMetadata) error {
	namespace := deploy.radixDeployment.GetNamespace()
	appName := deploy.radixDeployment.Spec.AppName //nolint:staticcheck
	componentName := deployComponent.GetName()

	varsConfigMap := &corev1.ConfigMap{Name: kube.GetEnvVarsConfigMapName(componentName), Namespace: namespace}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, varsConfigMap, func() error {
		varsConfigMap.Labels = radixlabels.Merge(varsConfigMap.Labels, map[string]string{
			kube.RadixAppLabel:           appName,
			kube.RadixComponentLabel:     componentName,
			kube.RadixConfigMapTypeLabel: string(kube.EnvVarsConfigMap),
		})
		componentVars := deployComponent.GetEnvironmentVariables()
		if componentVars == nil {
			return nil
		}
		desiredVars := make(map[string]string)
		for name, value := range componentVars {
			if utils.IsRadixEnvVar(name) {
				continue
			}
			if isChangedInRadixConsole(name, varsConfigMap.Data, metadata) {
				desiredVars[name] = varsConfigMap.Data[name]
				continue
			}
			desiredVars[name] = value
		}
		varsConfigMap.Data = desiredVars
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to create or update environment variables config-map for component %s: %w", componentName, err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", namespace).Str("configmap", varsConfigMap.Name).Str("op", string(op)).Msg("reconcile environment variables ConfigMap")
	}
	return nil
}

// isChangedInRadixConsole reports whether the variable has a value that differs from the RadixDeployment value recorded in metadata
func isChangedInRadixConsole(name string, vars map[string]string, metadata map[string]kube.EnvVarMetadata) bool {
	value, hasValue := vars[name]
	varMetadata, hasMetadata := metadata[name]
	return hasValue && hasMetadata && !strings.EqualFold(value, varMetadata.RadixConfigValue)
}
