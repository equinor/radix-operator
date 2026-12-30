package deployment

import (
	"cmp"
	"slices"
	"strings"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/envvars"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type testEnvProps struct {
	dynamicClient client.Client
}

func Test_OnSync_EnvVarsInComponentDeployment(t *testing.T) {
	configMapRef := func(configMapName, key string) corev1.EnvVar {
		return corev1.EnvVar{Name: key, ValueFrom: &corev1.EnvVarSource{
			ConfigMapKeyRef: &corev1.ConfigMapKeySelector{Name: configMapName, Key: key},
		}}
	}
	secretRef := func(secretName, key string) corev1.EnvVar {
		return corev1.EnvVar{Name: key, ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{Name: secretName, Key: key},
		}}
	}
	keyVaultSecretName := func(componentName, keyVaultName string) string {
		return kube.GetAzureKeyVaultSecretRefSecretName(componentName, "deployment1", keyVaultName, corev1.SecretTypeOpaque)
	}

	scenarios := map[string]struct {
		componentName   string
		expectedEnvVars []corev1.EnvVar // in addition to the default env vars set on all components
	}{
		"only default env vars when component has no config": {
			componentName:   "comp-defaults",
			expectedEnvVars: nil,
		},
		"component vars are referenced from config map and RADIX_ vars are set by value": {
			componentName: "comp-vars",
			expectedEnvVars: []corev1.EnvVar{
				configMapRef("env-vars-comp-vars", "A_KEY"),
				configMapRef("env-vars-comp-vars", "B_KEY"),
				configMapRef("env-vars-comp-vars", "C_KEY"),
				configMapRef("env-vars-comp-vars", "D_KEY"),
				{Name: defaults.RadixCommitHashEnvironmentVariable, Value: "abc123"},
				{Name: defaults.RadixRestartEnvironmentVariable, Value: "2026-12-21T09:00:00Z"},
			},
		},
		"ports and public domain names": {
			componentName: "comp-ports",
			expectedEnvVars: []corev1.EnvVar{
				{Name: defaults.RadixPortsEnvironmentVariable, Value: "(8080 9090)"},
				{Name: defaults.RadixPortNamesEnvironmentVariable, Value: "(http metrics)"},
				{Name: defaults.PublicEndpointEnvironmentVariable, Value: "comp-ports-any-app-test.dev.radix.equinor.com"},
				{Name: defaults.CanonicalEndpointEnvironmentVariable, Value: "comp-ports-any-app-test.AnyClusterName.dev.radix.equinor.com"},
			},
		},
		"secrets are referenced from component secret": {
			componentName: "comp-secrets",
			expectedEnvVars: []corev1.EnvVar{
				configMapRef("env-vars-comp-secrets", "VAR1"),
				secretRef(utils.GetComponentSecretName("comp-secrets"), "SECRET1"),
				secretRef(utils.GetComponentSecretName("comp-secrets"), "SECRET2"),
			},
		},
		"secret refs are referenced from the secret of each Azure Key Vault": {
			componentName: "comp-secretrefs",
			expectedEnvVars: []corev1.EnvVar{
				configMapRef("env-vars-comp-secretrefs", "VAR1"),
				secretRef(utils.GetComponentSecretName("comp-secretrefs"), "SECRET1"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv1"), "SECRET_REF_1"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv1"), "SECRET_REF_2"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv1"), "SECRET_REF_3"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv1"), "KEY_REF_1"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv1"), "CERT_REF_1"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv2"), "SECRET_REF_21"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv2"), "KEY_REF_21"),
				secretRef(keyVaultSecretName("comp-secretrefs", "kv2"), "CERT_REF_21"),
			},
		},
	}

	for name, scenario := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-envvars.yaml")

			env.sync(t, rr, rd)

			expectedEnvVars := append([]corev1.EnvVar{
				{Name: defaults.RadixAppEnvironmentVariable, Value: "any-app"},
				{Name: defaults.EnvironmentnameEnvironmentVariable, Value: "test"},
				{Name: defaults.RadixComponentEnvironmentVariable, Value: scenario.componentName},
				{Name: envvars.ComponentClusterName, Value: testConfig.Common.ClusterName},
				{Name: envvars.ComponentClusterType, Value: testConfig.Common.ClusterType},
				{Name: envvars.ComponentContainerRegistry, Value: testConfig.PipelineRunner.ContainerRegistry},
				{Name: envvars.ComponentDNSZone, Value: testConfig.Common.DNSZone},
			}, scenario.expectedEnvVars...)
			// Env vars must be sorted by name to prevent unnecessary restarts of the component
			slices.SortFunc(expectedEnvVars, func(a, b corev1.EnvVar) int { return strings.Compare(a.Name, b.Name) })

			depl := env.getDeployment(t, rd.Namespace, scenario.componentName)
			container := getContainerByName(scenario.componentName, depl.Spec.Template.Spec.Containers)
			require.NotNil(t, container)
			assert.Equal(t, expectedEnvVars, container.Env)
		})
	}
}

