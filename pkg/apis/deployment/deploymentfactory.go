package deployment

import (
	"github.com/equinor/radix-operator/pkg/apis/config"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// DeploymentSyncerFactoryFunc is an adapter that can be used to convert
// a function into a DeploymentSyncerFactory
type DeploymentSyncerFactoryFunc func(
	dynamicClient client.Client,
	registration *v1.RadixRegistration,
	radixDeployment *v1.RadixDeployment,
	auxResourceManagers []AuxiliaryResourceManager,
	config config.Config,
) DeploymentSyncer

func (f DeploymentSyncerFactoryFunc) CreateDeploymentSyncer(
	dynamicClient client.Client,
	registration *v1.RadixRegistration,
	radixDeployment *v1.RadixDeployment,
	auxResourceManagers []AuxiliaryResourceManager,
	config config.Config,
) DeploymentSyncer {
	return f(dynamicClient, registration, radixDeployment, auxResourceManagers, config)
}

// DeploymentSyncerFactory defines a factory to create a DeploymentSyncer
type DeploymentSyncerFactory interface {
	CreateDeploymentSyncer(
		dynamicClient client.Client,
		registration *v1.RadixRegistration,
		radixDeployment *v1.RadixDeployment,
		auxResourceManagers []AuxiliaryResourceManager,
		config config.Config,
	) DeploymentSyncer
}
