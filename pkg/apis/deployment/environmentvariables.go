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
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/equality"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// GetEnvironmentVariablesForRadixOperator Provides RADIX_* environment variables for Radix operator.
// It requires service account having access to config map in default namespace.
func GetEnvironmentVariablesForRadixOperator(ctx context.Context, dynamicClient client.Client, cfg config.Config, appName string, radixDeployment *v1.RadixDeployment, deployComponent v1.RadixCommonDeployComponent) ([]corev1.EnvVar, error) {
	envVarsConfigMap, _, err := getOrCreateEnvVarsConfigMapAndMetadataMap(ctx, dynamicClient, radixDeployment.GetNamespace(), appName, deployComponent.GetName())
	if err != nil {
		return nil, err
	}

	return GetEnvironmentVariables(appName, cfg, radixDeployment, deployComponent, envVarsConfigMap), nil
}

// GetEnvironmentVariables builds the effective container environment variables for a component.
func GetEnvironmentVariables(appName string, cfg config.Config, radixDeployment *v1.RadixDeployment, deployComponent v1.RadixCommonDeployComponent, envVarConfigMap *corev1.ConfigMap) []corev1.EnvVar {
	var (
		namespace          = radixDeployment.Namespace
		currentEnvironment = radixDeployment.Spec.Environment
	)

	var envVars = getEnvVars(envVarConfigMap, deployComponent.GetEnvironmentVariables())

	envVars = appendDefaultEnvVars(envVars, cfg, currentEnvironment, namespace, appName, deployComponent)

	envVars = append(envVars, utils.GetEnvVarsFromSecrets(deployComponent.GetName(), deployComponent.GetSecrets())...)
	envVars = append(envVars, utils.GetEnvVarsFromAzureKeyVaultSecretRefs(radixDeployment.GetName(), deployComponent.GetName(), deployComponent.GetSecretRefs())...)

	// Sorting envVars to prevent unneccessary restart of deployment due to change in the order of envvars
	// range over maps are not guaranteed to be the same from one iteration to the next. https://go.dev/ref/spec#For_statements
	sort.Slice(envVars, func(i, j int) bool { return envVars[i].Name < envVars[j].Name })

	return envVars
}

func getEnvVars(envVarConfigMap *corev1.ConfigMap, deployComponentEnvVars v1.EnvVarsMap) []corev1.EnvVar {
	envVarConfigMapName := envVarConfigMap.GetName()
	var resultEnvVars []corev1.EnvVar
	usedConfigMapEnvVarNames := map[string]bool{}
	// maps must be sorted to prevent random order of env variable in deployment
	// during stop/start/restart of a single component to prevent restart of other components
	for _, envVarName := range slices.Sorted(maps.Keys(envVarConfigMap.Data)) {
		if utils.IsRadixEnvVar(envVarName) {
			continue
		}
		resultEnvVars = append(resultEnvVars, createEnvVarWithConfigMapRef(envVarConfigMapName, envVarName))
		usedConfigMapEnvVarNames[envVarName] = true
	}

	// add env-vars, not existing in config-map
	for envVarName, envVarValue := range deployComponentEnvVars {
		if _, ok := usedConfigMapEnvVarNames[envVarName]; !ok {
			resultEnvVars = append(resultEnvVars, corev1.EnvVar{
				Name:  envVarName,
				Value: envVarValue,
			})
		}
	}

	return resultEnvVars
}

func removeFromConfigMapEnvVarsNotExistingInRadixconfig(envVarsMap v1.EnvVarsMap, envVarConfigMap *corev1.ConfigMap) {
	envVarCmRefs := maps.Keys(envVarConfigMap.Data)
	for envVarName := range envVarCmRefs {
		if _, ok := envVarsMap[envVarName]; !ok {
			delete(envVarConfigMap.Data, envVarName)
		}
	}
}

func removeFromConfigMapEnvVarsMetadataNotExistingInEnvVarsConfigMap(envVarConfigMap *corev1.ConfigMap, envVarMetadataMap map[string]kube.EnvVarMetadata) {
	for envVarName := range envVarMetadataMap {
		if _, ok := envVarConfigMap.Data[envVarName]; !ok {
			delete(envVarMetadataMap, envVarName)
		}
	}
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

func getOrCreateEnvVarsConfigMapAndMetadataMap(ctx context.Context, dynamicClient client.Client, namespace, appName, componentName string) (*corev1.ConfigMap, *corev1.ConfigMap, error) {
	envVarConfigMap, err := getOrCreateEnvVarsConfigMap(ctx, dynamicClient, namespace, appName, kube.BuildRadixConfigEnvVarsConfigMap(appName, componentName))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create config-map for environment variables metadata: %w", err)
	}
	if envVarConfigMap.Data == nil {
		envVarConfigMap.Data = make(map[string]string)
	}
	envVarMetadataConfigMap, err := getOrCreateEnvVarsConfigMap(ctx, dynamicClient, namespace, appName, kube.BuildRadixConfigEnvVarsMetadataConfigMap(appName, componentName))
	if err != nil {
		return nil, nil, fmt.Errorf("failed to create config-map for environment variables metadata: %w", err)
	}
	if envVarMetadataConfigMap.Data == nil {
		envVarMetadataConfigMap.Data = make(map[string]string)
	}
	return envVarConfigMap, envVarMetadataConfigMap, nil
}

