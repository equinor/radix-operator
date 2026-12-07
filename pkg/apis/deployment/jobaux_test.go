package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	k8stesting "k8s.io/client-go/testing"
)

func TestJobAux_DeploymentSpec(t *testing.T) {
	cfg := config.Config{
		Common: config.CommonConfig{ExternalRegistryAuthSecret: "reg-secret"},
		Runtime: config.RuntimeConfig{
			JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"from-base": "yes"},
						Annotations: map[string]string{"from-base": "yes", "override-me": "from-base"},
					},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:            auxContainerName,
							Image:           "aux:base",
							ImagePullPolicy: corev1.PullIfNotPresent,
							Env:             []corev1.EnvVar{{Name: "BASE_ENV", Value: "from-base"}},
						}},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{
						Labels:      map[string]string{"from-overlay": "yes"},
						Annotations: map[string]string{"from-overlay": "yes", "override-me": "from-overlay"},
					},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:  auxContainerName,
							Image: "aux:overlay",
						}},
					},
				},
			},
		},
	}

	t.Run("merges base, overlay and runtime fields", func(t *testing.T) {
		_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev", UID: "rd-uid", Generation: 3,
			Spec: radixv1.RadixDeploymentSpec{
				AppName:     "my-app", //nolint:staticcheck
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name:    "my-job",
					Runtime: &radixv1.Runtime{Architecture: "customarch"},
					VolumeMounts: []radixv1.RadixVolumeMount{{
						Name:     "vol-1",
						Path:     "/data",
						EmptyDir: &radixv1.RadixEmptyDirVolumeMount{},
					}},
				}},
			},
		}

		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfg)

		jobAuxDeploymentName := defaults.GetJobAuxKubeDeployName("my-job")
		got, err := kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)

		expectedDeployLabels := radixlabels.Merge(
			radixlabels.ForApplicationName("my-app"),
			radixlabels.ForJobAuxObject("my-job", kube.RadixJobTypeManagerAux),
		)
		assert.EqualValues(t, expectedDeployLabels, got.Labels)
		require.NotNil(t, got.Spec.Replicas)
		assert.Equal(t, int32(1), *got.Spec.Replicas)
		assert.Equal(t, map[string]string{kube.RadixDeploymentObservedGeneration: "3"}, got.Annotations)
		assert.Equal(t, []metav1.OwnerReference{getOwnerReferenceOfDeployment(rd)}, got.OwnerReferences)
		assert.Nil(t, got.Spec.Template.Spec.Affinity, "job aux component must not use job's runtime config")

		podLabels := got.Spec.Template.Labels
		assert.Equal(t, "yes", podLabels["from-base"])
		assert.Equal(t, "yes", podLabels["from-overlay"])
		assert.Equal(t, "my-app", podLabels[kube.RadixAppLabel])
		assert.Equal(t, "my-job", podLabels[kube.RadixAuxiliaryComponentLabel])
		assert.Equal(t, kube.RadixJobTypeManagerAux, podLabels[kube.RadixAuxiliaryComponentTypeLabel])
		assert.Equal(t, "true", podLabels[kube.RadixPodIsJobAuxObjectLabel])
		assert.Equal(t, rr.Spec.AppID.String(), podLabels[kube.RadixAppIDLabel])

		podAnnotations := got.Spec.Template.Annotations
		assert.Equal(t, "yes", podAnnotations["from-base"])
		assert.Equal(t, "yes", podAnnotations["from-overlay"])
		assert.Equal(t, "from-overlay", podAnnotations["override-me"])

		expectedSelectorMatchLabels := radixlabels.Merge(
			radixlabels.ForApplicationName("my-app"),
			map[string]string{kube.RadixAppIDLabel: podLabels[kube.RadixAppIDLabel]},
			radixlabels.ForJobAuxObject("my-job", kube.RadixJobTypeManagerAux),
		)
		assert.EqualValues(t, expectedSelectorMatchLabels, got.Spec.Selector.MatchLabels)

		assert.Equal(t, defaultServiceAccountName, got.Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, new(false), got.Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, []corev1.LocalObjectReference{{Name: "reg-secret"}}, got.Spec.Template.Spec.ImagePullSecrets)
		require.Len(t, got.Spec.Template.Spec.Volumes, 1)

		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		c := got.Spec.Template.Spec.Containers[0]
		assert.Equal(t, auxContainerName, c.Name)
		assert.Equal(t, "aux:overlay", c.Image)
		assert.Equal(t, corev1.PullIfNotPresent, c.ImagePullPolicy)
		assert.Equal(t, []corev1.EnvVar{{Name: "BASE_ENV", Value: "from-base"}}, c.Env)
		require.Len(t, c.VolumeMounts, 1)
		assert.Equal(t, "/data", c.VolumeMounts[0].MountPath)
	})

	t.Run("omits imagePullSecrets when ExternalRegistryAuthSecret is empty", func(t *testing.T) {
		_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				AppName:     "my-app", //nolint:staticcheck
				Environment: "dev",
				Jobs:        []radixv1.RadixDeployJobComponent{{Name: "my-job"}},
			},
		}
		cfgNoPullSecret := cfg
		cfgNoPullSecret.Common.ExternalRegistryAuthSecret = ""

		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfgNoPullSecret)

		got, err := kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), defaults.GetJobAuxKubeDeployName("my-job"), metav1.GetOptions{})
		require.NoError(t, err)
		assert.Empty(t, got.Spec.Template.Spec.ImagePullSecrets)
	})

	t.Run("forwards only restart env var from job component and updates when added", func(t *testing.T) {
		_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				AppName:     "my-app", //nolint:staticcheck
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name: "my-job",
					EnvironmentVariables: radixv1.EnvVarsMap{
						"JOB_ONLY_VAR": "secret-or-job-value",
					},
				}},
			},
		}

		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfg)

		jobAuxDeploymentName := defaults.GetJobAuxKubeDeployName("my-job")
		got, err := kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		assert.Equal(t, []corev1.EnvVar{{Name: "BASE_ENV", Value: "from-base"}}, got.Spec.Template.Spec.Containers[0].Env)

		// Add restart env var and verify job aux is updated while still excluding unrelated job env vars
		rd.Spec.Jobs[0].EnvironmentVariables[defaults.RadixRestartEnvironmentVariable] = "2026-12-03T12:00:00Z"
		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfg)

		got, err = kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		assert.ElementsMatch(t, []corev1.EnvVar{
			{Name: "BASE_ENV", Value: "from-base"},
			{Name: defaults.RadixRestartEnvironmentVariable, Value: "2026-12-03T12:00:00Z"},
		}, got.Spec.Template.Spec.Containers[0].Env)
	})

	t.Run("uses component service account when Azure identity is configured and cleans it up when removed", func(t *testing.T) {
		_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)
		rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
		rd := &radixv1.RadixDeployment{
			Name: "my-rd", Namespace: "my-app-dev",
			Spec: radixv1.RadixDeploymentSpec{
				AppName:     "my-app", //nolint:staticcheck
				Environment: "dev",
				Jobs: []radixv1.RadixDeployJobComponent{{
					Name:     "my-job",
					Identity: &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "client-id"}},
				}},
			},
		}

		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfg)

		jobAuxDeploymentName := defaults.GetJobAuxKubeDeployName("my-job")
		got, err := kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		expectedSA := utils.GetComponentServiceAccountName("my-job")
		assert.Equal(t, expectedSA, got.Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, new(false), got.Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, "true", got.Spec.Template.Labels["azure.workload.identity/use"])

		_, err = kubeclient.CoreV1().ServiceAccounts(rd.Namespace).Get(t.Context(), expectedSA, metav1.GetOptions{})
		require.NoError(t, err)

		// Remove Azure identity and verify JobAux switches back to default SA and component SA is garbage-collected
		rd.Spec.Jobs[0].Identity = nil
		syncDeploymentWithConfig(t, kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, cfg)

		got, err = kubeclient.AppsV1().Deployments(rd.Namespace).Get(t.Context(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		assert.Equal(t, defaultServiceAccountName, got.Spec.Template.Spec.ServiceAccountName)
		assert.NotContains(t, got.Spec.Template.Labels, "azure.workload.identity/use")

		_, err = kubeclient.CoreV1().ServiceAccounts(rd.Namespace).Get(t.Context(), expectedSA, metav1.GetOptions{})
		assert.Error(t, err)
	})
}

