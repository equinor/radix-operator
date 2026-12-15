package deployment

import (
	"context"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (deploy *Deployment) garbageCollectRolesNoLongerInSpecForComponent(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	roles := &rbacv1.RoleList{}
	if err := deploy.dynamicClient.List(ctx, roles,
		client.InNamespace(deploy.radixDeployment.GetNamespace()),
		client.MatchingLabels(getComponentSecretRbaclabels(deploy.registration.Name, component.GetName())),
	); err != nil {
		return err
	}

	for _, role := range roles.Items {
		if err := deploy.dynamicClient.Delete(ctx, &role); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}
