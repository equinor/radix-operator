package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	rbacv1 "k8s.io/api/rbac/v1"
)

func configureRbacForRadixJobSchedulers(ctx context.Context, deploy *Deployment) error {
	namespace := deploy.radixDeployment.Namespace
	appName := deploy.radixDeployment.Spec.AppName //nolint:staticcheck

	serviceAccount, err := deploy.kubeutil.CreateServiceAccount(ctx, namespace, defaults.RadixJobSchedulerServiceAccountName)
	if err != nil {
		return fmt.Errorf("failed to create service account for radix job scheduler: %w", err)
	}
	subjects := []rbacv1.Subject{
		{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      serviceAccount.Name,
			Namespace: serviceAccount.Namespace,
		}}

	envRoleBinding := kube.GetRolebindingToClusterRoleForSubjects(appName, defaults.RadixJobSchedulerRoleName, subjects)
	return deploy.kubeutil.ApplyRoleBinding(ctx, namespace, envRoleBinding)
}
