package deployment

import (
	"context"
	stderrors "errors"
	"fmt"
	"maps"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	radixannotations "github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (deploy *Deployment) garbageCollectScheduledJobAuxDeploymentsNoLongerInSpec(ctx context.Context) error {
	jobAuxDeployments := &appsv1.DeploymentList{}
	err := deploy.dynamicClient.List(ctx, jobAuxDeployments,
		client.InNamespace(deploy.radixDeployment.GetNamespace()),
		client.MatchingLabelsSelector{Selector: radixlabels.IsJobAuxObjectSelector(kube.RadixJobTypeManagerAux)},
	)
	if err != nil {
		return err
	}
	var errs []error
	for _, deployment := range jobAuxDeployments.Items {
		componentName, ok := RadixComponentNameFromAuxComponentLabel(&deployment)
		if !ok {
			continue
		}

		// Delete job aux deployment if a job is no longer defined in RD job section
		if !componentName.ExistInDeploymentSpecJobList(deploy.radixDeployment) {
			err = deploy.dynamicClient.Delete(ctx, &deployment, client.PropagationPolicy(metav1.DeletePropagationBackground))
			if client.IgnoreNotFound(err) != nil {
				errs = append(errs, err)
			}
		}
	}
	return stderrors.Join(errs...)
}

func (deploy *Deployment) createOrUpdateJobAuxDeployment(ctx context.Context, jobComp *v1.RadixDeployJobComponent, volumes []corev1.Volume, mounts []corev1.VolumeMount) error {
	jobAuxKubeDeploymentName := defaults.GetJobAuxKubeDeployName(jobComp.GetName())
	desiredMatchLabels := radixlabels.Merge(
		radixlabels.ForApplicationName(deploy.registration.Name),
		radixlabels.ForApplicationID(deploy.registration.Spec.AppID),
		radixlabels.ForJobAuxObject(jobComp.GetName(), kube.RadixJobTypeManagerAux),
	)

	var currentJobAuxDeployment appsv1.Deployment
	err := deploy.dynamicClient.Get(ctx, client.ObjectKey{Namespace: deploy.radixDeployment.Namespace, Name: jobAuxKubeDeploymentName}, &currentJobAuxDeployment)
	if err != nil && !k8sErrors.IsNotFound(err) {
		return err
	}
	if err == nil && (currentJobAuxDeployment.Spec.Selector == nil || !maps.Equal(currentJobAuxDeployment.Spec.Selector.MatchLabels, desiredMatchLabels)) {
		log.Ctx(ctx).Info().Msgf("Deleting outdated deployment (label selector does not match) %s", currentJobAuxDeployment.GetName())
		if err := deploy.dynamicClient.Delete(ctx, &currentJobAuxDeployment, client.PropagationPolicy(metav1.DeletePropagationBackground)); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	depl := &appsv1.Deployment{
		Name:      jobAuxKubeDeploymentName,
		Namespace: deploy.radixDeployment.Namespace,
	}

	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, depl, func() error {
		var imagePullSecrets []corev1.LocalObjectReference
		if deploy.cfg.Common.ExternalRegistryAuthSecret != "" {
			imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: deploy.cfg.Common.ExternalRegistryAuthSecret})
		}

		var env []corev1.EnvVar
		if restartComponentValue, ok := jobComp.GetEnvironmentVariables()[defaults.RadixRestartEnvironmentVariable]; ok {
			env = append(env, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: restartComponentValue})
		}

		podTemplate, err := kubemerge.MergePodTemplate(deploy.cfg.Runtime.JobAuxTemplate.Base, deploy.cfg.Runtime.JobAuxTemplate.Overlay, corev1.PodTemplateSpec{
			Labels: radixlabels.Merge(
				radixlabels.ForApplicationName(deploy.registration.Name),
				radixlabels.ForApplicationID(deploy.registration.Spec.AppID),
				radixlabels.ForPodWithRadixIdentity(jobComp.GetIdentity()),
				radixlabels.ForJobAuxObject(jobComp.GetName(), kube.RadixJobTypeManagerAux),
			),
			Spec: corev1.PodSpec{
				ImagePullSecrets:             imagePullSecrets,
				ServiceAccountName:           GetComponentServiceAccountName(jobComp),
				DeprecatedServiceAccount:     GetComponentServiceAccountName(jobComp), //nolint:staticcheck // the API server mirrors serviceAccountName here; set it to avoid an Update on every sync
				AutomountServiceAccountToken: new(false),
				Volumes:                      volumes,
				Containers: []corev1.Container{
					{
						Name:         auxContainerName,
						VolumeMounts: mounts,
						Env:          env,
					}},
			},
		})
		if err != nil {
			return fmt.Errorf("failed to merge pod spec for job scheduler aux %s: %w", jobComp.GetName(), err)
		}

		depl.Labels = radixlabels.Merge(
			depl.Labels,
			radixlabels.ForApplicationName(deploy.registration.Name),
			radixlabels.ForJobAuxObject(jobComp.GetName(), kube.RadixJobTypeManagerAux),
		)
		depl.Annotations = radixannotations.Merge(depl.Annotations, radixannotations.ForKubernetesDeploymentObservedGeneration(deploy.radixDeployment))
		depl.Spec.Replicas = new(int32(1))
		depl.Spec.Selector = &metav1.LabelSelector{
			MatchLabels: desiredMatchLabels,
		}
		depl.Spec.Template = podTemplate

		depl.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, depl, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", depl.Namespace).Str("deployment", depl.Name).Str("op", string(op)).Msg("reconcile job aux Deployment")
	}

	return nil
}
