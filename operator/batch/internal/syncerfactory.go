package internal

import (
	"github.com/equinor/radix-operator/pkg/apis/batch"
	"github.com/equinor/radix-operator/pkg/apis/config"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// SyncerFactory defines a factory to create a RadixBatches Syncer
type SyncerFactory interface {
	CreateSyncer(
		dynamicClient client.Client,
		registration *radixv1.RadixRegistration,
		radixBatch *radixv1.RadixBatch,
		config config.Config,
		options ...batch.SyncerOption,
	) batch.Syncer
}

// SyncerFactoryFunc is an adapter that can be used to convert
// a function into a SyncerFactory
type SyncerFactoryFunc func(
	dynamicClient client.Client,
	registration *radixv1.RadixRegistration,
	radixBatch *radixv1.RadixBatch,
	config config.Config,
	options ...batch.SyncerOption,
) batch.Syncer

func (f SyncerFactoryFunc) CreateSyncer(
	dynamicClient client.Client,
	registration *radixv1.RadixRegistration,
	radixBatch *radixv1.RadixBatch,
	config config.Config,
	options ...batch.SyncerOption,
) batch.Syncer {
	return f(dynamicClient, registration, radixBatch, config, options...)
}
