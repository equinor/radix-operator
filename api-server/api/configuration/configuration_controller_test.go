package configuration_test

import (
	"encoding/json"
	"net/http"
	"testing"

	"github.com/equinor/radix-operator/api-server/api/configuration"
	configurationModels "github.com/equinor/radix-operator/api-server/api/configuration/models"
	controllertest "github.com/equinor/radix-operator/api-server/api/test"
	authnmock "github.com/equinor/radix-operator/api-server/api/utils/token/mock"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"go.uber.org/mock/gomock"
	"sigs.k8s.io/yaml"
)

func TestGetSettings_Authenticated(t *testing.T) {

	cfg := config.Config{
		Common: config.CommonConfig{
			DNSZone:     "example.com",
			ClusterName: "test-cluster",
		},
		ApiServer: config.ApiServerConfig{
			ClusterEgressIps:   []string{"1.2.3.4"},
			ClusterOidcIssuers: []string{"https://issuer.example.com"},
		},
	}

	// Setup
	controllerTestUtils := setupTest(t, cfg, true)
	responseChannel := controllerTestUtils.ExecuteRequest("GET", "/api/v1/configuration")
	response := <-responseChannel

	settings := configurationModels.ClusterConfiguration{}
	err := controllertest.GetResponseBody(response, &settings)
	require.NoError(t, err)

	assert.Equal(t, cfg.Common.DNSZone, settings.DNSZone)
	assert.Equal(t, cfg.Common.ClusterName, settings.ClusterName)
	assert.Equal(t, cfg.ApiServer.ClusterEgressIps, settings.ClusterEgressIps)
	assert.Equal(t, cfg.ApiServer.ClusterOidcIssuers, settings.ClusterOidcIssuers)
}

func TestGetSettings_Runtime(t *testing.T) {
	type scenario struct {
		runtimeYaml  string
		expectedJSON string
	}

	scenarios := map[string]scenario{
		"architectures and node types are sorted and node types only expose name, architecture and description": {
			runtimeYaml: `
defaultArchitecture: amd64
architectures:
  arm64: {}
  amd64:
    jobTemplate:
      spec:
        nodeSelector:
          kubernetes.io/arch: amd64
nodeTypes:
  gpu-nvidia-v1:
    description: Nvidia GPU node
    architecture: amd64
    workloadTemplate:
      spec:
        nodeSelector:
          kubernetes.io/arch: amd64
  memory-optimized-v1:
    architecture: arm64
`,
			expectedJSON: `{
				"defaultArchitecture": "amd64",
				"architectures": ["amd64", "arm64"],
				"nodeTypes": [
					{"name": "gpu-nvidia-v1", "architecture": "amd64", "description": "Nvidia GPU node"},
					{"name": "memory-optimized-v1", "architecture": "arm64", "description": ""}
				]
			}`,
		},
		"unconfigured runtime returns empty values instead of null": {
			runtimeYaml:  `{}`,
			expectedJSON: `{"defaultArchitecture": "", "architectures": [], "nodeTypes": []}`,
		},
	}

	for name, ts := range scenarios {
		t.Run(name, func(t *testing.T) {
			var cfg config.Config
			require.NoError(t, yaml.Unmarshal([]byte(ts.runtimeYaml), &cfg.Runtime))

			controllerTestUtils := setupTest(t, cfg, true)
			response := <-controllerTestUtils.ExecuteRequest("GET", "/api/v1/configuration")
			require.Equal(t, http.StatusOK, response.Code)

			var body struct {
				Runtime json.RawMessage `json:"runtime"`
			}
			require.NoError(t, controllertest.GetResponseBody(response, &body))
			assert.JSONEq(t, ts.expectedJSON, string(body.Runtime))
		})
	}
}

func TestGetSettings_NotAuthenticated(t *testing.T) {

	cfg := config.Config{}

	// Setup
	controllerTestUtils := setupTest(t, cfg, false)
	responseChannel := controllerTestUtils.ExecuteRequest("GET", "/api/v1/configuration")
	response := <-responseChannel

	assert.Equal(t, 403, response.Code)
}

func setupTest(t *testing.T, cfg config.Config, authenticated bool) *controllertest.TestUtils {
	mockValidator := authnmock.NewMockValidatorInterface(gomock.NewController(t))
	mockValidator.EXPECT().ValidateToken(gomock.Any(), gomock.Any()).AnyTimes().Return(controllertest.NewTestPrincipal(authenticated), nil)

	// controllerTestUtils is used for issuing HTTP request and processing responses
	configurationControllerTestUtils := controllertest.NewTestUtils(nil, nil, nil, nil, nil, nil, mockValidator, configuration.NewConfigurationController(configuration.NewConfigurationHandler(cfg)))

	return &configurationControllerTestUtils
}
