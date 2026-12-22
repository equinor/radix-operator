package deployment

import (
	"context"
	"strings"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/envvars"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type testEnvProps struct {
	dynamicClient client.Client
	cfg           config.Config
}

func Test_getEnvVars(t *testing.T) {
	const cmName = "env-vars-cm"
	cmRef := func(name string) corev1.EnvVar { return createEnvVarWithConfigMapRef(cmName, name) }

	scenarios := map[string]struct {
		componentVars  v1.EnvVarsMap
		expectedEnvVar []corev1.EnvVar
	}{
		"component vars are referenced from config map, sorted by name": {
			componentVars:  v1.EnvVarsMap{"d_key": "4", "a_key": "1", "c_key": "3", "b_key": "2"},
			expectedEnvVar: []corev1.EnvVar{cmRef("a_key"), cmRef("b_key"), cmRef("c_key"), cmRef("d_key")},
		},
		"no env vars when component has no vars": {
			componentVars:  nil,
			expectedEnvVar: nil,
		},
		"radix vars are set by value": {
			componentVars:  v1.EnvVarsMap{"VAR1": "rd1", "RADIX_GIT_COMMIT_HASH": "rd-hash"},
			expectedEnvVar: []corev1.EnvVar{{Name: "RADIX_GIT_COMMIT_HASH", Value: "rd-hash"}, cmRef("VAR1")},
		},
	}

	for name, scenario := range scenarios {
		t.Run(name, func(t *testing.T) {
			actual := getComponentEnvVars(cmName, scenario.componentVars)
			assert.Equal(t, scenario.expectedEnvVar, actual)
		})
	}
}

func Test_createOrUpdateVariablesAndMetadataConfigMaps(t *testing.T) {
	const appName, envName, componentName = "any-app", "dev", "any-component"
	namespace := utils.GetEnvironmentNamespace(appName, envName)
	expectedLabels := func(cmType kube.RadixConfigMapType) map[string]string {
		return map[string]string{kube.RadixAppLabel: appName, kube.RadixComponentLabel: componentName, kube.RadixConfigMapTypeLabel: string(cmType)}
	}

	scenarios := map[string]struct {
		existingVars     map[string]string
		existingMetadata map[string]kube.EnvVarMetadata
		existingAppLabel string
		componentVars    v1.EnvVarsMap
		expectedVars     map[string]string
		expectedMetadata map[string]kube.EnvVarMetadata
	}{
		"creates config maps without RADIX_ variables": {
			componentVars:    v1.EnvVarsMap{"VAR1": "val1", "RADIX_GIT_COMMIT_HASH": "hash"},
			expectedVars:     map[string]string{"VAR1": "val1"},
			expectedMetadata: map[string]kube.EnvVarMetadata{},
		},
		"keeps value changed in Radix console": {
			existingVars:     map[string]string{"VAR1": "console-val"},
			existingMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "old-val"}},
			componentVars:    v1.EnvVarsMap{"VAR1": "new-val"},
			expectedVars:     map[string]string{"VAR1": "console-val"},
			expectedMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "new-val"}},
		},
		"uses new RadixDeployment value when Radix console value equals the previous RadixDeployment value": {
			existingVars:     map[string]string{"VAR1": "old-val"},
			existingMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "old-val"}},
			componentVars:    v1.EnvVarsMap{"VAR1": "new-val"},
			expectedVars:     map[string]string{"VAR1": "new-val"},
			expectedMetadata: map[string]kube.EnvVarMetadata{},
		},
		"keeps existing variables and metadata when component has no variables": {
			existingVars:     map[string]string{"VAR1": "console-val"},
			existingMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "old-val"}},
			componentVars:    nil,
			expectedVars:     map[string]string{"VAR1": "console-val"},
			expectedMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "old-val"}},
		},
		"removes variables not in component": {
			existingVars:     map[string]string{"VAR1": "val1", "OBSOLETE": "x"},
			componentVars:    v1.EnvVarsMap{"VAR1": "val1"},
			expectedVars:     map[string]string{"VAR1": "val1"},
			expectedMetadata: map[string]kube.EnvVarMetadata{},
		},
		"fixes wrong app label": {
			existingVars:     map[string]string{"VAR1": "val1"},
			existingAppLabel: "other-app",
			componentVars:    v1.EnvVarsMap{"VAR1": "val1"},
			expectedVars:     map[string]string{"VAR1": "val1"},
			expectedMetadata: map[string]kube.EnvVarMetadata{},
		},
	}

	for name, scenario := range scenarios {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			dynamicClient := test.CreateClient()
			if scenario.existingVars != nil {
				varsCm := kube.BuildRadixConfigEnvVarsConfigMap(appName, componentName)
				varsCm.Namespace = namespace
				varsCm.Data = scenario.existingVars
				metadataCm := kube.BuildRadixConfigEnvVarsMetadataConfigMap(appName, componentName)
				metadataCm.Namespace = namespace
				if scenario.existingMetadata != nil {
					require.NoError(t, kube.SetEnvVarsMetadataMapToConfigMap(metadataCm, scenario.existingMetadata))
				}
				if scenario.existingAppLabel != "" {
					varsCm.Labels[kube.RadixAppLabel] = scenario.existingAppLabel
					metadataCm.Labels[kube.RadixAppLabel] = scenario.existingAppLabel
				}
				require.NoError(t, dynamicClient.Create(ctx, varsCm))
				require.NoError(t, dynamicClient.Create(ctx, metadataCm))
			}
			deploy := &Deployment{
				radixDeployment: utils.ARadixDeployment().WithAppName(appName).WithEnvironment(envName).BuildRD(),
				dynamicClient:   dynamicClient,
			}

			err := deploy.createOrUpdateVariablesAndMetadataConfigMaps(ctx, &v1.RadixDeployComponent{Name: componentName, EnvironmentVariables: scenario.componentVars})
			require.NoError(t, err)

			varsCm, metadataCm, actualMetadata, err := getEnvVarsConfigMapAndMetadataMap(ctx, dynamicClient, namespace, componentName)
			require.NoError(t, err)
			assert.Equal(t, scenario.expectedVars, varsCm.Data)
			assert.Equal(t, scenario.expectedMetadata, actualMetadata)
			assert.Equal(t, expectedLabels(kube.EnvVarsConfigMap), varsCm.Labels)
			assert.Equal(t, expectedLabels(kube.EnvVarsMetadataConfigMap), metadataCm.Labels)
		})
	}
}

