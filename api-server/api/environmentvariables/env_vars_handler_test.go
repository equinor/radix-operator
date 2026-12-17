package environmentvariables

import (
	"context"
	"testing"

	"github.com/equinor/radix-common/utils/slice"
	envvarsmodels "github.com/equinor/radix-operator/api-server/api/environmentvariables/models"
	controllertest "github.com/equinor/radix-operator/api-server/api/test"
	"github.com/equinor/radix-operator/api-server/internal/accounts"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	"github.com/equinor/radix-operator/pkg/apis/envvars"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	operatorutils "github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func Test_GetEnvVars(t *testing.T) {
	namespace := operatorutils.GetEnvironmentNamespace(appName, environmentName)
	t.Run("Get existing env vars", func(t *testing.T) {
		t.Parallel()
		kubeClient, radixClient, _, promClient, commonTestUtils, kubeUtil, _, certClient := setupTest(t)

		envVarsMap := map[string]string{
			"VAR1": "val1",
			"VAR2": "val2",
		}
		err := setupDeployment(&commonTestUtils, kubeClient, radixClient, promClient, certClient, appName, environmentName, componentName, func(builder operatorutils.DeployComponentBuilder) {
			builder.WithEnvironmentVariables(envVarsMap).
				WithSecrets([]string{"SECRET1", "SECRET2"})
		})
		require.NoError(t, err)
		handler := envVarsHandler{
			kubeUtil:        commonTestUtils.GetKubeUtil(),
			inClusterClient: nil,
			accounts:        accounts.Accounts{UserAccount: accounts.Account{Client: kubeClient}},
		}

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsConfigMapName(componentName))
		require.NoError(t, err)

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsMetadataConfigMapName(componentName))
		require.NoError(t, err)

		envVars, err := handler.GetComponentEnvVars(context.Background(), appName, environmentName, componentName)

		assert.NoError(t, err)
		assert.NotEmpty(t, envVars)
		envVarMap := convertToMap(envVars)
		assert.Equal(t, "val1", envVarMap["VAR1"], "Invalid or missing VAR1")
		assert.Equal(t, "val2", envVarMap["VAR2"], "Invalid or missing VAR2")
		_, existsSecret1 := envVarMap["SECRET1"]
		assert.False(t, existsSecret1, "Unexpected secret SECRET1 among env-vars")
		_, existsSecret2 := envVarMap["SECRET2"]
		assert.False(t, existsSecret2, "Unexpected secret SECRET2 among env-vars")
		assertRadixEnvVars(t, envVarMap)
	})

	t.Run("Get and change env vars for job component", func(t *testing.T) {
		t.Parallel()
		kubeClient, radixClient, _, dynamicClient, commonTestUtils, kubeUtil, _, _ := setupTest(t)

		const jobName = "compute-job"
		jobBuilder := operatorutils.NewDeployJobComponentBuilder().
			WithName(jobName).
			WithEnvironmentVariables(map[string]string{
				"VAR1": "val1",
				"VAR2": "val2",
				defaults.RadixCommitHashEnvironmentVariable: "abc123",
			}).
			WithSecrets([]string{"SECRET1"}).
			WithSecretRefs(radixv1.RadixSecretRefs{
				AzureKeyVaults: []radixv1.RadixAzureKeyVault{{
					Name:  "kv1",
					Items: []radixv1.RadixAzureKeyVaultItem{{Name: "item1", EnvVar: "KV_SECRET1"}},
				}},
			})

		rd, err := commonTestUtils.ApplyDeployment(
			context.Background(),
			operatorutils.ARadixDeployment().
				WithDeploymentName("some-depl").
				WithAppName(appName).
				WithEnvironment(environmentName).
				WithJobComponent(jobBuilder).
				WithImageTag("1234"))
		require.NoError(t, err)

		radixRegistration, err := radixClient.RadixV1().RadixRegistrations().Get(context.Background(), rd.Spec.AppName, metav1.GetOptions{}) //nolint:staticcheck
		require.NoError(t, err)

		cfg := config.Config{
			Common: config.CommonConfig{
				ClusterName: clusterName,
				DNSZone:     "dev.radix.equinor.com",
				ClusterType: clusterType,
			},
			PipelineRunner: config.PipelineRunnerConfig{
				ContainerRegistry: "any.container.registry",
			},
			Runtime: config.RuntimeConfig{
				JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
					Base: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{{Name: "scheduler", Image: "job-scheduler:latest"}},
						},
					},
				},
				JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
					Base: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							Containers: []corev1.Container{{Name: "aux", Image: "bash:latest"}},
						},
					},
				},
			},
		}
		ctx := context.Background()
		require.NoError(t, controllertest.SyncRadixDeploymentToDynamic(ctx, dynamicClient, radixClient, rd.Namespace))
		require.NoError(t, dynamicClient.Get(ctx, client.ObjectKeyFromObject(rd), rd))
		deploymentSyncer := deployment.NewDeploymentSyncer(dynamicClient, radixRegistration, rd, nil, cfg)
		require.NoError(t, deploymentSyncer.OnSync(ctx))
		require.NoError(t, controllertest.MirrorDynamicToStaticClients(ctx, rd.Namespace, dynamicClient, kubeClient, radixClient, nil, nil, nil))

		handler := envVarsHandler{
			kubeUtil:        kubeUtil,
			inClusterClient: nil,
			accounts:        accounts.Accounts{UserAccount: accounts.Account{Client: kubeClient}},
			cfg:             cfg,
		}

		envVars, err := handler.GetComponentEnvVars(context.Background(), appName, environmentName, jobName)
		require.NoError(t, err)
		envVarMap := convertToMap(envVars)
		assert.Equal(t, "val1", envVarMap["VAR1"])
		assert.Equal(t, "val2", envVarMap["VAR2"])
		assert.Equal(t, "abc123", envVarMap[defaults.RadixCommitHashEnvironmentVariable])
		assert.NotContains(t, envVarMap, "SECRET1")
		assert.NotContains(t, envVarMap, "KV_SECRET1")
		assertRadixEnvVarsForComponent(t, envVarMap, jobName)

		err = handler.ChangeEnvVar(context.Background(), appName, environmentName, jobName, []envvarsmodels.EnvVarParameter{
			{Name: "VAR2", Value: "new-val2"},
		})
		require.NoError(t, err)

		envVars, err = handler.GetComponentEnvVars(context.Background(), appName, environmentName, jobName)
		require.NoError(t, err)
		var2, found := slice.FindFirst(envVars, func(ev envvarsmodels.EnvVar) bool { return ev.Name == "VAR2" })
		require.True(t, found)
		assert.Equal(t, "new-val2", var2.Value)
		require.NotNil(t, var2.Metadata)
		assert.Equal(t, "val2", var2.Metadata.RadixConfigValue)
	})
}