func Test_OnSync_EnvVarsConfigMaps(t *testing.T) {
	const appName = "any-app"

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
		"removes variables and metadata not in component": {
			existingVars: map[string]string{"VAR1": "console-val", "OUTDATED_VAR1": "x"},
			existingMetadata: map[string]kube.EnvVarMetadata{
				"VAR1":          {RadixConfigValue: "old-val"},
				"OUTDATED_VAR1": {RadixConfigValue: "old-val1"},
				"OUTDATED_VAR2": {RadixConfigValue: "old-val2"},
			},
			componentVars:    v1.EnvVarsMap{"VAR1": "new-val", "VAR2": "val2"},
			expectedVars:     map[string]string{"VAR1": "console-val", "VAR2": "val2"},
			expectedMetadata: map[string]kube.EnvVarMetadata{"VAR1": {RadixConfigValue: "new-val"}},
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
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-component-and-job.yaml")
			rd.Spec.Components[0].EnvironmentVariables = scenario.componentVars
			rd.Spec.Jobs[0].EnvironmentVariables = scenario.componentVars
			componentNames := []string{rd.Spec.Components[0].Name, rd.Spec.Jobs[0].Name}

			if scenario.existingVars != nil {
				appLabel := cmp.Or(scenario.existingAppLabel, appName)
				for _, componentName := range componentNames {
					createEnvVarsConfigMaps(t, env.dynamicClient, rd.Namespace, appLabel, componentName, scenario.existingVars, scenario.existingMetadata)
				}
			}

			env.sync(t, rr, rd)

			for _, componentName := range componentNames {
				varsCm, metadataCm, actualMetadata, err := getEnvVarsConfigMapAndMetadataMap(t.Context(), env.dynamicClient, rd.Namespace, componentName)
				require.NoError(t, err)
				assert.Equal(t, scenario.expectedVars, varsCm.Data, componentName)
				assert.Equal(t, scenario.expectedMetadata, actualMetadata, componentName)
				assert.Equal(t, envVarsConfigMapLabels(appName, componentName, kube.EnvVarsConfigMap), varsCm.Labels, componentName)
				assert.Equal(t, envVarsConfigMapLabels(appName, componentName, kube.EnvVarsMetadataConfigMap), metadataCm.Labels, componentName)
			}
		})
	}
}

func createEnvVarsConfigMaps(t *testing.T, dynamicClient client.Client, namespace, appLabel, componentName string, vars map[string]string, metadata map[string]kube.EnvVarMetadata) {
	t.Helper()
	varsCm := &corev1.ConfigMap{
		Name:      kube.GetEnvVarsConfigMapName(componentName),
		Namespace: namespace,
		Labels:    envVarsConfigMapLabels(appLabel, componentName, kube.EnvVarsConfigMap),
		Data:      vars,
	}
	require.NoError(t, dynamicClient.Create(t.Context(), varsCm))

	metadataCm := &corev1.ConfigMap{
		Name:      kube.GetEnvVarsMetadataConfigMapName(componentName),
		Namespace: namespace,
		Labels:    envVarsConfigMapLabels(appLabel, componentName, kube.EnvVarsMetadataConfigMap),
	}
	if metadata != nil {
		require.NoError(t, kube.SetEnvVarsMetadataMapToConfigMap(metadataCm, metadata))
	}
	require.NoError(t, dynamicClient.Create(t.Context(), metadataCm))
}

func envVarsConfigMapLabels(appName, componentName string, configMapType kube.RadixConfigMapType) map[string]string {
	return map[string]string{
		kube.RadixAppLabel:           appName,
		kube.RadixComponentLabel:     componentName,
		kube.RadixConfigMapTypeLabel: string(configMapType),
	}
}

func setupTestEnv(t *testing.T) *testEnvProps {
	t.Helper()
	return &testEnvProps{
		dynamicClient: test.CreateClient(),
	}
}
