package config_test

import (
	"net/url"
	"strings"
	"testing"
	"time"

	_ "embed"

	"github.com/equinor/radix-operator/pkg/apis/config"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/scheme"
	"github.com/equinor/radix-operator/pkg/apis/utils/configcodec"
	"github.com/rs/zerolog/log"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/tektoncd/pipeline/pkg/apis/pipeline/pod"

	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client/fake"
	"sigs.k8s.io/yaml"
)

//go:embed testdata/config-happypath.yaml
var configHappyYaml string

//go:embed testdata/config-missing-required.yaml
var configMissingRequiredYaml string

type MutateConfigFunc func(*config.Config)

func mutateConfig(t *testing.T, mutate func(*config.Config)) string {
	t.Helper()
	var cfg config.Config
	require.NoError(t, configcodec.Decode([]byte(configHappyYaml), &cfg))

	mutate(&cfg)

	configYaml, err := configcodec.Encode(&cfg)
	require.NoError(t, err)

	return string(configYaml)
}

func TestParse_HappyPath(t *testing.T) {
	var cfg = &config.Config{}
	err := configcodec.Decode([]byte(configHappyYaml), cfg)
	require.NoError(t, err)

	expected := &config.Config{
		Common: config.CommonConfig{
			DNSZone:                    "dev.local.radix.equinor.com",
			ClusterName:                "test-cluster",
			ClusterType:                "development",
			AppAliasBaseURL:            "app.dev.radix.equinor.com",
			ExternalRegistryAuthSecret: "anyExternalAuth",
			OAuth2Proxy: config.OAuth2ProxyConfig{
				ProxyDefaults: v1.OAuth2{
					Scope:                  "openid profile email",
					ProxyPrefix:            "/oauth2",
					SetXAuthRequestHeaders: new(false),
					SetAuthorizationHeader: new(false),
					SessionStoreType:       v1.SessionStoreCookie,
					Cookie: &v1.OAuth2Cookie{
						Name:     "_oauth2_proxy",
						Expire:   "168h0m0s",
						Refresh:  "60m0s",
						SameSite: v1.SameSiteLax,
					},
					OIDC: &v1.OAuth2OIDC{
						IssuerURL:     "https://issuer.com",
						SkipDiscovery: new(false),
					},
				},
			},
			CertificateAutomation: config.CertificateAutomationConfig{
				DefaultIssuer: "digicert",
				Issuers: map[string]config.CertificateIssuerConfig{
					"digicert": {
						ClusterIssuerName: "digicert-http01-gateway",
						RenewBefore:       768 * time.Hour,
						Duration:          2160 * time.Hour,
					},
					"letsencrypt": {
						ClusterIssuerName: "letsencrypt-http01",
						RenewBefore:       768 * time.Hour,
						Duration:          2160 * time.Hour,
					},
				},
			},
		},
		Runtime: config.RuntimeConfig{
			DefaultArchitecture: "amd64",
			Architectures: map[string]config.ArchitectureSpec{
				"amd64": {
					BuilderTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{
								"kubernetes.io/arch": "amd64-builder",
								"kubernetes.io/os":   "linux",
							},
						},
					},
					JobTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{
								"kubernetes.io/arch": "amd64-job",
								"kubernetes.io/os":   "linux",
							},
						},
					},
					ComponentTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{
								"kubernetes.io/arch": "amd64-component",
								"kubernetes.io/os":   "linux",
							},
						},
					},
				},
				"arm64": {
					BuilderTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{
								"kubernetes.io/arch": "arm64",
								"kubernetes.io/os":   "linux",
							},
						},
					},
				},
			},
			NodeTypes: map[string]config.NodeTypeConfig{
				"gpu-nvidia-v0": {
					Description:  "Nvidia GPU node 0",
					Architecture: "amd64",
					WorkloadTemplate: corev1.PodTemplateSpec{
						Spec: corev1.PodSpec{
							NodeSelector: map[string]string{
								"kubernetes.io/arch": "amd64",
								"kubernetes.io/os":   "linux",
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
								Name:  "session-store",
								Image: "docker.io/redis:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1001)),
						},
						Containers: []corev1.Container{
							{
								Name:  "session-store",
								Image: "docker.io/redis:v8.6.0",
							},
						},
					},
				},
			},
			Oauth2ProxyTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "proxy",
								Image: "quay.io/oauth2-proxy/oauth2-proxy:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1001)),
						},
						Containers: []corev1.Container{
							{
								Name:  "proxy",
								Image: "quay.io/oauth2-proxy/oauth2-proxy:v7.15.0",
							},
						},
					},
				},
			},
			PipelineRunnerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "radix-pipeline",
								Image: "ghcr.io/equinor/radix/pipeline:1.0.0",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "radix-pipeline",
								Image: "ghcr.io/equinor/radix/pipeline:1.2.0",
							},
						},
					},
				},
			},
			JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "scheduler",
								Image: "ghcr.io/equinor/radix/job-scheduler:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "scheduler",
								Image: "ghcr.io/equinor/radix/job-scheduler:1.2.0",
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
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "aux",
								Image: "docker.io/bash:5.3.20-alpine3.24",
							},
						},
					},
				},
			},
			ComponentTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "component",
								Image: "docker.io/bash:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "component",
								Image: "docker.io/bash:5.3.20-alpine3.24",
							},
						},
					},
				},
			},
			JobTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "job",
								Image: "docker.io/job:latest",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "job",
								Image: "docker.io/job:5.3.20-alpine3.24",
							},
						},
					},
				},
			},
			PipelineBuilderTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							{
								Name:  "build",
								Image: "ghcr.io/equinor/radix/builder:1.0.0",
							},
						},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						AutomountServiceAccountToken: new(false),
						SecurityContext: &corev1.PodSecurityContext{
							RunAsUser: new(int64(1000)),
						},
						Containers: []corev1.Container{
							{
								Name:  "build",
								Image: "ghcr.io/equinor/radix/builder:1.2.0",
							},
						},
					},
				},
			},
			TektonPodTemplate: config.RuntimeBaseOverlayTektonPodConfig{
				Base: pod.Template{
					AutomountServiceAccountToken: new(false),
					SecurityContext: &corev1.PodSecurityContext{
						RunAsNonRoot: new(true),
					},
				},
				Overlay: pod.Template{
					NodeSelector: map[string]string{
						"kubernetes.io/arch": "amd64-tekton",
						"kubernetes.io/os":   "linux",
					},
				},
			},
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry:      "any.registry.com",
			CacheContainerRegistry: "app.registry.com",
		},

		Operator: config.OperatorConfig{
			MetricsPort:                       9000,
			LogLevel:                          "info",
			LogPrettyPrint:                    true,
			UseProfiler:                       false,
			RegistrationControllerThreads:     1,
			ApplicationControllerThreads:      2,
			EnvironmentControllerThreads:      3,
			DeploymentControllerThreads:       4,
			JobControllerThreads:              5,
			AlertControllerThreads:            6,
			KubeClientRateLimitBurst:          100,
			KubeClientRateLimitQPS:            50.5,
			ReadinessProbeInitialDelaySeconds: 5,
			ReadinessProbePeriodSeconds:       10,

			DeploymentHistoryLimit: 10,

			DefaultRollingUpdateMaxUnavailable: "25%",
			DefaultRollingUpdateMaxSurge:       "35%",

			DefaultAppAdminGroups: []string{"default-app-admin-group1", "default-app-admin-group2"},

			PodSecurityStandard: config.PodSecurityStandardConfig{
				AppNamespace: config.PodSecurityStandardPolicyConfig{
					Enforce: config.PodSecurityStandardModeConfig{
						Level:   "app-enforce-level",
						Version: "app-enforce-version",
					},
					Audit: config.PodSecurityStandardModeConfig{
						Level:   "app-audit-level",
						Version: "app-audit-version",
					},
					Warn: config.PodSecurityStandardModeConfig{
						Level:   "app-warn-level",
						Version: "app-warn-version",
					},
				},
				EnvNamespace: config.PodSecurityStandardPolicyConfig{
					Enforce: config.PodSecurityStandardModeConfig{
						Level:   "env-enforce-level",
						Version: "env-enforce-version",
					},
					Audit: config.PodSecurityStandardModeConfig{
						Level:   "env-audit-level",
						Version: "env-audit-version",
					},
					Warn: config.PodSecurityStandardModeConfig{
						Level:   "env-warn-level",
						Version: "env-warn-version",
					},
				},
			},
			BatchSafeToRestartJobThreshold: 1234,
			AzureKeyVaultTenantID:          "any-tenant-id",
			KubernetesAPIPort:              443,
			Gateway: config.GatewayConfig{
				Name:        "gateway",
				Namespace:   "istio-system",
				SectionName: "https",
			},
			OrphanedEnvironmentsRetentionPeriod: 720 * time.Hour,
			OrphanedEnvironmentsCleanupCron:     "0 0 * * *",
			PipelineJobsHistoryLimit:            5,
			PipelineJobsHistoryPeriodLimit:      720 * time.Hour,
			JobPerEnvironmentHistoryLimit:       10,
		},
		Webhook: config.WebhookConfig{
			LogLevel:                 "info",
			LogPrettyPrint:           false,
			Port:                     9443,
			MetricsPort:              9000,
			HealthPort:               9440,
			RequireGroups:            true,
			RequireConfigurationItem: true,
			ReservedDNSAppAliases: map[string]string{
				"canary":   "radix-canary-golang",
				"console":  "radix-web-console",
				"cost-api": "radix-cost-allocation-api",
				"www":      "radix-public-site",
			},
			ReservedDNSAliases:                 []string{"grafana", "prometheus", "app", "playground", "dev", "api", "webhook"},
			SecretName:                         "radix-webhook-certs",
			SecretNamespace:                    "default",
			DisableCertRotation:                false,
			DNSName:                            "radix-webhook.example.svc",
			CAName:                             "radix-webhook-ca",
			CAOrganization:                     "Radix Webhook CA",
			CertsDir:                           "/run/certs",
			ExtraDNSNames:                      []string{"helloworld.example.svc"},
			ValidatingWebhookConfigurationName: "radix-webhook-configuration",
			AllowedCloneURLs:                   []string{"git@github.com:my-org/", "git@github.com:someone/some-repo.git"},
		},
		ApiServer: config.ApiServerConfig{
			Port:               3002,
			MetricsPort:        9090,
			UseProfiler:        true,
			LogLevel:           "info",
			LogPrettyPrint:     true,
			ClusterEgressIps:   []string{"IP1", "IP2", "IP3"},
			ClusterOidcIssuers: []string{"Issuer1", "Issuer2", "Issuer3"},
			Authenticators: map[string]config.OidcAuthenticatorConfig{
				"azure": {
					Issuer:   MustParseUrl("https://fakeissuer.com"),
					Audience: "fakeAudience",
				},
				"kubernetes": {
					Issuer:   MustParseUrl("https://fakeissuer.com"),
					Audience: "fakeAudience",
				},
			},
			PrometheusUrl: MustParseUrl("https://prometheus.example.com"),
			PodNamespace:  "fakePodNamespace",
		},
	}

	assert.Equal(t, expected, cfg)
}