func Test_ChangeGetEnvVars(t *testing.T) {
	namespace := operatorutils.GetEnvironmentNamespace(appName, environmentName)
	t.Run("Change existing env var", func(t *testing.T) {
		t.Parallel()
		kubeClient, radixClient, _, promClient, commonTestUtils, kubeUtil, _, certClient := setupTest(t)

		envVarsMap := map[string]string{
			"VAR1": "val1",
			"VAR2": "val2",
			"VAR3": "val3",
		}
		err := setupDeployment(&commonTestUtils, kubeClient, radixClient, promClient, certClient, appName, environmentName, componentName, func(builder operatorutils.DeployComponentBuilder) {
			builder.WithEnvironmentVariables(envVarsMap)
		})
		require.NoError(t, err)
		handler := envVarsHandler{
			kubeUtil:        commonTestUtils.GetKubeUtil(),
			inClusterClient: nil,
			accounts:        accounts.Accounts{UserAccount: accounts.Account{Client: kubeClient}},
		}

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsConfigMapName(componentName))
		require.NoError(t, err)

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsMetadataConfigMapName(componentName))
		require.NoError(t, err)

		params := []envvarsmodels.EnvVarParameter{
			{
				Name:  "VAR2",
				Value: "new-val2",
			},
			{
				Name:  "VAR3",
				Value: "new-val3",
			},
		}
		err = handler.ChangeEnvVar(context.Background(), appName, environmentName, componentName, params)

		assert.NoError(t, err)

		envVars, err := handler.GetComponentEnvVars(context.Background(), appName, environmentName, componentName)
		assert.NoError(t, err)
		assert.NotEmpty(t, envVars)
		envVarMap := convertToMap(envVars)
		assert.Equal(t, "val1", envVarMap["VAR1"], "Invalid or missing VAR1")
		assert.Equal(t, "new-val2", envVarMap["VAR2"], "Invalid or missing VAR2")
		assert.Equal(t, "new-val3", envVarMap["VAR3"], "Invalid or missing VAR3")
		assertRadixEnvVars(t, envVarMap)
	})
	t.Run("Skipped changing not-existing env vars", func(t *testing.T) {
		t.Parallel()
		kubeClient, radixClient, _, promClient, commonTestUtils, kubeUtil, _, certClient := setupTest(t)

		envVarsMap := map[string]string{
			"VAR1": "val1",
			"VAR2": "val2",
		}
		err := setupDeployment(&commonTestUtils, kubeClient, radixClient, promClient, certClient, appName, environmentName, componentName, func(builder operatorutils.DeployComponentBuilder) {
			builder.WithEnvironmentVariables(envVarsMap)
		})
		require.NoError(t, err)
		handler := envVarsHandler{
			kubeUtil:        commonTestUtils.GetKubeUtil(),
			inClusterClient: nil,
			accounts:        accounts.Accounts{UserAccount: accounts.Account{Client: kubeClient}},
		}

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsConfigMapName(componentName))
		require.NoError(t, err)

		_, err = kubeUtil.GetConfigMap(context.Background(), namespace, kube.GetEnvVarsMetadataConfigMapName(componentName))
		require.NoError(t, err)

		params := []envvarsmodels.EnvVarParameter{
			{
				Name:  "SOME_NOT_EXISTING_VAR",
				Value: "new-val",
			},
			{
				Name:  "VAR2",
				Value: "new-val2",
			},
		}
		err = handler.ChangeEnvVar(context.Background(), appName, environmentName, componentName, params)

		require.NoError(t, err)

		envVars, err := handler.GetComponentEnvVars(context.Background(), appName, environmentName, componentName)
		assert.NoError(t, err)
		assert.NotEmpty(t, envVars)
		envVarMap := convertToMap(envVars)
		assert.Equal(t, "val1", envVarMap["VAR1"], "Invalid or missing VAR1")
		assert.Equal(t, "new-val2", envVarMap["VAR2"], "Invalid or missing VAR2")
		assertRadixEnvVars(t, envVarMap)
	})
}