func getOrCreateEnvVarsConfigMap(ctx context.Context, dynamicClient client.Client, namespace, appName string, defaultConfigMap *corev1.ConfigMap) (*corev1.ConfigMap, error) {
	cm := &corev1.ConfigMap{}
	err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: defaultConfigMap.Name}, cm)
	if err != nil && !k8serrors.IsNotFound(err) {
		return nil, err
	}
	if err == nil {
		if appNameLabel, ok := cm.Labels[kube.RadixAppLabel]; ok && !strings.EqualFold(appNameLabel, appName) {
			desired := cm.DeepCopy()
			desired.Labels[kube.RadixAppLabel] = appName
			if err := dynamicClient.Update(ctx, desired); err != nil {
				return nil, err
			}
			return desired, nil
		}
		return cm, nil
	}

	defaultConfigMap.Namespace = namespace
	if err := dynamicClient.Create(ctx, defaultConfigMap); err != nil {
		return nil, err
	}
	log.Ctx(ctx).Info().Msgf("Created config map %s/%s", defaultConfigMap.Namespace, defaultConfigMap.Name)
	return defaultConfigMap, nil
}

func (deploy *Deployment) createOrUpdateEnvironmentVariableConfigMaps(ctx context.Context, deployComponent v1.RadixCommonDeployComponent) error {
	currentEnvVarsConfigMap, envVarsMetadataConfigMap, err := getOrCreateEnvVarsConfigMapAndMetadataMap(ctx, deploy.dynamicClient, deploy.radixDeployment.GetNamespace(), deploy.radixDeployment.Spec.AppName, deployComponent.GetName()) //nolint:staticcheck
	if err != nil {
		return err
	}
	desiredEnvVarsConfigMap := currentEnvVarsConfigMap.DeepCopy()
	envVarsMetadataMap, err := kube.GetEnvVarsMetadataFromConfigMap(ctx, envVarsMetadataConfigMap)
	if err != nil {
		return err
	}

	buildEnvVarsFromRadixConfig(ctx, deployComponent.GetEnvironmentVariables(), desiredEnvVarsConfigMap, envVarsMetadataMap)

	if !equality.Semantic.DeepEqual(currentEnvVarsConfigMap, desiredEnvVarsConfigMap) {
		if err := deploy.dynamicClient.Update(ctx, desiredEnvVarsConfigMap); err != nil {
			return err
		}
	}

	desiredMetadataConfigMap := envVarsMetadataConfigMap.DeepCopy()
	if err := kube.SetEnvVarsMetadataMapToConfigMap(desiredMetadataConfigMap, envVarsMetadataMap); err != nil {
		return err
	}
	if !equality.Semantic.DeepEqual(envVarsMetadataConfigMap, desiredMetadataConfigMap) {
		if err := deploy.dynamicClient.Update(ctx, desiredMetadataConfigMap); err != nil {
			return err
		}
	}
	return nil
}

func buildEnvVarsFromRadixConfig(ctx context.Context, radixConfigEnvVars v1.EnvVarsMap, envVarConfigMap *corev1.ConfigMap, envVarMetadataMap map[string]kube.EnvVarMetadata) {
	if radixConfigEnvVars == nil {
		log.Ctx(ctx).Debug().Msg("No environment variables are set for this RadixDeployment in radixconfig")
		return
	}

	for envVarName, radixConfigEnvVarValue := range radixConfigEnvVars {
		if utils.IsRadixEnvVar(envVarName) {
			continue
		}
		envVarConfigMapValue, foundValueInEnvVarConfigMap := envVarConfigMap.Data[envVarName]
		envVarMetadata, foundEnvVarMetadata := envVarMetadataMap[envVarName]

		if !foundValueInEnvVarConfigMap || !foundEnvVarMetadata { // no such env-var, created or changed in Radix console
			envVarConfigMap.Data[envVarName] = radixConfigEnvVarValue // use env-var from radixconfig
			if foundEnvVarMetadata {                                  // exists metadata without config-map env-var
				delete(envVarMetadataMap, envVarName) // remove this orphaned metadata
			}
			continue
		}

		if !foundEnvVarMetadata { // no metadata to update
			continue
		}

		if strings.EqualFold(envVarConfigMapValue, envVarMetadata.RadixConfigValue) { // config-map env-var is the same as in metadata
			delete(envVarMetadataMap, envVarName)                     // remove metadata (it is not necessary anymore)
			envVarConfigMap.Data[envVarName] = radixConfigEnvVarValue // use env-var from radixconfig
			continue
		}

		// save radixconfig env-var value to metadata
		envVarMetadata.RadixConfigValue = radixConfigEnvVarValue
		envVarMetadataMap[envVarName] = envVarMetadata
		log.Ctx(ctx).Debug().Msgf("RadixConfig environment variable %s has been set or changed in Radix console", envVarName)
	}
	removeFromConfigMapEnvVarsNotExistingInRadixconfig(radixConfigEnvVars, envVarConfigMap)
	removeFromConfigMapEnvVarsMetadataNotExistingInEnvVarsConfigMap(envVarConfigMap, envVarMetadataMap)
}
