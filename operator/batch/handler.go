package batch

import (
	"context"

	"github.com/equinor/radix-operator/operator/batch/internal"
	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/batch"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/rs/zerolog/log"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

var _ common.Handler = &handler{}

// HandlerConfigOption defines a configuration function used for additional configuration of handler
type HandlerConfigOption func(*handler)

// WithSyncerFactory configures the SyncerFactory for the handler
func WithSyncerFactory(factory internal.SyncerFactory) HandlerConfigOption {
	return func(h *handler) {
		h.syncerFactory = factory
	}
}

type handler struct {
	dynamicClient client.Client
	syncerFactory internal.SyncerFactory
	events        common.SyncEventRecorder
	config        config.Config
}

func NewHandler(
	dynamicClient client.Client,
	eventRecorder record.EventRecorder,
	config config.Config,
	options ...HandlerConfigOption) common.Handler {

	h := &handler{
		dynamicClient: dynamicClient,
		syncerFactory: internal.SyncerFactoryFunc(batch.NewSyncer),
		events:        common.NewSyncEventRecorder(eventRecorder),
		config:        config,
	}

	for _, option := range options {
		option(h)
	}

	return h
}

func (h *handler) Sync(ctx context.Context, namespace, name string) error {
	radixBatch := &radixv1.RadixBatch{}
	err := h.dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, radixBatch)
	if err != nil {
		// The resource may no longer exist, in which case we stop
		// processing.
		if errors.IsNotFound(err) {
			log.Ctx(ctx).Info().Msgf("RadixBatch %s/%s in work queue no longer exists", namespace, name)
			return nil
		}

		return err
	}

	appName, found := radixBatch.Labels[kube.RadixAppLabel]
	if !found {
		log.Ctx(ctx).Debug().Msgf("App name for radixbatch %s is not found", radixBatch.Name)
		return nil
	}

	radixRegistration := &radixv1.RadixRegistration{}
	err = h.dynamicClient.Get(ctx, client.ObjectKey{Name: appName}, radixRegistration)
	if err != nil {
		// The Registration resource may no longer exist, in which case we stop
		// processing.
		if errors.IsNotFound(err) {
			log.Ctx(ctx).Debug().Msgf("RadixRegistration %s no longer exists", appName)
			return nil
		}

		return err
	}

	ctx = log.Ctx(ctx).With().Str("app_name", radixBatch.Labels[kube.RadixAppLabel]).Logger().WithContext(ctx)
	syncBatch := radixBatch.DeepCopy()
	syncer := h.syncerFactory.CreateSyncer(h.dynamicClient, radixRegistration, syncBatch, h.config)
	err = syncer.OnSync(ctx)
	if err != nil {
		h.events.RecordSyncErrorEvent(syncBatch, err)
		return err
	}

	h.events.RecordSyncSuccessEvent(syncBatch)
	return nil
}
