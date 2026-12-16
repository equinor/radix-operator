package deployment

import (
	"context"
	"strings"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (deploy *Deployment) createOrUpdateService(ctx context.Context, deployComponent v1.RadixCommonDeployComponent) error {
	namespace := deploy.radixDeployment.Namespace
	ports := deployComponent.GetPorts()
	if len(ports) == 0 {
		return nil
	}
	svc := &corev1.Service{
		Name:      deployComponent.GetName(),
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, svc, func() error {
		svc.Labels = radixlabels.Merge(svc.Labels, map[string]string{
			kube.RadixAppLabel:       deploy.radixDeployment.Spec.AppName, //nolint:staticcheck
			kube.RadixComponentLabel: deployComponent.GetName(),
		})
		svc.Spec.Type = corev1.ServiceTypeClusterIP
		svc.Spec.Selector = map[string]string{kube.RadixComponentLabel: deployComponent.GetName()}
		svc.Spec.Ports = utils.GetServicePorts(ports)
		svc.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, svc, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", svc.Namespace).Str("service", svc.Name).Str("op", string(op)).Msg("reconcile component Service")
	}
	return nil
}

func (deploy *Deployment) garbageCollectServicesNoLongerInSpec(ctx context.Context) error {
	services := &corev1.ServiceList{}
	if err := deploy.dynamicClient.List(ctx, services, client.InNamespace(deploy.radixDeployment.GetNamespace())); err != nil {
		return err
	}

	for _, service := range services.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&service)
		if !ok {
			continue
		}
		// TODO: Add labels for job-scheduler service that describe it, then check that labels exists,
		// instead of checking it is a external service. Eg check it is a JobScheduler service, isntead of checking if its a bacthjob service
		if _, isBatchService := service.Labels[kube.RadixBatchNameLabel]; isBatchService {
			continue // Batch job services are owned and garbage-collected by their RadixBatch resource
		}
		if deploy.isEligibleForGarbageCollectServiceForComponent(&service, componentName) {
			if err := deploy.dynamicClient.Delete(ctx, &service); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (deploy *Deployment) isEligibleForGarbageCollectServiceForComponent(service *corev1.Service, componentName RadixComponentName) bool {
	if jobType, ok := NewRadixJobTypeFromObjectLabels(service); ok && jobType.IsJobScheduler() {
		if !componentName.ExistInDeploymentSpecJobList(deploy.radixDeployment) {
			return true // Garbage collect if service is labelled radix-job-type=job-scheduler and not defined in RD jobs
		}
	} else if !componentName.ExistInDeploymentSpec(deploy.radixDeployment) {
		return true // Garbage collect service if not defined in RD components or jobs
	}

	return !componentOrJobSchedulerHasPort(deploy.radixDeployment, componentName)
}

// componentOrJobSchedulerHasPort Checks id the deploy component has regular or schedule ports
func componentOrJobSchedulerHasPort(rd *v1.RadixDeployment, t RadixComponentName) bool {
	if comp := t.findInDeploymentSpecComponentList(rd); comp != nil {
		return len(comp.GetPorts()) > 0
	}
	for _, job := range rd.Spec.Jobs {
		if strings.EqualFold(job.Name, string(t)) {
			return job.SchedulerPort != nil && *job.SchedulerPort != 0
		}
	}
	return false
}
