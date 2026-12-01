package wait

import (
	"errors"
	"fmt"
	"time"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/rs/zerolog/log"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonclient "github.com/tektoncd/pipeline/pkg/client/clientset/versioned"
	tektonInformerFactory "github.com/tektoncd/pipeline/pkg/client/informers/externalversions"
	corev1 "k8s.io/api/core/v1"
	"k8s.io/client-go/tools/cache"
	knativeApis "knative.dev/pkg/apis"
)

// PipelineRunsCompletionWaiter the pipeline runs completion waiter
type PipelineRunsCompletionWaiter interface {
	Wait(pipelineRuns map[string]*pipelinev1.PipelineRun, pipelineInfo *model.PipelineInfo) error
}

// NewPipelineRunsCompletionWaiter New instance of the pipeline runs completion waiter
func NewPipelineRunsCompletionWaiter(tektonClient tektonclient.Interface) PipelineRunsCompletionWaiter {
	return PipelineRunsCompletionWaiterFunc(func(pipelineRuns map[string]*pipelinev1.PipelineRun, pipelineInfo *model.PipelineInfo) error {
		return waitForCompletionOfPipelineRuns(pipelineRuns, tektonClient, pipelineInfo)
	})
}

// PipelineRunsCompletionWaiterFunc the pipeline runs completion waiter function
type PipelineRunsCompletionWaiterFunc func(pipelineRuns map[string]*pipelinev1.PipelineRun, pipelineInfo *model.PipelineInfo) error

// Wait Wait for the pipeline runs to complete
func (f PipelineRunsCompletionWaiterFunc) Wait(pipelineRuns map[string]*pipelinev1.PipelineRun, pipelineInfo *model.PipelineInfo) error {
	return f(pipelineRuns, pipelineInfo)
}

// WaitForCompletionOf Will wait for job to complete
func waitForCompletionOfPipelineRuns(pipelineRuns map[string]*pipelinev1.PipelineRun, tektonClient tektonclient.Interface, pipelineInfo *model.PipelineInfo) error {
	stop := make(chan struct{})
	defer close(stop)

	if len(pipelineRuns) == 0 {
		return nil
	}

	errChan := make(chan error)

	kubeInformerFactory := tektonInformerFactory.NewSharedInformerFactoryWithOptions(tektonClient, time.Second*5, tektonInformerFactory.WithNamespace(pipelineInfo.GetAppNamespace()))
	genericInformer, err := kubeInformerFactory.ForResource(pipelinev1.SchemeGroupVersion.WithResource("pipelineruns"))
	if err != nil {
		return fmt.Errorf("waitForCompletionOfPipelineRuns failed to create informer: %w", err)
	}
	informer := genericInformer.Informer()
	_, err = informer.AddEventHandler(cache.ResourceEventHandlerFuncs{
		UpdateFunc: func(old, cur any) {
			run, success := cur.(*pipelinev1.PipelineRun)
			if !success {
				errChan <- errors.New("updatefunc conversion failed")
				return
			}
			pipelineRun, ok := pipelineRuns[run.GetName()]
			if !ok {
				return
			}
			if pipelineRun.GetName() == run.GetName() && pipelineRun.GetNamespace() == run.GetNamespace() && run.Status.PipelineRunStatusFields.CompletionTime != nil {
				succeededCond, ok := slice.FindFirst(run.Status.Conditions, func(cond knativeApis.Condition) bool { return cond.Type == knativeApis.ConditionSucceeded })
				if !ok {
					return
				}

				delete(pipelineRuns, run.GetName())

				switch succeededCond.Status {
				case corev1.ConditionTrue:
					log.Info().Msgf("PipelineRun completed: %s", succeededCond.Message)
				case corev1.ConditionFalse:
					errChan <- fmt.Errorf("PipelineRun failed: %s", succeededCond.Message)
					return
				}

				if len(pipelineRuns) == 0 {
					errChan <- nil
				}
			} else {
				log.Debug().Msgf("Ongoing - PipelineRun has not completed yet")
			}
		},
		DeleteFunc: func(old any) {
			run, success := old.(*pipelinev1.PipelineRun)
			if !success {
				errChan <- errors.New("deletefunc conversion failed")
				return
			}
			pipelineRun, ok := pipelineRuns[run.GetName()]
			if !ok {
				return
			}
			if pipelineRun.GetNamespace() == run.GetNamespace() {
				delete(pipelineRuns, run.GetName())
				errChan <- errors.New("pipelineRun failed - Job deleted")
			}
		},
	})
	if err != nil {
		return fmt.Errorf("waitForCompletionOfPipelineRuns failed to create event handler: %w", err)
	}

	go informer.Run(stop)
	if !cache.WaitForCacheSync(stop, informer.HasSynced) {
		errChan <- fmt.Errorf("timed out waiting for caches to sync")
	}

	err = <-errChan
	if err != nil {
		return fmt.Errorf("waitForCompletionOfPipelineRuns failed during wait: %w", err)
	}
	return nil
}
