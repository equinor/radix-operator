package environmentvariables

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/equinor/radix-common/utils/slice"
	envvarsmodels "github.com/equinor/radix-operator/api-server/api/environmentvariables/models"
	"github.com/equinor/radix-operator/api-server/internal/accounts"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	crdUtils "github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
)

type EnvVarsHandler interface {
	GetComponentEnvVars(ctx context.Context, appName string, envName string, componentName string) ([]envvarsmodels.EnvVar, error)
	ChangeEnvVar(ctx context.Context, appName, envName, componentName string, envVarsParams []envvarsmodels.EnvVarParameter) error
}

// EnvVarsHandler Instance variables
type envVarsHandler struct {
	kubeUtil        *kube.Kube
	inClusterClient kubernetes.Interface
	accounts        accounts.Accounts
	cfg             config.Config
}

// NewEnvVarsHandler creates a new EnvVarsHandler
func NewEnvVarsHandler(accounts accounts.Accounts, cfg config.Config) EnvVarsHandler {
	kubeUtil, _ := kube.New(accounts.UserAccount.Client, accounts.UserAccount.RadixClient, accounts.UserAccount.KedaClient, accounts.UserAccount.SecretProviderClient)
	return &envVarsHandler{
		kubeUtil:        kubeUtil,
		inClusterClient: accounts.ServiceAccount.Client,
		accounts:        accounts,
		cfg:             cfg,
	}
}

// GetComponentEnvVars Get environment variables with metadata for the component
func (eh *envVarsHandler) GetComponentEnvVars(ctx context.Context, appName string, envName string, componentName string) ([]envvarsmodels.EnvVar, error) {
	namespace := crdUtils.GetEnvironmentNamespace(appName, envName)

	rd, err := kube.GetActiveDeployment(ctx, eh.kubeUtil.RadixClient(), namespace)
	if err != nil {
		return nil, err
	}
	radixDeployComponent := getComponent(rd, componentName)
	if radixDeployComponent == nil {
		return nil, fmt.Errorf("RadixDeployComponent not found by name")
	}
	envVarsConfigMap, _, envVarsMetadataMap, err := eh.kubeUtil.GetEnvVarsConfigMapAndMetadataMap(ctx, namespace, componentName)
	if err != nil {
		return nil, err
	}
	secretNamesMap := make(map[string]any)
	secretNamesMap = appendKeysToMap(secretNamesMap, radixDeployComponent.GetSecrets())
	secretNamesMap = appendSecretRefsKeysToMap(secretNamesMap, radixDeployComponent.GetSecretRefs())

	var envVars []corev1.EnvVar
	if radixDeployComponent.GetType() == v1.RadixComponentTypeJob {
		envVars = slice.FindAll(
			deployment.GetEnvironmentVariables(appName, eh.cfg, rd, radixDeployComponent, envVarsConfigMap),
			isNonSecretEnvVar,
		)
	} else {
		envVars, err = eh.getDeploymentEnvironmentVariables(ctx, appName, rd.Spec.Environment, radixDeployComponent)
		if err != nil {
			return nil, err
		}
	}

	var apiEnvVars []envvarsmodels.EnvVar
	for _, envVar := range envVars {
		apiEnvVar := envvarsmodels.EnvVar{Name: envVar.Name}
		if envVar.ValueFrom == nil {
			apiEnvVar.Value = envVar.Value
			apiEnvVars = append(apiEnvVars, apiEnvVar)
			continue
		}
		if _, ok := secretNamesMap[envVar.Name]; ok {
			continue // skip secrets
		}
		if envVarsConfigMap.Data == nil {
			continue
		}
		if envVarValue, foundValue := envVarsConfigMap.Data[envVar.Name]; foundValue {
			apiEnvVar.Value = envVarValue
		}
		if envVarsMetadataMap != nil {
			if envVarMetadata, foundMetadata := envVarsMetadataMap[envVar.Name]; foundMetadata {
				apiEnvVar.Metadata = &envvarsmodels.EnvVarMetadata{RadixConfigValue: envVarMetadata.RadixConfigValue}
			}
		}
		apiEnvVars = append(apiEnvVars, apiEnvVar)
	}
	sort.Slice(apiEnvVars, func(i, j int) bool { return apiEnvVars[i].Name < apiEnvVars[j].Name })
	return apiEnvVars, nil
}

