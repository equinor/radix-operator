package deployment

import (
	"context"
	"fmt"
	"testing"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	oauthutil "github.com/equinor/radix-operator/pkg/apis/utils/oauth"
	"github.com/equinor/radix-operator/pkg/apis/utils/random"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type OAuthProxyResourceManagerTestSuite struct {
	suite.Suite
	dynamicClient   client.Client
	ctrl            *gomock.Controller
	dnsZone         string
	appAliasDnsZone string
	cfg             config.Config
}

func TestOAuthProxyResourceManagerTestSuite(t *testing.T) {
	suite.Run(t, new(OAuthProxyResourceManagerTestSuite))
}

func (s *OAuthProxyResourceManagerTestSuite) SetupSuite() {
	s.dnsZone = "dev.radix.equinor.com"
	s.appAliasDnsZone = "app.dev.radix.equinor.com"
	s.cfg = config.Config{
		Common: config.CommonConfig{
			DNSZone:         s.dnsZone,
			AppAliasBaseURL: s.appAliasDnsZone,
			OAuth2Proxy: config.OAuth2ProxyConfig{
				ProxyDefaults: radixv1.OAuth2{
					OIDC: &radixv1.OAuth2OIDC{
						IssuerURL: "https://oidc_issuer_url",
					},
				},
			},
		},
		Runtime: config.RuntimeConfig{
			Oauth2ProxyTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  ProxyContainerName,
								Image: "quay.io/oauth2-proxy/oauth2-proxy:v7.6.2",
								Ports: []corev1.ContainerPort{
									{
										ContainerPort: 4180,
									},
								},
							},
						},
					},
				},
			},
			Oauth2SessionStoreTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Image: "redis:123",
							},
						},
					},
				},
			},
		},
	}
}

func (s *OAuthProxyResourceManagerTestSuite) SetupTest() {
	s.setupTest()
}

func (s *OAuthProxyResourceManagerTestSuite) SetupSubTest() {
	s.setupTest()
}

func (s *OAuthProxyResourceManagerTestSuite) setupTest() {
	s.dynamicClient = test.CreateClient()
	s.ctrl = gomock.NewController(s.T())
}

func (s *OAuthProxyResourceManagerTestSuite) listDeployments(namespace string) (*appsv1.DeploymentList, error) {
	deploys := &appsv1.DeploymentList{}
	err := s.dynamicClient.List(context.Background(), deploys, client.InNamespace(namespace))
	return deploys, err
}

func (s *OAuthProxyResourceManagerTestSuite) listServices(namespace string) (*corev1.ServiceList, error) {
	list := &corev1.ServiceList{}
	err := s.dynamicClient.List(context.Background(), list, client.InNamespace(namespace))
	return list, err
}

func (s *OAuthProxyResourceManagerTestSuite) listSecrets(namespace string) (*corev1.SecretList, error) {
	list := &corev1.SecretList{}
	err := s.dynamicClient.List(context.Background(), list, client.InNamespace(namespace))
	return list, err
}

func (s *OAuthProxyResourceManagerTestSuite) listRoles(namespace string) (*rbacv1.RoleList, error) {
	list := &rbacv1.RoleList{}
	err := s.dynamicClient.List(context.Background(), list, client.InNamespace(namespace))
	return list, err
}

func (s *OAuthProxyResourceManagerTestSuite) listRoleBindings(namespace string) (*rbacv1.RoleBindingList, error) {
	list := &rbacv1.RoleBindingList{}
	err := s.dynamicClient.List(context.Background(), list, client.InNamespace(namespace))
	return list, err
}

func (s *OAuthProxyResourceManagerTestSuite) TearDownTest() {
	s.ctrl.Finish()
}