func Test_GetEnvironmentVariables(t *testing.T) {
	appName := "any-app"
	envName := "dev"
	componentName := "any-component"

	t.Run("static env vars are set", func(t *testing.T) {
		testEnv := setupTestEnv(t)

		rd := testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
			componentBuilder.WithEnvironmentVariables(map[string]string{
				"VAR1": "val1",
			})
		})

		envVars := GetEnvironmentVariables(testEnv.cfg, appName, rd, &rd.Spec.Components[0])

		resultEnvVarsMap := map[string]corev1.EnvVar{}
		for _, envVar := range envVars {
			resultEnvVarsMap[envVar.Name] = envVar
		}

		assert.Equal(t, appName, resultEnvVarsMap[defaults.RadixAppEnvironmentVariable].Value)
		assert.Equal(t, envName, resultEnvVarsMap[defaults.EnvironmentnameEnvironmentVariable].Value)
		assert.Equal(t, testEnv.cfg.Common.ClusterName, resultEnvVarsMap[envvars.ComponentClusterName].Value)
		assert.Equal(t, testEnv.cfg.Common.ClusterType, resultEnvVarsMap[envvars.ComponentClusterType].Value)
		assert.Equal(t, componentName, resultEnvVarsMap[defaults.RadixComponentEnvironmentVariable].Value)
		assert.Equal(t, testEnv.cfg.PipelineRunner.ContainerRegistry, resultEnvVarsMap[envvars.ComponentContainerRegistry].Value)
		assert.Equal(t, testEnv.cfg.Common.DNSZone, resultEnvVarsMap[envvars.ComponentDNSZone].Value)
	})

	t.Run("custom env vars from radix config", func(t *testing.T) {
		testEnv := setupTestEnv(t)

		rd := testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
			componentBuilder.WithEnvironmentVariables(map[string]string{
				"VAR1": "val1",
				"VAR2": "val2",
				"VAR3": "val3",
			})
		})

		envVars := GetEnvironmentVariables(testEnv.cfg, appName, rd, &rd.Spec.Components[0])

		resultEnvVarsMap := map[string]corev1.EnvVar{}
		for _, envVar := range envVars {
			resultEnvVarsMap[envVar.Name] = envVar
		}

		for _, name := range []string{"VAR1", "VAR2", "VAR3"} {
			envVar, ok := resultEnvVarsMap[name]
			assert.True(t, ok, "%s should be present in env vars", name)
			require.NotNil(t, envVar.ValueFrom)
			require.NotNil(t, envVar.ValueFrom.ConfigMapKeyRef)
			assert.Equal(t, name, envVar.ValueFrom.ConfigMapKeyRef.Key)
		}
	})

	t.Run("restart triggered env var is set by value in the component deployment", func(t *testing.T) {
		testEnv := setupTestEnv(t)
		const restartTimestamp = "2026-12-21T09:00:00Z"

		testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
			componentBuilder.WithEnvironmentVariables(map[string]string{
				"VAR1":                                   "val1",
				defaults.RadixRestartEnvironmentVariable: restartTimestamp,
			})
		})

		deployment := &appsv1.Deployment{}
		err := testEnv.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: utils.GetEnvironmentNamespace(appName, envName), Name: componentName}, deployment)
		require.NoError(t, err)
		require.Len(t, deployment.Spec.Template.Spec.Containers, 1)
		assert.Contains(t, deployment.Spec.Template.Spec.Containers[0].Env, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: restartTimestamp})
	})

	t.Run("secrets are mapped as SecretKeyRef", func(t *testing.T) {
		testEnv := setupTestEnv(t)

		rd := testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
			componentBuilder.
				WithEnvironmentVariables(map[string]string{"VAR1": "val1"}).
				WithSecrets([]string{"SECRET1", "SECRET2"})
		})

		envVars := GetEnvironmentVariables(testEnv.cfg, appName, rd, &rd.Spec.Components[0])

		resultEnvVarsMap := map[string]corev1.EnvVar{}
		for _, envVar := range envVars {
			resultEnvVarsMap[envVar.Name] = envVar
		}

		expectedSecretName := utils.GetComponentSecretName(componentName)

		for _, secretName := range []string{"SECRET1", "SECRET2"} {
			secretEnvVar, ok := resultEnvVarsMap[secretName]
			assert.True(t, ok, "%s should be present in env vars", secretName)
			require.NotNil(t, secretEnvVar.ValueFrom)
			require.NotNil(t, secretEnvVar.ValueFrom.SecretKeyRef)
			assert.Equal(t, secretName, secretEnvVar.ValueFrom.SecretKeyRef.Key)
			assert.Equal(t, expectedSecretName, secretEnvVar.ValueFrom.SecretKeyRef.LocalObjectReference.Name)
		}

		// Verify custom env var is still present alongside secrets
		var1, ok := resultEnvVarsMap["VAR1"]
		assert.True(t, ok, "VAR1 should be present in env vars")
		require.NotNil(t, var1.ValueFrom)
		require.NotNil(t, var1.ValueFrom.ConfigMapKeyRef)
		assert.Equal(t, "VAR1", var1.ValueFrom.ConfigMapKeyRef.Key)
	})
}