func appendKeysToMap(namesMap map[string]any, values []string) map[string]any {
	for _, value := range values {
		namesMap[value] = true
	}
	return namesMap
}

func appendSecretRefsKeysToMap(namesMap map[string]any, secretRefs v1.RadixSecretRefs) map[string]any {
	for _, azureKeyVault := range secretRefs.AzureKeyVaults {
		for _, keyVaultItem := range azureKeyVault.Items {
			namesMap[keyVaultItem.EnvVar] = true
		}
	}
	return namesMap
}

// ChangeEnvVar Change environment variables
func (eh *envVarsHandler) ChangeEnvVar(ctx context.Context, appName, envName, componentName string, envVarsParams []envvarsmodels.EnvVarParameter) error {
	namespace := crdUtils.GetEnvironmentNamespace(appName, envName)
	currentEnvVarsConfigMap, envVarsMetadataConfigMap, envVarsMetadataMap, err := eh.kubeUtil.GetEnvVarsConfigMapAndMetadataMap(ctx, namespace, componentName)
	desiredEnvVarsConfigMap := currentEnvVarsConfigMap.DeepCopy()
	if err != nil {
		return err
	}
	hasChanges := false
	for _, envVarParam := range envVarsParams {
		if crdUtils.IsRadixEnvVar(envVarParam.Name) {
			continue
		}
		currentEnvVarValue, foundEnvVar := desiredEnvVarsConfigMap.Data[envVarParam.Name]
		if !foundEnvVar {

			log.Ctx(ctx).Info().Msgf("Not found changing variable %s", envVarParam.Name)
			hasChanges = true
			delete(envVarsMetadataMap, envVarParam.Name)
			continue
		}
		newEnvVarValue := strings.TrimSpace(envVarParam.Value)
		desiredEnvVarsConfigMap.Data[envVarParam.Name] = newEnvVarValue
		hasChanges = true
		metadata, foundMetadata := envVarsMetadataMap[envVarParam.Name]
		if foundMetadata {
			if strings.EqualFold(metadata.RadixConfigValue, newEnvVarValue) {
				delete(envVarsMetadataMap, envVarParam.Name) // delete metadata for equal value in radixconfig
			}
			continue
		}
		if !strings.EqualFold(currentEnvVarValue, newEnvVarValue) { // create metadata for changed env-var
			envVarsMetadataMap[envVarParam.Name] = kube.EnvVarMetadata{RadixConfigValue: currentEnvVarValue}
		}
	}
	if !hasChanges {
		return nil
	}
	err = eh.kubeUtil.ApplyConfigMap(ctx, namespace, currentEnvVarsConfigMap, desiredEnvVarsConfigMap)
	if err != nil {
		return err
	}
	return eh.kubeUtil.ApplyEnvVarsMetadataConfigMap(ctx, namespace, envVarsMetadataConfigMap, envVarsMetadataMap)
}

func (eh *envVarsHandler) getDeploymentEnvironmentVariables(ctx context.Context, appName, envName string, radixDeployComponent v1.RadixCommonDeployComponent) ([]corev1.EnvVar, error) {
	deployment, err := eh.accounts.UserAccount.Client.AppsV1().Deployments(crdUtils.GetEnvironmentNamespace(appName, envName)).Get(ctx, radixDeployComponent.GetName(), metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	componentContainer, ok := slice.FindFirst(deployment.Spec.Template.Spec.Containers, func(container corev1.Container) bool { return container.Name == radixDeployComponent.GetName() })
	if !ok {
		return nil, fmt.Errorf("container %s not found in deployment", radixDeployComponent.GetName())
	}
	return slice.FindAll(componentContainer.Env, isNonSecretEnvVar), nil
}

func isNonSecretEnvVar(envVar corev1.EnvVar) bool {
	return envVar.ValueFrom == nil || envVar.ValueFrom.SecretKeyRef == nil
}

func getComponent(rd *v1.RadixDeployment, componentName string) v1.RadixCommonDeployComponent {
	for _, component := range rd.Spec.Components {
		if strings.EqualFold(component.Name, componentName) {
			return &component
		}
	}
	for _, jobComponent := range rd.Spec.Jobs {
		if strings.EqualFold(jobComponent.Name, componentName) {
			return &jobComponent
		}
	}
	return nil
}