func (s *OAuthProxyResourceManagerTestSuite) TestNewOAuthProxyResourceManager() {
	ctrl := gomock.NewController(s.T())
	defer ctrl.Finish()
	rd := utils.NewDeploymentBuilder().BuildRD()
	rr := utils.NewRegistrationBuilder().BuildRR()

	oauthManager := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	sut, ok := oauthManager.(*oauthProxyResourceManager)
	s.True(ok)
	s.Equal(rd, sut.rd)
	s.Equal(rr, sut.rr)
	s.Equal(s.dynamicClient, sut.dynamicClient)
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_ComponentRestartEnvVar() {
	const (
		appName = "anyapp"
		envName = "qa"
	)
	auth := &radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: "1234"}}
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	baseComp := func() utils.DeployComponentBuilder {
		return utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080).WithAuthentication(auth)
	}

	tests := map[string]struct {
		rd                  *radixv1.RadixDeployment
		expectRestartEnvVar bool
	}{
		"component default config": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithEnvironmentVariable(defaults.RadixRestartEnvironmentVariable, "anyval")).
				BuildRD(),
			expectRestartEnvVar: true,
		},
		"component replicas set to 1": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(1))).
				BuildRD(),
			expectRestartEnvVar: false,
		},
	}
	for name, test := range tests {
		s.Run(name, func() {
			sut := NewOAuthProxyResourceManager(test.rd, rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))

			deploys, _ := s.listDeployments(utils.GetEnvironmentNamespace(appName, envName))
			envVarExist := slice.Any(deploys.Items[0].Spec.Template.Spec.Containers[0].Env, func(ev corev1.EnvVar) bool { return ev.Name == defaults.RadixRestartEnvironmentVariable })
			s.Equal(test.expectRestartEnvVar, envVarExist)
		})
	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_Uninstall() {
	const (
		appName = "anyapp"
		envName = "qa"
	)

	namespace := utils.GetEnvironmentNamespace(appName, envName)
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()

	tests := map[string]struct {
		testComponentModifier func(component utils.DeployComponentBuilder) utils.DeployComponentBuilder
		expectUninstall       bool
	}{
		"no changes": {
			testComponentModifier: func(component utils.DeployComponentBuilder) utils.DeployComponentBuilder { return component },
			expectUninstall:       false,
		},
		"missing oauth": {
			testComponentModifier: func(component utils.DeployComponentBuilder) utils.DeployComponentBuilder {
				return component.WithAuthentication(&radixv1.Authentication{OAuth2: nil})
			},
			expectUninstall: true,
		},
		"not public": {
			testComponentModifier: func(component utils.DeployComponentBuilder) utils.DeployComponentBuilder {
				return component.WithPublicPort("")
			},
			expectUninstall: true,
		},
	}

	for name, test := range tests {
		s.Run(name, func() {
			// Fixture
			component := utils.NewDeployComponentBuilder().WithName("any").WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}}).
				WithDNSAppAlias(true).
				WithExternalDNS(radixv1.RadixDeployExternalDNS{FQDN: "foo1"}, radixv1.RadixDeployExternalDNS{FQDN: "foo2"})
			rd := utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).WithComponents(component)
			sut := NewOAuthProxyResourceManager(rd.BuildRD(), rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))
			deploys, _ := s.listDeployments(namespace)
			s.Require().Len(deploys.Items, 1)
			services, _ := s.listServices(namespace)
			s.Require().Len(services.Items, 1)
			secrets, _ := s.listSecrets(namespace)
			s.Require().Len(secrets.Items, 1)
			roles, _ := s.listRoles(namespace)
			s.Require().Len(roles.Items, 2)
			rolebindings, _ := s.listRoleBindings(namespace)
			s.Require().Len(rolebindings.Items, 2)

			// Test
			component = test.testComponentModifier(component)
			rd = rd.WithComponents(component)
			sut = NewOAuthProxyResourceManager(rd.BuildRD(), rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))
			deploys, _ = s.listDeployments(namespace)
			if test.expectUninstall {
				s.Empty(deploys.Items)
			} else {
				s.Len(deploys.Items, 1)
			}
			services, _ = s.listServices(namespace)
			if test.expectUninstall {
				s.Empty(services.Items)
			} else {
				s.Len(services.Items, 1)
			}
			secrets, _ = s.listSecrets(namespace)
			if test.expectUninstall {
				s.Empty(secrets.Items)
			} else {
				s.Len(secrets.Items, 1)
			}
			roles, _ = s.listRoles(namespace)
			if test.expectUninstall {
				s.Empty(roles.Items)
			} else {
				s.Len(roles.Items, 2)
			}
			rolebindings, _ = s.listRoleBindings(namespace)
			if test.expectUninstall {
				s.Empty(rolebindings.Items)
			} else {
				s.Len(rolebindings.Items, 2)
			}
		})

	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_UseClientSecretOrIdentity() {
	const (
		appName                    = "anyapp"
		componentAzureClientId     = "some-azure-client-id"
		oauth2ClientId             = "oauth2-client-id"
		componentName1             = "comp1"
		expectedServiceAccountName = "comp1-aux-oauth-sa"
		envName                    = "qa"
	)
	identity := &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: componentAzureClientId}}
	auxOAuthServiceAccount := &corev1.ServiceAccount{
		Name:        expectedServiceAccountName,
		Namespace:   utils.GetEnvironmentNamespace(appName, envName),
		Labels:      radixlabels.ForOAuthProxyComponentServiceAccount(&radixv1.RadixDeployComponent{Name: componentName1}),
		Annotations: annotations.AzureWorkloadIdentityAnnotation(oauth2ClientId),
	}

	scenarios := map[string]struct {
		rd                          *radixv1.RadixDeployment
		expectedSa                  *corev1.ServiceAccount
		expectedAuxOauthDeployCount int
		existingSa                  *corev1.ServiceAccount
	}{
		"Not created service account without Authentication": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: componentAzureClientId}})).
				BuildRD(),
			expectedAuxOauthDeployCount: 0},
		"Not created service account with Authentication, no OAuth2": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: componentAzureClientId}}).WithAuthentication(&radixv1.Authentication{})).
				BuildRD(),
			expectedAuxOauthDeployCount: 0},
		"Not created service account with Authentication, OAuth2, false useAzureIdentity": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: componentAzureClientId}}).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: oauth2ClientId}})).
				BuildRD(),
			expectedAuxOauthDeployCount: 1,
		},
		"Created the service account with Authentication, OAuth2, true useAzureIdentity": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(identity).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: oauth2ClientId, Credentials: radixv1.AzureWorkloadIdentity}})).
				BuildRD(),
			expectedAuxOauthDeployCount: 1,
			expectedSa:                  auxOAuthServiceAccount,
		},
		"Delete existing service account, with Authentication, OAuth2, no useAzureIdentity": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: componentAzureClientId}}).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: oauth2ClientId}})).
				BuildRD(),
			expectedAuxOauthDeployCount: 1,
			existingSa:                  auxOAuthServiceAccount,
		},
		"Not overridden the existing service account with Authentication, OAuth2, true useAzureIdentity": {
			rd: utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName1).WithPublicPort("http").WithPort("http", 8080).WithIdentity(identity).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: oauth2ClientId, Credentials: radixv1.AzureWorkloadIdentity}})).
				BuildRD(),
			expectedAuxOauthDeployCount: 1,
			existingSa:                  auxOAuthServiceAccount,
			expectedSa:                  auxOAuthServiceAccount,
		},
	}
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()

	for name, scenario := range scenarios {
		s.Run(name, func() {
			sut := &oauthProxyResourceManager{scenario.rd, rr, s.dynamicClient, s.cfg, zerolog.Nop()}
			if scenario.existingSa != nil {
				s.NoError(s.dynamicClient.Create(context.Background(), scenario.existingSa.DeepCopy()), "Failed to create service account")
			}
			auxOAuthSecret := &corev1.Secret{
				Name:      utils.GetAuxiliaryComponentSecretName(scenario.rd.Spec.Components[0].GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix),
				Namespace: scenario.rd.Namespace,
				Data: map[string][]byte{
					defaults.OAuthCookieSecretKeyName: []byte("cookiesecret"),
					defaults.OAuthClientSecretKeyName: []byte("some-client-secret"),
				},
			}
			s.NoError(s.dynamicClient.Create(context.Background(), auxOAuthSecret), "Failed to create secret")

			s.Require().NoError(sut.Sync(context.Background()))

			deploys, err := s.listDeployments(scenario.rd.Namespace)
			s.NoError(err, "Failed to list deployments")
			s.Len(deploys.Items, scenario.expectedAuxOauthDeployCount, "Expected aux oauth deployment count")
			saList := &corev1.ServiceAccountList{}
			err = s.dynamicClient.List(context.Background(), saList,
				client.InNamespace(scenario.rd.Namespace),
				client.MatchingLabels(radixlabels.ForOAuthProxyComponentServiceAccount(&radixv1.RadixDeployComponent{Name: componentName1})),
			)
			s.NoError(err, "Failed to list service accounts")
			existsClientSecretEnvVar := false
			existsOAuthProxyDeployment := len(deploys.Items) > 0
			if existsOAuthProxyDeployment {
				auxOAuthDeployment := deploys.Items[0]
				auxOAuthContainer := auxOAuthDeployment.Spec.Template.Spec.Containers[0]
				secretName := utils.GetAuxiliaryComponentSecretName(scenario.rd.Spec.Components[0].GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
				existsClientSecretEnvVar = slice.Any(auxOAuthContainer.Env, func(ev corev1.EnvVar) bool {
					return ev.Name == oauth2ProxyClientSecretEnvironmentVariable && ev.ValueFrom != nil && ev.ValueFrom.SecretKeyRef != nil &&
						ev.ValueFrom.SecretKeyRef.Key == defaults.OAuthClientSecretKeyName &&
						ev.ValueFrom.SecretKeyRef.LocalObjectReference.Name == secretName
				})
				actualSecret := &corev1.Secret{}
				err := s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: scenario.rd.Namespace, Name: auxOAuthSecret.GetName()}, actualSecret)
				s.NoError(err, "Failed to get aux OAuth secret")
				_, existsOAuthClientSecret := actualSecret.Data[defaults.OAuthClientSecretKeyName]
				azureWorkloadIdentityUse, existsAzureWorkloadIdentityUse := auxOAuthDeployment.Spec.Template.GetLabels()["azure.workload.identity/use"]
				if scenario.expectedSa != nil {
					s.False(existsOAuthClientSecret, "Unexpected client secret")
					s.Equal("true", azureWorkloadIdentityUse, "Expected azure workload identity use label")
				} else {
					s.True(existsOAuthClientSecret, "Expected client secret")
					s.False(existsAzureWorkloadIdentityUse, "Unexpected azure workload identity use label")
				}
			}
			if scenario.expectedSa != nil {
				s.Len(saList.Items, 1, fmt.Sprintf("Expected service account %s", scenario.expectedSa.GetName()))
				actualSa := saList.Items[0]
				actualSa.ResourceVersion = ""
				s.Equal(scenario.expectedSa, &actualSa, fmt.Sprintf("Expected service account %s", scenario.expectedSa.GetName()))
				if existsOAuthProxyDeployment {
					s.False(existsClientSecretEnvVar, "Unexpected client secret env var")
				}
			} else {
				s.Len(saList.Items, 0, "Expected no service account")
				if existsOAuthProxyDeployment {
					s.True(existsClientSecretEnvVar, "Expected client secret env var")
				}
			}
		})
	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_Oauth_DeploymentReplicas() {
	const (
		appName = "anyapp"
		envName = "qa"
	)

	auth := &radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: "1234"}}
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	baseComp := func() utils.DeployComponentBuilder {
		return utils.NewDeployComponentBuilder().WithName("comp").WithPublicPort("http").WithPort("http", 8080).WithAuthentication(auth)
	}

	tests := map[string]struct {
		rd               *radixv1.RadixDeployment
		expectedReplicas int32
	}{
		"component default config": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp()).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component replicas set to 1": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(1))).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component replicas set to 2": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(2))).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component replicas set to 0": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(0))).
				BuildRD(),
			expectedReplicas: 0,
		},
		"component replicas set override to 0": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(1)).WithReplicasOverride(new(0))).
				BuildRD(),
			expectedReplicas: 0,
		},
		"component with hpa and default config": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(3).WithMaxReplicas(4).WithCPUTrigger(1).WithMemoryTrigger(1).Build())).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component with hpa and replicas set to 1": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(1)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(3).WithMaxReplicas(4).WithCPUTrigger(1).WithMemoryTrigger(1).Build())).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component with hpa and replicas set to 2": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(2)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(3).WithMaxReplicas(4).WithCPUTrigger(1).WithMemoryTrigger(1).Build())).
				BuildRD(),
			expectedReplicas: 1,
		},
		"component with hpa and replicas set to 0": {
			rd: utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).
				WithComponent(baseComp().WithReplicas(new(1)).WithReplicasOverride(new(0)).WithHorizontalScaling(utils.NewHorizontalScalingBuilder().WithMinReplicas(3).WithMaxReplicas(4).WithCPUTrigger(1).WithMemoryTrigger(1).Build())).
				BuildRD(),
			expectedReplicas: 0,
		},
	}

	for name, test := range tests {
		s.Run(name, func() {
			sut := NewOAuthProxyResourceManager(test.rd, rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))

			deploys, _ := s.listDeployments(test.rd.Namespace)
			s.Equal(test.expectedReplicas, *deploys.Items[0].Spec.Replicas)
		})
	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_PassUserHeaders() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)

	tests := map[string]struct {
		setXAuthRequestHeaders *bool
		setUserHeaders         *bool
		expected               string
		expectedPassAccessTok  string
	}{
		"not set":                           {expected: "", expectedPassAccessTok: ""},
		"only setXAuthRequestHeaders=true":  {setXAuthRequestHeaders: new(true), expected: "true", expectedPassAccessTok: "true"},
		"only setXAuthRequestHeaders=false": {setXAuthRequestHeaders: new(false), expected: "false", expectedPassAccessTok: "false"},
		"only setUserHeaders=true":          {setUserHeaders: new(true), expected: "true", expectedPassAccessTok: ""},
		"setUserHeaders=true overrides":     {setXAuthRequestHeaders: new(false), setUserHeaders: new(true), expected: "true", expectedPassAccessTok: "false"},
		"setUserHeaders=false overrides":    {setXAuthRequestHeaders: new(true), setUserHeaders: new(false), expected: "false", expectedPassAccessTok: "true"},
	}

	for name, test := range tests {
		s.Run(name, func() {
			rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
			rd := utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().
					WithName(componentName).
					WithPublicPort("http").
					WithPorts([]radixv1.ComponentPort{{Name: "http", Port: 80}}).
					WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{
						ClientID:               "client",
						SetXAuthRequestHeaders: test.setXAuthRequestHeaders,
						SetUserHeaders:         test.setUserHeaders,
					}})).
				BuildRD()

			sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))

			deploys, _ := s.listDeployments(envNs)
			s.Require().Len(deploys.Items, 1)
			env := deploys.Items[0].Spec.Template.Spec.Containers[0].Env
			s.Equal(test.expected, s.getEnvVarValueByName("OAUTH2_PROXY_PASS_USER_HEADERS", env))
			s.Equal(test.expectedPassAccessTok, s.getEnvVarValueByName("OAUTH2_PROXY_PASS_ACCESS_TOKEN", env))
		})
	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_DeploymentCreated() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)
	returnOAuth := &radixv1.OAuth2{
		ClientID:               random.RandString(20),
		Scope:                  random.RandString(20),
		SetXAuthRequestHeaders: new(true),
		SetAuthorizationHeader: new(false),
		ProxyPrefix:            random.RandString(20),
		LoginURL:               random.RandString(20),
		RedeemURL:              random.RandString(20),
		SessionStoreType:       "redis",
		Cookie: &radixv1.OAuth2Cookie{
			Name:     random.RandString(20),
			Expire:   random.RandString(20),
			Refresh:  random.RandString(20),
			SameSite: radixv1.CookieSameSiteType(random.RandString(20)),
		},
		CookieStore: &radixv1.OAuth2CookieStore{
			Minimal: new(true),
		},
		RedisStore: &radixv1.OAuth2RedisStore{
			ConnectionURL: random.RandString(20),
		},
		OIDC: &radixv1.OAuth2OIDC{
			IssuerURL:               random.RandString(20),
			JWKSURL:                 random.RandString(20),
			SkipDiscovery:           new(true),
			InsecureSkipVerifyNonce: new(false),
		},
		SkipAuthRoutes: []string{"POST=^/api/public-entity/?$", "GET=^/skip/auth/routes/get", "!=^/api"},
		AllowedGroups:  []string{"group-a", "group-b"},
		GroupClaim:     "roles",
	}

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().
			WithName(componentName).
			WithPublicPort("http").
			WithAuthentication(&radixv1.Authentication{OAuth2: returnOAuth}).
			WithRuntime(&radixv1.Runtime{Architecture: "customarch"}).
			WithPorts([]radixv1.ComponentPort{
				{Name: "http", Port: 80},
				{Name: "ftp", Port: 21},
				{Name: "ssh", Port: 22},
			})).
		BuildRD()

	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	actualDeploys, _ := s.listDeployments(envNs)
	s.Len(actualDeploys.Items, 1)

	actualDeploy := actualDeploys.Items[0]
	s.Equal(utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix), actualDeploy.Name)
	expectedOwnerRef := getOwnerReferenceOfDeployment(rd)
	expectedOwnerRef.BlockOwnerDeletion = new(true)
	s.ElementsMatch([]metav1.OwnerReference{expectedOwnerRef}, actualDeploy.OwnerReferences)

	expectedDeployLabels := map[string]string{
		kube.RadixAppLabel:                    appName,
		kube.RadixAuxiliaryComponentLabel:     componentName,
		kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType,
	}
	expectedPodLabels := map[string]string{
		kube.RadixAppLabel:                    appName,
		kube.RadixAppIDLabel:                  rr.Spec.AppID.String(),
		kube.RadixAuxiliaryComponentLabel:     componentName,
		kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType,
	}
	s.Equal(expectedDeployLabels, actualDeploy.Labels)
	s.Len(actualDeploy.Spec.Template.Spec.Containers, 1)
	s.Equal(expectedPodLabels, actualDeploy.Spec.Template.Labels)
	s.Equal(actualDeploy.Spec.Template.Spec.ServiceAccountName, actualDeploy.Spec.Template.Spec.DeprecatedServiceAccount) //nolint:staticcheck

	defaultContainer := actualDeploy.Spec.Template.Spec.Containers[0]
	s.Equal("quay.io/oauth2-proxy/oauth2-proxy:v7.6.2", defaultContainer.Image)

	s.Require().Len(defaultContainer.Ports, 1)
	s.Equal(defaults.OAuthProxyPortNumber, defaultContainer.Ports[0].ContainerPort)

	s.Len(defaultContainer.Env, 37)
	s.Equal("oidc", s.getEnvVarValueByName("OAUTH2_PROXY_PROVIDER", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_HTTPONLY", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_SECURE", defaultContainer.Env))
	s.Equal("false", s.getEnvVarValueByName("OAUTH2_PROXY_PASS_BASIC_AUTH", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_SKIP_PROVIDER_BUTTON", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_SKIP_CLAIMS_FROM_PROFILE_URL", defaultContainer.Env))
	s.Equal("*", s.getEnvVarValueByName("OAUTH2_PROXY_EMAIL_DOMAINS", defaultContainer.Env))
	s.Equal(fmt.Sprintf("http://:%v", defaults.OAuthProxyPortNumber), s.getEnvVarValueByName("OAUTH2_PROXY_HTTP_ADDRESS", defaultContainer.Env))
	s.Equal("0s", s.getEnvVarValueByName("OAUTH2_PROXY_UPSTREAM_TIMEOUT", defaultContainer.Env))
	s.Equal(fmt.Sprintf("%s/callback", oauthutil.SanitizePathPrefix(returnOAuth.ProxyPrefix)), s.getEnvVarValueByName("OAUTH2_PROXY_REDIRECT_URL", defaultContainer.Env))
	s.Equal("auto", s.getEnvVarValueByName("OAUTH2_PROXY_APPROVAL_PROMPT", defaultContainer.Env))
	s.Equal(fmt.Sprintf("%s://%s:%v", "http", componentName, 80), s.getEnvVarValueByName("OAUTH2_PROXY_UPSTREAMS", defaultContainer.Env))
	s.Equal(returnOAuth.ClientID, s.getEnvVarValueByName("OAUTH2_PROXY_CLIENT_ID", defaultContainer.Env))
	s.Equal(returnOAuth.Scope, s.getEnvVarValueByName("OAUTH2_PROXY_SCOPE", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_PASS_USER_HEADERS", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_PASS_ACCESS_TOKEN", defaultContainer.Env))
	s.Equal("false", s.getEnvVarValueByName("OAUTH2_PROXY_PASS_AUTHORIZATION_HEADER", defaultContainer.Env))
	s.Equal("/"+returnOAuth.ProxyPrefix, s.getEnvVarValueByName("OAUTH2_PROXY_PROXY_PREFIX", defaultContainer.Env))
	s.Equal(returnOAuth.LoginURL, s.getEnvVarValueByName("OAUTH2_PROXY_LOGIN_URL", defaultContainer.Env))
	s.Equal(returnOAuth.RedeemURL, s.getEnvVarValueByName("OAUTH2_PROXY_REDEEM_URL", defaultContainer.Env))
	s.Equal("redis", s.getEnvVarValueByName("OAUTH2_PROXY_SESSION_STORE_TYPE", defaultContainer.Env))
	s.Equal(returnOAuth.OIDC.IssuerURL, s.getEnvVarValueByName("OAUTH2_PROXY_OIDC_ISSUER_URL", defaultContainer.Env))
	s.Equal("roles", s.getEnvVarValueByName(oauth2ProxyOIDCGroupsClaimEnvironmentVariable, defaultContainer.Env))
	s.Equal(returnOAuth.OIDC.JWKSURL, s.getEnvVarValueByName("OAUTH2_PROXY_OIDC_JWKS_URL", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_SKIP_OIDC_DISCOVERY", defaultContainer.Env))
	s.Equal("false", s.getEnvVarValueByName("OAUTH2_PROXY_INSECURE_OIDC_SKIP_NONCE", defaultContainer.Env))
	s.Equal(returnOAuth.Cookie.Name, s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_NAME", defaultContainer.Env))
	s.Equal(returnOAuth.Cookie.Expire, s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_EXPIRE", defaultContainer.Env))
	s.Equal(returnOAuth.Cookie.Refresh, s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_REFRESH", defaultContainer.Env))
	s.Equal(string(returnOAuth.Cookie.SameSite), s.getEnvVarValueByName("OAUTH2_PROXY_COOKIE_SAMESITE", defaultContainer.Env))
	s.Equal("true", s.getEnvVarValueByName("OAUTH2_PROXY_SESSION_COOKIE_MINIMAL", defaultContainer.Env))
	s.Equal(returnOAuth.RedisStore.ConnectionURL, s.getEnvVarValueByName("OAUTH2_PROXY_REDIS_CONNECTION_URL", defaultContainer.Env))
	s.Equal("POST=^/api/public-entity/?$,GET=^/skip/auth/routes/get,!=^/api", s.getEnvVarValueByName(oauth2ProxySkipAuthRoutesEnvironmentVariable, defaultContainer.Env))
	s.Equal("group-a,group-b", s.getEnvVarValueByName(oauth2ProxyAllowedGroupsEnvironmentVariable, defaultContainer.Env))
	secretName := utils.GetAuxiliaryComponentSecretName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)
	s.Equal(corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Key: defaults.OAuthCookieSecretKeyName, Name: secretName}}, s.getEnvVarValueFromByName(oauth2ProxyCookieSecretEnvironmentVariable, defaultContainer.Env))
	s.Equal(corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Key: defaults.OAuthClientSecretKeyName, Name: secretName}}, s.getEnvVarValueFromByName(oauth2ProxyClientSecretEnvironmentVariable, defaultContainer.Env))
	s.Equal(corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Key: defaults.OAuthRedisPasswordKeyName, Name: secretName}}, s.getEnvVarValueFromByName(oauth2ProxyRedisPasswordEnvironmentVariable, defaultContainer.Env))

	// Env var OAUTH2_PROXY_REDIS_PASSWORD and OAUTH2_PROXY_REDIS_CONNECTION_URL should not be present when SessionStoreType is cookie
	returnOAuth.SessionStoreType = "cookie"
	s.Require().NoError(sut.Sync(context.Background()))

	actualDeploys, _ = s.listDeployments(envNs)
	s.Len(actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env, 35, "Unexpected amount of env-vars")
	s.False(s.getEnvVarExist(oauth2ProxyRedisPasswordEnvironmentVariable, actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env), "Env var OAUTH2_PROXY_REDIS_PASSWORD should not be present when SessionStoreType is cookie")
	s.False(s.getEnvVarExist("OAUTH2_PROXY_REDIS_CONNECTION_URL", actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env), "Env var OAUTH2_PROXY_REDIS_CONNECTION_URL should not be present when SessionStoreType is cookie")

	// Env var OAUTH2_PROXY_REDIS_PASSWORD and OAUTH2_PROXY_REDIS_CONNECTION_URL should be present again when SessionStoreType is systemManaged redis
	returnOAuth.SessionStoreType = radixv1.SessionStoreSystemManaged
	s.Require().NoError(sut.Sync(context.Background()))

	actualDeploys, _ = s.listDeployments(envNs)
	s.Len(actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env, 37, "Unexpected amount of env-vars")
	s.True(s.getEnvVarExist(oauth2ProxyRedisPasswordEnvironmentVariable, actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env), "Env var OAUTH2_PROXY_REDIS_PASSWORD should not be present when SessionStoreType is cookie")
	redisConnectUrlEnvVar, redisConnectUrlExists := slice.FindFirst(actualDeploys.Items[0].Spec.Template.Spec.Containers[0].Env, func(ev corev1.EnvVar) bool {
		return ev.Name == "OAUTH2_PROXY_REDIS_CONNECTION_URL"
	})
	s.True(redisConnectUrlExists, "Env var OAUTH2_PROXY_REDIS_CONNECTION_URL should be present when SessionStoreType is systemManaged")
	s.Equal("redis://server-aux-oauth-redis:6379", redisConnectUrlEnvVar.Value, "Invalid env var OAUTH2_PROXY_REDIS_CONNECTION_URL")
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_PodTemplateFromConfigIsMerged() {
	appName, envName, componentName := "anyapp", "qa", "server"
	cfg := s.cfg
	cfg.Common.ExternalRegistryAuthSecret = "someSecret"
	cfg.Runtime.Oauth2ProxyTemplate = config.RuntimeBaseOverlayPodConfig{
		Base: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{
					Name:            ProxyContainerName,
					Image:           "someproxyimage:latest",
					ImagePullPolicy: corev1.PullAlways,
				}},
				AutomountServiceAccountToken: new(false),
			},
		},
		Overlay: corev1.PodTemplateSpec{
			Spec: corev1.PodSpec{
				Containers: []corev1.Container{{
					Name:  ProxyContainerName,
					Image: "someproxyimage:v1.2.3",
				}},
			},
		},
	}

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{ClientID: "1234"}})).
		BuildRD()

	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	deploys, err := s.listDeployments(utils.GetEnvironmentNamespace(appName, envName))
	s.Require().NoError(err)
	s.Require().Len(deploys.Items, 1)

	podSpec := deploys.Items[0].Spec.Template.Spec
	s.Equal([]corev1.LocalObjectReference{{Name: "someSecret"}}, podSpec.ImagePullSecrets)
	s.Equal(new(false), podSpec.AutomountServiceAccountToken)
	s.Require().Len(podSpec.Containers, 1)
	container := podSpec.Containers[0]
	s.Equal(ProxyContainerName, container.Name)
	s.Equal("someproxyimage:v1.2.3", container.Image)
	s.Equal(corev1.PullAlways, container.ImagePullPolicy)
	s.Equal("1234", s.getEnvVarValueByName("OAUTH2_PROXY_CLIENT_ID", container.Env))
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_DeploymentFailed_Upstream_PublicPort_NotFound() {
	appName, envName, componentName := "anyapp", "qa", "server"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().
			WithName(componentName).
			WithPublicPort("http").
			WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}}).
			WithPorts([]radixv1.ComponentPort{
				{Name: "ftp", Port: 21},
				{Name: "ssh", Port: 22},
			})).
		BuildRD()

	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	err := sut.Sync(context.Background())
	s.Require().ErrorContains(err, fmt.Sprintf("public port not found in list of ports for component '%s'", componentName))
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_DeploymentFailed_Upstream_Ports_NotSet() {
	appName, envName, componentName := "anyapp", "qa", "server"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().
			WithName(componentName).
			WithPublicPort("http").
			WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})).
		BuildRD()

	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	err := sut.Sync(context.Background())
	s.Require().ErrorContains(err, fmt.Sprintf("no ports defined for component '%s'", componentName))
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_SecretCreated() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)
	adminGroups, adminUsers := []string{"adm1", "adm2"}, []string{"admUsr1", "admUsr2"}

	rr := utils.NewRegistrationBuilder().WithName(appName).WithAdGroups(adminGroups).WithAdUsers(adminUsers).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})).
		BuildRD()
	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	expectedLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAuxiliaryComponentLabel: componentName, kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType}
	expectedSecretName := utils.GetAuxiliaryComponentSecretName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)
	actualSecrets, _ := s.listSecrets(envNs)
	s.Len(actualSecrets.Items, 1)
	s.Equal(expectedSecretName, actualSecrets.Items[0].Name)
	s.Equal(expectedLabels, actualSecrets.Items[0].Labels)
	s.NotEmpty(actualSecrets.Items[0].Data[defaults.OAuthCookieSecretKeyName])
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_RbacCreated() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)
	adminGroups, adminUsers := []string{"adm1", "adm2"}, []string{"admUsr1", "admUsr2"}
	readerGroups, readerUsers := []string{"rdr1", "rdr2"}, []string{"rdrUsr1", "rdrUsr2"}

	rr := utils.NewRegistrationBuilder().WithName(appName).WithAdGroups(adminGroups).WithAdUsers(adminUsers).WithReaderAdGroups(readerGroups).WithReaderAdUsers(readerUsers).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})).
		BuildRD()
	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	expectedRoles := []string{fmt.Sprintf("radix-app-adm-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)), fmt.Sprintf("radix-app-reader-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix))}
	expectedLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAuxiliaryComponentLabel: componentName, kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType}
	expectedSecretName := utils.GetAuxiliaryComponentSecretName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)

	actualRoles, _ := s.listRoles(envNs)
	s.ElementsMatch(expectedRoles, getRoleNames(actualRoles))

	admRole := getRoleByName(fmt.Sprintf("radix-app-adm-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)), actualRoles)
	s.Equal(expectedLabels, admRole.Labels)
	s.Len(admRole.Rules, 1)
	s.ElementsMatch([]string{""}, admRole.Rules[0].APIGroups)
	s.ElementsMatch([]string{"secrets"}, admRole.Rules[0].Resources)
	s.ElementsMatch([]string{expectedSecretName}, admRole.Rules[0].ResourceNames)
	s.ElementsMatch([]string{"get", "update", "patch", "list", "watch", "delete"}, admRole.Rules[0].Verbs)

	readerRole := getRoleByName(fmt.Sprintf("radix-app-reader-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)), actualRoles)
	s.Equal(expectedLabels, readerRole.Labels)
	s.Len(readerRole.Rules, 1)
	s.ElementsMatch([]string{""}, readerRole.Rules[0].APIGroups)
	s.ElementsMatch([]string{"secrets"}, readerRole.Rules[0].Resources)
	s.ElementsMatch([]string{expectedSecretName}, readerRole.Rules[0].ResourceNames)
	s.ElementsMatch([]string{"get", "list", "watch"}, readerRole.Rules[0].Verbs)

	actualRoleBindings, _ := s.listRoleBindings(envNs)
	s.ElementsMatch(expectedRoles, getRoleBindingNames(actualRoleBindings))

	admRoleBinding := getRoleBindingByName(fmt.Sprintf("radix-app-adm-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)), actualRoleBindings)
	s.Equal(expectedLabels, admRoleBinding.Labels)
	s.Equal(admRole.Name, admRoleBinding.RoleRef.Name)
	expectedSubjects := []rbacv1.Subject{
		{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "adm1"},
		{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "adm2"},
		{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "admUsr1"},
		{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "admUsr2"},
	}
	s.ElementsMatch(expectedSubjects, admRoleBinding.Subjects)

	readerRoleBinding := getRoleBindingByName(fmt.Sprintf("radix-app-reader-%s", utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)), actualRoleBindings)
	s.Equal(expectedLabels, readerRoleBinding.Labels)
	s.Equal(readerRole.Name, readerRoleBinding.RoleRef.Name)
	expectedSubjects = []rbacv1.Subject{
		{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "rdr1"},
		{Kind: rbacv1.GroupKind, APIGroup: rbacv1.GroupName, Name: "rdr2"},
		{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "rdrUsr1"},
		{Kind: rbacv1.UserKind, APIGroup: rbacv1.GroupName, Name: "rdrUsr2"},
	}
	s.ElementsMatch(expectedSubjects, readerRoleBinding.Subjects)
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxySecret_SecretKeysGarbageCollected() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)

	secretName := utils.GetAuxiliaryComponentSecretName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)
	err := s.dynamicClient.Create(
		context.Background(),
		&corev1.Secret{
			Name:      secretName,
			Namespace: envNs,
			Data: map[string][]byte{
				defaults.OAuthRedisPasswordKeyName: []byte("redispassword"),
				defaults.OAuthCookieSecretKeyName:  []byte("cookiesecret"),
				defaults.OAuthClientSecretKeyName:  []byte("clientsecret"),
			},
		})
	s.Require().NoError(err)

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{SessionStoreType: radixv1.SessionStoreRedis}})).
		BuildRD()
	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	// Keep redispassword if sessionstoretype is redis
	actualSecret := &corev1.Secret{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: envNs, Name: secretName}, actualSecret))
	s.Equal(
		map[string][]byte{
			defaults.OAuthRedisPasswordKeyName: []byte("redispassword"),
			defaults.OAuthCookieSecretKeyName:  []byte("cookiesecret"),
			defaults.OAuthClientSecretKeyName:  []byte("clientsecret")},
		actualSecret.Data)

	// Remove redispassword if sessionstoretype is cookie
	rd.Spec.Components[0].Authentication.OAuth2.SessionStoreType = radixv1.SessionStoreCookie
	err = sut.Sync(context.Background())
	s.Require().NoError(err)
	actualSecret = &corev1.Secret{}
	s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: envNs, Name: secretName}, actualSecret))
	s.Equal(
		map[string][]byte{
			defaults.OAuthCookieSecretKeyName: []byte("cookiesecret"),
			defaults.OAuthClientSecretKeyName: []byte("clientsecret")},
		actualSecret.Data)
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxySecret_ExistingSecretMissingKeysGenerated() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)
	secretName := utils.GetAuxiliaryComponentSecretName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)

	type scenario struct {
		existingData       map[string][]byte
		sessionStoreType   radixv1.SessionStoreType
		expectRedisPwd     bool
		expectedClientData []byte
	}
	scenarios := map[string]scenario{
		"nil data generates cookie secret": {
			existingData:     nil,
			sessionStoreType: radixv1.SessionStoreCookie,
		},
		"missing cookie secret is generated and client secret kept": {
			existingData:       map[string][]byte{defaults.OAuthClientSecretKeyName: []byte("clientsecret")},
			sessionStoreType:   radixv1.SessionStoreCookie,
			expectedClientData: []byte("clientsecret"),
		},
		"missing redis password is generated for system managed session store": {
			existingData:     map[string][]byte{defaults.OAuthCookieSecretKeyName: []byte("cookiesecret")},
			sessionStoreType: radixv1.SessionStoreSystemManaged,
			expectRedisPwd:   true,
		},
	}

	for name, ts := range scenarios {
		s.Run(name, func() {
			s.Require().NoError(s.dynamicClient.Create(context.Background(), &corev1.Secret{Name: secretName, Namespace: envNs, Data: ts.existingData}))

			rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
			rd := utils.NewDeploymentBuilder().
				WithAppName(appName).
				WithEnvironment(envName).
				WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{SessionStoreType: ts.sessionStoreType}})).
				BuildRD()
			sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
			s.Require().NoError(sut.Sync(context.Background()))

			actualSecret := &corev1.Secret{}
			s.Require().NoError(s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: envNs, Name: secretName}, actualSecret))
			s.NotEmpty(actualSecret.Data[defaults.OAuthCookieSecretKeyName])
			if cookieSecret, ok := ts.existingData[defaults.OAuthCookieSecretKeyName]; ok {
				s.Equal(cookieSecret, actualSecret.Data[defaults.OAuthCookieSecretKeyName], "existing cookie secret must not be regenerated")
			}
			if ts.expectRedisPwd {
				s.NotEmpty(actualSecret.Data[defaults.OAuthRedisPasswordKeyName])
			} else {
				s.NotContains(actualSecret.Data, defaults.OAuthRedisPasswordKeyName)
			}
			s.Equal(ts.expectedClientData, actualSecret.Data[defaults.OAuthClientSecretKeyName])
			s.Empty(actualSecret.OwnerReferences, "secret must not be owned by the RadixDeployment")
		})
	}
}

