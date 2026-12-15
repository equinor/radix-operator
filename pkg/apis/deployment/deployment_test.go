// file deepcode ignore HardcodedPassword/test: unit tests
//
//nolint:staticcheck
package deployment

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"testing"
	"time"

	cmv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	v1 "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/envvars"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/equinor/radix-operator/pkg/apis/utils/pointers"
	"github.com/equinor/radix-operator/pkg/apis/utils/random"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kubeerrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/apimachinery/pkg/util/uuid"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/client/interceptor"
)

const (
	testClusterName = "AnyClusterName"
)

var testConfig = config.Config{
	Common: config.CommonConfig{
		DNSZone:     "dev.radix.equinor.com",
		ClusterName: testClusterName,
		ClusterType: "development",
		CertificateAutomation: config.CertificateAutomationConfig{
			DefaultIssuer: "digicert",
			Issuers: map[string]config.CertificateIssuerConfig{
				"digicert": {
					ClusterIssuerName: "digicert-http01-gateway",
					Duration:          10000 * time.Hour,
					RenewBefore:       5000 * time.Hour,
				},
			},
		},
	},
	PipelineRunner: config.PipelineRunnerConfig{
		ContainerRegistry: "any.container.registry",
	},
	Operator: config.OperatorConfig{
		ReadinessProbeInitialDelaySeconds:  25,
		ReadinessProbePeriodSeconds:        15,
		DefaultRollingUpdateMaxUnavailable: "25%",
		DefaultRollingUpdateMaxSurge:       "35%",
		AzureKeyVaultTenantID:              "123456789",
		KubernetesAPIPort:                  543,
		DeploymentHistoryLimit:             10,
		JobPerEnvironmentHistoryLimit:      10,
	},
	Runtime: config.RuntimeConfig{
		DefaultArchitecture: defaults.DefaultNodeSelectorArchitecture,
		Architectures: map[string]config.ArchitectureSpec{
			defaults.DefaultNodeSelectorArchitecture: {},
			"customarch":                             {},
		},
		JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
			Base: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "scheduler",
							Image: "docker.io/radix-job-scheduler:main-latest",
						},
					},
				},
			},
		},
		JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
			Base: corev1.PodTemplateSpec{
				Spec: corev1.PodSpec{
					Containers: []corev1.Container{
						{
							Name:  "aux",
							Image: "docker.io/bash:latest",
						},
					},
				},
			},
		},
	},
}

func createEnvNamespace(ctx context.Context, dynamicClient client.Client, appName, envName string) (string, error) {
	nsName := utils.GetEnvironmentNamespace(appName, envName)
	ns := &corev1.Namespace{
		ObjectMeta: metav1.ObjectMeta{
			Name: nsName,
			Labels: map[string]string{
				kube.RadixAppLabel: appName,
				kube.RadixEnvLabel: envName,
			},
		},
	}
	err := dynamicClient.Create(ctx, ns)
	if err != nil && !kubeerrors.IsAlreadyExists(err) {
		return nsName, err
	}
	return nsName, nil
}

func getEnvVarsConfigMapAndMetadataMap(ctx context.Context, dynamicClient client.Client, namespace, componentName string) (*corev1.ConfigMap, *corev1.ConfigMap, map[string]kube.EnvVarMetadata, error) {
	varCm := &corev1.ConfigMap{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: kube.GetEnvVarsConfigMapName(componentName)}, varCm); err != nil {
		return nil, nil, nil, err
	}
	metaCm := &corev1.ConfigMap{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: kube.GetEnvVarsMetadataConfigMapName(componentName)}, metaCm); err != nil {
		return nil, nil, nil, err
	}
	varMeta, err := kube.GetEnvVarsMetadataFromConfigMap(ctx, metaCm)
	if err != nil {
		return nil, nil, nil, err
	}
	return varCm, metaCm, varMeta, nil
}

func getDeployment(t *testing.T, dynamicClient client.Client, namespace, name string) (*appsv1.Deployment, error) {
	t.Helper()
	depl := &appsv1.Deployment{}
	err := dynamicClient.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: name}, depl)
	return depl, err
}

func listDeployments(t *testing.T, dynamicClient client.Client, namespace string, opts ...client.ListOption) (*appsv1.DeploymentList, error) {
	t.Helper()
	list := &appsv1.DeploymentList{}
	allOpts := append([]client.ListOption{client.InNamespace(namespace)}, opts...)
	err := dynamicClient.List(t.Context(), list, allOpts...)
	return list, err
}

func TestObjectSynced_MultiComponent_ContainsAllElements(t *testing.T) {
	commitId := string(uuid.NewUUID())
	const componentNameApp = "app"
	adminGroups, readerGroups := []string{"adm1", "adm2"}, []string{"rdr1", "rdr2"}
	adminUsers, readerUsers := []string{"admUsr1", "admUsr2"}, []string{"rdrUsr1", "rdrUsr2"}

	for _, componentsExist := range []bool{true, false} {
		testScenario := "Creating deployment"
		if componentsExist {
			testScenario = "Updating deployment"
		}

		dynamicClient := test.CreateClient()

		t.Run("Test Suite", func(t *testing.T) {
			aRadixRegistrationBuilder := utils.ARadixRegistration().WithAdGroups(adminGroups).WithAdUsers(adminUsers).WithReaderAdGroups(readerGroups).WithReaderAdUsers(readerUsers)
			aRadixApplicationBuilder := utils.ARadixApplication().
				WithRadixRegistration(aRadixRegistrationBuilder)
			environment := "test"
			appName := "edcradix"
			componentNameRedis := "redis"
			componentNameRadixQuote := "radixquote"
			outdatedSecret := "outdatedSecret"
			remainingSecret := "remainingSecret"
			addingSecret := "addingSecret"
			blobCsiAzureVolumeName := "blobCsiAzure_volume_1"

			if componentsExist {
				// Update component
				existingRadixDeploymentBuilder := utils.ARadixDeployment().
					WithRadixApplication(aRadixApplicationBuilder).
					WithAppName(appName).
					WithImageTag("old_axmz8").
					WithEnvironment(environment).
					WithJobComponents().
					WithLabel(kube.RadixCommitLabel, commitId).
					WithComponents(
						utils.NewDeployComponentBuilder().
							WithImage("old_radixdev.azurecr.io/radix-loadbalancer-html-app:1igdh").
							WithName(componentNameApp).
							WithPort("http", 8081).
							WithPublicPort("http").
							WithDNSAppAlias(true).
							WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, commitId).
							WithResource(map[string]string{
								"memory": "65Mi",
								"cpu":    "251m",
							}, map[string]string{
								"memory": "129Mi",
								"cpu":    "501m",
							}).
							WithReplicas(new(2)),
						utils.NewDeployComponentBuilder().
							WithImage("old_radixdev.azurecr.io/radix-loadbalancer-html-redis:1igdh").
							WithName(componentNameRedis).
							WithEnvironmentVariable("a_variable", "3002").
							WithPort("http", 6378).
							WithPublicPort("").
							WithReplicas(new(1)),
						utils.NewDeployComponentBuilder().
							WithImage("old_radixdev.azurecr.io/edcradix-radixquote:axmz8").
							WithName(componentNameRadixQuote).
							WithPort("http", 3001).
							WithPublicPort("http").
							WithSecrets([]string{remainingSecret, addingSecret}))
				_, err := ApplyDeploymentWithSync(dynamicClient, existingRadixDeploymentBuilder)
				assert.NoError(t, err)

			} else {
				aRadixDeploymentBuilder := utils.ARadixDeployment().
					WithRadixApplication(aRadixApplicationBuilder).
					WithAppName(appName).
					WithImageTag("axmz8").
					WithEnvironment(environment).
					WithJobComponents().
					WithLabel(kube.RadixCommitLabel, commitId).
					WithComponents(
						utils.NewDeployComponentBuilder().
							WithImage("radixdev.azurecr.io/radix-loadbalancer-html-app:1igdh").
							WithName(componentNameApp).
							WithPort("http", 8080).
							WithPublicPort("http").
							WithDNSAppAlias(true).
							WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, commitId).
							WithResource(map[string]string{
								"memory": "64Mi",
								"cpu":    "250m",
							}, map[string]string{
								"memory": "128Mi",
								"cpu":    "500m",
							}).
							WithReplicas(new(4)),
						utils.NewDeployComponentBuilder().
							WithImage("radixdev.azurecr.io/radix-loadbalancer-html-redis:1igdh").
							WithName(componentNameRedis).
							WithEnvironmentVariable("a_variable", "3001").
							WithPort("http", 6379).
							WithPublicPort("").
							WithReplicas(new(0)),
						utils.NewDeployComponentBuilder().
							WithImage("radixdev.azurecr.io/edcradix-radixquote:axmz8").
							WithName(componentNameRadixQuote).
							WithPort("http", 3000).
							WithPublicPort("http").
							WithVolumeMounts(
								radixv1.RadixVolumeMount{
									Name:      blobCsiAzureVolumeName,
									Path:      "some-path2",
									BlobFuse2: &radixv1.RadixBlobFuse2VolumeMount{Container: "some-storage", GID: "1000"},
								},
							).
							WithSecrets([]string{outdatedSecret, remainingSecret}))

				// Test
				_, err := ApplyDeploymentWithSync(dynamicClient, aRadixDeploymentBuilder)
				assert.NoError(t, err)
			}

			envNamespace := utils.GetEnvironmentNamespace(appName, environment)

			t.Run(fmt.Sprintf("%s: validate deploy", testScenario), func(t *testing.T) {
				t.Parallel()
				allDeployments, _ := listDeployments(t, dynamicClient, envNamespace)
				deployments := getDeploymentsForRadixComponents(allDeployments.Items)
				assert.Equal(t, 3, len(deployments), "Number of deployments wasn't as expected")
				assert.Equal(t, componentNameApp, getDeploymentByName(componentNameApp, deployments).Name, "app deployment not there")

				if !componentsExist {
					assert.Equal(t, int32(4), *getDeploymentByName(componentNameApp, deployments).Spec.Replicas, "number of replicas was unexpected")

				} else {
					assert.Equal(t, int32(2), *getDeploymentByName(componentNameApp, deployments).Spec.Replicas, "number of replicas was unexpected")

				}

				pdbs := &policyv1.PodDisruptionBudgetList{}
				require.NoError(t, dynamicClient.List(context.Background(), pdbs, client.InNamespace(envNamespace)))
				assert.Equal(t, 1, len(pdbs.Items))
				assert.Equal(t, "app", pdbs.Items[0].Spec.Selector.MatchLabels[kube.RadixComponentLabel])
				assert.Equal(t, int32(1), pdbs.Items[0].Spec.MinAvailable.IntVal)

				assert.Equal(t, 12, len(getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Env), "number of environment variables was unexpected for component. It should contain default and custom")
				assert.Equal(t, testConfig.PipelineRunner.ContainerRegistry, getEnvVariableByNameOnDeployment(dynamicClient, envvars.ComponentContainerRegistry, componentNameApp, deployments))
				assert.Equal(t, testConfig.Common.DNSZone, getEnvVariableByNameOnDeployment(dynamicClient, envvars.ComponentDNSZone, componentNameApp, deployments))
				assert.Equal(t, "AnyClusterName", getEnvVariableByNameOnDeployment(dynamicClient, envvars.ComponentClusterName, componentNameApp, deployments))
				assert.Equal(t, environment, getEnvVariableByNameOnDeployment(dynamicClient, defaults.EnvironmentnameEnvironmentVariable, componentNameApp, deployments))
				assert.Equal(t, "app-edcradix-test.dev.radix.equinor.com", getEnvVariableByNameOnDeployment(dynamicClient, defaults.PublicEndpointEnvironmentVariable, componentNameApp, deployments))
				assert.Equal(t, "app-edcradix-test.AnyClusterName.dev.radix.equinor.com", getEnvVariableByNameOnDeployment(dynamicClient, defaults.CanonicalEndpointEnvironmentVariable, componentNameApp, deployments))
				assert.Equal(t, appName, getEnvVariableByNameOnDeployment(dynamicClient, defaults.RadixAppEnvironmentVariable, componentNameApp, deployments))
				assert.Equal(t, componentNameApp, getEnvVariableByNameOnDeployment(dynamicClient, defaults.RadixComponentEnvironmentVariable, componentNameApp, deployments))

				if !componentsExist {
					assert.Equal(t, "(8080)", getEnvVariableByNameOnDeployment(dynamicClient, defaults.RadixPortsEnvironmentVariable, componentNameApp, deployments))
				} else {
					assert.Equal(t, "(8081)", getEnvVariableByNameOnDeployment(dynamicClient, defaults.RadixPortsEnvironmentVariable, componentNameApp, deployments))
				}

				assert.Equal(t, "(http)", getEnvVariableByNameOnDeployment(dynamicClient, defaults.RadixPortNamesEnvironmentVariable, componentNameApp, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(defaults.RadixCommitHashEnvironmentVariable, componentNameApp, deployments))

				if !componentsExist {
					assert.Equal(t, parseQuantity("128Mi"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Limits["memory"])
					assert.Equal(t, parseQuantity("500m"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Limits["cpu"])
					assert.Equal(t, parseQuantity("64Mi"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Requests["memory"])
					assert.Equal(t, parseQuantity("250m"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Requests["cpu"])
				} else {
					assert.Equal(t, parseQuantity("129Mi"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Limits["memory"])
					assert.Equal(t, parseQuantity("501m"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Limits["cpu"])
					assert.Equal(t, parseQuantity("65Mi"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Requests["memory"])
					assert.Equal(t, parseQuantity("251m"), getContainerByName(componentNameApp, getDeploymentByName(componentNameApp, deployments).Spec.Template.Spec.Containers).Resources.Requests["cpu"])
				}

				assert.Equal(t, componentNameRedis, getDeploymentByName(componentNameRedis, deployments).Name, "redis deployment not there")

				if !componentsExist {
					assert.Equal(t, int32(0), *getDeploymentByName(componentNameRedis, deployments).Spec.Replicas, "number of replicas was unexpected")
				} else {
					assert.Equal(t, int32(1), *getDeploymentByName(componentNameRedis, deployments).Spec.Replicas, "number of replicas was unexpected")
				}

				assert.Equal(t, 10, len(getContainerByName(componentNameRedis, getDeploymentByName(componentNameRedis, deployments).Spec.Template.Spec.Containers).Env), "number of environment variables was unexpected for component. It should contain default and custom")
				assert.True(t, envVariableByNameExistOnDeployment("a_variable", componentNameRedis, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentContainerRegistry, componentNameRedis, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentDNSZone, componentNameRedis, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentClusterName, componentNameRedis, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(defaults.EnvironmentnameEnvironmentVariable, componentNameRedis, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentClusterType, componentNameRedis, deployments))

				if !componentsExist {
					assert.Equal(t, "3001", getEnvVariableByNameOnDeployment(dynamicClient, "a_variable", componentNameRedis, deployments))
				} else {
					assert.Equal(t, "3002", getEnvVariableByNameOnDeployment(dynamicClient, "a_variable", componentNameRedis, deployments))
				}

				assert.True(t, deploymentByNameExists(componentNameRadixQuote, deployments), "radixquote deployment not there")
				spec := getDeploymentByName(componentNameRadixQuote, deployments).Spec
				assert.Equal(t, defaults.DefaultReplicas, *spec.Replicas, "number of replicas was unexpected")
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentContainerRegistry, componentNameRadixQuote, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentDNSZone, componentNameRadixQuote, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(envvars.ComponentClusterName, componentNameRadixQuote, deployments))
				assert.True(t, envVariableByNameExistOnDeployment(defaults.EnvironmentnameEnvironmentVariable, componentNameRadixQuote, deployments))

				if !componentsExist {
					assert.True(t, envVariableByNameExistOnDeployment(outdatedSecret, componentNameRadixQuote, deployments))
				} else {
					assert.False(t, envVariableByNameExistOnDeployment(outdatedSecret, componentNameRadixQuote, deployments))
				}

				assert.True(t, envVariableByNameExistOnDeployment(remainingSecret, componentNameRadixQuote, deployments))

				if !componentsExist {
					assert.False(t, envVariableByNameExistOnDeployment(addingSecret, componentNameRadixQuote, deployments))
				} else {
					assert.True(t, envVariableByNameExistOnDeployment(addingSecret, componentNameRadixQuote, deployments))
				}

				volumesExist := len(spec.Template.Spec.Volumes) > 0
				volumeMountsExist := len(spec.Template.Spec.Containers[0].VolumeMounts) > 0
				if !componentsExist {
					assert.True(t, volumesExist, "expected existing volumes")
					assert.True(t, volumeMountsExist, "expected existing volume mounts")
				} else {
					assert.False(t, volumesExist, "unexpected existing volumes")
					assert.False(t, volumeMountsExist, "unexpected existing volume mounts")
				}

				for _, componentName := range []string{componentNameApp, componentNameRedis, componentNameRadixQuote} {
					deploy := getDeploymentByName(componentName, deployments)
					assert.Equal(t, componentName, deploy.Spec.Template.Labels[kube.RadixComponentLabel], "invalid/missing value for label component-name")
				}

				expectedStrategy := appsv1.DeploymentStrategy{
					Type: appsv1.RollingUpdateDeploymentStrategyType,
					RollingUpdate: &appsv1.RollingUpdateDeployment{
						MaxUnavailable: &intstr.IntOrString{Type: intstr.String, StrVal: "25%"},
						MaxSurge:       &intstr.IntOrString{Type: intstr.String, StrVal: "35%"},
					},
				}

				for _, deployment := range deployments {
					assert.Equal(t, expectedStrategy, deployment.Spec.Strategy)

					expectedAffinity := &corev1.Affinity{
						NodeAffinity: &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
							{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
							{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorArchitecture}},
						}}}}},
						PodAntiAffinity: &corev1.PodAntiAffinity{PreferredDuringSchedulingIgnoredDuringExecution: []corev1.WeightedPodAffinityTerm{{Weight: 1, PodAffinityTerm: corev1.PodAffinityTerm{TopologyKey: corev1.LabelHostname, LabelSelector: &metav1.LabelSelector{MatchExpressions: []metav1.LabelSelectorRequirement{
							{Key: kube.RadixAppLabel, Operator: metav1.LabelSelectorOpIn, Values: []string{appName}},
							{Key: kube.RadixComponentLabel, Operator: metav1.LabelSelectorOpIn, Values: []string{deployment.Name}},
						}}}}}},
					}
					assert.Equal(t, expectedAffinity, deployment.Spec.Template.Spec.Affinity)
				}
			})

			t.Run(fmt.Sprintf("%s: validate hpa", testScenario), func(t *testing.T) {
				t.Parallel()
				hpas := &autoscalingv2.HorizontalPodAutoscalerList{}
				require.NoError(t, dynamicClient.List(context.Background(), hpas, client.InNamespace(envNamespace)))
				assert.Equal(t, 0, len(hpas.Items), "Number of horizontal pod autoscaler wasn't as expected")
			})

			t.Run(fmt.Sprintf("%s: validate service", testScenario), func(t *testing.T) {
				t.Parallel()
				services := &corev1.ServiceList{}
				require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
				expectedServices := getServicesForRadixComponents(&services.Items)
				assert.Equal(t, 3, len(expectedServices), "Number of services wasn't as expected")

				for _, component := range []string{componentNameApp, componentNameRedis, componentNameRadixQuote} {
					svc := getServiceByName(component, services)
					assert.NotNil(t, svc, "component service does not exist")
					assert.Equal(t, map[string]string{kube.RadixComponentLabel: component}, svc.Spec.Selector)
				}
			})

			t.Run(fmt.Sprintf("%s: validate secrets", testScenario), func(t *testing.T) {
				t.Parallel()
				secrets := &corev1.SecretList{}
				require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))

				if !componentsExist {
					assert.Equal(t, 2, len(secrets.Items), "Number of secrets was not according to spec")
				} else {
					assert.Equal(t, 1, len(secrets.Items), "Number of secrets was not according to spec")
				}

				componentSecretName := utils.GetComponentSecretName(componentNameRadixQuote)
				assert.True(t, secretByNameExists(componentSecretName, secrets), "Component secret is not as expected")
				blobCsiAzureFuseSecretExists := secretByNameExists(defaults.GetCsiAzureVolumeMountCredsSecretName(componentNameRadixQuote, blobCsiAzureVolumeName), secrets)
				if !componentsExist {
					assert.True(t, blobCsiAzureFuseSecretExists, "expected blob CSI Azure volume mount secret")
				} else {
					assert.False(t, blobCsiAzureFuseSecretExists, "unexpected volume mount secrets")
				}
			})

			t.Run(fmt.Sprintf("%s: validate service accounts", testScenario), func(t *testing.T) {
				t.Parallel()
				serviceAccounts := &corev1.ServiceAccountList{}
				require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNamespace)))
				assert.Equal(t, 0, len(serviceAccounts.Items), "Number of service accounts was not expected")
			})

			t.Run(fmt.Sprintf("%s: validate roles", testScenario), func(t *testing.T) {
				t.Parallel()
				roles := &rbacv1.RoleList{}
				require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(envNamespace)))
				assert.Subset(t, getRoleNames(roles), []string{"radix-app-adm-radixquote", "radix-app-reader-radixquote"})
			})

			t.Run(fmt.Sprintf("%s validate rolebindings", testScenario), func(t *testing.T) {
				t.Parallel()
				rolebindings := &rbacv1.RoleBindingList{}
				require.NoError(t, dynamicClient.List(context.Background(), rolebindings, client.InNamespace(envNamespace)))

				require.Subset(t, getRoleBindingNames(rolebindings), []string{"radix-app-adm-radixquote", "radix-app-reader-radixquote"})
				assert.ElementsMatch(t, slices.Concat(adminGroups, adminUsers), slice.Map(getRoleBindingByName("radix-app-adm-radixquote", rolebindings).Subjects, func(s rbacv1.Subject) string { return s.Name }))
				assert.ElementsMatch(t, slices.Concat(readerGroups, readerUsers), slice.Map(getRoleBindingByName("radix-app-reader-radixquote", rolebindings).Subjects, func(s rbacv1.Subject) string { return s.Name }))
			})

			t.Run(fmt.Sprintf("%s: validate networkpolicy", testScenario), func(t *testing.T) {
				t.Parallel()
				np := &networkingv1.NetworkPolicyList{}
				require.NoError(t, dynamicClient.List(context.Background(), np, client.InNamespace(envNamespace)))
				assert.Equal(t, 3, len(np.Items), "Number of networkpolicy was not expected")
			})
		})
	}
}