func Test_RemoveFromConfigMapEnvVarsNotExistingInRadixDeployment(t *testing.T) {
	appName := "any-app"
	envName := "dev"
	namespace := utils.GetEnvironmentNamespace(appName, envName)
	componentName := "any-component"
	testEnv := setupTestEnv(t)

	t.Run("Remove obsolete env-vars from config-maps", func(t *testing.T) {
		err := testEnv.dynamicClient.Create(context.Background(), &corev1.ConfigMap{
			Name:      kube.GetEnvVarsConfigMapName(componentName),
			Namespace: namespace,
			Data: map[string]string{
				"VAR1":          "val1",
				"OUTDATED_VAR1": "val1z",
			},
		})
		require.NoError(t, err)

		existingEnvVarsMetadataConfigMap := corev1.ConfigMap{Name: kube.GetEnvVarsMetadataConfigMapName(componentName), Namespace: namespace}
		err = kube.SetEnvVarsMetadataMapToConfigMap(&existingEnvVarsMetadataConfigMap,
			map[string]kube.EnvVarMetadata{
				"VAR1":          {RadixConfigValue: "orig-val1"},
				"OUTDATED_VAR1": {RadixConfigValue: "orig-val1a"},
				"OUTDATED_VAR2": {RadixConfigValue: "orig-val2a"},
			})
		require.NoError(t, err)

		err = testEnv.dynamicClient.Create(context.Background(), &existingEnvVarsMetadataConfigMap)
		require.NoError(t, err)

		testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
			componentBuilder.WithEnvironmentVariables(map[string]string{
				"VAR1": "new-val1",
				"VAR2": "val2",
				"VAR3": "val3",
			})
		})
		envVarsConfigMap, envVarsMetadataConfigMap, _, err := getEnvVarsConfigMapAndMetadataMap(context.Background(), testEnv.dynamicClient, utils.GetEnvironmentNamespace(appName, envName), componentName)
		assert.NoError(t, err)
		assert.NotNil(t, envVarsConfigMap)
		assert.NotNil(t, envVarsConfigMap.Data)
		assert.Len(t, envVarsConfigMap.Data, 3)
		assert.Equal(t, "val1", envVarsConfigMap.Data["VAR1"])
		assert.Equal(t, "val2", envVarsConfigMap.Data["VAR2"])
		assert.Equal(t, "val3", envVarsConfigMap.Data["VAR3"])
		assert.Equal(t, "", envVarsConfigMap.Data["OUTDATED_VAR1"])
		assert.NotNil(t, envVarsMetadataConfigMap)
		assert.NotNil(t, envVarsMetadataConfigMap.Data)
		resultEnvVarsMetadataMap, err := kube.GetEnvVarsMetadataFromConfigMap(envVarsMetadataConfigMap)
		assert.NoError(t, err)
		assert.NotNil(t, resultEnvVarsMetadataMap)
		assert.Len(t, resultEnvVarsMetadataMap, 1)
		assert.NotEmpty(t, resultEnvVarsMetadataMap["VAR1"])
		assert.Equal(t, "new-val1", resultEnvVarsMetadataMap["VAR1"].RadixConfigValue)
		assert.Empty(t, resultEnvVarsMetadataMap["OUTDATED_VAR1"])
		assert.Empty(t, resultEnvVarsMetadataMap["OUTDATED_VAR2"])
	})
}