func (s *OAuthProxyResourceManagerTestSuite) Test_Sync_OAuthProxy_ServiceCreated() {
	appName, envName, componentName := "anyapp", "qa", "server"
	envNs := utils.GetEnvironmentNamespace(appName, envName)

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	rd := utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(envName).
		WithComponent(utils.NewDeployComponentBuilder().WithName(componentName).WithPublicPort("http").WithPort("http", 8080).WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})).
		BuildRD()
	sut := NewOAuthProxyResourceManager(rd, rr, s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))

	expectedLabels := map[string]string{kube.RadixAppLabel: appName, kube.RadixAuxiliaryComponentLabel: componentName, kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType}
	expectedServiceName := utils.GetAuxOAuthProxyComponentServiceName(componentName)
	actualServices, _ := s.listServices(envNs)
	s.Len(actualServices.Items, 1)
	s.Equal(expectedServiceName, actualServices.Items[0].Name)
	s.Equal(expectedLabels, actualServices.Items[0].Labels)
	expectedOwnerRef := getOwnerReferenceOfDeployment(rd)
	expectedOwnerRef.BlockOwnerDeletion = new(true)
	s.ElementsMatch([]metav1.OwnerReference{expectedOwnerRef}, actualServices.Items[0].OwnerReferences)
	s.Equal(corev1.ServiceTypeClusterIP, actualServices.Items[0].Spec.Type)
	s.Len(actualServices.Items[0].Spec.Ports, 1)
	s.Equal(corev1.ServicePort{Port: defaults.OAuthProxyPortNumber, TargetPort: intstr.FromInt32(defaults.OAuthProxyPortNumber), Protocol: corev1.ProtocolTCP}, actualServices.Items[0].Spec.Ports[0])
}