func TestObjectSynced_Components_AffinityAccordingToSpec(t *testing.T) {
	var (
		appName             = "anyapp"
		environment         = "anyenv"
		comp1, comp2, comp3 = "comp1", "comp2", "comp3"
	)
	dynamicClient := test.CreateClient()

	rrBuilder := utils.ARadixRegistration()
	raBuilder := utils.ARadixApplication().WithRadixRegistration(rrBuilder)
	rdBuilder := utils.ARadixDeployment().
		WithRadixApplication(raBuilder).
		WithAppName(appName).
		WithEnvironment(environment).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(comp1).
				WithRuntime(nil),
			utils.NewDeployComponentBuilder().
				WithName(comp2).
				WithRuntime(&radixv1.Runtime{Architecture: ""}),
			utils.NewDeployComponentBuilder().
				WithName(comp3).
				WithRuntime(&radixv1.Runtime{Architecture: "customarch"}))

	_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	deployments, err := listDeployments(t, dynamicClient, utils.GetEnvironmentNamespace(appName, environment))
	require.NoError(t, err)

	// Check affinity for comp1
	deployment := getDeploymentByName(comp1, deployments.Items)
	require.NotNil(t, deployment)
	expectedAffinity := &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
		{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
		{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorArchitecture}},
	}}}}}
	assert.Equal(t, expectedAffinity, deployment.Spec.Template.Spec.Affinity.NodeAffinity)

	// Check affinity for comp2
	deployment = getDeploymentByName(comp2, deployments.Items)
	require.NotNil(t, deployment)
	expectedAffinity = &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
		{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
		{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorArchitecture}},
	}}}}}
	assert.Equal(t, expectedAffinity, deployment.Spec.Template.Spec.Affinity.NodeAffinity)

	// Check affinity for comp3
	deployment = getDeploymentByName(comp3, deployments.Items)
	require.NotNil(t, deployment)
	expectedAffinity = &corev1.NodeAffinity{RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{NodeSelectorTerms: []corev1.NodeSelectorTerm{{MatchExpressions: []corev1.NodeSelectorRequirement{
		{Key: corev1.LabelOSStable, Operator: corev1.NodeSelectorOpIn, Values: []string{defaults.DefaultNodeSelectorOS}},
		{Key: corev1.LabelArchStable, Operator: corev1.NodeSelectorOpIn, Values: []string{"customarch"}},
	}}}}}
	assert.Equal(t, expectedAffinity, deployment.Spec.Template.Spec.Affinity.NodeAffinity)
}

func getServicesForRadixComponents(services *[]corev1.Service) []corev1.Service {
	var result []corev1.Service
	for _, svc := range *services {
		if _, ok := svc.Labels[kube.RadixComponentLabel]; ok {
			result = append(result, svc)
		}
	}
	return result
}

func getDeploymentsForRadixComponents(deployments []appsv1.Deployment) []appsv1.Deployment {

	selector := radixlabels.IsComponentSelector()
	return slice.FindAll(deployments, func(depl appsv1.Deployment) bool {
		return selector.Matches(labels.Set(depl.GetLabels()))
	})
}

func getDeploymentsForRadixJobAux(deployments []appsv1.Deployment) []appsv1.Deployment {
	selector := radixlabels.IsJobAuxObjectSelector(kube.RadixJobTypeManagerAux)
	return slice.FindAll(deployments, func(depl appsv1.Deployment) bool {
		return selector.Matches(labels.Set(depl.GetLabels()))
	})
}

func Test_ReconcileStatus(t *testing.T) {
	dynamicClient := test.CreateClient()
	ns, err := createEnvNamespace(context.Background(), dynamicClient, "any-app", "any-env")
	require.NoError(t, err)
	rr := &radixv1.RadixRegistration{}
	rd := &radixv1.RadixDeployment{Name: "any-rd", Namespace: ns, Generation: 42}
	require.NoError(t, dynamicClient.Create(context.Background(), rd))

	// First sync sets status
	expectedGen := rd.Generation
	sut := NewDeploymentSyncer(dynamicClient, rr, rd, nil, config.Config{})
	err = sut.OnSync(context.Background())
	require.NoError(t, err)
	rd = &radixv1.RadixDeployment{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: "any-rd"}, rd))
	assert.Equal(t, radixv1.RadixDeploymentReconcileSucceeded, rd.Status.ReconcileStatus)
	assert.Empty(t, rd.Status.Message)
	assert.Equal(t, expectedGen, rd.Status.ObservedGeneration)
	assert.False(t, rd.Status.Reconciled.IsZero())

	// Second sync with updated generation
	rd.Generation++
	expectedGen = rd.Generation
	require.NoError(t, dynamicClient.Update(context.Background(), rd))
	sut = NewDeploymentSyncer(dynamicClient, rr, rd, nil, config.Config{})
	err = sut.OnSync(context.Background())
	require.NoError(t, err)
	rd = &radixv1.RadixDeployment{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: "any-rd"}, rd))
	assert.Equal(t, radixv1.RadixDeploymentReconcileSucceeded, rd.Status.ReconcileStatus)
	assert.Empty(t, rd.Status.Message)
	assert.Equal(t, expectedGen, rd.Status.ObservedGeneration)
	assert.False(t, rd.Status.Reconciled.IsZero())

	// Sync with error
	errorMsg := "any sync error"
	failingClient := interceptor.NewClient(dynamicClient.(client.WithWatch), interceptor.Funcs{
		List: func(ctx context.Context, c client.WithWatch, list client.ObjectList, opts ...client.ListOption) error {
			if _, ok := list.(*radixv1.RadixDeploymentList); ok {
				return c.List(ctx, list, opts...)
			}
			return errors.New(errorMsg)
		},
	})
	rr.Generation++
	sut = NewDeploymentSyncer(failingClient, rr, rd, nil, config.Config{})
	err = sut.OnSync(context.Background())
	assert.ErrorContains(t, err, errorMsg)
	rd = &radixv1.RadixDeployment{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: "any-rd"}, rd))
	assert.Equal(t, radixv1.RadixDeploymentReconcileFailed, rd.Status.ReconcileStatus)
	assert.Contains(t, rd.Status.Message, errorMsg)
	assert.Equal(t, expectedGen, rd.Status.ObservedGeneration)
	assert.False(t, rd.Status.Reconciled.IsZero())
}

func TestObjectSynced_ReadOnlyFileSystem(t *testing.T) {
	type scenarioSpec struct {
		readOnlyFileSystem         *bool
		expectedReadOnlyFileSystem *bool
	}

	tests := map[string]scenarioSpec{
		"notSet": {readOnlyFileSystem: nil, expectedReadOnlyFileSystem: nil},
		"false":  {readOnlyFileSystem: new(false), expectedReadOnlyFileSystem: new(false)},
		"true":   {readOnlyFileSystem: new(true), expectedReadOnlyFileSystem: new(true)},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dynamicClient := test.CreateClient()
			appName := "any-app"
			envName := "any-env"
			componentName := "readOnlyFileSystem-app"
			envNamespace := utils.GetEnvironmentNamespace(appName, envName)
			_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponents(
					utils.NewDeployComponentBuilder().
						WithName(componentName).
						WithReadOnlyFileSystem(tc.readOnlyFileSystem)))

			assert.NoError(t, err)
			deployments, _ := listDeployments(t, dynamicClient, envNamespace, client.MatchingLabels(radixlabels.ForComponentName(componentName)))

			assert.NotEmpty(t, deployments.Items)

			for _, deployment := range deployments.Items {
				assert.Equal(t, tc.expectedReadOnlyFileSystem, deployment.Spec.Template.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem)
			}
		})
	}
}

func TestObjectSynced_RunAsUser(t *testing.T) {
	type scenarioSpec struct {
		runAsUser         *int64
		expectedRunAsUser *int64
	}

	tests := map[string]scenarioSpec{
		"notSet": {runAsUser: nil, expectedRunAsUser: nil},
		"1000":   {runAsUser: new(int64(1000)), expectedRunAsUser: new(int64(1000))},
		"1001":   {runAsUser: new(int64(1001)), expectedRunAsUser: new(int64(1001))},
	}

	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			dynamicClient := test.CreateClient()
			appName := "any-app"
			envName := "any-env"
			componentName := "runAsUser-app"
			envNamespace := utils.GetEnvironmentNamespace(appName, envName)
			_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponents(
					utils.NewDeployComponentBuilder().
						WithName(componentName).
						WithRunAsUser(tc.runAsUser)))

			assert.NoError(t, err)
			deployments, _ := listDeployments(t, dynamicClient, envNamespace, client.MatchingLabels(radixlabels.ForComponentName(componentName)))

			assert.NotEmpty(t, deployments.Items)

			for _, deployment := range deployments.Items {
				assert.Equal(t, tc.expectedRunAsUser, deployment.Spec.Template.Spec.Containers[0].SecurityContext.RunAsUser)
			}
		})
	}

}