func Test_GetRadixSecretRefsAsEnvironmentVariables(t *testing.T) {
	appName := "any-app"
	envName := "dev"
	componentName, jobName := "any-component", "any-job"
	scenarios := []struct {
		name                      string
		secrets                   []string
		envVars                   map[string]string
		azureKeyVaults            []v1.RadixAzureKeyVault
		expectedEnvVars           map[string]string
		expectedSecrets           []string
		expectedSecretRefsEnvVars []string
	}{{
		name: "Env vars with one Azure Key Vault of different types",
		envVars: map[string]string{
			"VAR1": "val1",
			"VAR2": "val2",
		},
		secrets: []string{"SECRET1", "SECRET2"},
		azureKeyVaults: []v1.RadixAzureKeyVault{
			{
				Name: "kv1",
				Items: []v1.RadixAzureKeyVaultItem{
					{Name: "secret1", EnvVar: "SECRET_REF_1"},
					{Name: "secret1", EnvVar: "SECRET_REF_2"},
					{Name: "secret3", EnvVar: "SECRET_REF_3", Type: new(v1.RadixAzureKeyVaultObjectTypeSecret)},
					{Name: "key1", EnvVar: "KEY_REF_1", Type: new(v1.RadixAzureKeyVaultObjectTypeKey)},
					{Name: "cert1", EnvVar: "CERT_REF_1", Type: new(v1.RadixAzureKeyVaultObjectTypeCert)},
				},
			},
		},
		expectedEnvVars: map[string]string{
			"VAR1": "val1",
			"VAR2": "val2",
		},
		expectedSecrets: []string{"SECRET1", "SECRET2"},
		expectedSecretRefsEnvVars: []string{
			"SECRET_REF_1",
			"SECRET_REF_2",
			"SECRET_REF_3",
			"KEY_REF_1",
			"CERT_REF_1",
		},
	},
		{
			name: "Multiple Azure Key Vault of different types",
			azureKeyVaults: []v1.RadixAzureKeyVault{
				{
					Name: "kv1",
					Items: []v1.RadixAzureKeyVaultItem{
						{Name: "secret1", EnvVar: "SECRET_REF_1"},
						{Name: "secret1", EnvVar: "SECRET_REF_2"},
						{Name: "secret3", EnvVar: "SECRET_REF_3", Type: new(v1.RadixAzureKeyVaultObjectTypeSecret)},
						{Name: "key1", EnvVar: "KEY_REF_1", Type: new(v1.RadixAzureKeyVaultObjectTypeKey)},
						{Name: "cert1", EnvVar: "CERT_REF_1", Type: new(v1.RadixAzureKeyVaultObjectTypeCert)},
					},
				},
				{
					Name: "kv2",
					Items: []v1.RadixAzureKeyVaultItem{
						{Name: "secret1", EnvVar: "SECRET_REF_21"},
						{Name: "secret1", EnvVar: "SECRET_REF_22"},
						{Name: "secret3", EnvVar: "SECRET_REF_23", Type: new(v1.RadixAzureKeyVaultObjectTypeSecret)},
						{Name: "key1", EnvVar: "KEY_REF_21", Type: new(v1.RadixAzureKeyVaultObjectTypeKey)},
						{Name: "cert1", EnvVar: "CERT_REF_21", Type: new(v1.RadixAzureKeyVaultObjectTypeCert)},
					},
				},
			},
			expectedSecretRefsEnvVars: []string{
				"SECRET_REF_1",
				"SECRET_REF_2",
				"SECRET_REF_3",
				"KEY_REF_1",
				"CERT_REF_1",
				"SECRET_REF_21",
				"SECRET_REF_22",
				"SECRET_REF_23",
				"KEY_REF_21",
				"CERT_REF_21",
			},
		},
	}

	t.Run("Get env vars, secrets and secret-refs for component", func(t *testing.T) {
		for _, testCase := range scenarios {
			t.Logf("Test case: %s", testCase.name)
			testEnv := setupTestEnv(t)
			testEnv.applyRdComponent(t, appName, envName, componentName, func(componentBuilder utils.DeployComponentBuilder) {
				componentBuilder.
					WithEnvironmentVariables(testCase.envVars).
					WithSecrets(testCase.secrets).
					WithSecretRefs(v1.RadixSecretRefs{AzureKeyVaults: testCase.azureKeyVaults})
			})

			resultEnvVarMap := make(map[string]corev1.EnvVar)
			envVarsConfigMap, envVarsConfigMapMetadata, _, err := getEnvVarsConfigMapAndMetadataMap(context.Background(), testEnv.dynamicClient, utils.GetEnvironmentNamespace(appName, envName), componentName)
			assert.NoError(t, err)
			assert.NotNil(t, envVarsConfigMap)
			assert.NotNil(t, envVarsConfigMapMetadata)
			assert.Equal(t, appName, envVarsConfigMap.ObjectMeta.Labels[kube.RadixAppLabel])
			assert.Equal(t, appName, envVarsConfigMapMetadata.ObjectMeta.Labels[kube.RadixAppLabel])
			testedResultEnvVars := make(map[string]bool)
			for envVarName, envVarVal := range testCase.expectedEnvVars {
				assert.Equal(t, envVarVal, envVarsConfigMap.Data[envVarName])
				testedResultEnvVars[envVarName] = true
			}
			for _, secretName := range testCase.expectedSecrets {
				testedResultEnvVars[secretName] = true
			}
			for _, secretRefsEnvVar := range testCase.expectedSecretRefsEnvVars {
				testedResultEnvVars[secretRefsEnvVar] = true
			}
			var notTestedEnvVars []string
			for envVarName := range resultEnvVarMap {
				if _, tested := testedResultEnvVars[envVarName]; !tested {
					notTestedEnvVars = append(notTestedEnvVars, envVarName)
				}
			}
			if len(notTestedEnvVars) > 0 {
				assert.Fail(t, "Not expected env-vars and/or secrets:", strings.Join(notTestedEnvVars, ", "))
			}
		}
	})

	t.Run("Get env vars, secrets and secret-refs for job component", func(t *testing.T) {
		for _, testCase := range scenarios {
			t.Logf("Test case: %s", testCase.name)
			testEnv := setupTestEnv(t)
			testEnv.applyRdJobComponent(t, appName, envName, jobName, func(jobBuilder utils.DeployJobComponentBuilder) {
				jobBuilder.
					WithEnvironmentVariables(testCase.envVars).
					WithSecrets(testCase.secrets).
					WithSecretRefs(v1.RadixSecretRefs{AzureKeyVaults: testCase.azureKeyVaults})
			})

			resultEnvVarMap := make(map[string]corev1.EnvVar)

			envVarsConfigMap, envVarsConfigMapMetadata, _, err := getEnvVarsConfigMapAndMetadataMap(context.Background(), testEnv.dynamicClient, utils.GetEnvironmentNamespace(appName, envName), jobName)
			assert.NoError(t, err)
			assert.NotNil(t, envVarsConfigMap)
			assert.NotNil(t, envVarsConfigMapMetadata)
			assert.Equal(t, appName, envVarsConfigMap.ObjectMeta.Labels[kube.RadixAppLabel])
			assert.Equal(t, appName, envVarsConfigMapMetadata.ObjectMeta.Labels[kube.RadixAppLabel])
			testedResultEnvVars := make(map[string]bool)
			for envVarName, envVarVal := range testCase.expectedEnvVars {
				assert.Equal(t, envVarVal, envVarsConfigMap.Data[envVarName])
				testedResultEnvVars[envVarName] = true
			}
			for _, secretName := range testCase.expectedSecrets {
				testedResultEnvVars[secretName] = true
			}
			for _, secretRefsEnvVar := range testCase.expectedSecretRefsEnvVars {
				testedResultEnvVars[secretRefsEnvVar] = true
			}
			var notTestedEnvVars []string
			for envVarName := range resultEnvVarMap {
				if _, tested := testedResultEnvVars[envVarName]; !tested {
					notTestedEnvVars = append(notTestedEnvVars, envVarName)
				}
			}
			if len(notTestedEnvVars) > 0 {
				assert.Fail(t, "Not expected env-vars and/or secrets:", strings.Join(notTestedEnvVars, ", "))
			}
		}
	})
}