func convertToMap(envVars []envvarsmodels.EnvVar) map[string]string {
	return slice.Reduce(envVars, make(map[string]string), func(acc map[string]string, envVar envvarsmodels.EnvVar) map[string]string {
		acc[envVar.Name] = envVar.Value
		return acc
	})
}

func assertRadixEnvVars(t *testing.T, envVarMap map[string]string) {
	t.Helper()
	assertRadixEnvVarsForComponent(t, envVarMap, componentName)
}

func assertRadixEnvVarsForComponent(t *testing.T, envVarMap map[string]string, expectedComponentName string) {
	t.Helper()

	assert.Equal(t, appName, envVarMap[defaults.RadixAppEnvironmentVariable], "Invalid or missing RADIX_APP env-var")
	assert.Equal(t, environmentName, envVarMap[defaults.EnvironmentnameEnvironmentVariable], "Invalid or missing RADIX_ENVIRONMENT env-var")
	assert.Equal(t, clusterName, envVarMap[envvars.ComponentClusterName], "Invalid or missing RADIX_CLUSTERNAME env-var")
	assert.Equal(t, clusterType, envVarMap[envvars.ComponentClusterType], "Invalid or missing RADIX_CLUSTER_TYPE env-var")
	assert.Equal(t, expectedComponentName, envVarMap[defaults.RadixComponentEnvironmentVariable], "Invalid or missing RADIX_COMPONENT env-var")
	assert.Equal(t, "any.container.registry", envVarMap[envvars.ComponentContainerRegistry], "Invalid or missing RADIX_CONTAINER_REGISTRY env-var")
	assert.Equal(t, "dev.radix.equinor.com", envVarMap[envvars.ComponentDNSZone], "Invalid or missing RADIX_DNS_ZONE env-var")
}