func TestObjectSynced_ServiceAccountSettingsAndRbac(t *testing.T) {
	// Test
	t.Run("app with component use default SA", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithJobComponents().
			WithAppName("any-other-app").
			WithEnvironment("test"))
		require.NoError(t, err)
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(utils.GetEnvironmentNamespace("any-other-app", "test"))))
		assert.Equal(t, 0, len(serviceAccounts.Items), "Number of service accounts was not expected")
		deployments, _ := listDeployments(t, dynamicClient, utils.GetEnvironmentNamespace("any-other-app", "test"))
		expectedDeployments := getDeploymentsForRadixComponents(deployments.Items)
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaultServiceAccountName, expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)
	})

	t.Run("app with component using identity use custom SA", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		appName, envName, componentName, clientId, newClientId := "any-app", "any-env", "any-component", "any-client-id", "new-client-id"
		envNs := utils.GetEnvironmentNamespace(appName, envName)

		// Deploy component with Azure identity must create custom SA
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
		sa := serviceAccounts.Items[0]
		assert.Equal(t, utils.GetComponentServiceAccountName(componentName), sa.Name)
		assert.Equal(t, map[string]string{"azure.workload.identity/client-id": clientId}, sa.Annotations)
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: componentName, kube.IsServiceAccountForComponent: "true"}, sa.Labels)

		deployments, _ := listDeployments(t, dynamicClient, envNs)
		expectedDeployments := getDeploymentsForRadixComponents(deployments.Items)
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, utils.GetComponentServiceAccountName(componentName), expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, "true", expectedDeployments[0].Spec.Template.Labels["azure.workload.identity/use"])

		// Deploy component with new Azure identity must update SA
		_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: newClientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts = &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
		sa = serviceAccounts.Items[0]
		assert.Equal(t, utils.GetComponentServiceAccountName(componentName), sa.Name)
		assert.Equal(t, map[string]string{"azure.workload.identity/client-id": newClientId}, sa.Annotations)
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: componentName, kube.IsServiceAccountForComponent: "true"}, sa.Labels)

		deployments, _ = listDeployments(t, dynamicClient, envNs)
		expectedDeployments = getDeploymentsForRadixComponents(deployments.Items)
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, utils.GetComponentServiceAccountName(componentName), expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, "true", expectedDeployments[0].Spec.Template.Labels["azure.workload.identity/use"])

		// Redploy component without Azure identity should delete custom SA
		_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(utils.NewDeployComponentBuilder().WithName(componentName)).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts = &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 0, len(serviceAccounts.Items), "Number of service accounts was not expected")

		deployments, _ = listDeployments(t, dynamicClient, envNs)
		expectedDeployments = getDeploymentsForRadixComponents(deployments.Items)
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaultServiceAccountName, expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)
		_, hasLabel := expectedDeployments[0].Spec.Template.Labels["azure.workload.identity/use"]
		assert.False(t, hasLabel)
	})

	t.Run("app with component using identity reconciles existing SA with missing is-service-account-for-component label", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		appName, envName, componentName, clientId := "any-app", "any-env", "any-component", "any-client-id"
		require.NoError(t, dynamicClient.Create(context.Background(), &corev1.ServiceAccount{
			Name:      utils.GetComponentServiceAccountName(componentName),
			Namespace: "any-app-any-env",
			Labels:    map[string]string{kube.RadixComponentLabel: componentName},
		}))
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		sa := &corev1.ServiceAccount{}
		require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: utils.GetEnvironmentNamespace(appName, envName), Name: utils.GetComponentServiceAccountName(componentName)}, sa))
		assert.Equal(t, map[string]string{"azure.workload.identity/client-id": clientId}, sa.Annotations)
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: componentName, kube.IsServiceAccountForComponent: "true"}, sa.Labels)
	})

	t.Run("app with component using identity success if SA exist with correct labels", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		appName, envName, componentName, clientId := "any-app", "any-env", "any-component", "any-client-id"
		require.NoError(t, dynamicClient.Create(context.Background(), &corev1.ServiceAccount{
			Name:      utils.GetComponentServiceAccountName(componentName),
			Namespace: "any-app-any-env",
			Labels:    map[string]string{kube.RadixComponentLabel: componentName, kube.IsServiceAccountForComponent: "true", "any-other-label": "any-value"},
		}))
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(utils.GetEnvironmentNamespace(appName, envName))))
		assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
		sa := serviceAccounts.Items[0]
		assert.Equal(t, utils.GetComponentServiceAccountName(componentName), sa.Name)
		assert.Equal(t, map[string]string{"azure.workload.identity/client-id": clientId}, sa.Annotations)
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: componentName, kube.IsServiceAccountForComponent: "true"}, sa.Labels)
	})

	t.Run("component removed, custom SA is garbage collected", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		appName, envName, componentName, clientId, anyOtherServiceAccountName := "any-app", "any-env", "any-component", "any-client-id", "any-other-serviceaccount"
		envNs := utils.GetEnvironmentNamespace(appName, envName)

		// A service account that must not be deleted
		require.NoError(t, dynamicClient.Create(context.Background(), &corev1.ServiceAccount{
			Name:      anyOtherServiceAccountName,
			Namespace: envNs,
			Labels:    map[string]string{kube.RadixComponentLabel: "anything"},
		}))
		// Deploy component with Azure identity must create custom SA
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
				utils.NewDeployComponentBuilder().
					WithName("any-other-component").
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 3, len(serviceAccounts.Items), "Number of service accounts was not expected")

		// Redploy component without Azure identity should delete custom SA
		_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: clientId}}),
			).
			WithJobComponents().
			WithAppName(appName).
			WithEnvironment(envName))
		require.NoError(t, err)
		serviceAccounts = &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 2, len(serviceAccounts.Items), "Number of service accounts was not expected")
		assert.NotNil(t, getServiceAccountByName(utils.GetComponentServiceAccountName(componentName), serviceAccounts))
		assert.NotNil(t, getServiceAccountByName(anyOtherServiceAccountName, serviceAccounts))
	})

	// Test
	t.Run("app from component to job and back to component", func(t *testing.T) {
		dynamicClient := test.CreateClient()
		envNs := utils.GetEnvironmentNamespace("any-other-app", "test")

		// Initial deployment, app is a component
		_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().WithName("comp1")).
			WithJobComponents().
			WithAppName("any-other-app").
			WithEnvironment("test"))
		require.NoError(t, err)
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 0, len(serviceAccounts.Items), "Number of service accounts was not expected")
		allDeployments, _ := listDeployments(t, dynamicClient, envNs)
		expectedDeployments := getDeploymentsForRadixComponents(allDeployments.Items)
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaultServiceAccountName, expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)

		// Change app to be a job
		_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents().
			WithJobComponents(
				utils.NewDeployJobComponentBuilder().WithName("job1")).
			WithAppName("any-other-app").
			WithEnvironment("test"))
		require.NoError(t, err)
		serviceAccounts = &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
		allDeployments, _ = listDeployments(t, dynamicClient, envNs)
		expectedJobDeployments := getDeploymentsForRadixComponents(allDeployments.Items)
		require.Equal(t, 1, len(expectedJobDeployments))
		assert.Equal(t, new(true), expectedJobDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaults.RadixJobSchedulerServiceAccountName, expectedJobDeployments[0].Spec.Template.Spec.ServiceAccountName)
		expectedJobAuxDeployments := getDeploymentsForRadixJobAux(allDeployments.Items)
		require.Equal(t, 1, len(expectedJobAuxDeployments))
		assert.Equal(t, new(false), expectedJobAuxDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaultServiceAccountName, expectedJobAuxDeployments[0].Spec.Template.Spec.ServiceAccountName)

		// And change app back to a component
		_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
			WithComponents(
				utils.NewDeployComponentBuilder().WithName("comp1")).
			WithJobComponents().
			WithAppName("any-other-app").
			WithEnvironment("test"))
		require.NoError(t, err)
		serviceAccounts = &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNs)))
		assert.Equal(t, 1, len(serviceAccounts.Items), "Number of service accounts was not expected")
		allDeployments, _ = listDeployments(t, dynamicClient, envNs)
		expectedDeployments = getDeploymentsForRadixComponents(allDeployments.Items)
		assert.Equal(t, 1, len(expectedDeployments))
		assert.Equal(t, new(false), expectedDeployments[0].Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, defaultServiceAccountName, expectedDeployments[0].Spec.Template.Spec.ServiceAccountName)
	})
}

func TestObjectSynced_MultiComponentWithSameName_ContainsOneComponent(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName("app").
		WithEnvironment("test").
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithImage("anyimage").
				WithName("app").
				WithPort("http", 8080).
				WithPublicPort("http"),
			utils.NewDeployComponentBuilder().
				WithImage("anotherimage").
				WithName("app").
				WithPort("http", 8080).
				WithPublicPort("http")))
	require.NoError(t, err)
	envNamespace := utils.GetEnvironmentNamespace("app", "test")
	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	expectedDeployments := getDeploymentsForRadixComponents(deployments.Items)
	assert.Equal(t, 1, len(expectedDeployments), "Number of deployments wasn't as expected")

	services := &corev1.ServiceList{}
	require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
	expectedServices := getServicesForRadixComponents(&services.Items)
	assert.Equal(t, 1, len(expectedServices), "Number of services wasn't as expected")
}

func TestConfigMap_IsGarbageCollected(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	appName := "app"
	comp1, comp2, job1, job2 := "comp1", "comp2", "job1", "job2"
	anyEnvironment := "test"
	namespace := utils.GetEnvironmentNamespace(appName, anyEnvironment)

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(anyEnvironment).
		WithComponents(
			utils.NewDeployComponentBuilder().WithName(comp1),
			utils.NewDeployComponentBuilder().WithName(comp2),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName(job1),
			utils.NewDeployJobComponentBuilder().WithName(job2),
		),
	)
	require.NoError(t, err)

	cmNameMapper := func(cm corev1.ConfigMap) string { return cm.Name }
	componentsEnvNames := func(names ...string) []string {
		return slice.Map(names, func(n string) string { return kube.GetEnvVarsConfigMapName(n) })
	}
	componentsEnvMetaNames := func(names ...string) []string {
		return slice.Map(names, func(n string) string { return kube.GetEnvVarsMetadataConfigMapName(n) })
	}

	// check that config maps with env vars and env vars metadata were created
	envVarCms := &corev1.ConfigMapList{}
	require.NoError(t, dynamicClient.List(context.Background(), envVarCms, client.InNamespace(namespace), client.MatchingLabels(radixlabels.ForEnvVarsConfigMap())))
	assert.ElementsMatch(t, componentsEnvNames(comp1, comp2, job1, job2), slice.Map(envVarCms.Items, cmNameMapper))
	envVarMetadataCms := &corev1.ConfigMapList{}
	require.NoError(t, dynamicClient.List(context.Background(), envVarMetadataCms, client.InNamespace(namespace), client.MatchingLabels(radixlabels.ForEnvVarsMetadataConfigMap())))
	assert.ElementsMatch(t, componentsEnvMetaNames(comp1, comp2, job1, job2), slice.Map(envVarMetadataCms.Items, cmNameMapper))

	// delete 2nd component
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(anyEnvironment).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().WithName(comp1),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName(job1),
		),
	)
	require.NoError(t, err)

	// check that config maps were garbage collected for the component and job we just deleted
	envVarCms = &corev1.ConfigMapList{}
	require.NoError(t, dynamicClient.List(context.Background(), envVarCms, client.InNamespace(namespace), client.MatchingLabels(radixlabels.ForEnvVarsConfigMap())))
	assert.ElementsMatch(t, componentsEnvNames(comp1, job1), slice.Map(envVarCms.Items, cmNameMapper))
	envVarMetadataCms = &corev1.ConfigMapList{}
	require.NoError(t, dynamicClient.List(context.Background(), envVarMetadataCms, client.InNamespace(namespace), client.MatchingLabels(radixlabels.ForEnvVarsMetadataConfigMap())))
	assert.ElementsMatch(t, componentsEnvMetaNames(comp1, job1), slice.Map(envVarMetadataCms.Items, cmNameMapper))
}

func TestConfigMap_RetainDataBetweenSync(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	appName := "app"
	comp, job1, job2 := "comp", "job1", "job2"
	anyEnvironment := "test"
	namespace := utils.GetEnvironmentNamespace(appName, anyEnvironment)

	// Initial apply of RadixDeployment
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(anyEnvironment).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(comp).
				WithEnvironmentVariables(map[string]string{"COMPVAR1": "comp_original1", "COMPVAR2": "comp_original2"}),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().
				WithName(job1).
				WithEnvironmentVariables(map[string]string{"JOB1VAR1": "job1_original1", "JOB1VAR2": "job1_original2"}),
			utils.NewDeployJobComponentBuilder().
				WithName(job2).
				WithEnvironmentVariables(map[string]string{"JOB2VAR1": "job2_original1", "JOB2VAR2": "job2_original2"}),
		),
	)
	require.NoError(t, err)

	// Check initial state of configmaps
	// comp configmaps
	varCm, _, varMeta, err := getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, comp)
	require.NoError(t, err)
	expectedData := map[string]string{"COMPVAR1": "comp_original1", "COMPVAR2": "comp_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Empty(t, varMeta)
	// job1 configmaps
	varCm, _, varMeta, err = getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, job1)
	require.NoError(t, err)
	expectedData = map[string]string{"JOB1VAR1": "job1_original1", "JOB1VAR2": "job1_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Empty(t, varMeta)
	// job2 configmaps
	varCm, _, varMeta, err = getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, job2)
	require.NoError(t, err)
	expectedData = map[string]string{"JOB2VAR1": "job2_original1", "JOB2VAR2": "job2_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Empty(t, varMeta)

	// Update variables and metadata configmaps, the way radix api-server will do a change from a user
	updateVariable := func(compName, varName, newVal, configValue string) error {
		varCm, varMetaCm, varMeta, err := getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, compName)
		if err != nil {
			return err
		}
		varCm.Data[varName] = newVal
		if err := dynamicClient.Update(context.Background(), varCm); err != nil {
			return err
		}
		varMeta[varName] = kube.EnvVarMetadata{RadixConfigValue: configValue}
		if err := kube.SetEnvVarsMetadataMapToConfigMap(varMetaCm, varMeta); err != nil {
			return err
		}
		return dynamicClient.Update(context.Background(), varMetaCm)
	}
	// Change comp configmaps
	err = updateVariable(comp, "COMPVAR1", "comp_new1", "comp_original1")
	require.NoError(t, err)
	// Change job1 configmaps
	err = updateVariable(job1, "JOB1VAR1", "job1_new1", "job1_original1")
	require.NoError(t, err)
	// Change job2 configmaps
	err = updateVariable(job2, "JOB2VAR1", "job2_new1", "job2_original1")
	require.NoError(t, err)

	// Apply update of RadixDeployment - job2 is moved from jobs to components
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(anyEnvironment).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(comp).
				WithEnvironmentVariables(map[string]string{"COMPVAR1": "comp_original1", "COMPVAR2": "comp_original2"}),
			utils.NewDeployComponentBuilder().
				WithName(job2).
				WithEnvironmentVariables(map[string]string{"JOB2VAR1": "job2_original1", "JOB2VAR2": "job2_original2"}),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().
				WithName(job1).
				WithEnvironmentVariables(map[string]string{"JOB1VAR1": "job1_original1", "JOB1VAR2": "job1_original2"}),
		),
	)
	require.NoError(t, err)

	// Check state of configmaps is kept between syncs
	// comp configmaps
	varCm, _, varMeta, err = getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, comp)
	require.NoError(t, err)
	expectedData = map[string]string{"COMPVAR1": "comp_new1", "COMPVAR2": "comp_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Equal(t, map[string]kube.EnvVarMetadata{"COMPVAR1": {RadixConfigValue: "comp_original1"}}, varMeta)
	// job1 configmaps
	varCm, _, varMeta, err = getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, job1)
	require.NoError(t, err)
	expectedData = map[string]string{"JOB1VAR1": "job1_new1", "JOB1VAR2": "job1_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Equal(t, map[string]kube.EnvVarMetadata{"JOB1VAR1": {RadixConfigValue: "job1_original1"}}, varMeta)
	// job2 configmaps
	varCm, _, varMeta, err = getEnvVarsConfigMapAndMetadataMap(context.Background(), dynamicClient, namespace, job2)
	require.NoError(t, err)
	expectedData = map[string]string{"JOB2VAR1": "job2_new1", "JOB2VAR2": "job2_original2"}
	assert.Equal(t, expectedData, varCm.Data)
	assert.Equal(t, map[string]kube.EnvVarMetadata{"JOB2VAR1": {RadixConfigValue: "job2_original1"}}, varMeta)
}

