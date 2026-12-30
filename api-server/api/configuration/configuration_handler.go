package configuration

import (
	"context"
	"maps"
	"slices"

	configurationModels "github.com/equinor/radix-operator/api-server/api/configuration/models"
	"github.com/equinor/radix-operator/pkg/apis/config"
)

type configurationHandler struct {
	cfg config.Config
}

type ConfigurationHandler interface {
	// Init Constructor
	GetClusterConfiguration(ctx context.Context) (configurationModels.ClusterConfiguration, error)
}

// NewConfigurationHandler Constructor
func NewConfigurationHandler(config config.Config) ConfigurationHandler {
	return &configurationHandler{
		cfg: config,
	}
}

func (h *configurationHandler) GetClusterConfiguration(ctx context.Context) (configurationModels.ClusterConfiguration, error) {
	return configurationModels.ClusterConfiguration{
		ClusterEgressIps:   h.cfg.ApiServer.ClusterEgressIps,
		ClusterOidcIssuers: h.cfg.ApiServer.ClusterOidcIssuers,
		DNSZone:            h.cfg.Common.DNSZone,
		ClusterName:        h.cfg.Common.ClusterName,
		Runtime:            buildRuntimeConfiguration(h.cfg.Runtime),
	}, nil
}

func buildRuntimeConfiguration(runtime config.RuntimeConfig) configurationModels.RuntimeConfiguration {
	// Lists are initialized as non-nil to be serialized as empty lists instead of null
	architectures := slices.AppendSeq([]string{}, maps.Keys(runtime.Architectures))
	slices.Sort(architectures)

	nodeTypes := make([]configurationModels.NodeType, 0, len(runtime.NodeTypes))
	for _, name := range slices.Sorted(maps.Keys(runtime.NodeTypes)) {
		nodeType := runtime.NodeTypes[name]
		nodeTypes = append(nodeTypes, configurationModels.NodeType{
			Name:         name,
			Architecture: nodeType.Architecture,
			Description:  nodeType.Description,
		})
	}

	return configurationModels.RuntimeConfiguration{
		DefaultArchitecture: runtime.DefaultArchitecture,
		Architectures:       architectures,
		NodeTypes:           nodeTypes,
	}
}