func TestParse_EnvOverride(t *testing.T) {
	t.Setenv("RADIXCONFIG_OPERATOR_LOGLEVEL", "debug")
	var cfg config.Config
	err := configcodec.Decode([]byte(configHappyYaml), &cfg)

	require.NoError(t, err)
	assert.Equal(t, "debug", cfg.Operator.LogLevel)
}

func TestParse_EnvOverrideAuthenticatorByKey(t *testing.T) {
	t.Setenv("RADIXCONFIG_APISERVER_AUTHENTICATORS_AZURE_AUDIENCE", "overriddenAudience")

	var cfg config.Config
	err := configcodec.Decode([]byte(configHappyYaml), &cfg)

	require.NoError(t, err)
	assert.Equal(t, "overriddenAudience", cfg.ApiServer.Authenticators["azure"].Audience)
}

func TestParse_EnvMacro(t *testing.T) {
	t.Setenv("TEST_KUBERNETES_API_PORT", "6443")

	configYaml := []byte(strings.ReplaceAll(configHappyYaml, "kubernetesAPIPort: 443", `kubernetesAPIPort: $__env(TEST_KUBERNETES_API_PORT)`))

	var cfg config.Config
	err := configcodec.Decode(configYaml, &cfg)

	require.NoError(t, err)
	assert.Equal(t, int32(6443), cfg.Operator.KubernetesAPIPort)
}