func Test_ComponentAndJobSecrets_SecretKeyExistAndDataRetainedBetweenSync(t *testing.T) {
	appName, envName := "anyapp", "anyenv"
	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()

	initialRD := utils.ARadixDeployment().
		WithDeploymentName("rd-init").
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithSecrets([]string{"compsecret1", "compsecret2", "compsecret3", "compsecret4"})).
		WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job").WithSecrets([]string{"jobsecret1", "jobsecret2", "jobsecret3", "jobsecret4"}))
	updatedRD := utils.ARadixDeployment().
		WithDeploymentName("rd-update").
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithSecrets([]string{"compsecret1", "compsecret3", "compsecret5"})).
		WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job").WithSecrets([]string{"jobsecret1", "jobsecret3", "jobsecret5"}))

	// Apply initial RD
	_, err := ApplyDeploymentWithSync(dynamicClient, initialRD)
	require.NoError(t, err)
	// Verify secret created and Data is empty
	actualCompSecret := &corev1.Secret{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: utils.GetComponentSecretName("comp")}, actualCompSecret))
	assert.Empty(t, actualCompSecret.Data)
	actualJobSecret := &corev1.Secret{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: utils.GetComponentSecretName("job")}, actualJobSecret))
	assert.Empty(t, actualJobSecret.Data)

	// Set secret data for test
	actualCompSecret.Data = map[string][]byte{
		"compsecret1": []byte("compvalue1"),
		"compsecret2": []byte("compvalue2"),
		"compsecret3": []byte("compvalue3"),
		"compsecret4": []byte("compvalue4"),
	}
	require.NoError(t, dynamicClient.Update(context.Background(), actualCompSecret))
	actualJobSecret.Data = map[string][]byte{
		"jobsecret1": []byte("jobvalue1"),
		"jobsecret2": []byte("jobvalue2"),
		"jobsecret3": []byte("jobvalue3"),
		"jobsecret4": []byte("jobvalue4"),
	}
	require.NoError(t, dynamicClient.Update(context.Background(), actualJobSecret))

	// Apply updated RD
	_, err = ApplyDeploymentWithSync(dynamicClient, updatedRD)
	require.NoError(t, err)
	actualCompSecret = &corev1.Secret{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: utils.GetComponentSecretName("comp")}, actualCompSecret))
	expectedCompSecretData := map[string][]byte{
		"compsecret1": []byte("compvalue1"),
		"compsecret3": []byte("compvalue3"),
	}
	assert.Equal(t, expectedCompSecretData, actualCompSecret.Data)
	actualJobSecret = &corev1.Secret{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: utils.GetComponentSecretName("job")}, actualJobSecret))
	expectedJobSecretData := map[string][]byte{
		"jobsecret1": []byte("jobvalue1"),
		"jobsecret3": []byte("jobvalue3"),
	}
	assert.Equal(t, expectedJobSecretData, actualJobSecret.Data)
}

func Test_BlobFuse2VolumeMountSecret_ExpectedKeysAndData(t *testing.T) {
	tests := map[string]struct {
		initialSpec         radixv1.RadixBlobFuse2VolumeMount
		expectedInitialData map[string][]byte
		setData             map[string][]byte
		updateSpec          radixv1.RadixBlobFuse2VolumeMount
		expectedUpdateData  map[string][]byte
	}{
		"volume requiring account key+name": {
			initialSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any"},
			expectedInitialData: map[string][]byte{
				"accountkey":  nil,
				"accountname": nil,
			},
			setData: map[string][]byte{
				"accountkey":  []byte("anykey"),
				"accountname": []byte("anyname"),
			},
			updateSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any"},
			expectedUpdateData: map[string][]byte{
				"accountkey":  []byte("anykey"),
				"accountname": []byte("anyname"),
			},
		},
		"initial volume requiring account key+name, updated volume only key": {
			initialSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any"},
			expectedInitialData: map[string][]byte{
				"accountkey":  nil,
				"accountname": nil,
			},
			setData: map[string][]byte{
				"accountkey":  []byte("anykey"),
				"accountname": []byte("anyname"),
			},
			updateSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any", StorageAccount: "anyaccount"},
			expectedUpdateData: map[string][]byte{
				"accountkey": []byte("anykey"),
			},
		},
		"initial volume requiring account key only, updated volume key+name": {
			initialSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any", StorageAccount: "anyaccount"},
			expectedInitialData: map[string][]byte{
				"accountkey": nil,
			},
			setData: map[string][]byte{
				"accountkey": []byte("anykey"),
			},
			updateSpec: radixv1.RadixBlobFuse2VolumeMount{Container: "any"},
			expectedUpdateData: map[string][]byte{
				"accountkey":  []byte("anykey"),
				"accountname": nil,
			},
		},
	}

	appName, envName := "anyapp", "anyenv"
	ns := utils.GetEnvironmentNamespace(appName, envName)

	for testName, testSpec := range tests {
		t.Run(testName, func(t *testing.T) {
			dynamicClient := test.CreateClient()

			testComponentSecret := func(componentName string, expectedData map[string][]byte) *corev1.Secret {
				secret := &corev1.Secret{}
				require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: defaults.GetCsiAzureVolumeMountCredsSecretName(componentName, "vol")}, secret))
				assert.Equal(t, expectedData, secret.Data)
				return secret
			}

			initialVolume := radixv1.RadixVolumeMount{Name: "vol", BlobFuse2: &testSpec.initialSpec}
			initialRD := utils.ARadixDeployment().
				WithDeploymentName("rd-init").
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithVolumeMounts(initialVolume)).
				WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job").WithVolumeMounts(initialVolume))

			_, err := ApplyDeploymentWithSync(dynamicClient, initialRD)
			require.NoError(t, err)
			compSecret := testComponentSecret("comp", testSpec.expectedInitialData)
			jobSecret := testComponentSecret("job", testSpec.expectedInitialData)
			for k, v := range testSpec.setData {
				compSecret.Data[k] = v
				jobSecret.Data[k] = v
			}
			require.NoError(t, dynamicClient.Update(context.Background(), compSecret))
			require.NoError(t, dynamicClient.Update(context.Background(), jobSecret))

			updatedVolume := radixv1.RadixVolumeMount{Name: "vol", BlobFuse2: &testSpec.updateSpec}
			updatedRD := utils.ARadixDeployment().
				WithDeploymentName("rd-update").
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithVolumeMounts(updatedVolume)).
				WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job").WithVolumeMounts(updatedVolume))

			_, err = ApplyDeploymentWithSync(dynamicClient, updatedRD)
			require.NoError(t, err)
			_ = testComponentSecret("comp", testSpec.expectedUpdateData)
			_ = testComponentSecret("job", testSpec.expectedUpdateData)
		})
	}
}

func TestObjectSynced_NoEnvAndNoSecrets_ContainsDefaultEnvVariables(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	anyEnvironment := "test"
	commitId := string(uuid.NewUUID())

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName("app").
		WithEnvironment(anyEnvironment).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("component").
				WithEnvironmentVariables(nil).
				WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, commitId).
				WithSecrets(nil)))
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace("app", "test")
	t.Run("validate deploy", func(t *testing.T) {
		t.Parallel()
		deployments, _ := listDeployments(t, dynamicClient, envNamespace)
		container := deployments.Items[0].Spec.Template.Spec.Containers[0]
		cm := &corev1.ConfigMap{}
		_ = dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: envNamespace, Name: kube.GetEnvVarsConfigMapName(container.Name)}, cm)

		templateSpecEnv := container.Env
		assert.Equal(t, 8, len(templateSpecEnv), "Should only have default environment variables")
		assert.True(t, envVariableByNameExist(envvars.ComponentContainerRegistry, templateSpecEnv))
		assert.True(t, envVariableByNameExist(envvars.ComponentDNSZone, templateSpecEnv))
		assert.True(t, envVariableByNameExist(envvars.ComponentClusterName, templateSpecEnv))
		assert.True(t, envVariableByNameExist(envvars.ComponentClusterType, templateSpecEnv))
		assert.True(t, envVariableByNameExist(defaults.RadixAppEnvironmentVariable, templateSpecEnv))
		assert.True(t, envVariableByNameExist(defaults.RadixComponentEnvironmentVariable, templateSpecEnv))
		assert.True(t, envVariableByNameExist(defaults.RadixCommitHashEnvironmentVariable, templateSpecEnv))
		assert.True(t, envVariableByNameExist(defaults.RadixCommitHashEnvironmentVariable, templateSpecEnv))
		assert.Equal(t, testConfig.PipelineRunner.ContainerRegistry, getEnvVariableByName(envvars.ComponentContainerRegistry, templateSpecEnv, nil))
		assert.Equal(t, testConfig.Common.DNSZone, getEnvVariableByName(envvars.ComponentDNSZone, templateSpecEnv, cm))
		assert.Equal(t, testClusterName, getEnvVariableByName(envvars.ComponentClusterName, templateSpecEnv, cm))
		assert.Equal(t, anyEnvironment, getEnvVariableByName(defaults.EnvironmentnameEnvironmentVariable, templateSpecEnv, cm))
		assert.Equal(t, "app", getEnvVariableByName(defaults.RadixAppEnvironmentVariable, templateSpecEnv, cm))
		assert.Equal(t, "component", getEnvVariableByName(defaults.RadixComponentEnvironmentVariable, templateSpecEnv, cm))
	})

	t.Run("validate secrets", func(t *testing.T) {
		t.Parallel()
		secrets := &corev1.SecretList{}
		require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))
		assert.Equal(t, 0, len(secrets.Items), "Should have no secrets")
	})
}

func TestObjectSynced_WithLabels_LabelsAppliedToDeployment(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient,
		utils.ARadixDeploymentWithComponentModifier(func(builder utils.DeployComponentBuilder) utils.DeployComponentBuilder {
			return builder.WithEnvironmentVariable(defaults.RadixCommitHashEnvironmentVariable, "4faca8595c5283a9d0f17a623b9255a0d9866a2e")
		}).
			WithAppName("app").
			WithEnvironment("test").
			WithLabel("radix-branch", "master"))
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace("app", "test")

	t.Run("validate deploy labels", func(t *testing.T) {
		t.Parallel()
		deployments, _ := listDeployments(t, dynamicClient, envNamespace)
		assert.Equal(t, "master", deployments.Items[0].Annotations[kube.RadixBranchAnnotation])
		assert.Equal(t, "0", deployments.Items[0].Annotations[kube.RadixDeploymentObservedGeneration])
		assert.Equal(t, "4faca8595c5283a9d0f17a623b9255a0d9866a2e", deployments.Items[0].Labels["radix-commit"])
	})
}

func TestObjectSynced_NotLatest_DeploymentIsIgnored(t *testing.T) {
	// Setup
	dynamicClient := test.CreateClient()

	// Test
	now := time.Now().UTC()
	var firstUID, secondUID types.UID

	firstUID = "fda3d224-3115-11e9-b189-06c15a8f2fbb"
	secondUID = "5a8f2fbb-3115-11e9-b189-06c1fda3d224"

	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("app1").
		WithEnvironment("prod").
		WithImageTag("firstdeployment").
		WithCreated(now).
		WithUID(firstUID).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app").
				WithPort("http", 8080).
				WithPublicPort("http")))
	require.NoError(t, err)
	envNamespace := utils.GetEnvironmentNamespace("app1", "prod")
	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, firstUID, deployments.Items[0].OwnerReferences[0].UID, "First RD didn't take effect")

	services := &corev1.ServiceList{}
	require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
	assert.Equal(t, firstUID, services.Items[0].OwnerReferences[0].UID, "First RD didn't take effect")

	time.Sleep(1 * time.Millisecond)
	// This is one second newer deployment
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName("app1").
		WithEnvironment("prod").
		WithImageTag("seconddeployment").
		WithCreated(now.Add(time.Second*time.Duration(1))).
		WithUID(secondUID).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app").
				WithPort("http", 8080).
				WithPublicPort("http")))
	require.NoError(t, err)
	deployments, _ = listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, secondUID, deployments.Items[0].OwnerReferences[0].UID, "Second RD didn't take effect")

	services = &corev1.ServiceList{}
	require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
	assert.Equal(t, secondUID, services.Items[0].OwnerReferences[0].UID, "Second RD didn't take effect")

	// Re-apply the first  This should be ignored and cause an error as it is not the latest
	rdBuilder := utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("app1").
		WithEnvironment("prod").
		WithImageTag("firstdeployment").
		WithCreated(now).
		WithUID(firstUID).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app").
				WithPort("http", 8080).
				WithPublicPort("http"))

	err = applyDeploymentUpdateWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	deployments, _ = listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, secondUID, deployments.Items[0].OwnerReferences[0].UID, "Should still be second RD which is the effective in the namespace")

	services = &corev1.ServiceList{}
	require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
	assert.Equal(t, secondUID, services.Items[0].OwnerReferences[0].UID, "Should still be second RD which is the effective in the namespace")
}

func Test_UpdateAndAddDeployment_DeploymentAnnotationIsCorrectlyUpdated(t *testing.T) {
	dynamicClient := test.CreateClient()

	// Test first deployment
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("first_deployment").
		WithAppName("anyapp1").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("first").
				WithAlwaysPullImageOnDeploy(true),
			utils.NewDeployComponentBuilder().
				WithName("second").
				WithAlwaysPullImageOnDeploy(false)))
	require.NoError(t, err)
	envNamespace := utils.GetEnvironmentNamespace("anyapp1", "test")

	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	firstDeployment := getDeploymentByName("first", deployments.Items)
	assert.Equal(t, "first_deployment", firstDeployment.Spec.Template.Annotations[kube.RadixDeploymentNameAnnotation])
	secondDeployment := getDeploymentByName("second", deployments.Items)
	assert.Empty(t, secondDeployment.Spec.Template.Annotations[kube.RadixDeploymentNameAnnotation])

	// Test second deployment
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("second_deployment").
		WithAppName("anyapp1").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("first").
				WithAlwaysPullImageOnDeploy(true),
			utils.NewDeployComponentBuilder().
				WithName("second").
				WithAlwaysPullImageOnDeploy(false)))
	require.NoError(t, err)
	deployments, _ = listDeployments(t, dynamicClient, envNamespace)
	firstDeployment = getDeploymentByName("first", deployments.Items)
	assert.Equal(t, "second_deployment", firstDeployment.Spec.Template.Annotations[kube.RadixDeploymentNameAnnotation])
	secondDeployment = getDeploymentByName("second", deployments.Items)
	assert.Empty(t, secondDeployment.Spec.Template.Annotations[kube.RadixDeploymentNameAnnotation])
}

func TestObjectUpdated_ZeroReplicasExistsAndNotSpecifiedReplicas_SetsDefaultReplicaCount(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app").
				WithReplicas(new(0))))
	require.NoError(t, err)

	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, int32(0), *deployments.Items[0].Spec.Replicas)

	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app")))
	require.NoError(t, err)
	deployments, _ = listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, int32(1), *deployments.Items[0].Spec.Replicas)
}

func TestObjectSynced_DeploymentReplicasSetAccordingToSpec(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1"),
			utils.NewDeployComponentBuilder().WithName("comp2").WithReplicas(new(2)),
			utils.NewDeployComponentBuilder().WithName("comp3").WithReplicas(new(4)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(5).WithMaxReplicas(10).Build()),
			utils.NewDeployComponentBuilder().WithName("comp4").WithReplicas(new(6)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(5).WithMaxReplicas(10).Build()),
			utils.NewDeployComponentBuilder().WithName("comp5").WithReplicas(new(11)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(5).WithMaxReplicas(10).Build()),
			utils.NewDeployComponentBuilder().WithName("comp6").WithReplicas(new(1)).WithReplicasOverride(new(0)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(5).WithMaxReplicas(10).Build()),
			utils.NewDeployComponentBuilder().WithName("comp7").WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(5).WithMaxReplicas(10).Build()),
		))
	require.NoError(t, err)
	comp1, _ := getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(1), *comp1.Spec.Replicas)
	comp2, _ := getDeployment(t, dynamicClient, envNamespace, "comp2")
	assert.Equal(t, int32(2), *comp2.Spec.Replicas)
	comp3, _ := getDeployment(t, dynamicClient, envNamespace, "comp3")
	assert.Equal(t, int32(5), *comp3.Spec.Replicas)
	comp4, _ := getDeployment(t, dynamicClient, envNamespace, "comp4")
	assert.Equal(t, int32(6), *comp4.Spec.Replicas)
	comp5, _ := getDeployment(t, dynamicClient, envNamespace, "comp5")
	assert.Equal(t, int32(10), *comp5.Spec.Replicas)
	comp6, _ := getDeployment(t, dynamicClient, envNamespace, "comp6")
	assert.Equal(t, int32(0), *comp6.Spec.Replicas)
	comp7, _ := getDeployment(t, dynamicClient, envNamespace, "comp7")
	assert.Equal(t, int32(5), *comp7.Spec.Replicas)
}

