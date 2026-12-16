package job

import (
	"context"

	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/metrics"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	radixclient "github.com/equinor/radix-operator/pkg/client/clientset/versioned"
	informers "github.com/equinor/radix-operator/pkg/client/informers/externalversions"
	"github.com/google/go-cmp/cmp"
	"github.com/google/go-cmp/cmp/cmpopts"
	"github.com/rs/zerolog/log"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	kubeinformers "k8s.io/client-go/informers"
	"k8s.io/client-go/kubernetes"
	"k8s.io/client-go/tools/cache"
)

const (
	controllerAgentName = "job-controller"
	crType              = "RadixJobs"
)

// NewController creates a new controller that handles RadixJobs
func NewController(ctx context.Context,
	client kubernetes.Interface,
	radixClient radixclient.Interface,
	handler Handler,
	kubeInformerFactory kubeinformers.SharedInformerFactory,
	radixInformerFactory informers.SharedInformerFactory) *common.Controller {
	logger := log.With().Str("controller", controllerAgentName).Logger()
	radixJobInformer := radixInformerFactory.Radix().V1().RadixJobs()
	kubernetesJobInformer := kubeInformerFactory.Batch().V1().Jobs()
	podInformer := kubeInformerFactory.Core().V1().Pods()

	controller := &common.Controller{
		Name:                 controllerAgentName,
		HandlerOf:            crType,
		KubeClient:           client,
		RadixClient:          radixClient,
		KubeInformerFactory:  kubeInformerFactory,
		RadixInformerFactory: radixInformerFactory,
		WorkQueue:            common.NewRateLimitedWorkQueue(ctx, crType),
		Handler:              handler,
		LockKey:              common.NamespacePartitionKey,
	}

	logger.Info().Msg("Setting up event handlers")
	if _, err := radixJobInformer.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		AddFunc: func(cur any) {
			radixJob, _ := cur.(*v1.RadixJob)
			if radixJob.Status.Condition.IsDone() {
				logger.Debug().Msgf("Skip job object %s as it is complete", radixJob.GetName())
				metrics.CustomResourceAddedButSkipped(crType)
				metrics.InitiateRadixJobStatusChanged(radixJob)
				return
			}

			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixJob informer AddFunc")
			}
			metrics.CustomResourceAdded(crType)
			if radixJobInformer.Informer().HasSynced() {
				handler.CleanupJobHistory(ctx, radixJob.Spec.AppName)
			}
		},
		UpdateFunc: func(old, cur any) {
			newRJ := cur.(*v1.RadixJob)
			oldRJ := old.(*v1.RadixJob)

			if newRJ.Status.Condition.IsDone() {
				logger.Debug().Msgf("Skip job object %s as it is complete", newRJ.GetName())
				metrics.CustomResourceUpdatedButSkipped(crType)
				metrics.InitiateRadixJobStatusChanged(newRJ)
				return
			}

			// Skip enqueue if no changes
			if compare(oldRJ, newRJ) {
				return
			}

			if err := controller.Enqueue(cur); err != nil {
				logger.Error().Err(err).Msg("Failed to enqueue object received from RadixJob informer UpdateFunc")
			}
			metrics.CustomResourceUpdated(crType)
		},
		DeleteFunc: func(obj any) {
			radixJob, converted := obj.(*v1.RadixJob)
			if !converted {
				tombstone, ok := obj.(cache.DeletedFinalStateUnknown)
				if !ok {
					logger.Error().Msg("RadixJob object cast failed during deleted event received.")
					return
				}
				radixJob, converted = tombstone.Obj.(*v1.RadixJob)
				if !converted {
					logger.Error().Msg("RadixJob tombstone object cast failed during deleted event received.")
					return
				}
			}
			key, err := cache.MetaNamespaceKeyFunc(radixJob)
			if err != nil {
				logger.Error().Err(err).Msg("Failed to get key for deleted RadixJob")
				return
			}
			logger.Debug().Msgf("Job object deleted event received for %s", key)
			metrics.CustomResourceDeleted(crType)
			requeueQueuedJobs(controller, radixJob.Namespace, key)
		},
	}); err != nil {
		panic(err)
	}

	if _, err := kubernetesJobInformer.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		UpdateFunc: func(old, cur any) {
			controller.HandleObject(ctx, cur, v1.KindRadixJob, getRadixJob)
		},
		DeleteFunc: func(obj any) {
			radixJob, converted := obj.(*batchv1.Job)
			if !converted {
				logger.Error().Msg("RadixJob object cast failed during deleted event received.")
				return
			}
			// If a kubernetes job gets deleted for a running job, the running radix job should
			// take this into account. The running job will get restarted
			controller.HandleObject(ctx, radixJob, v1.KindRadixJob, getRadixJob)
		},
	}); err != nil {
		panic(err)
	}

	if _, err := podInformer.Informer().AddEventHandler(cache.ResourceEventHandlerFuncs{
		UpdateFunc: func(old, cur any) {
			newPod := cur.(*corev1.Pod)
			if ownerRef := metav1.GetControllerOf(newPod); ownerRef != nil {
				if ownerRef.Kind != "Job" || newPod.Labels[kube.RadixJobNameLabel] == "" {
					return
				}

				kubeJob, err := client.BatchV1().Jobs(newPod.Namespace).Get(ctx, newPod.Labels[kube.RadixJobNameLabel], metav1.GetOptions{})
				if err != nil {
					// This job may not be found because application is being deleted and resources are being deleted
					logger.Debug().Msgf("Could not find owning job of pod %s due to %v", newPod.Name, err)
					return
				}

				controller.HandleObject(ctx, kubeJob, v1.KindRadixJob, getRadixJob)
			}
		},
	}); err != nil {
		panic(err)
	}

	return controller
}

func requeueQueuedJobs(controller *common.Controller, namespace, deletedJobKey string) {
	logger := log.With().Str("controller", controllerAgentName).Logger()
	queuedJobs, err := controller.RadixInformerFactory.Radix().V1().RadixJobs().Lister().RadixJobs(namespace).List(labels.Everything())
	if err != nil {
		logger.Error().Err(err).Msgf("Failed to list RadixJobs after deleted event for %s", deletedJobKey)
		return
	}
	for _, queuedJob := range queuedJobs {
		if !queuedJob.Status.Condition.IsQueuedOrEmpty() {
			continue
		}
		if err := controller.Enqueue(queuedJob); err != nil {
			logger.Error().Err(err).Msgf("Failed to enqueue RadixJob %s after deleting %s", queuedJob.Name, deletedJobKey)
		}
	}
}

func getRadixJob(ctx context.Context, radixClient radixclient.Interface, namespace, name string) (any, error) {
	return radixClient.RadixV1().RadixJobs(namespace).Get(ctx, name, metav1.GetOptions{})
}

func compare(a, b *v1.RadixJob) bool {
	return a.Generation == b.Generation &&
		a.Status.Condition == b.Status.Condition &&
		cmp.Equal(a.Labels, b.Labels, cmpopts.EquateEmpty()) &&
		cmp.Equal(a.Annotations, b.Annotations, cmpopts.EquateEmpty())
}
