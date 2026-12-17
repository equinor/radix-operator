package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	batchv1 "k8s.io/api/batch/v1"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	auxContainerName       = "aux"
	schedulerContainerName = "scheduler"
)

func (deploy *Deployment) createOrUpdateJobSchedulerDeployment(ctx context.Context, component *v1.RadixDeployJobComponent) error {
	depl := &appsv1.Deployment{
		Name:      component.GetName(),
		Namespace: deploy.radixDeployment.Namespace,
	}

	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, depl, func() error {
		var imagePullSecrets []corev1.LocalObjectReference
		if deploy.cfg.Common.ExternalRegistryAuthSecret != "" {
			imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: deploy.cfg.Common.ExternalRegistryAuthSecret})
		}

		env := []corev1.EnvVar{
			{
				Name:  defaults.RadixAppEnvironmentVariable,
				Value: deploy.registration.Name,
			},
			{
				Name:  defaults.RadixComponentEnvironmentVariable,
				Value: component.Name,
			},
			{
				Name:  defaults.RadixDeploymentEnvironmentVariable,
				Value: deploy.radixDeployment.Name,
			},
			{
				Name:  defaults.EnvironmentnameEnvironmentVariable,
				Value: deploy.radixDeployment.Spec.Environment,
			},
			{
				Name:  defaults.JobSchedulerHistoryLimit,
				Value: fmt.Sprintf("%d", deploy.cfg.Operator.JobPerEnvironmentHistoryLimit),
			},
		}

		if val, ok := component.GetEnvironmentVariables()[defaults.RadixRestartEnvironmentVariable]; ok {
			env = append(env, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: val})
		}

		var ports []corev1.ContainerPort
		if component.SchedulerPort != nil && *component.SchedulerPort > 0 {
			ports = []corev1.ContainerPort{{
				Name:          defaults.RadixJobSchedulerPortName,
				ContainerPort: *component.SchedulerPort,
				Protocol:      corev1.ProtocolTCP,
			}}
		}

		podTemplate, err := kubemerge.MergePodTemplate(deploy.cfg.Runtime.JobSchedulerTemplate.Base, deploy.cfg.Runtime.JobSchedulerTemplate.Overlay, corev1.PodTemplateSpec{
			Labels: radixlabels.Merge(
				radixlabels.ForApplicationName(deploy.registration.Name),
				radixlabels.ForApplicationID(deploy.registration.Spec.AppID),
				radixlabels.ForComponentName(component.Name),
				radixlabels.ForCommitId(getDeployComponentCommitId(component)),
				radixlabels.ForPodIsJobScheduler(),
			),
			Spec: corev1.PodSpec{
				ImagePullSecrets:             imagePullSecrets,
				ServiceAccountName:           defaults.RadixJobSchedulerServiceAccountName,
				DeprecatedServiceAccount:     defaults.RadixJobSchedulerServiceAccountName, //nolint:staticcheck // the API server mirrors serviceAccountName here; set it to avoid an Update on every sync
				AutomountServiceAccountToken: new(true),
				Containers: []corev1.Container{
					{
						Name:  schedulerContainerName,
						Ports: ports,
						Env:   env,
					},
				},
			},
		})
		if err != nil {
			return fmt.Errorf("failed to merge pod spec for job scheduler %s: %w", component.Name, err)
		}

		depl.Labels = radixlabels.Merge(depl.Labels, deploy.getDeploymentLabels(component))
		depl.Annotations = annotations.Merge(depl.Annotations, annotations.ForKubernetesDeploymentObservedGeneration(deploy.radixDeployment))
		depl.Spec.Replicas = new(int32(1))
		depl.Spec.Strategy = getDeploymentStrategy(deploy.cfg)
		depl.Spec.Selector = &metav1.LabelSelector{
			MatchLabels: radixlabels.ForComponentName(component.Name),
		}
		depl.Spec.Template = podTemplate

		depl.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, depl, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", depl.Namespace).Str("deployment", depl.Name).Str("op", string(op)).Msg("reconcile job scheduler Deployment")
	}

	return nil
}

func (deploy *Deployment) garbageCollectScheduledJobsNoLongerInSpec(ctx context.Context) error {
	jobs := &batchv1.JobList{}
	if err := deploy.dynamicClient.List(ctx, jobs, client.InNamespace(deploy.radixDeployment.GetNamespace())); err != nil {
		return err
	}

	for _, job := range jobs.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&job)
		if !ok {
			continue
		}

		jobType, ok := NewRadixJobTypeFromObjectLabels(&job)
		if !ok {
			continue
		}

		// Delete job if it originates from job-scheduler and is no longer defined in RD jobs section
		if jobType.IsJobScheduler() && !componentName.ExistInDeploymentSpecJobList(deploy.radixDeployment) {
			if err := deploy.dynamicClient.Delete(ctx, &job, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (deploy *Deployment) createOrUpdateServiceForJobScheduler(ctx context.Context, job *v1.RadixDeployJobComponent) error {
	if job.SchedulerPort == nil || *job.SchedulerPort == 0 {
		return nil
	}

	svc := &corev1.Service{
		Name:      job.GetName(),
		Namespace: deploy.radixDeployment.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, svc, func() error {
		svc.Labels = radixlabels.Merge(svc.Labels, map[string]string{
			kube.RadixAppLabel:       deploy.registration.GetName(),
			kube.RadixComponentLabel: job.GetName(),
		})
		svc.Spec.Type = corev1.ServiceTypeClusterIP
		svc.Spec.Selector = map[string]string{
			kube.RadixComponentLabel:         job.GetName(),
			kube.RadixPodIsJobSchedulerLabel: "true",
		}
		svc.Spec.Ports = utils.GetServicePorts([]v1.ComponentPort{{
			Name: defaults.RadixJobSchedulerPortName,
			Port: *job.SchedulerPort,
		}})
		svc.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, svc, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", svc.Namespace).Str("service", svc.Name).Str("op", string(op)).Msg("reconcile job scheduler Service")
	}
	return nil
}