func TestObjectSynced_DeploymentReplicasFromCurrentDeploymentWhenHPAEnabled(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Initial sync creating deployments should use replicas from spec
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(1).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ := getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(1), *comp1.Spec.Replicas)

	// Simulate HPA scaling up comp1 to 3 replicas
	comp1.Spec.Replicas = new(int32(3))
	err = dynamicClient.Update(context.Background(), comp1)
	require.NoError(t, err)
	// Resync existing RD should use replicas from current deployment for HPA enabled component
	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(1).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(3), *comp1.Spec.Replicas)

	// Resync new RD should use replicas from current deployment for HPA enabled component
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment2").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(1).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(3), *comp1.Spec.Replicas)

	// Resync new RD with HPA removed should use replicas from RD spec
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment3").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(1), *comp1.Spec.Replicas)
}

func TestObjectSynced_StopAndStartDeploymentWhenHPAEnabled(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Initial sync creating deployments should use replicas from spec
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(2).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ := getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(2), *comp1.Spec.Replicas)

	// Resync existing RD with replicas 0 (stop) should set deployment replicas to 0
	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("comp1").
				WithReplicas(new(1)).
				WithReplicasOverride(new(0)).
				WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(1).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(0), *comp1.Spec.Replicas)

	// Resync existing RD with replicas set back to original value (start) should use replicas from spec
	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(2).WithMaxReplicas(4).Build()),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(2), *comp1.Spec.Replicas)
}

func TestObjectSynced_ManuallyOverridingReplicasIsApplied(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Initial sync creating deployments should use replicas from spec
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)),
		))
	require.NoError(t, err)

	comp1, _ := getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(1), *comp1.Spec.Replicas)

	// Resync existing RD with replicas override to 5 should set deployment replicas to 5
	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)).WithReplicasOverride(new(5)),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(5), *comp1.Spec.Replicas)

	// Resync existing RD with replicas set back to original value (start) should use replicas from spec
	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("deployment1").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithReplicas(new(1)),
		))
	require.NoError(t, err)

	comp1, _ = getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, int32(1), *comp1.Spec.Replicas)
}

func TestObjectSynced_DeploymentRevisionHistoryLimit(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1"),
			utils.NewDeployComponentBuilder().WithName("comp2").WithSecretRefs(radixv1.RadixSecretRefs{AzureKeyVaults: []radixv1.RadixAzureKeyVault{{}}}),
		))
	require.NoError(t, err)
	comp1, _ := getDeployment(t, dynamicClient, envNamespace, "comp1")
	assert.Equal(t, new(int32(10)), comp1.Spec.RevisionHistoryLimit, "Invalid default RevisionHistoryLimit")
	comp2, _ := getDeployment(t, dynamicClient, envNamespace, "comp2")
	assert.Equal(t, new(int32(0)), comp2.Spec.RevisionHistoryLimit, "Invalid RevisionHistoryLimit")
}

func TestObjectSynced_DeploymentsUsedByScheduledJobsMaintainHistoryLimit(t *testing.T) {
	type scenario struct {
		deploymentNames             []string
		deploymentsReferencedInJobs map[string][]string
		expectedDeploymentNames     []string
	}
	scenarios := map[string]scenario{
		"no jobs, no history cleanup": {
			deploymentNames: []string{"d1", "d2"}, expectedDeploymentNames: []string{"d1", "d2"},
		},
		"no jobs, rd, deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3"}, expectedDeploymentNames: []string{"d2", "d3"},
		},
		"one oldest rd, referenced by a job, not deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3"}, deploymentsReferencedInJobs: map[string][]string{"d1": {"j1"}}, expectedDeploymentNames: []string{"d1", "d2", "d3"},
		},
		"one intermediate rd, referenced by a job, not deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3"}, deploymentsReferencedInJobs: map[string][]string{"d2": {"j1"}}, expectedDeploymentNames: []string{"d2", "d3"},
		},
		"multiple rds, referenced by multiple jobs, not deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3", "d4"}, deploymentsReferencedInJobs: map[string][]string{"d1": {"j1", "j2"}, "d2": {"j3", "j4"}}, expectedDeploymentNames: []string{"d1", "d2", "d3", "d4"},
		},
		"multiple rds, referenced by multiple jobs, not referenced deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3", "d4"}, deploymentsReferencedInJobs: map[string][]string{"d1": {"j1", "j2"}, "d3": {"j3", "j4"}}, expectedDeploymentNames: []string{"d1", "d3", "d4"},
		},
		"many rds, referenced by multiple jobs, not referenced deleted by history cleanup": {
			deploymentNames: []string{"d1", "d2", "d3", "d4", "d5"}, deploymentsReferencedInJobs: map[string][]string{"d1": {"j1", "j2"}, "d3": {"j3", "j4"}}, expectedDeploymentNames: []string{"d1", "d3", "d4", "d5"},
		},
	}

	for name, ts := range scenarios {
		t.Run(name, func(tt *testing.T) {
			dynamicClient := test.CreateClient()

			envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

			radixApplication := utils.ARadixApplication()
			now := time.Now()
			timeShift := 1
			for _, deploymentName := range ts.deploymentNames {
				_, err := applyDeploymentWithModifiedSync(dynamicClient, utils.NewDeploymentBuilder().
					WithRadixApplication(radixApplication).
					WithDeploymentName(deploymentName).
					WithAppName("anyapp").
					WithCreated(now.Add(time.Duration(timeShift)*time.Minute)).
					WithEnvironment("test").
					WithJobComponents(
						utils.NewDeployJobComponentBuilder().WithName("job1"),
					), func(syncer DeploymentSyncer) {
					if s, ok := syncer.(*Deployment); ok {
						s.cfg.Operator.DeploymentHistoryLimit = 2
					}
				})
				require.NoError(t, err)
				err = addRadixBatches(dynamicClient, envNamespace, deploymentName, ts.deploymentsReferencedInJobs[deploymentName])
				assert.NoError(tt, err)
				timeShift++
			}

			rdList := &radixv1.RadixDeploymentList{}
			assert.NoError(tt, dynamicClient.List(context.Background(), rdList, client.InNamespace(envNamespace)))
			rbList := &radixv1.RadixBatchList{}
			assert.NoError(tt, dynamicClient.List(context.Background(), rbList, client.InNamespace(envNamespace)))
			assert.NotNil(tt, rbList)
			foundRdNames := slice.Map(rdList.Items, func(rd radixv1.RadixDeployment) string { return rd.GetName() })
			assert.ElementsMatch(tt, ts.expectedDeploymentNames, foundRdNames)
		})
	}
}

func addRadixBatches(dynamicClient client.Client, envNamespace string, deploymentName string, jobNames []string) error {
	var errs []error
	for _, jobName := range jobNames {
		err := dynamicClient.Create(context.Background(), &radixv1.RadixBatch{
			Name:      deploymentName + jobName,
			Namespace: envNamespace,
			Spec: radixv1.RadixBatchSpec{
				RadixDeploymentJobRef: radixv1.RadixDeploymentJobComponentSelector{
					LocalObjectReference: radixv1.LocalObjectReference{Name: deploymentName},
					Job:                  jobName,
				},
				Jobs: []radixv1.RadixBatchJob{{Name: random.RandString(5)}},
			},
		})
		if err != nil {
			errs = append(errs, err)
		}
	}
	return errors.Join(errs...)
}

func TestObjectUpdated_MultipleReplicasExistsAndNotSpecifiedReplicas_SetsDefaultReplicaCount(t *testing.T) {
	dynamicClient := test.CreateClient()

	envNamespace := utils.GetEnvironmentNamespace("anyapp", "test")

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app").
				WithReplicas(new(3))))
	require.NoError(t, err)

	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, int32(3), *deployments.Items[0].Spec.Replicas)

	err = applyDeploymentUpdateWithSync(dynamicClient, utils.ARadixDeployment().
		WithDeploymentName("a_deployment_name").
		WithAppName("anyapp").
		WithEnvironment("test").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("app")))
	require.NoError(t, err)
	deployments, _ = listDeployments(t, dynamicClient, envNamespace)
	assert.Equal(t, int32(1), *deployments.Items[0].Spec.Replicas)
}

func TestObjectSynced_MultiComponentToOneComponent_HandlesChange(t *testing.T) {
	dynamicClient := test.CreateClient()

	anyAppName := "anyappname"
	anyEnvironmentName := "test"
	componentOneName := "componentOneName"
	componentTwoName := "componentTwoName"
	componentThreeName := "componentThreeName"

	// Test
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(componentOneName).
				WithPort("http", 8080).
				WithPublicPort("http").
				WithDNSAppAlias(true).
				WithReplicas(new(4)),
			utils.NewDeployComponentBuilder().
				WithName(componentTwoName).
				WithPort("http", 6379).
				WithPublicPort("").
				WithReplicas(new(0)),
			utils.NewDeployComponentBuilder().
				WithName(componentThreeName).
				WithPort("http", 3000).
				WithPublicPort("http")))

	require.NoError(t, err)
	envNamespace := utils.GetEnvironmentNamespace(anyAppName, anyEnvironmentName)

	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	expectedDeployments := getDeploymentsForRadixComponents(deployments.Items)
	assert.Equal(t, 3, len(expectedDeployments), "Number of deployments wasn't as expected")
	assert.Equal(t, componentOneName, deployments.Items[0].Name, "app deployment not there")

	// Remove components
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironmentName).
		WithJobComponents().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(componentTwoName).
				WithPort("http", 6379).
				WithPublicPort("").
				WithReplicas(new(0)).
				WithSecrets([]string{"a_secret"})))

	require.NoError(t, err)
	t.Run("validate deploy", func(t *testing.T) {
		t.Parallel()
		deployments, _ := listDeployments(t, dynamicClient, envNamespace)
		expectedDeployments := getDeploymentsForRadixComponents(deployments.Items)
		assert.Equal(t, 1, len(expectedDeployments), "Number of deployments wasn't as expected")
		assert.Equal(t, componentTwoName, deployments.Items[0].Name, "app deployment not there")
	})

	t.Run("validate service", func(t *testing.T) {
		t.Parallel()
		services := &corev1.ServiceList{}
		require.NoError(t, dynamicClient.List(context.Background(), services, client.InNamespace(envNamespace)))
		expectedServices := getServicesForRadixComponents(&services.Items)
		assert.Equal(t, 1, len(expectedServices), "Number of services wasn't as expected")
	})

	t.Run("validate secrets", func(t *testing.T) {
		t.Parallel()
		secrets := &corev1.SecretList{}
		require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))
		assert.Equal(t, 1, len(secrets.Items), "Number of secrets was not according to spec")
		assert.Equal(t, utils.GetComponentSecretName(componentTwoName), secrets.Items[0].GetName(), "Component secret is not as expected")
	})

	t.Run("validate service accounts", func(t *testing.T) {
		t.Parallel()
		serviceAccounts := &corev1.ServiceAccountList{}
		require.NoError(t, dynamicClient.List(context.Background(), serviceAccounts, client.InNamespace(envNamespace)))
		assert.Equal(t, 0, len(serviceAccounts.Items), "Number of service accounts was not expected")
	})

	t.Run("validate roles", func(t *testing.T) {
		t.Parallel()
		roles := &rbacv1.RoleList{}
		require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(envNamespace)))
		assert.ElementsMatch(t, []string{"radix-app-adm-componentTwoName", "radix-app-reader-componentTwoName"}, getRoleNames(roles))
	})

	t.Run("validate rolebindings", func(t *testing.T) {
		t.Parallel()
		rolebindings := &rbacv1.RoleBindingList{}
		require.NoError(t, dynamicClient.List(context.Background(), rolebindings, client.InNamespace(envNamespace)))
		assert.ElementsMatch(t, []string{"radix-app-adm-componentTwoName", "radix-app-reader-componentTwoName"}, getRoleBindingNames(rolebindings))
	})
}

func TestNewDeploymentStatus(t *testing.T) {
	anyApp := "any-app"
	anyEnv := "dev"
	anyComponentName := "frontend"

	dynamicClient := test.CreateClient()

	radixDeployBuilder := utils.ARadixDeployment().
		WithAppName(anyApp).
		WithEnvironment(anyEnv).
		WithEmptyStatus().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(anyComponentName).
				WithPort("http", 8080).
				WithPublicPort("http"))

	rd, err := ApplyDeploymentWithSync(dynamicClient, radixDeployBuilder)
	require.NoError(t, err)
	assert.Equal(t, radixv1.DeploymentActive, rd.Status.Condition)
	assert.True(t, !rd.Status.ActiveFrom.IsZero())
	assert.True(t, rd.Status.ActiveTo.IsZero())

	time.Sleep(2 * time.Millisecond)

	radixDeployBuilder = utils.ARadixDeployment().
		WithAppName(anyApp).
		WithEnvironment(anyEnv).
		WithEmptyStatus().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(anyComponentName).
				WithPort("http", 8080).
				WithPublicPort("http"))

	rd2, err := ApplyDeploymentWithSync(dynamicClient, radixDeployBuilder)
	require.NoError(t, err)
	rd, _ = getUpdatedRD(dynamicClient, rd)

	assert.Equal(t, radixv1.DeploymentInactive, rd.Status.Condition)
	assert.Equal(t, rd.Status.ActiveTo, rd2.Status.ActiveFrom)

	assert.Equal(t, radixv1.DeploymentActive, rd2.Status.Condition)
	assert.True(t, !rd2.Status.ActiveFrom.IsZero())
}

func Test_AddMultipleNewDeployments_CorrectStatuses(t *testing.T) {
	anyApp := "any-app"
	anyEnv := "dev"
	anyComponentName := "frontend"
	dynamicClient := test.CreateClient()

	rd1 := addRadixDeployment(anyApp, anyEnv, anyComponentName, dynamicClient)

	time.Sleep(2 * time.Millisecond)
	rd2 := addRadixDeployment(anyApp, anyEnv, anyComponentName, dynamicClient)
	rd1, _ = getUpdatedRD(dynamicClient, rd1)

	assert.Equal(t, radixv1.DeploymentInactive, rd1.Status.Condition)
	assert.Equal(t, rd1.Status.ActiveTo, rd2.Status.ActiveFrom)
	assert.Equal(t, radixv1.DeploymentActive, rd2.Status.Condition)
	assert.True(t, !rd2.Status.ActiveFrom.IsZero())

	time.Sleep(3 * time.Millisecond)
	rd3 := addRadixDeployment(anyApp, anyEnv, anyComponentName, dynamicClient)
	rd1, _ = getUpdatedRD(dynamicClient, rd1)
	rd2, _ = getUpdatedRD(dynamicClient, rd2)

	assert.Equal(t, radixv1.DeploymentInactive, rd1.Status.Condition)
	assert.Equal(t, radixv1.DeploymentInactive, rd2.Status.Condition)
	assert.Equal(t, rd1.Status.ActiveTo, rd2.Status.ActiveFrom)
	assert.Equal(t, rd2.Status.ActiveTo, rd3.Status.ActiveFrom)
	assert.Equal(t, radixv1.DeploymentActive, rd3.Status.Condition)
	assert.True(t, !rd3.Status.ActiveFrom.IsZero())

	time.Sleep(4 * time.Millisecond)
	rd4 := addRadixDeployment(anyApp, anyEnv, anyComponentName, dynamicClient)
	rd1, _ = getUpdatedRD(dynamicClient, rd1)
	rd2, _ = getUpdatedRD(dynamicClient, rd2)
	rd3, _ = getUpdatedRD(dynamicClient, rd3)

	assert.Equal(t, radixv1.DeploymentInactive, rd1.Status.Condition)
	assert.Equal(t, radixv1.DeploymentInactive, rd2.Status.Condition)
	assert.Equal(t, radixv1.DeploymentInactive, rd3.Status.Condition)
	assert.Equal(t, rd1.Status.ActiveTo, rd2.Status.ActiveFrom)
	assert.Equal(t, rd2.Status.ActiveTo, rd3.Status.ActiveFrom)
	assert.Equal(t, rd3.Status.ActiveTo, rd4.Status.ActiveFrom)
	assert.Equal(t, radixv1.DeploymentActive, rd4.Status.Condition)
	assert.True(t, !rd4.Status.ActiveFrom.IsZero())
}

