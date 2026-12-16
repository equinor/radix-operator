package deployment

import (
	"context"
	"fmt"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixannotations "github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	kubelabels "k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (deploy *Deployment) createOrUpdateServiceAccountForJobScheduler(ctx context.Context, job *radixv1.RadixDeployJobComponent) error {
	if !componentRequiresServiceAccount(job) {
		return nil
	}

	sa := &corev1.ServiceAccount{
		Name:      utils.GetComponentServiceAccountName(job.GetName()),
		Namespace: deploy.radixDeployment.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, sa, func() error {
		sa.Labels = radixlabels.Merge(sa.Labels, getComponentServiceAccountLabels(job.GetName()))
		sa.Annotations = radixannotations.Merge(sa.Annotations, radixannotations.AzureWorkloadIdentityAnnotation(job.GetIdentity().GetAzure().GetClientId()))
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to create service account: %w", err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", sa.Namespace).Str("serviceaccount", sa.Name).Str("op", string(op)).Msg("reconcile ServiceAccount")
	}
	return nil
}

func createOrUpdateServiceAccountForComponent(ctx context.Context, component *radixv1.RadixDeployComponent, deploy *Deployment) error {
	if !componentRequiresServiceAccount(component) {
		return nil
	}

	sa := &corev1.ServiceAccount{
		Name:      utils.GetComponentServiceAccountName(component.GetName()),
		Namespace: deploy.radixDeployment.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, sa, func() error {
		sa.Labels = radixlabels.Merge(sa.Labels, getComponentServiceAccountLabels(component.GetName()))
		sa.Annotations = radixannotations.Merge(sa.Annotations, radixannotations.AzureWorkloadIdentityAnnotation(component.GetIdentity().GetAzure().GetClientId()))
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to create service account: %w", err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", sa.Namespace).Str("serviceaccount", sa.Name).Str("op", string(op)).Msg("reconcile ServiceAccount")
	}
	return nil
}

func (deploy *Deployment) garbageCollectServiceAccountNoLongerInSpecForComponent(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	if componentRequiresServiceAccount(component) {
		return nil
	}

	serviceAccountList := &corev1.ServiceAccountList{}
	if err := deploy.dynamicClient.List(ctx, serviceAccountList,
		client.InNamespace(deploy.radixDeployment.Namespace),
		client.MatchingLabels(getComponentServiceAccountLabels(component.GetName())),
	); err != nil {
		return err
	}

	for _, sa := range serviceAccountList.Items {
		if err := deploy.dynamicClient.Delete(ctx, &sa); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func garbageCollectServiceAccountNoLongerInSpecForOAuthProxyComponent(ctx context.Context, dynamicClient client.Client, radixDeployment *radixv1.RadixDeployment, component radixv1.RadixCommonDeployComponent) error {
	if component.GetAuthentication().GetOAuth2().GetUseAzureIdentity() {
		return nil
	}

	return deleteOAuthProxyServiceAccounts(ctx, dynamicClient, radixDeployment.Namespace, component)
}

func deleteOAuthProxyServiceAccounts(ctx context.Context, dynamicClient client.Client, namespace string, component radixv1.RadixCommonDeployComponent) error {
	serviceAccountList := &corev1.ServiceAccountList{}
	if err := dynamicClient.List(ctx, serviceAccountList,
		client.InNamespace(namespace),
		client.MatchingLabels(radixlabels.ForOAuthProxyComponentServiceAccount(component)),
	); err != nil {
		return err
	}

	for _, sa := range serviceAccountList.Items {
		if err := dynamicClient.Delete(ctx, &sa); client.IgnoreNotFound(err) != nil {
			return err
		}
		log.Ctx(ctx).Info().Msgf("Deleted serviceAccount: %s in namespace %s", sa.Name, namespace)
	}

	return nil
}

func (deploy *Deployment) garbageCollectServiceAccountNoLongerInSpec(ctx context.Context) error {
	serviceAccounts := &corev1.ServiceAccountList{}
	if err := deploy.dynamicClient.List(ctx, serviceAccounts, client.InNamespace(deploy.radixDeployment.GetNamespace())); err != nil {
		return err
	}

	for _, serviceAccount := range serviceAccounts.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&serviceAccount)
		if !ok {
			continue
		}

		if !componentName.ExistInDeploymentSpec(deploy.radixDeployment) {
			// Skip garbage collect if service account is not labelled as a component/job service account
			if !isServiceAccountForComponent(&serviceAccount, string(componentName)) {
				continue
			}

			if err := deploy.dynamicClient.Delete(ctx, &serviceAccount); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

const defaultServiceAccountName = "default"

// GetComponentServiceAccountName returns the service account name for a component or job pod.
func GetComponentServiceAccountName(component radixv1.RadixCommonDeployComponent) string {
	if componentRequiresServiceAccount(component) {
		return utils.GetComponentServiceAccountName(component.GetName())
	}
	return defaultServiceAccountName
}

func componentRequiresServiceAccount(component radixv1.RadixCommonDeployComponent) bool {
	identity := component.GetIdentity()
	return identity != nil && identity.Azure != nil
}

func getComponentServiceAccountLabels(componentName string) kubelabels.Set {
	return radixlabels.Merge(
		radixlabels.ForComponentName(componentName),
		radixlabels.ForServiceAccountIsForComponent(),
	)
}

func isServiceAccountForComponent(sa *corev1.ServiceAccount, componentName string) bool {
	return getComponentServiceAccountLabels(componentName).AsSelector().Matches(kubelabels.Set(sa.Labels))
}
