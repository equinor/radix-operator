package deployment

import (
	"context"
	"reflect"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/metrics"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/cache"
	ctrlcache "sigs.k8s.io/controller-runtime/pkg/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

const (
	controllerAgentName = "deployment-controller"
	crType              = "RadixDeployments"
)

// NewController creates a new controller that handles RadixDeployments
func NewController(
	ctx context.Context,
	dynamicClient client.Client,
	dynamicCache ctrlcache.Cache,
	handler common.Handler,
) *common.Controller {
	logger := log.Ctx(ctx).With().Str("controller", controllerAgentName).Logger()
	ctx = logger.WithContext(ctx)

	deploymentInformer, err := dynamicCache.GetInformer(ctx, &v1.RadixDeployment{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to get deployment informer")
	}
	serviceInformer, err := dynamicCache.GetInformer(ctx, &corev1.Service{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to get service informer")
	}
	registrationInformer, err := dynamicCache.GetInformer(ctx, &v1.RadixRegistration{}, ctrlcache.BlockUntilSynced(false))
	if err != nil {
		logger.Fatal().Err(err).Msg("Failed to get registration informer")
	}

	controller := &common.Controller{
		Name:         controllerAgentName,
		HandlerOf:    crType,
		DynamicCache: dynamicCache,
		WorkQueue:    common.NewRateLimitedWorkQueue(ctx, crType),
		Handler:      handler,
		LockKey:      common.NamespacePartitionKey,
	}

	getRadixDeployment := func(ctx context.Context, namespace, name string) (any, error) {
		rd := &v1.RadixDeployment{}
		if err := dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: name}, rd); err != nil {
			return nil, err
		}
		return rd, nil
	}

	logger.Info().Msg("Setting up event handlers")
	if _, err := deploymentInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(cur any) {
			radixDeployment, _ := cur.(*v1.RadixDeployment)
			if radixDeployment.Status.Condition == v1.DeploymentInactive {
				logger.Debug().Msgf("Skip deployment object %s as it is inactive", radixDeployment.GetName())
				metrics.CustomResourceAddedButSkipped(crType)
				return
			}

			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixDeployment informer AddFunc")
			}
			metrics.CustomResourceAdded(crType)
		},
		UpdateFunc: func(old, cur any) {
			newRD := cur.(*v1.RadixDeployment)
			oldRD := old.(*v1.RadixDeployment)
			if newRD.Status.Condition == v1.DeploymentInactive {
				logger.Debug().Msgf("Skip deployment object %s as it is inactive", newRD.GetName())
				metrics.CustomResourceUpdatedButSkipped(crType)
				return
			}

			if deepEqual(oldRD, newRD) {
				logger.Debug().Msgf("Deployment object is equal to old for %s. Do nothing", newRD.GetName())
				metrics.CustomResourceUpdatedButSkipped(crType)
				return
			}
			if oldRD.Status.Condition != v1.DeploymentActive && newRD.Status.Condition == v1.DeploymentActive {
				metrics.RadixDeploymentActivated(ctx, newRD)
			}
			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixDeployment informer UpdateFunc")
			}
			metrics.CustomResourceUpdated(crType)
		},
		DeleteFunc: func(obj any) {
			radixDeployment, converted := obj.(*v1.RadixDeployment)
			if !converted {
				logger.Error().Msg("RadixDeployment object cast failed during deleted event received.")
				return
			}
			key, err := cache.MetaNamespaceKeyFunc(radixDeployment)
			if err == nil {
				logger.Debug().Msgf("Deployment object deleted event received for %s. Do nothing", key)
			}
			metrics.CustomResourceDeleted(crType)
		},
	}); err != nil {
		panic(err)
	}

	// Only the service informer works with this, because it makes use of patch
	// if not it will end up in an endless loop (deployment, ingress etc.)
	if _, err := serviceInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(obj any) {
			service := obj.(*corev1.Service)
			logger.Debug().Msgf("Service object added event received for %s. Do nothing", service.Name)
		},
		UpdateFunc: func(old, cur any) {
			controller.HandleObject(ctx, cur, v1.KindRadixDeployment, getRadixDeployment)
		},
		DeleteFunc: func(obj any) {
			controller.HandleObject(ctx, obj, v1.KindRadixDeployment, getRadixDeployment)
		},
	}); err != nil {
		panic(err)
	}

	if _, err := registrationInformer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		UpdateFunc: func(old, cur any) {
			newRr := cur.(*v1.RadixRegistration)
			oldRr := old.(*v1.RadixRegistration)

			// If neither admin or reader groups change, this
			// does not affect the deployment
			if slice.ElementsMatch(newRr.Spec.AdGroups, oldRr.Spec.AdGroups) &&
				slice.ElementsMatch(newRr.Spec.AdUsers, oldRr.Spec.AdUsers) &&
				slice.ElementsMatch(newRr.Spec.ReaderAdGroups, oldRr.Spec.ReaderAdGroups) &&
				slice.ElementsMatch(newRr.Spec.ReaderAdUsers, oldRr.Spec.ReaderAdUsers) {
				return
			}

			// Trigger sync of active RD, living in the namespaces of the app
			rds := &v1.RadixDeploymentList{}
			err := dynamicClient.List(ctx, rds, client.MatchingLabels{kube.RadixAppLabel: newRr.Name})
			if err == nil && len(rds.Items) > 0 {
				// Will sync the active RD (there can only be one within each namespace)
				for _, rd := range rds.Items {
					if rd.Status.Condition != v1.DeploymentInactive {
						obj := &rd
						if err := controller.Enqueue(obj); err != nil {
							logger.Error().Str("rd", rd.Name).Err(err).Msg("Failed to enqueue object received from RadixRegistration informer UpdateFunc")
						}
					}
				}
			}
		},
	}); err != nil {
		panic(err)
	}

	return controller
}

func deepEqual(old, new *v1.RadixDeployment) bool {
	if !reflect.DeepEqual(new.Spec, old.Spec) ||
		!reflect.DeepEqual(new.ObjectMeta.Labels, old.ObjectMeta.Labels) ||
		!reflect.DeepEqual(new.ObjectMeta.Annotations, old.ObjectMeta.Annotations) ||
		!reflect.DeepEqual(new.Status.Condition, old.Status.Condition) {
		return false
	}

	return true
}