func getUpdatedRD(dynamicClient client.Client, rd *radixv1.RadixDeployment) (*radixv1.RadixDeployment, error) {
	updated := &radixv1.RadixDeployment{}
	err := dynamicClient.Get(context.Background(), client.ObjectKeyFromObject(rd), updated)
	return updated, err
}

func addRadixDeployment(anyApp string, anyEnv string, anyComponentName string, dynamicClient client.Client) *radixv1.RadixDeployment {
	radixDeployBuilder := utils.ARadixDeployment().
		WithAppName(anyApp).
		WithEnvironment(anyEnv).
		WithEmptyStatus().
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(anyComponentName).
				WithPort("http", 8080).
				WithPublicPort("http"))
	rd, _ := ApplyDeploymentWithSync(dynamicClient, radixDeployBuilder)
	return rd
}

func TestObjectUpdated_RemoveOneSecret_SecretIsRemoved(t *testing.T) {
	anyAppName := "any-app"
	anyEnvironment := "dev"
	anyComponentName := "frontend"
	envNamespace := utils.GetEnvironmentNamespace(anyAppName, anyEnvironment)

	dynamicClient := test.CreateClient()

	// Setup
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironment).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(anyComponentName).
				WithPort("http", 8080).
				WithPublicPort("http").
				WithSecrets([]string{"a_secret", "another_secret", "a_third_secret"})))
	require.NoError(t, err)
	secrets := &corev1.SecretList{}
	require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))
	assert.Len(t, secrets.Items, 1)
	anyComponentSecret := getSecretByName(utils.GetComponentSecretName(anyComponentName), secrets)
	assert.NotNil(t, anyComponentSecret, "Component secret is not found")

	// Secret is initially empty but get filled with data from the API
	assert.Len(t, anyComponentSecret.Data, 0, "Component secret data is not as expected")

	// Will emulate that data is set from the API
	anySecretValue := "anySecretValue"
	secretData := make(map[string][]byte)
	secretData["a_secret"] = []byte(anySecretValue)
	secretData["another_secret"] = []byte(anySecretValue)
	secretData["a_third_secret"] = []byte(anySecretValue)

	anyComponentSecret.Data = secretData
	require.NoError(t, dynamicClient.Update(context.Background(), anyComponentSecret))
	// Removing one secret from config and therefore from the deployment
	// should cause it to disappear
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(anyAppName).
		WithEnvironment(anyEnvironment).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(anyComponentName).
				WithPort("http", 8080).
				WithPublicPort("http").
				WithSecrets([]string{"a_secret", "a_third_secret"})))
	require.NoError(t, err)
	secrets = &corev1.SecretList{}
	require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(envNamespace)))
	assert.Len(t, secrets.Items, 1)
	anyComponentSecret = getSecretByName(utils.GetComponentSecretName(anyComponentName), secrets)
	assert.ElementsMatch(t, []string{"a_secret", "a_third_secret"}, slices.Collect(maps.Keys(anyComponentSecret.Data)), "Component secret data is not as expected")
}

func TestMonitoringConfig(t *testing.T) {
	dynamicClient := test.CreateClient()

	myAppName := "anyappname"
	myEnvName := "test"

	compNames := []string{
		"withMonitoringConfigAndEnabled",
		"withMonitoringEnabled",
		"withMonitoringConfigAndDisabled",
		"withMonitoringDisabled",
	}
	monitoringConfig := radixv1.MonitoringConfig{PortName: "monitoring", Path: "some/special/path"}
	ports := []radixv1.ComponentPort{
		{Name: "public", Port: 8080},
		{Name: monitoringConfig.PortName, Port: 9001},
		{Name: "super_secure_public_port", Port: 8443},
	}

	serviceMonitorTestFunc := func(t *testing.T, compName string, port radixv1.MonitoringConfig, serviceMonitor *monitoringv1.ServiceMonitor) {
		assert.Equal(t, port.PortName, serviceMonitor.Spec.Endpoints[0].Port)
		assert.Equal(t, port.Path, serviceMonitor.Spec.Endpoints[0].Path)
		assert.Equal(t, fmt.Sprintf("%s-%s-%s", myAppName, myEnvName, compName), serviceMonitor.Spec.JobLabel)
		assert.Len(t, serviceMonitor.Spec.NamespaceSelector.MatchNames, 1)
		assert.Equal(t, fmt.Sprintf("%s-%s", myAppName, myEnvName), serviceMonitor.Spec.NamespaceSelector.MatchNames[0])
		assert.Len(t, serviceMonitor.Spec.Selector.MatchLabels, 1)
		assert.Equal(t, compName, serviceMonitor.Spec.Selector.MatchLabels[kube.RadixComponentLabel])
	}

	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName(myAppName).
		WithEnvironment(myEnvName).
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName(compNames[0]).
				WithPorts(ports).
				WithMonitoring(true).
				WithMonitoringConfig(monitoringConfig),
			utils.NewDeployComponentBuilder().
				WithName(compNames[1]).
				WithPorts(ports).
				WithMonitoring(true),
			utils.NewDeployComponentBuilder().
				WithName(compNames[2]).
				WithPorts(ports).
				WithMonitoringConfig(monitoringConfig),
			utils.NewDeployComponentBuilder().
				WithName(compNames[3]).
				WithPorts(ports)))
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace(myAppName, myEnvName)
	t.Run("validate service monitors", func(t *testing.T) {
		serviceMonitors := &monitoringv1.ServiceMonitorList{}
		err := dynamicClient.List(t.Context(), serviceMonitors, client.InNamespace(envNamespace))
		require.NoError(t, err)
		assert.Equal(t, 2, len(serviceMonitors.Items), "Number of service monitors was not as expected")
		assert.True(t, serviceMonitorByNameExists(compNames[0], serviceMonitors), "compName[0] service monitor should exist")
		assert.True(t, serviceMonitorByNameExists(compNames[1], serviceMonitors), "compNames[1] service monitor should exist")
		assert.False(t, serviceMonitorByNameExists(compNames[2], serviceMonitors), "compNames[2] service monitor should NOT exist")
		assert.False(t, serviceMonitorByNameExists(compNames[3], serviceMonitors), "compNames[3] service monitor should NOT exist")

		// serviceMonitor, monitoringConfig, should use monitoringConfig
		serviceMonitor := getServiceMonitorByName(compNames[0], serviceMonitors)
		serviceMonitorTestFunc(t, compNames[0], monitoringConfig, serviceMonitor)

		// serviceMonitor, no monitoringConfig, should use first port
		serviceMonitor = getServiceMonitorByName(compNames[1], serviceMonitors)
		serviceMonitorTestFunc(t, compNames[1], radixv1.MonitoringConfig{PortName: ports[0].Name}, serviceMonitor)

		// no serviceMonitor, monitoringConfig, should not exist
		serviceMonitor = getServiceMonitorByName(compNames[2], serviceMonitors)
		assert.Nil(t, serviceMonitor)

		// no serviceMonitor, no monitoringConfig, should not exist
		serviceMonitor = getServiceMonitorByName(compNames[3], serviceMonitors)
		assert.Nil(t, serviceMonitor)
	})
}

func TestObjectUpdated_UpdatePort_DeploymentPodPortSpecIsCorrect(t *testing.T) {
	dynamicClient := test.CreateClient()

	var portTestFunc = func(portName string, portNumber int32, ports []corev1.ContainerPort) {
		port := getPortByName(portName, ports)
		assert.NotNil(t, port)
		assert.Equal(t, portNumber, port.ContainerPort)
	}

	// Initial build
	_, err := ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName("app").
		WithEnvironment("env").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("comp").
				WithPort("port1", 8001).
				WithPort("port2", 8002)).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().
				WithName("job").
				WithSchedulerPort(new(int32(8080)))))
	require.NoError(t, err)

	deployments, _ := listDeployments(t, dynamicClient, "app-env")
	comp := getDeploymentByName("comp", deployments.Items)
	assert.Len(t, comp.Spec.Template.Spec.Containers[0].Ports, 2)
	portTestFunc("port1", 8001, comp.Spec.Template.Spec.Containers[0].Ports)
	portTestFunc("port2", 8002, comp.Spec.Template.Spec.Containers[0].Ports)
	job := getDeploymentByName("job", deployments.Items)
	assert.Len(t, job.Spec.Template.Spec.Containers[0].Ports, 1)
	portTestFunc("scheduler-port", 8080, job.Spec.Template.Spec.Containers[0].Ports)

	// Update ports
	_, err = ApplyDeploymentWithSync(dynamicClient, utils.ARadixDeployment().
		WithAppName("app").
		WithEnvironment("env").
		WithComponents(
			utils.NewDeployComponentBuilder().
				WithName("comp").
				WithPort("port2", 9002)).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().
				WithName("job").
				WithSchedulerPort(new(int32(9090)))))
	require.NoError(t, err)

	deployments, _ = listDeployments(t, dynamicClient, "app-env")
	comp = getDeploymentByName("comp", deployments.Items)
	assert.Len(t, comp.Spec.Template.Spec.Containers[0].Ports, 1)
	portTestFunc("port2", 9002, comp.Spec.Template.Spec.Containers[0].Ports)
	job = getDeploymentByName("job", deployments.Items)
	assert.Len(t, job.Spec.Template.Spec.Containers[0].Ports, 1)
	portTestFunc("scheduler-port", 9090, job.Spec.Template.Spec.Containers[0].Ports)
}

func Test_AuxiliaryResourceManagers_Called(t *testing.T) {
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
	rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithComponent(utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080)).BuildRD()
	rd.ResourceVersion = ""
	require.NoError(t, dynamicClient.Create(context.Background(), rr))
	_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
	require.NoError(t, err)
	require.NoError(t, dynamicClient.Create(context.Background(), rd))
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	auxResource := NewMockAuxiliaryResourceManager(ctrl)
	auxResource.EXPECT().GarbageCollect(gomock.Any()).Times(1).Return(nil)
	auxResource.EXPECT().Sync(gomock.Any()).Times(1).Return(nil)

	syncer := NewDeploymentSyncer(dynamicClient, rr, rd, []AuxiliaryResourceManager{auxResource}, config.Config{})
	err = syncer.OnSync(context.Background())
	assert.NoError(t, err)
}

func Test_AuxiliaryResourceManagers_Sync_ReturnErr(t *testing.T) {
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
	rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithComponent(utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080)).BuildRD()
	rd.ResourceVersion = ""
	require.NoError(t, dynamicClient.Create(context.Background(), rr))
	_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
	require.NoError(t, err)
	require.NoError(t, dynamicClient.Create(context.Background(), rd))
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	auxErr := errors.New("an error")
	auxResource := NewMockAuxiliaryResourceManager(ctrl)
	auxResource.EXPECT().GarbageCollect(gomock.Any()).Times(1).Return(nil)
	auxResource.EXPECT().Sync(gomock.Any()).Times(1).Return(auxErr)

	syncer := NewDeploymentSyncer(dynamicClient, rr, rd, []AuxiliaryResourceManager{auxResource}, config.Config{})
	err = syncer.OnSync(context.Background())
	assert.Contains(t, err.Error(), auxErr.Error())
}

