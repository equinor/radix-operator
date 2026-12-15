package deployment

import (
	"context"

	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/rs/zerolog/log"
	"k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

// HandlerConfigOption defines a configuration function used for additional configuration of Handler
type HandlerConfigOption func(*handler)

// WithDeploymentSyncerFactory configures the deploymentSyncerFactory for the Handler
func WithDeploymentSyncerFactory(factory deployment.DeploymentSyncerFactory) HandlerConfigOption {
	return func(h *handler) {
		h.deploymentSyncerFactory = factory
	}
}

// handler Instance variables
type handler struct {
	dynamicClient           client.Client
	events                  common.SyncEventRecorder
	deploymentSyncerFactory deployment.DeploymentSyncerFactory
	config                  config.Config
}

// NewHandler Constructor
func NewHandler(
	dynamicClient client.Client,
	eventRecorder record.EventRecorder,
	config config.Config,
	options ...HandlerConfigOption) common.Handler {

	handler := &handler{
		dynamicClient:           dynamicClient,
		deploymentSyncerFactory: deployment.DeploymentSyncerFactoryFunc(deployment.NewDeploymentSyncer),
		events:                  common.NewSyncEventRecorder(eventRecorder),
		config:                  config,
	}

	for _, option := range options {
		option(handler)
	}

	return handler
}

// Sync Is created on sync of resource
func (t *handler) Sync(ctx context.Context, namespace, name string) error {
	rd := &radixv1.RadixDeployment{}
	if err := t.dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, rd); err != nil {
		// The Deployment resource may no longer exist, in which case we stop
		// processing.
		if errors.IsNotFound(err) {
			log.Ctx(ctx).Info().Msgf("RadixDeployment %s/%s in work queue no longer exists", namespace, name)
			return nil
		}

		return err
	}
	logger := log.Ctx(ctx).With().Str("app_name", rd.Spec.AppName).Logger() //nolint:staticcheck
	ctx = logger.WithContext(ctx)
	logger.Debug().Msgf("Sync deployment %s", rd.Name)

	radixRegistration := &radixv1.RadixRegistration{}
	if err := t.dynamicClient.Get(ctx, client.ObjectKey{Name: rd.Spec.AppName}, radixRegistration); err != nil { //nolint:staticcheck
		// The Registration resource may no longer exist, in which case we stop
		// processing.
		if errors.IsNotFound(err) {
			logger.Debug().Msgf("RadixRegistration %s no longer exists", rd.Spec.AppName) //nolint:staticcheck
			return nil
		}

		return err
	}

	auxResourceManagers := []deployment.AuxiliaryResourceManager{
		deployment.NewOAuthProxyResourceManager(rd, radixRegistration, t.dynamicClient, t.config),
		deployment.NewOAuthRedisResourceManager(rd, radixRegistration, t.dynamicClient, t.config),
	}

	syncRD := rd.DeepCopy()
	deploymentSyncer := t.deploymentSyncerFactory.CreateDeploymentSyncer(t.dynamicClient, radixRegistration, syncRD, auxResourceManagers, t.config)
	if err := deploymentSyncer.OnSync(ctx); err != nil {
		t.events.RecordSyncErrorEvent(syncRD, err)
		return err
	}

	t.events.RecordSyncSuccessEvent(syncRD)
	return nil
}