func (s *OAuthProxyResourceManagerTestSuite) Test_GarbageCollect_ComponentRemoved() {
	const (
		appName = "anyapp"
		envName = "dev"
	)
	var (
		envNamespace = utils.GetEnvironmentNamespace(appName, envName)
	)

	// Fixture
	rr := utils.NewRegistrationBuilder().WithName(appName)
	comp1 := utils.NewDeployComponentBuilder().WithName("c1").WithPort("http", 8000).WithPublicPort("http").WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})
	comp2 := utils.NewDeployComponentBuilder().WithName("c2").WithPort("http", 8000).WithPublicPort("http").WithAuthentication(&radixv1.Authentication{OAuth2: &radixv1.OAuth2{}})
	rd := utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).WithComponents(comp1, comp2)
	sut := NewOAuthProxyResourceManager(rd.BuildRD(), rr.BuildRR(), s.dynamicClient, s.cfg)
	s.Require().NoError(sut.Sync(context.Background()))
	actualDeployments, _ := s.listDeployments(envNamespace)
	s.Require().Len(actualDeployments.Items, 2)
	actualSecrets, _ := s.listSecrets(envNamespace)
	s.Require().Len(actualSecrets.Items, 2)
	actualServices, _ := s.listServices(envNamespace)
	s.Require().Len(actualServices.Items, 2)
	actualRoles, _ := s.listRoles(envNamespace)
	s.Require().Len(actualRoles.Items, 4)
	actualRoleBindings, _ := s.listRoleBindings(envNamespace)
	s.Require().Len(actualRoleBindings.Items, 4)

	// Test garbage collect
	rd = utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment(envName).WithComponents(comp1)
	sut = NewOAuthProxyResourceManager(rd.BuildRD(), rr.BuildRR(), s.dynamicClient, s.cfg)
	s.Require().NoError(sut.GarbageCollect(context.Background()))
	actualDeployments, _ = s.listDeployments(envNamespace)
	s.Len(actualDeployments.Items, 1)
	actualSecrets, _ = s.listSecrets(envNamespace)
	s.Len(actualSecrets.Items, 1)
	actualServices, _ = s.listServices(envNamespace)
	s.Len(actualServices.Items, 1)
	actualRoles, _ = s.listRoles(envNamespace)
	s.Len(actualRoles.Items, 2)
	actualRoleBindings, _ = s.listRoleBindings(envNamespace)
	s.Len(actualRoleBindings.Items, 2)
}

func (*OAuthProxyResourceManagerTestSuite) getEnvVarExist(name string, envvars []corev1.EnvVar) bool {
	for _, envvar := range envvars {
		if envvar.Name == name {
			return true
		}
	}
	return false
}

func (*OAuthProxyResourceManagerTestSuite) getEnvVarValueByName(name string, envvars []corev1.EnvVar) string {
	for _, envvar := range envvars {
		if envvar.Name == name {
			return envvar.Value
		}
	}
	return ""
}

func (*OAuthProxyResourceManagerTestSuite) getEnvVarValueFromByName(name string, envvars []corev1.EnvVar) corev1.EnvVarSource {
	for _, envvar := range envvars {
		if envvar.Name == name && envvar.ValueFrom != nil {
			return *envvar.ValueFrom
		}
	}
	return corev1.EnvVarSource{}
}
