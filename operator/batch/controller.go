package batch

import (
	"context"
	"reflect"

	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/metrics"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/rs/zerolog/log"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/tools/cache"
	ctrlcache "sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	controllerAgentName = "batch-controller"
	crType              = "RadixBatches"
)

// NewController creates a new controller that handles RadixBatches
func NewController(
	ctx context.Context,
	dynamicClient client.Client,
	dynamicCache ctrlcache.Cache,
	handler common.Handler,
) *common.Controller {
	logger := log.With().Str("controller", controllerAgentName).Logger()

	batchInformer, err := dynamicCache.GetInformer(ctx, &radixv1.RadixBatch{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to get deployment informer")
	}
	jobInformer, err := dynamicCache.GetInformer(ctx, &batchv1.Job{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to get deployment informer")
	}

	controller := &common.Controller{
		Name:         controllerAgentName,
		HandlerOf:    crType,
		DynamicCache: dynamicCache,
		WorkQueue:    common.NewRateLimitedWorkQueue(ctx, crType),
		Handler:      handler,
		LockKey:      common.NamespacePartitionKey,
	}

	getRadixBatch := func(ctx context.Context, namespace, name string) (any, error) {
		rb := &radixv1.RadixBatch{}
		if err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, rb); err != nil {
			return nil, err
		}
		return rb, nil
	}

	logger.Info().Msg("Setting up event handlers")
	if _, err := batchInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(cur any) {
			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixBatch informer AddFunc")
			}
			metrics.CustomResourceAdded(crType)
		},
		UpdateFunc: func(old, cur any) {
			oldRadixBatch := old.(*radixv1.RadixBatch)
			newRadixBatch := cur.(*radixv1.RadixBatch)
			if deepEqual(oldRadixBatch, newRadixBatch) {
				logger.Debug().Msgf("RadixBatch object is equal to old for %s. Do nothing", newRadixBatch.GetName())
				metrics.CustomResourceUpdatedButSkipped(crType)
				return
			}
			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixBatch informer UpdateFunc")
			}
		},
		DeleteFunc: func(obj any) {
			// TODO: We don't do any processing of the deleted object, so perhaps we should remove everything except for metrics call
			// Also check if other event handlers have the same noop code
			radixBatch, converted := obj.(*radixv1.RadixBatch)
			if !converted {
				log.Ctx(ctx).Error().Msg("RadixBatch object cast failed during deleted event.")
				return
			}
			key, err := cache.MetaNamespaceKeyFunc(radixBatch)
			if err == nil {
				logger.Debug().Msgf("RadixBatch object deleted event received for %s. Do nothing", key)
			}
			metrics.CustomResourceDeleted(crType)
		},
	}); err != nil {
		panic(err)
	}

	if _, err := jobInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		UpdateFunc: func(oldObj, newObj any) {
			oldMeta := oldObj.(metav1.Object)
			newMeta := newObj.(metav1.Object)
			if oldMeta.GetResourceVersion() == newMeta.GetResourceVersion() {
				return
			}
			controller.HandleObject(ctx, newObj, radixv1.KindRadixBatch, getRadixBatch)
		},
		DeleteFunc: func(obj any) {
			controller.HandleObject(ctx, obj, radixv1.KindRadixBatch, getRadixBatch)
		},
	}); err != nil {
		panic(err)
	}
	return controller
}

func deepEqual(old, new *radixv1.RadixBatch) bool {
	return reflect.DeepEqual(new.Spec, old.Spec)
}