func TestParse_AuthenticatorsValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"one entry should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.ApiServer.Authenticators = map[string]config.OidcAuthenticatorConfig{
					"azure": {
						Issuer:   MustParseUrl("https://fakeissuer.com"),
						Audience: "fakeAudience",
					},
				}
			},
		},
		"nil entry should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.ApiServer.Authenticators = nil
			},
			expectedError: `field "ApiServer.Authenticators" did not pass validation expression`,
		},
		"zero entries should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.ApiServer.Authenticators = map[string]config.OidcAuthenticatorConfig{}
			},
			expectedError: `field "ApiServer.Authenticators" did not pass validation expression`,
		},
		"authenticator without issuer should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.ApiServer.Authenticators = map[string]config.OidcAuthenticatorConfig{
					"azure": {Audience: "fakeAudience"},
				}
			},
			expectedError: `field "ApiServer.Authenticators[azure].Issuer" is required but not set`,
		},
		"authenticator without audience should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.ApiServer.Authenticators = map[string]config.OidcAuthenticatorConfig{
					"azure": {Issuer: MustParseUrl("https://fakeissuer.com")},
				}
			},
			expectedError: `field "ApiServer.Authenticators[azure].Audience" is required but not set`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)
			if test.expectedError == "" {
				require.NoError(t, err)
				return
			}

			require.Error(t, err)
			assert.ErrorContains(t, err, test.expectedError)
			assert.Empty(t, cfg)
		})
	}
}