func Test_AuxiliaryResourceManagers_GarbageCollect_ReturnErr(t *testing.T) {
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
	rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithComponent(utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http")).BuildRD()
	rd.ResourceVersion = ""
	require.NoError(t, dynamicClient.Create(context.Background(), rr))
	_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
	require.NoError(t, err)
	require.NoError(t, dynamicClient.Create(context.Background(), rd))
	ctrl := gomock.NewController(t)
	defer ctrl.Finish()
	auxErr := errors.New("an error")
	auxResource := NewMockAuxiliaryResourceManager(ctrl)
	auxResource.EXPECT().GarbageCollect(gomock.Any()).Times(1).Return(auxErr)
	auxResource.EXPECT().Sync(gomock.Any()).Times(0)

	syncer := NewDeploymentSyncer(dynamicClient, rr, rd, []AuxiliaryResourceManager{auxResource}, config.Config{})
	err = syncer.OnSync(context.Background())
	assert.Contains(t, err.Error(), auxErr.Error())
}

func Test_ComponentSynced_VolumeAndMounts(t *testing.T) {
	appName, environment, compName := "app", "dev", "comp"
	dynamicClient := test.CreateClient()

	_, err := ApplyDeploymentWithSync(dynamicClient,
		utils.NewDeploymentBuilder().
			WithRadixApplication(
				utils.NewRadixApplicationBuilder().
					WithAppName(appName).
					WithRadixRegistration(utils.NewRegistrationBuilder().WithName(appName)),
			).
			WithAppName(appName).
			WithEnvironment(environment).
			WithComponent(
				utils.NewDeployComponentBuilder().
					WithName(compName).
					WithVolumeMounts(
						radixv1.RadixVolumeMount{Name: "blobcsi", Path: "blobcsipath", BlobFuse2: &radixv1.RadixBlobFuse2VolumeMount{Container: "blobcsistorage"}},
					),
			),
	)
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace(appName, environment)
	deployment, _ := getDeployment(t, dynamicClient, envNamespace, compName)
	require.NotNil(t, deployment)
	assert.Len(t, deployment.Spec.Template.Spec.Volumes, 1, "incorrect number of volumes")
	assert.Len(t, deployment.Spec.Template.Spec.Containers[0].VolumeMounts, 1, "incorrect number of volumemounts")
}

func Test_ComponentSynced_SecretRefs(t *testing.T) {
	appName, environment, compName := "app", "dev", "comp"
	dynamicClient := test.CreateClient()

	_, err := ApplyDeploymentWithSync(dynamicClient,
		utils.NewDeploymentBuilder().
			WithRadixApplication(
				utils.NewRadixApplicationBuilder().
					WithAppName(appName).
					WithRadixRegistration(utils.NewRegistrationBuilder().WithName(appName)),
			).
			WithAppName(appName).
			WithEnvironment(environment).
			WithComponent(
				utils.NewDeployComponentBuilder().
					WithName(compName).
					WithSecretRefs(
						radixv1.RadixSecretRefs{AzureKeyVaults: []radixv1.RadixAzureKeyVault{
							{Name: "kv1", Path: new("/mnt/kv1"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret", EnvVar: "SECRET1"}}},
							{Name: "kv2", Path: new("/mnt/kv2"), Items: []radixv1.RadixAzureKeyVaultItem{{Name: "secret", EnvVar: "SECRET2"}}},
						}},
					),
			),
	)
	require.NoError(t, err)

	envNamespace := utils.GetEnvironmentNamespace(appName, environment)
	deployments, _ := listDeployments(t, dynamicClient, envNamespace)
	require.NotNil(t, deployments)
	require.Len(t, deployments.Items, 1)
	require.Equal(t, compName, deployments.Items[0].Name)
	assert.Len(t, deployments.Items[0].Spec.Template.Spec.Volumes, 2, "incorrect number of volumes")
	assert.Len(t, deployments.Items[0].Spec.Template.Spec.Containers[0].VolumeMounts, 2, "incorrect number of volumemounts")
	assert.True(t, envVariableByNameExistOnDeployment("SECRET1", compName, deployments.Items), "SECRET1 does not exist")
	assert.True(t, envVariableByNameExistOnDeployment("SECRET2", compName, deployments.Items), "SECRET2 does not exist")
}

func Test_ExternalDNS_ContainsAllResources(t *testing.T) {
	appName, envName := "anyapp", "anyenv"
	fqdnManual1, fqdnManual2 := "foo1.example.com", "foo2.example.com"
	fqdnAutomation1, fqdnAutomation2 := "bar1.example.com", "bar2.example.com"
	adminGroups, adminUsers := []string{"adm1", "adm2"}, []string{"admUsr1", "admUsr2"}
	readerGroups, readerUsers := []string{"rdr1", "rdr2"}, []string{"rdrUsr1", "rdrUsr2"}
	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()

	rrBuilder := utils.NewRegistrationBuilder().WithName(appName).WithAdGroups(adminGroups).WithAdUsers(adminUsers).WithReaderAdGroups(readerGroups).WithReaderAdUsers(readerUsers)
	raBuilder := utils.NewRadixApplicationBuilder().WithAppName(appName).WithRadixRegistration(rrBuilder)
	rdBuilder := utils.NewDeploymentBuilder().
		WithRadixApplication(raBuilder).
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS(
			radixv1.RadixDeployExternalDNS{FQDN: fqdnManual1, UseCertificateAutomation: false},
			radixv1.RadixDeployExternalDNS{FQDN: fqdnManual2, UseCertificateAutomation: false},
			radixv1.RadixDeployExternalDNS{FQDN: fqdnAutomation1, UseCertificateAutomation: true},
			radixv1.RadixDeployExternalDNS{FQDN: fqdnAutomation2, UseCertificateAutomation: true},
		)).
		WithJobComponents()

	_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	// Non-automation secrets
	secrets := &corev1.SecretList{}
	require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(ns)))
	require.ElementsMatch(t, []string{fqdnManual1, fqdnManual2}, getSecretNames(secrets))
	assertSecret := func(fqdn string) {
		secret := getSecretByName(fqdn, secrets)
		assert.Equal(t, map[string]string{kube.RadixAppLabel: appName, kube.RadixExternalAliasFQDNLabel: fqdn}, secret.Labels)
		assert.Equal(t, corev1.SecretTypeTLS, secret.Type)
		assert.Equal(t, map[string][]byte{corev1.TLSCertKey: nil, corev1.TLSPrivateKeyKey: nil}, secret.Data)
	}
	assertSecret(fqdnManual1)
	assertSecret(fqdnManual2)

	// Certificate
	certs := &cmv1.CertificateList{}
	require.NoError(t, dynamicClient.List(context.Background(), certs, client.InNamespace(ns)))
	require.ElementsMatch(t, []string{fqdnAutomation1, fqdnAutomation2}, slice.Map(certs.Items, func(c cmv1.Certificate) string { return c.Name }))
	assertCert := func(fqdn string) {
		cert, _ := slice.FindFirst(certs.Items, func(c cmv1.Certificate) bool { return c.Name == fqdn })
		assert.Equal(t, map[string]string{kube.RadixAppLabel: appName, kube.RadixExternalAliasFQDNLabel: fqdn}, cert.Labels)
		assert.Empty(t, cert.OwnerReferences)
		expectedCertSpec := cmv1.CertificateSpec{
			DNSNames:    []string{fqdn},
			Duration:    &metav1.Duration{Duration: testConfig.Common.CertificateAutomation.Issuers["digicert"].Duration},
			RenewBefore: &metav1.Duration{Duration: testConfig.Common.CertificateAutomation.Issuers["digicert"].RenewBefore},
			IssuerRef: v1.IssuerReference{
				Name:  testConfig.Common.CertificateAutomation.Issuers["digicert"].ClusterIssuerName,
				Kind:  "ClusterIssuer",
				Group: "cert-manager.io",
			},
			SecretName: fqdn,
			SecretTemplate: &cmv1.CertificateSecretTemplate{
				Labels: map[string]string{kube.RadixAppLabel: appName, kube.RadixExternalAliasFQDNLabel: fqdn},
			},
			PrivateKey: &cmv1.CertificatePrivateKey{RotationPolicy: cmv1.RotationPolicyAlways},
		}
		assert.Equal(t, expectedCertSpec, cert.Spec)
	}
	assertCert(fqdnAutomation1)
	assertCert(fqdnAutomation2)

	// Roles
	roles := &rbacv1.RoleList{}
	require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(ns)))
	require.Subset(t, getRoleNames(roles), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	expectedAdmRules := []rbacv1.PolicyRule{{Verbs: []string{"get", "list", "watch", "update", "patch", "delete"}, APIGroups: []string{""}, Resources: []string{"secrets"}, ResourceNames: []string{fqdnManual1, fqdnManual2}}}
	assert.Equal(t, expectedAdmRules, getRoleByName("radix-app-externaldns-adm", roles).Rules)
	expectedReaderRules := []rbacv1.PolicyRule{{Verbs: []string{"get", "list", "watch"}, Resources: []string{"secrets"}, APIGroups: []string{""}, ResourceNames: []string{fqdnManual1, fqdnManual2}}}
	assert.Equal(t, expectedReaderRules, getRoleByName("radix-app-externaldns-reader", roles).Rules)

	// RoleBindings
	roleBindings := &rbacv1.RoleBindingList{}
	require.NoError(t, dynamicClient.List(context.Background(), roleBindings, client.InNamespace(ns)))
	require.Subset(t, getRoleBindingNames(roleBindings), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	assert.Equal(t, rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Name: "radix-app-externaldns-adm", Kind: "Role"}, getRoleBindingByName("radix-app-externaldns-adm", roleBindings).RoleRef)

	assert.ElementsMatch(t,
		[]rbacv1.Subject{
			{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "adm1"},
			{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "adm2"},
			{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "admUsr1"},
			{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "admUsr2"},
		},
		getRoleBindingByName("radix-app-externaldns-adm", roleBindings).Subjects,
	)
	assert.Equal(t, rbacv1.RoleRef{APIGroup: rbacv1.GroupName, Name: "radix-app-externaldns-reader", Kind: "Role"}, getRoleBindingByName("radix-app-externaldns-reader", roleBindings).RoleRef)
	assert.ElementsMatch(t,
		[]rbacv1.Subject{
			{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "rdr1"},
			{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "rdr2"},
			{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "rdrUsr1"},
			{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "rdrUsr2"},
		},
		getRoleBindingByName("radix-app-externaldns-reader", roleBindings).Subjects,
	)
}

func Test_ExternalDNS_RolesAndBinding_Lifecycle(t *testing.T) {
	appName, envName := "anyapp", "anyenv"
	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()

	rrBuilder := utils.NewRegistrationBuilder().WithName(appName).WithAdGroups([]string{"any"}).WithAdUsers([]string{"any"}).WithReaderAdGroups([]string{"any"}).WithReaderAdUsers([]string{"any"})
	raBuilder := utils.NewRadixApplicationBuilder().WithAppName(appName).WithRadixRegistration(rrBuilder)
	rdBuilder := utils.NewDeploymentBuilder().WithRadixApplication(raBuilder).WithAppName(appName).WithEnvironment(envName).WithJobComponents()

	// Initial sync without external DNS should not create roles and bindings
	rdBuilder = rdBuilder.WithComponents(utils.NewDeployComponentBuilder().WithName("comp"))
	_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	roles := &rbacv1.RoleList{}
	require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleNames(roles), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	roleBindings := &rbacv1.RoleBindingList{}
	require.NoError(t, dynamicClient.List(context.Background(), roleBindings, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleBindingNames(roleBindings), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})

	// Sync with external DNS and cert automation should not create roles and bindings
	rdBuilder = rdBuilder.WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: "example.com", UseCertificateAutomation: true}))
	_, err = ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	roles = &rbacv1.RoleList{}
	require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleNames(roles), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	roleBindings = &rbacv1.RoleBindingList{}
	require.NoError(t, dynamicClient.List(context.Background(), roleBindings, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleBindingNames(roleBindings), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})

	// Sync with external DNS and manual tls secret should create roles and bindings
	rdBuilder = rdBuilder.WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: "example.com", UseCertificateAutomation: false}))
	_, err = ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	roles = &rbacv1.RoleList{}
	require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(ns)))
	assert.Subset(t, getRoleNames(roles), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	roleBindings = &rbacv1.RoleBindingList{}
	require.NoError(t, dynamicClient.List(context.Background(), roleBindings, client.InNamespace(ns)))
	assert.Subset(t, getRoleBindingNames(roleBindings), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})

	// Sync with external DNS removed should delete roles and bindings
	rdBuilder = rdBuilder.WithComponents(utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS())
	_, err = ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	roles = &rbacv1.RoleList{}
	require.NoError(t, dynamicClient.List(context.Background(), roles, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleNames(roles), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})
	roleBindings = &rbacv1.RoleBindingList{}
	require.NoError(t, dynamicClient.List(context.Background(), roleBindings, client.InNamespace(ns)))
	assert.NotSubset(t, getRoleBindingNames(roleBindings), []string{"radix-app-externaldns-adm", "radix-app-externaldns-reader"})

}

func Test_ExternalDNS_RetainSecretData(t *testing.T) {
	appName, envName, fqdn := "anyapp", "anyenv", "app1.example.com"
	keyData, certData := "keydata", "certdata"
	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()

	rdBuilder := utils.ARadixDeployment().
		WithDeploymentName("rd-init").
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents(utils.NewDeployComponentBuilder().WithName("comp").
			WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: fqdn, UseCertificateAutomation: false})).
		WithJobComponents()

	// Init deployment and set TLS secret data
	_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)
	tlsSecret := &corev1.Secret{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: fqdn}, tlsSecret))
	tlsSecret.Data[corev1.TLSCertKey] = []byte(certData)
	tlsSecret.Data[corev1.TLSPrivateKeyKey] = []byte(keyData)
	require.NoError(t, dynamicClient.Update(context.Background(), tlsSecret))

	type testSpec struct {
		componentName string
		useAutomation bool
	}

	tests := []testSpec{
		{componentName: "comp", useAutomation: true},
		{componentName: "comp", useAutomation: false},
		{componentName: "comp2", useAutomation: true},
		{componentName: "comp3", useAutomation: false},
	}
	expectedTlsData := map[string][]byte{corev1.TLSCertKey: []byte(certData), corev1.TLSPrivateKeyKey: []byte(keyData)}

	for i, test := range tests {
		t.Run(fmt.Sprintf("test %v", i), func(t *testing.T) {
			rdBuilder.
				WithDeploymentName(fmt.Sprintf("rd%v", i)).
				WithComponents(utils.NewDeployComponentBuilder().WithName(test.componentName).
					WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: fqdn, UseCertificateAutomation: test.useAutomation}),
				)
			_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
			require.NoError(t, err)
			tlsSecret := &corev1.Secret{}
			require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: fqdn}, tlsSecret))
			assert.Equal(t, expectedTlsData, tlsSecret.Data)
			cert := &cmv1.Certificate{}
			err = dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: ns, Name: fqdn}, cert)
			if test.useAutomation {
				assert.NoError(t, err)
			} else {
				assert.True(t, kubeerrors.IsNotFound(err))
			}
		})
	}
}

func Test_ExternalDNS_CertificateDurationAndRenewBefore_MinValue(t *testing.T) {
	fqdn := "any.example.com"
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
	rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithComponent(
		utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080).WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: fqdn, UseCertificateAutomation: true}),
	).BuildRD()
	rd.ResourceVersion = ""
	require.NoError(t, dynamicClient.Create(context.Background(), rr))
	_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
	require.NoError(t, err)
	require.NoError(t, dynamicClient.Create(context.Background(), rd))

	// Duration and RenewBefore not below min values
	cfg := config.Config{
		Common: config.CommonConfig{
			CertificateAutomation: config.CertificateAutomationConfig{
				DefaultIssuer: "digicert",
				Issuers: map[string]config.CertificateIssuerConfig{
					"digicert": {
						ClusterIssuerName: "digicert-http01-gateway",
						Duration:          8760 * time.Hour,
						RenewBefore:       720 * time.Hour,
					},
				},
			},
		},
	}
	syncer := NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
	require.NoError(t, syncer.OnSync(context.Background()))
	cert := &cmv1.Certificate{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: "app-dev", Name: fqdn}, cert))
	assert.Equal(t, cfg.Common.CertificateAutomation.Issuers["digicert"].Duration, cert.Spec.Duration.Duration)
	assert.Equal(t, cfg.Common.CertificateAutomation.Issuers["digicert"].RenewBefore, cert.Spec.RenewBefore.Duration)

	// Duration below min value
	cfg = config.Config{
		Common: config.CommonConfig{
			CertificateAutomation: config.CertificateAutomationConfig{
				DefaultIssuer: "digicert",
				Issuers: map[string]config.CertificateIssuerConfig{
					"digicert": {
						ClusterIssuerName: "digicert-http01-gateway",
						Duration:          2159 * time.Hour,
						RenewBefore:       1000 * time.Hour,
					},
				},
			},
		},
	}

	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKeyFromObject(rd), rd))
	syncer = NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
	require.NoError(t, syncer.OnSync(context.Background()))
	cert = &cmv1.Certificate{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: "app-dev", Name: fqdn}, cert))
	assert.Equal(t, 2160*time.Hour, cert.Spec.Duration.Duration)
	assert.Equal(t, cfg.Common.CertificateAutomation.Issuers["digicert"].RenewBefore, cert.Spec.RenewBefore.Duration)

	// RenewBefore below min value
	cfg = config.Config{
		Common: config.CommonConfig{
			CertificateAutomation: config.CertificateAutomationConfig{
				DefaultIssuer: "digicert",
				Issuers: map[string]config.CertificateIssuerConfig{
					"digicert": {
						ClusterIssuerName: "digicert-http01-gateway",
						Duration:          10000 * time.Hour,
						RenewBefore:       359 * time.Hour,
					},
				},
			},
		},
	}

	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKeyFromObject(rd), rd))
	syncer = NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
	require.NoError(t, syncer.OnSync(context.Background()))
	cert = &cmv1.Certificate{}
	require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: "app-dev", Name: fqdn}, cert))
	assert.Equal(t, cfg.Common.CertificateAutomation.Issuers["digicert"].Duration, cert.Spec.Duration.Duration)
	assert.Equal(t, 360*time.Hour, cert.Spec.RenewBefore.Duration)
}

func Test_ExternalDNS_ClusterIssuerNotSet(t *testing.T) {
	fqdn := "any.example.com"
	dynamicClient := test.CreateClient()

	rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
	rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithComponent(
		utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080).WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: fqdn, UseCertificateAutomation: true}),
	).BuildRD()
	rd.ResourceVersion = ""
	require.NoError(t, dynamicClient.Create(context.Background(), rr))
	_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
	require.NoError(t, err)
	require.NoError(t, dynamicClient.Create(context.Background(), rd))

	// Duration and RenewBefore not below min values
	cfg := config.Config{
		Common: config.CommonConfig{
			CertificateAutomation: config.CertificateAutomationConfig{
				//DefaultIssuer: "digicert",
				// Issuers: map[string]config.CertificateIssuerConfig{
				// 	"digicert": {
				// 		ClusterIssuerName: "digicert-http01-gateway",
				// 		Duration:          10000 * time.Hour,
				// 		RenewBefore:       1000 * time.Hour,
				// 	},
				// },
			},
		},
	}

	syncer := NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
	assert.ErrorContains(t, syncer.OnSync(context.Background()), "list of issuers is empty in certificate automation config")
}

func Test_ExternalDNS_CertificateUsesCorrectClusterIssuer(t *testing.T) {
	fqdn := "any.example.com"
	gatewayClusterIssuer := "digicert-http01-gateway"
	envName := "dev"

	dynamicClient := test.CreateClient()

	cfg := config.Config{
		Common: config.CommonConfig{
			CertificateAutomation: config.CertificateAutomationConfig{
				DefaultIssuer: "digicert",
				Issuers: map[string]config.CertificateIssuerConfig{
					"digicert": {
						ClusterIssuerName: "digicert-http01-gateway",
						Duration:          10000 * time.Hour,
						RenewBefore:       1000 * time.Hour,
					},
				},
			},
		},
	}

	t.Run("uses GatewayClusterIssuer", func(t *testing.T) {
		rr := utils.NewRegistrationBuilder().WithName("app2").BuildRR()
		rd := utils.NewDeploymentBuilder().WithAppName("app2").WithEnvironment(envName).
			WithComponent(
				utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080).WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: fqdn, UseCertificateAutomation: true}),
			).BuildRD()
		rd.ResourceVersion = ""
		require.NoError(t, dynamicClient.Create(context.Background(), rr))
		_, err := createEnvNamespace(context.Background(), dynamicClient, "app2", envName)
		require.NoError(t, err)
		require.NoError(t, dynamicClient.Create(context.Background(), rd))

		syncer := NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
		require.NoError(t, syncer.OnSync(context.Background()))
		cert := &cmv1.Certificate{}
		require.NoError(t, dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: utils.GetEnvironmentNamespace("app2", envName), Name: fqdn}, cert))
		assert.Equal(t, gatewayClusterIssuer, cert.Spec.IssuerRef.Name)
	})
}