func (testEnv *testEnvProps) applyRdComponent(t *testing.T, appName string, envName string, componentName string, modify func(componentBuilder utils.DeployComponentBuilder)) *v1.RadixDeployment {
	componentBuilder := utils.NewDeployComponentBuilder().
		WithName(componentName).
		WithPort("http", 8080).
		WithPublicPort("http")
	modify(componentBuilder)
	radixDeployBuilder := utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(envName).
		WithEmptyStatus().
		WithComponents(componentBuilder)

	rd, err := ApplyDeploymentWithSync(testEnv.dynamicClient, radixDeployBuilder)
	assert.NoError(t, err)
	return rd
}

func (testEnv *testEnvProps) applyRdJobComponent(t *testing.T, appName string, envName string, jobName string, modify func(job utils.DeployJobComponentBuilder)) *v1.RadixDeployment {
	jobBuilder := utils.NewDeployJobComponentBuilder().
		WithName(jobName)
	modify(jobBuilder)
	radixDeployBuilder := utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(envName).
		WithEmptyStatus().
		WithJobComponents(jobBuilder)

	rd, err := ApplyDeploymentWithSync(testEnv.dynamicClient, radixDeployBuilder)
	assert.NoError(t, err)
	return rd
}

func setupTestEnv(t *testing.T) *testEnvProps {
	t.Helper()
	return &testEnvProps{
		dynamicClient: test.CreateClient(),
		cfg: config.Config{
			Common: config.CommonConfig{
				DNSZone:     "test.radix.equinor.com",
				ClusterName: testClusterName,
				ClusterType: "development",
			},
			PipelineRunner: config.PipelineRunnerConfig{
				ContainerRegistry: "testcr.azurecr.io",
			},
		},
	}
}