// Only slice fields are comma separated, a scalar keeps the value as it is.
func TestParse_EnvOverrideDoesNotSplitStrings(t *testing.T) {
	t.Setenv("RADIXCONFIG_OPERATOR_LOGLEVEL", "debug,info")

	var cfg config.Config
	err := configcodec.Decode([]byte(configHappyYaml), &cfg)

	require.NoError(t, err)
	assert.Equal(t, "debug,info", cfg.Operator.LogLevel)
}
func TestParse_RequiredFieldFromEnvOverride(t *testing.T) {
	t.Setenv("RADIXCONFIG_COMMON_CLUSTERNAME", "env-cluster")
	configYamlStr := []byte(strings.ReplaceAll(configHappyYaml, "  clusterName: test-cluster\n", ""))

	var cfg config.Config
	err := configcodec.Decode(configYamlStr, &cfg)

	require.NoError(t, err)
	assert.Equal(t, "env-cluster", cfg.Common.ClusterName)
}

// A field without an env tag is overridden by the uppercased field path, with dots replaced by underscores.
func TestParse_EnvOverrideFromFieldPath(t *testing.T) {
	t.Setenv("RADIXCONFIG_COMMON_OAUTH2PROXY_PROXYDEFAULTS_SCOPE", "openid email")
	t.Setenv("RADIXCONFIG_COMMON_OAUTH2PROXY_PROXYDEFAULTS_COOKIE_NAME", "_custom_cookie")

	var cfg config.Config
	err := configcodec.Decode([]byte(configHappyYaml), &cfg)

	require.NoError(t, err)
	assert.Equal(t, "openid email", cfg.Common.OAuth2Proxy.ProxyDefaults.Scope)
	require.NotNil(t, cfg.Common.OAuth2Proxy.ProxyDefaults.Cookie)
	assert.Equal(t, "_custom_cookie", cfg.Common.OAuth2Proxy.ProxyDefaults.Cookie.Name)
}