func TestJobAux_SecretRefs(t *testing.T) {
	appName, environment, jobName := "app", "dev", "job"
	tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, _, certClient := SetupTest(t)

	_, err := ApplyDeploymentWithSync(tu, client, kubeUtil, radixclient, kedaClient, prometheusclient, certClient,
		utils.NewDeploymentBuilder().
			WithRadixApplication(
				utils.NewRadixApplicationBuilder().
					WithAppName(appName).
					WithRadixRegistration(utils.NewRegistrationBuilder().WithName(appName)),
			).
			WithAppName(appName).
			WithEnvironment(environment).
			WithJobComponent(
				utils.NewDeployJobComponentBuilder().
					WithName(jobName).
					WithSecretRefs(
						radixv1.RadixSecretRefs{AzureKeyVaults: []radixv1.RadixAzureKeyVault{
							{Name: "kv1", Path: new("/mnt/kv1"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret"}}},
							{Name: "kv2", Path: new("/mnt/kv2"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret"}}},
						}},
					),
			),
	)
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace(appName, environment)
	allDeployments, err := client.AppsV1().Deployments(envNamespace).List(context.Background(), metav1.ListOptions{})
	require.NoError(t, err)
	jobDeployments := getDeploymentsForRadixComponents(allDeployments.Items)
	jobAuxDeployments := getDeploymentsForRadixJobAux(allDeployments.Items)
	require.Len(t, jobDeployments, 1)
	require.Len(t, jobAuxDeployments, 1)
	require.Equal(t, "job", jobDeployments[0].Name)
	require.Equal(t, "job-aux", jobAuxDeployments[0].Name)
	assert.Len(t, jobAuxDeployments[0].Spec.Template.Spec.Volumes, 2, "number of volumes")
	assert.Len(t, jobAuxDeployments[0].Spec.Template.Spec.Containers[0].VolumeMounts, 2, "number of volume mounts")
	schedulerContainer := getContainerByName(schedulerContainerName, jobDeployments[0].Spec.Template.Spec.Containers)
	require.NotNil(t, schedulerContainer)
	assert.False(t, envVariableByNameExist("SECRET1", schedulerContainer.Env), "SECRET1 exist")
	assert.False(t, envVariableByNameExist("SECRET2", schedulerContainer.Env), "SECRET2 exist")
}

func TestJobAux_DeletedOnlyWhenSelectorMatchLabelsChange(t *testing.T) {
	const (
		appName        = "app"
		environment    = "dev"
		jobName        = "job"
		deploymentName = "deployment1"
	)

	applicationBuilder := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithRadixRegistration(utils.NewRegistrationBuilder().WithName(appName))
	jobComponentBuilder := utils.NewDeployJobComponentBuilder().WithName(jobName)
	newDeploymentBuilder := func() utils.DeploymentBuilder {
		return utils.NewDeploymentBuilder().
			WithDeploymentName(deploymentName).
			WithRadixApplication(applicationBuilder).
			WithAppName(appName).
			WithEnvironment(environment).
			WithJobComponent(jobComponentBuilder)
	}
	jobAuxDeploymentName := defaults.GetJobAuxKubeDeployName(jobName)

	t.Run("kept when selector matchlabels are equal", func(t *testing.T) {
		tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, _, certClient := SetupTest(t)

		jobAuxDeleteCount := 0
		kubeclient.PrependReactor("delete", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
			deleteAction, ok := action.(k8stesting.DeleteAction)
			if ok && deleteAction.GetName() == jobAuxDeploymentName {
				jobAuxDeleteCount++
			}
			return false, nil, nil
		})

		_, err := ApplyDeploymentWithSync(tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, newDeploymentBuilder())
		require.NoError(t, err)

		err = applyDeploymentUpdateWithSync(tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, newDeploymentBuilder())
		require.NoError(t, err)

		assert.Equal(t, 0, jobAuxDeleteCount)
	})

	t.Run("deleted when selector matchlabels do not match", func(t *testing.T) {
		tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, _, certClient := SetupTest(t)

		jobAuxDeleteCount := 0
		kubeclient.PrependReactor("delete", "deployments", func(action k8stesting.Action) (bool, runtime.Object, error) {
			deleteAction, ok := action.(k8stesting.DeleteAction)
			if ok && deleteAction.GetName() == jobAuxDeploymentName {
				jobAuxDeleteCount++
			}
			return false, nil, nil
		})

		_, err := ApplyDeploymentWithSync(tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, newDeploymentBuilder())
		require.NoError(t, err)

		envNamespace := utils.GetEnvironmentNamespace(appName, environment)
		jobAuxDeployment, err := kubeclient.AppsV1().Deployments(envNamespace).Get(context.Background(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		jobAuxDeployment.Spec.Selector.MatchLabels[kube.RadixAuxiliaryComponentLabel] = "other-job"
		_, err = kubeclient.AppsV1().Deployments(envNamespace).Update(context.Background(), jobAuxDeployment, metav1.UpdateOptions{})
		require.NoError(t, err)

		err = applyDeploymentUpdateWithSync(tu, kubeclient, kubeUtil, radixclient, kedaClient, prometheusclient, certClient, newDeploymentBuilder())
		require.NoError(t, err)

		assert.Equal(t, 1, jobAuxDeleteCount)

		jobAuxDeployment, err = kubeclient.AppsV1().Deployments(envNamespace).Get(context.Background(), jobAuxDeploymentName, metav1.GetOptions{})
		require.NoError(t, err)
		require.NotEmpty(t, jobAuxDeployment.Spec.Template.Labels[kube.RadixAppIDLabel])
		expectedSelectorMatchLabels := radixlabels.Merge(
			radixlabels.ForApplicationName(appName),
			map[string]string{kube.RadixAppIDLabel: jobAuxDeployment.Spec.Template.Labels[kube.RadixAppIDLabel]},
			radixlabels.ForJobAuxObject(jobName, kube.RadixJobTypeManagerAux),
		)
		assert.EqualValues(t, expectedSelectorMatchLabels, jobAuxDeployment.Spec.Selector.MatchLabels)
	})
}