func Test_ExternalDNS_GarbageCollectResourceNoLongerInSpec(t *testing.T) {
	appName, envName := "anyapp", "anyenv"
	ns := utils.GetEnvironmentNamespace(appName, envName)

	dynamicClient := test.CreateClient()

	rdBuilder := utils.ARadixDeployment().
		WithDeploymentName("rd1").
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS(
				radixv1.RadixDeployExternalDNS{FQDN: "app1.example.com", UseCertificateAutomation: false},
				radixv1.RadixDeployExternalDNS{FQDN: "app2.example.com", UseCertificateAutomation: false},
				radixv1.RadixDeployExternalDNS{FQDN: "app3.example.com", UseCertificateAutomation: true},
				radixv1.RadixDeployExternalDNS{FQDN: "app4.example.com", UseCertificateAutomation: true},
			),
		).
		WithJobComponents()
	_, err := ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)

	certs := &cmv1.CertificateList{}
	require.NoError(t, dynamicClient.List(context.Background(), certs, client.InNamespace(ns)))
	require.Len(t, certs.Items, 2)
	// Simulate that cert-manager creates Certificate secrets
	for _, cert := range certs.Items {
		require.NoError(t, dynamicClient.Create(context.Background(), &corev1.Secret{
			Name:      cert.Spec.SecretName,
			Namespace: ns,
			Labels:    cert.Spec.SecretTemplate.Labels,
			Type:      corev1.SecretTypeTLS,
		}))
	}

	secrets := &corev1.SecretList{}
	require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(ns)))
	require.ElementsMatch(t, []string{"app1.example.com", "app2.example.com", "app3.example.com", "app4.example.com"}, getSecretNames(secrets))

	// Remove app2 and app4 should remove respective TLS secrets and app4 certificate
	rdBuilder.WithDeploymentName("rd2").WithComponents(
		utils.NewDeployComponentBuilder().WithName("comp").WithExternalDNS(
			radixv1.RadixDeployExternalDNS{FQDN: "app1.example.com", UseCertificateAutomation: false},
			radixv1.RadixDeployExternalDNS{FQDN: "app3.example.com", UseCertificateAutomation: true},
		),
	)
	_, err = ApplyDeploymentWithSync(dynamicClient, rdBuilder)
	require.NoError(t, err)
	certs = &cmv1.CertificateList{}
	require.NoError(t, dynamicClient.List(context.Background(), certs, client.InNamespace(ns)))
	require.Len(t, certs.Items, 1)
	assert.Equal(t, "app3.example.com", certs.Items[0].Name)
	secrets = &corev1.SecretList{}
	require.NoError(t, dynamicClient.List(context.Background(), secrets, client.InNamespace(ns)))
	require.ElementsMatch(t, []string{"app1.example.com", "app3.example.com"}, getSecretNames(secrets))
}

func Test_Deployment_ImagePullSecrets(t *testing.T) {
	tests := map[string]struct {
		rdImagePullSecrets          []corev1.LocalObjectReference
		defaultRegistryAuthSecret   string
		expectedImagePullSecrets    []corev1.LocalObjectReference
		expectedJobImagePullSecrets []corev1.LocalObjectReference
	}{
		"none defined => empty": {
			rdImagePullSecrets:          nil,
			defaultRegistryAuthSecret:   "",
			expectedImagePullSecrets:    nil,
			expectedJobImagePullSecrets: nil,
		},
		"rd defined": {
			rdImagePullSecrets:          []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
			defaultRegistryAuthSecret:   "",
			expectedImagePullSecrets:    []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
			expectedJobImagePullSecrets: nil,
		},
		"default defined": {
			rdImagePullSecrets:          nil,
			defaultRegistryAuthSecret:   "default-auth",
			expectedImagePullSecrets:    []corev1.LocalObjectReference{{Name: "default-auth"}},
			expectedJobImagePullSecrets: []corev1.LocalObjectReference{{Name: "default-auth"}},
		},
		"both defined": {
			rdImagePullSecrets:          []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}},
			defaultRegistryAuthSecret:   "default-auth",
			expectedImagePullSecrets:    []corev1.LocalObjectReference{{Name: "secret1"}, {Name: "secret2"}, {Name: "default-auth"}},
			expectedJobImagePullSecrets: []corev1.LocalObjectReference{{Name: "default-auth"}},
		},
	}

	for testName, scenario := range tests {
		t.Run(testName, func(t *testing.T) {
			dynamicClient := test.CreateClient()

			rr := utils.NewRegistrationBuilder().WithName("app").BuildRR()
			rd := utils.NewDeploymentBuilder().WithAppName("app").WithEnvironment("dev").WithImagePullSecrets(scenario.rdImagePullSecrets).
				WithComponents(utils.NewDeployComponentBuilder().WithName("comp")).
				WithJobComponents(utils.NewDeployJobComponentBuilder().WithName("job")).
				BuildRD()
			rd.ResourceVersion = ""
			require.NoError(t, dynamicClient.Create(context.Background(), rr))
			_, err := createEnvNamespace(context.Background(), dynamicClient, "app", "dev")
			require.NoError(t, err)
			require.NoError(t, dynamicClient.Create(context.Background(), rd))

			cfg := config.Config{Common: config.CommonConfig{ExternalRegistryAuthSecret: scenario.defaultRegistryAuthSecret}}

			syncer := NewDeploymentSyncer(dynamicClient, rr, rd, nil, cfg)
			err = syncer.OnSync(context.Background())
			require.NoError(t, err)
			compDeployment, err := getDeployment(t, dynamicClient, "app-dev", "comp")
			require.NoError(t, err)
			assert.ElementsMatch(t, scenario.expectedImagePullSecrets, compDeployment.Spec.Template.Spec.ImagePullSecrets, "comp deployment")
			jobDeployment, err := getDeployment(t, dynamicClient, "app-dev", "job")
			require.NoError(t, err)
			assert.ElementsMatch(t, scenario.expectedJobImagePullSecrets, jobDeployment.Spec.Template.Spec.ImagePullSecrets, "job component")
		})
	}
}

func parseQuantity(value string) resource.Quantity {
	q, _ := resource.ParseQuantity(value)
	return q
}

func applyRegistrationToDynamic(ctx context.Context, dynamicClient client.Client, regBuilder utils.RegistrationBuilder) (*radixv1.RadixRegistration, error) {
	rr := regBuilder.BuildRR()
	rr.ResourceVersion = ""
	err := dynamicClient.Create(ctx, rr)
	if err == nil {
		return rr, nil
	}
	if !kubeerrors.IsAlreadyExists(err) {
		return nil, err
	}
	rrPrev := &radixv1.RadixRegistration{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Name: rr.Name}, rrPrev); err != nil {
		return nil, err
	}
	rr.ResourceVersion = rrPrev.ResourceVersion
	rr.Status = rrPrev.Status
	if err := dynamicClient.Update(ctx, rr); err != nil {
		return nil, err
	}
	return rr, nil
}

func applyDeploymentToDynamic(ctx context.Context, dynamicClient client.Client, deploymentBuilder utils.DeploymentBuilder) (*radixv1.RadixRegistration, *radixv1.RadixDeployment, error) {
	envs := make(map[string]struct{})

	applicationBuilder := deploymentBuilder.GetApplicationBuilder()
	if !pointers.IsNil(applicationBuilder) {
		regBuilder := applicationBuilder.GetRegistrationBuilder()
		if !pointers.IsNil(regBuilder) {
			if _, err := applyRegistrationToDynamic(ctx, dynamicClient, regBuilder); err != nil {
				return nil, nil, err
			}
		}
		ra := applicationBuilder.BuildRA()
		for _, env := range ra.Spec.Environments {
			envs[env.Name] = struct{}{}
		}
	}

	rd := deploymentBuilder.BuildRD()
	rd.ResourceVersion = ""
	envs[rd.Spec.Environment] = struct{}{}
	for env := range envs {
		if _, err := createEnvNamespace(ctx, dynamicClient, rd.Spec.AppName, env); err != nil {
			return nil, nil, err
		}
	}

	if err := dynamicClient.Create(ctx, rd); err != nil {
		return nil, nil, err
	}

	rr := &radixv1.RadixRegistration{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Name: rd.Spec.AppName}, rr); err != nil {
		return nil, nil, err
	}

	return rr, rd, nil
}

func applyDeploymentUpdateToDynamic(ctx context.Context, dynamicClient client.Client, deploymentBuilder utils.DeploymentBuilder) (*radixv1.RadixRegistration, *radixv1.RadixDeployment, error) {
	rd := deploymentBuilder.BuildRD()
	envNamespace := utils.GetEnvironmentNamespace(rd.Spec.AppName, rd.Spec.Environment)
	rd.Namespace = envNamespace

	rdPrev := &radixv1.RadixDeployment{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: envNamespace, Name: rd.Name}, rdPrev); err != nil {
		return nil, nil, err
	}
	rd.ResourceVersion = rdPrev.ResourceVersion
	rd.Status = rdPrev.Status
	if err := dynamicClient.Update(ctx, rd); err != nil {
		return nil, nil, err
	}

	rr := &radixv1.RadixRegistration{}
	if err := dynamicClient.Get(ctx, client.ObjectKey{Name: rd.Spec.AppName}, rr); err != nil {
		return nil, nil, err
	}

	return rr, rd, nil
}

func applyDeploymentWithSyncForTestEnv(testEnv *testEnvProps, deploymentBuilder utils.DeploymentBuilder) (*radixv1.RadixDeployment, error) {
	return ApplyDeploymentWithSync(testEnv.dynamicClient, deploymentBuilder)
}

func ApplyDeploymentWithSync(dynamicClient client.Client, deploymentBuilder utils.DeploymentBuilder) (*radixv1.RadixDeployment, error) {
	return applyDeploymentWithModifiedSync(dynamicClient, deploymentBuilder, func(syncer DeploymentSyncer) {})
}

func applyDeploymentWithModifiedSync(dynamicClient client.Client, deploymentBuilder utils.DeploymentBuilder, modifySyncer func(syncer DeploymentSyncer)) (*radixv1.RadixDeployment, error) {
	ctx := context.Background()
	radixRegistration, rd, err := applyDeploymentToDynamic(ctx, dynamicClient, deploymentBuilder)
	if err != nil {
		return nil, err
	}

	deploymentSyncer := NewDeploymentSyncer(dynamicClient, radixRegistration, rd, nil, testConfig)
	modifySyncer(deploymentSyncer)
	err = deploymentSyncer.OnSync(ctx)
	if err != nil {
		return nil, err
	}

	updatedRD := &radixv1.RadixDeployment{}
	err = dynamicClient.Get(ctx, client.ObjectKeyFromObject(rd), updatedRD)
	return updatedRD, err
}

func applyDeploymentUpdateWithSync(dynamicClient client.Client, deploymentBuilder utils.DeploymentBuilder) error {
	ctx := context.Background()
	radixRegistration, rd, err := applyDeploymentUpdateToDynamic(ctx, dynamicClient, deploymentBuilder)
	if err != nil {
		return err
	}

	deployment := NewDeploymentSyncer(dynamicClient, radixRegistration, rd, nil, testConfig)
	return deployment.OnSync(ctx)
}

func envVariableByNameExistOnDeployment(name, deploymentName string, deployments []appsv1.Deployment) bool {
	return envVariableByNameExist(name, getContainerByName(deploymentName, getDeploymentByName(deploymentName, deployments).Spec.Template.Spec.Containers).Env)
}

func getEnvVariableByNameOnDeployment(dynamicClient client.Client, name, deploymentName string, deployments []appsv1.Deployment) string {
	deployment := getDeploymentByName(deploymentName, deployments)
	container := getContainerByName(deploymentName, deployment.Spec.Template.Spec.Containers)
	envVarsConfigMapName := kube.GetEnvVarsConfigMapName(container.Name)
	cm := &corev1.ConfigMap{}
	_ = dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: deployment.Namespace, Name: envVarsConfigMapName}, cm)
	return getEnvVariableByName(name, container.Env, cm)
}

func deploymentByNameExists(name string, deployments []appsv1.Deployment) bool {
	return getDeploymentByName(name, deployments) != nil
}

func getDeploymentByName(name string, deployments []appsv1.Deployment) *appsv1.Deployment {
	for _, deployment := range deployments {
		if deployment.GetName() == name {
			return &deployment
		}
	}

	return nil
}

func getContainerByName(name string, containers []corev1.Container) *corev1.Container {
	for _, container := range containers {
		if container.Name == name {
			return &container
		}
	}

	return nil
}

func envVariableByNameExist(name string, envVars []corev1.EnvVar) bool {
	for _, envVar := range envVars {
		if envVar.Name == name {
			return true
		}
	}

	return false
}

func getEnvVariableByName(name string, envVars []corev1.EnvVar, envVarsConfigMap *corev1.ConfigMap) string {
	for _, envVar := range envVars {
		if envVar.Name != name {
			continue
		}
		if envVar.ValueFrom == nil {
			return envVar.Value
		}
		value := envVarsConfigMap.Data[envVar.ValueFrom.ConfigMapKeyRef.Key]
		return value
	}

	return ""
}

func serviceMonitorByNameExists(name string, serviceMonitors *monitoringv1.ServiceMonitorList) bool {
	return getServiceMonitorByName(name, serviceMonitors) != nil
}

func getServiceMonitorByName(name string, serviceMonitors *monitoringv1.ServiceMonitorList) *monitoringv1.ServiceMonitor {
	for _, serviceMonitor := range serviceMonitors.Items {
		if serviceMonitor.Name == name {
			return &serviceMonitor
		}
	}

	return nil
}

func getServiceByName(name string, services *corev1.ServiceList) *corev1.Service {
	for _, service := range services.Items {
		if service.Name == name {
			return &service
		}
	}

	return nil
}

func getServiceAccountByName(name string, serviceAccounts *corev1.ServiceAccountList) *corev1.ServiceAccount {
	for _, serviceAccount := range serviceAccounts.Items {
		if serviceAccount.Name == name {
			return &serviceAccount
		}
	}

	return nil
}

func getRoleByName(name string, roles *rbacv1.RoleList) *rbacv1.Role {
	for _, role := range roles.Items {
		if role.Name == name {
			return &role
		}
	}

	return nil
}

func getRoleNames(roles *rbacv1.RoleList) []string {
	if roles == nil {
		return nil
	}
	return slice.Map(roles.Items, func(r rbacv1.Role) string { return r.GetName() })
}

func getSecretByName(name string, secrets *corev1.SecretList) *corev1.Secret {
	for _, secret := range secrets.Items {
		if secret.Name == name {
			return &secret
		}
	}

	return nil
}

func secretByNameExists(name string, secrets *corev1.SecretList) bool {
	return getSecretByName(name, secrets) != nil
}

func getSecretNames(secrets *corev1.SecretList) []string {
	if secrets == nil {
		return nil
	}
	return slice.Map(secrets.Items, func(s corev1.Secret) string { return s.Name })
}

func getRoleBindingByName(name string, roleBindings *rbacv1.RoleBindingList) *rbacv1.RoleBinding {
	for _, roleBinding := range roleBindings.Items {
		if roleBinding.Name == name {
			return &roleBinding
		}
	}

	return nil
}

func getRoleBindingNames(roleBindings *rbacv1.RoleBindingList) []string {
	if roleBindings == nil {
		return nil
	}
	return slice.Map(roleBindings.Items, func(r rbacv1.RoleBinding) string { return r.GetName() })
}

func getPortByName(name string, ports []corev1.ContainerPort) *corev1.ContainerPort {
	for _, port := range ports {
		if port.Name == name {
			return &port
		}
	}
	return nil
}