func TestParse_EnvTagTakesPrecedenceOverFieldPath(t *testing.T) {
	t.Setenv("RADIXCONFIG_COMMON_CLUSTERNAME", "env-cluster")

	var cfg config.Config
	err := configcodec.Decode([]byte(configHappyYaml), &cfg)

	require.NoError(t, err)
	assert.Equal(t, "env-cluster", cfg.Common.ClusterName)
}

func TestParse_MissingRequiredField(t *testing.T) {
	var cfg config.Config
	err := configcodec.Decode([]byte(configMissingRequiredYaml), &cfg)

	require.Error(t, err)
	assert.Empty(t, cfg)
}

func TestParse_DeploymentHistoryLimitValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"below 3 should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.DeploymentHistoryLimit = 2
			},
			expectedError: `failed to validate config: field "Operator.DeploymentHistoryLimit" did not pass validation expression`,
		},
		"equal to 3 should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.DeploymentHistoryLimit = 3
			},
			expectedError: ``,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			} else {
				require.Error(t, err)
				assert.Empty(t, cfg)
				assert.ErrorContains(t, err, test.expectedError)
			}
		})
	}

}

func TestParse_JobPerEnvironmentHistoryLimitValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"below 3 should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.JobPerEnvironmentHistoryLimit = 2
			},
			expectedError: `failed to validate config: field "Operator.JobPerEnvironmentHistoryLimit" did not pass validation expression`,
		},
		"equal to 3 should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.JobPerEnvironmentHistoryLimit = 3
			},
			expectedError: ``,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			} else {
				require.Error(t, err)
				assert.Empty(t, cfg)
				assert.ErrorContains(t, err, test.expectedError)
			}
		})
	}
}
func TestParse_OrphanedEnvironmentsValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"below 5 minutes should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.OrphanedEnvironmentsRetentionPeriod = 4 * time.Minute
			},
			expectedError: `failed to validate config: field "Operator.OrphanedEnvironmentsRetentionPeriod" did not pass validation expression`,
		},
		"equal to 5 minutes should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.OrphanedEnvironmentsRetentionPeriod = 5 * time.Minute
			},
			expectedError: ``,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			} else {
				require.Error(t, err)
				assert.Empty(t, cfg)
				assert.ErrorContains(t, err, test.expectedError)
			}
		})
	}

}

func TestParse_RuntimeDefaultArchitectureValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"defined architecture should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = "arm64"
			},
		},
		"empty default architecture should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = ""
			},
		},
		"empty architectures and empty default architecture should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = ""
				cfg.Runtime.Architectures = map[string]config.ArchitectureSpec{}
				cfg.Runtime.NodeTypes = nil
			},
		},
		"undefined architecture should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = "s390x"
			},
			expectedError: `failed to validate config: field "Runtime.DefaultArchitecture" did not pass validation expression`,
		},
		"architecture matching node type name should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = "gpu-nvidia-v1"
			},
			expectedError: `failed to validate config: field "Runtime.DefaultArchitecture" did not pass validation expression`,
		},
		"defined default architecture with empty architectures should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.Architectures = map[string]config.ArchitectureSpec{}
				cfg.Runtime.NodeTypes = nil
			},
			expectedError: `failed to validate config: field "Runtime.DefaultArchitecture" did not pass validation expression`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Empty(t, cfg)
			assert.ErrorContains(t, err, test.expectedError)
		})
	}
}

func TestParse_RuntimeNodeTypesArchitectureValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"defined architecture should pass": {
			mutateConfig: func(cfg *config.Config) {
				nt := cfg.Runtime.NodeTypes["gpu-nvidia-v1"]
				nt.Architecture = "arm64"
				cfg.Runtime.NodeTypes["gpu-nvidia-v1"] = nt
			},
		},
		"undefined architecture should fail": {
			mutateConfig: func(cfg *config.Config) {
				nt := cfg.Runtime.NodeTypes["gpu-nvidia-v1"]
				nt.Architecture = "s390x"
				cfg.Runtime.NodeTypes["gpu-nvidia-v1"] = nt
			},
			expectedError: `failed to validate config: field "Runtime.NodeTypes[gpu-nvidia-v1].Architecture" did not pass validation expression`,
		},
		"missing architecture should fail": {
			mutateConfig: func(cfg *config.Config) {
				nt := cfg.Runtime.NodeTypes["gpu-nvidia-v1"]
				nt.Architecture = ""
				cfg.Runtime.NodeTypes["gpu-nvidia-v1"] = nt
			},
			expectedError: `failed to validate config: field "Runtime.NodeTypes[gpu-nvidia-v1].Architecture" is required but not set`,
		},
		"node type architecture with empty architectures should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = ""
				cfg.Runtime.Architectures = map[string]config.ArchitectureSpec{}
				cfg.Runtime.NodeTypes = map[string]config.NodeTypeConfig{
					"gpu-nvidia-v1": {
						Architecture: "amd64",
					},
				}
			},
			expectedError: `failed to validate config: field "Runtime.NodeTypes[gpu-nvidia-v1].Architecture" did not pass validation expression`,
		},
		"node type architecture not matching configured architectures should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Runtime.DefaultArchitecture = "arm64"
				cfg.Runtime.Architectures = map[string]config.ArchitectureSpec{
					"arm64": {},
					"amd64": {},
				}
				cfg.Runtime.NodeTypes = map[string]config.NodeTypeConfig{
					"gpu-nvidia-v1": {
						Architecture: "s390x",
					},
				}
			},
			expectedError: `failed to validate config: field "Runtime.NodeTypes[gpu-nvidia-v1].Architecture" did not pass validation expression`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Empty(t, cfg)
			assert.ErrorContains(t, err, test.expectedError)
		})
	}
}

func TestParse_RuntimeTemplatesBaseRequiredValidation(t *testing.T) {
	tests := map[string]struct {
		templateKey   string
		expectedError string
	}{
		"missing PipelineBuilderTemplate.Base should fail": {
			templateKey:   "pipelineBuilderTemplate",
			expectedError: `failed to validate config: field "Runtime.PipelineBuilderTemplate.Base" is required but not set`,
		},
		"missing ComponentTemplate.Base should fail": {
			templateKey:   "componentTemplate",
			expectedError: `failed to validate config: field "Runtime.ComponentTemplate.Base" is required but not set`,
		},
		"missing JobTemplate.Base should fail": {
			templateKey:   "jobTemplate",
			expectedError: `failed to validate config: field "Runtime.JobTemplate.Base" is required but not set`,
		},
		"missing TektonPodTemplate.Base should fail": {
			templateKey:   "tektonPodTemplate",
			expectedError: `failed to validate config: field "Runtime.TektonPodTemplate.Base" is required but not set`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			var raw map[string]any
			require.NoError(t, yaml.Unmarshal([]byte(configHappyYaml), &raw))
			runtimeMap, ok := raw["runtime"].(map[string]any)
			require.True(t, ok)
			templateMap, ok := runtimeMap[test.templateKey].(map[string]any)
			require.True(t, ok)
			delete(templateMap, "base")

			configYaml, err := yaml.Marshal(raw)
			require.NoError(t, err)

			var cfg config.Config
			err = configcodec.Decode(configYaml, &cfg)

			require.Error(t, err)
			assert.Empty(t, cfg)
			assert.ErrorContains(t, err, test.expectedError)
		})
	}
}

func TestParse_CertificateAutomationDefaultIssuerValidation(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"default issuer defined in issuers should pass": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Common.CertificateAutomation.DefaultIssuer = "letsencrypt"
			},
			expectedError: ``,
		},
		"default issuer not defined in issuers should fail": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Common.CertificateAutomation.DefaultIssuer = "nonexisting"
			},
			expectedError: `failed to validate config: field "Common.CertificateAutomation.DefaultIssuer" did not pass validation expression`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			if test.expectedError == "" {
				require.NoError(t, err)
				return
			}
			require.Error(t, err)
			assert.Empty(t, cfg)
			assert.ErrorContains(t, err, test.expectedError)
		})
	}
}

func TestParse_RequiredStructMustNotBeZero(t *testing.T) {
	configYaml := []byte(mutateConfig(t, func(cfg *config.Config) {
		cfg.Operator.Gateway = config.GatewayConfig{}
	}))
	var cfg config.Config
	err := configcodec.Decode(configYaml, &cfg)

	require.Error(t, err)
	assert.ErrorContains(t, err, `field "Operator.Gateway" is required but not set`)
}

func TestParse_FieldValidator(t *testing.T) {
	tests := map[string]struct {
		mutateConfig  MutateConfigFunc
		expectedError string
	}{
		"deployment history limit must be at least 3": {
			mutateConfig: func(cfg *config.Config) {
				cfg.Operator.DeploymentHistoryLimit = 2
			},
			expectedError: `failed to validate config: field "Operator.DeploymentHistoryLimit" did not pass validation expression`,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			configYaml := []byte(mutateConfig(t, test.mutateConfig))

			var cfg config.Config
			err := configcodec.Decode(configYaml, &cfg)

			require.Error(t, err)
			assert.Empty(t, cfg)
			assert.ErrorContains(t, err, test.expectedError)
		})
	}
}

func TestEnvConfigMapReader(t *testing.T) {

	tests := map[string]struct {
		env       map[string]string
		configMap *corev1.ConfigMap
		expectErr bool
	}{
		"defaults are used when env vars are not set": {
			configMap: &corev1.ConfigMap{
				Name: "radix-common-config", Namespace: "default",
				Data: map[string]string{"configYaml": configHappyYaml},
			},
		},
		"env vars select namespace, name and key": {
			env: map[string]string{
				"POD_NAMESPACE":            "radix-system",
				"RADIX_COMMON_CONFIG_NAME": "custom-config",
				"RADIX_COMMON_CONFIG_KEY":  "customKey",
			},
			configMap: &corev1.ConfigMap{
				Name: "custom-config", Namespace: "radix-system",
				Data: map[string]string{"customKey": configHappyYaml},
			},
		},
		"configmap not found": {
			configMap: &corev1.ConfigMap{
				Name: "other-config", Namespace: "default",
				Data: map[string]string{"configYaml": configHappyYaml},
			},
			expectErr: true,
		},
		"key not found in configmap": {
			configMap: &corev1.ConfigMap{
				Name: "radix-common-config", Namespace: "default",
				Data: map[string]string{"someOtherKey": configHappyYaml},
			},
			expectErr: true,
		},
	}

	for name, test := range tests {
		t.Run(name, func(t *testing.T) {
			for k, v := range test.env {
				t.Setenv(k, v)
			}
			client := fake.NewClientBuilder().WithScheme(scheme.NewScheme()).WithObjects(test.configMap).Build()

			reader, err := config.EnvConfigMapReader(t.Context(), client)
			if test.expectErr {
				require.Error(t, err)
				assert.Empty(t, reader)
				return
			}
			require.NoError(t, err)

			var cfg config.Config
			err = configcodec.Decode([]byte(reader), &cfg)
			require.NoError(t, err)
			assert.Equal(t, "test-cluster", cfg.Common.ClusterName)
			assert.Equal(t, "info", cfg.Operator.LogLevel)
		})
	}
}

func MustParseUrl(u string) url.URL {
	x, err := url.Parse(u)
	if err != nil {
		log.Fatal().Err(err).Msg("Failed to parse url")
	}
	return *x
}

// func podTemplateWithNodeSelector(selector map[string]string) corev1.PodTemplateSpec {
// 	return corev1.PodTemplateSpec{Spec: corev1.PodSpec{NodeSelector: selector}}
// }
