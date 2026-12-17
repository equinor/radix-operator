package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/defaults/k8s"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	rbacv1 "k8s.io/api/rbac/v1"
	kubelabels "k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	externalDnsAdminRoleName  = "radix-app-externaldns-adm"
	externalDnsReaderRoleName = "radix-app-externaldns-reader"
)

func getComponentSecretRbaclabels(appName, componentName string) kubelabels.Set {
	return labels.Merge(labels.ForApplicationName(appName), labels.ForComponentName(componentName))
}

func (deploy *Deployment) grantAccessToExternalDnsSecrets(ctx context.Context, secretNames []string) error {
	if len(secretNames) == 0 {
		for _, roleName := range []string{externalDnsAdminRoleName, externalDnsReaderRoleName} {
			if err := deploy.dynamicClient.Delete(ctx, &rbacv1.Role{Name: roleName, Namespace: deploy.radixDeployment.Namespace}); client.IgnoreNotFound(err) != nil {
				return fmt.Errorf("failed to delete external dns secret role: %w", err)
			}
			if err := deploy.dynamicClient.Delete(ctx, &rbacv1.RoleBinding{Name: roleName, Namespace: deploy.radixDeployment.Namespace}); client.IgnoreNotFound(err) != nil {
				return fmt.Errorf("failed to delete external dns secret rolebinding: %w", err)
			}
		}
		return nil
	}

	if err := deploy.grantAdminAccessToSecrets(ctx, externalDnsAdminRoleName, secretNames, nil); err != nil {
		return fmt.Errorf("failed to grant admin access to external dns secrets: %w", err)
	}

	if err := deploy.grantReaderAccessToSecrets(ctx, externalDnsReaderRoleName, secretNames, nil); err != nil {
		return fmt.Errorf("failed to grant reader access to external dns secrets: %w", err)
	}

	return nil
}

func (deploy *Deployment) grantAccessToComponentRuntimeSecrets(ctx context.Context, component radixv1.RadixCommonDeployComponent, secretNames []string) error {
	if len(secretNames) == 0 {
		err := deploy.garbageCollectRoleBindingsNoLongerInSpecForComponent(ctx, component)
		if err != nil {
			return err
		}

		err = deploy.garbageCollectRolesNoLongerInSpecForComponent(ctx, component)
		if err != nil {
			return err
		}

		return nil
	}

	extraLabels := getComponentSecretRbaclabels(deploy.registration.Name, component.GetName())
	adminRoleName := fmt.Sprintf("radix-app-adm-%s", component.GetName())
	readerRoleName := fmt.Sprintf("radix-app-reader-%s", component.GetName())

	if err := deploy.grantAdminAccessToSecrets(ctx, adminRoleName, secretNames, extraLabels); err != nil {
		return err
	}

	return deploy.grantReaderAccessToSecrets(ctx, readerRoleName, secretNames, extraLabels)
}

func (deploy *Deployment) grantAdminAccessToSecrets(ctx context.Context, roleName string, secretNames []string, extraLabels map[string]string) error {
	namespace, registration := deploy.radixDeployment.Namespace, deploy.registration
	roleLabels := labels.Merge(labels.ForApplicationName(registration.Name), extraLabels)

	role := &rbacv1.Role{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, role, func() error {
		role.Labels = labels.Merge(role.Labels, roleLabels)
		role.Rules = []rbacv1.PolicyRule{
			{
				APIGroups:     []string{""},
				Resources:     []string{"secrets"},
				ResourceNames: secretNames,
				Verbs:         []string{"get", "list", "watch", "update", "patch", "delete"},
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", role.Namespace).Str("role", role.Name).Str("op", string(op)).Msg("reconcile Role")
	}

	rb := &rbacv1.RoleBinding{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err = controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, rb, func() error {
		rb.Labels = labels.Merge(rb.Labels, roleLabels)
		rb.RoleRef = rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     k8s.KindRole,
			Name:     roleName,
		}
		rb.Subjects = utils.GetAppAdminRbacSubjects(deploy.cfg, registration)
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", rb.Namespace).Str("rolebinding", rb.Name).Str("op", string(op)).Msg("reconcile RoleBinding")
	}
	return nil
}

func (deploy *Deployment) grantReaderAccessToSecrets(ctx context.Context, roleName string, secretNames []string, extraLabels map[string]string) error {
	namespace, registration := deploy.radixDeployment.Namespace, deploy.registration
	roleLabels := labels.Merge(labels.ForApplicationName(registration.Name), extraLabels)

	role := &rbacv1.Role{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, role, func() error {
		role.Labels = labels.Merge(role.Labels, roleLabels)
		role.Rules = []rbacv1.PolicyRule{
			{
				APIGroups:     []string{""},
				Resources:     []string{"secrets"},
				ResourceNames: secretNames,
				Verbs:         []string{"get", "list", "watch"},
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", role.Namespace).Str("role", role.Name).Str("op", string(op)).Msg("reconcile Role")
	}

	rb := &rbacv1.RoleBinding{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err = controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, rb, func() error {
		rb.Labels = labels.Merge(rb.Labels, roleLabels)
		rb.RoleRef = rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     k8s.KindRole,
			Name:     roleName,
		}
		rb.Subjects = utils.GetAppReaderRbacSubjects(registration)
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", rb.Namespace).Str("rolebinding", rb.Name).Str("op", string(op)).Msg("reconcile RoleBinding")
	}
	return nil
}

func (deploy *Deployment) garbageCollectRoleBindingsNoLongerInSpecForComponent(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	roleBindings := &rbacv1.RoleBindingList{}
	if err := deploy.dynamicClient.List(ctx, roleBindings,
		client.InNamespace(deploy.radixDeployment.GetNamespace()),
		client.MatchingLabels(getComponentSecretRbaclabels(deploy.registration.Name, component.GetName())),
	); err != nil {
		return err
	}

	for _, rb := range roleBindings.Items {
		if err := deploy.dynamicClient.Delete(ctx, &rb); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (deploy *Deployment) garbageCollectRoleBindingsNoLongerInSpec(ctx context.Context) error {
	roleBindings := &rbacv1.RoleBindingList{}
	if err := deploy.dynamicClient.List(ctx, roleBindings, client.InNamespace(deploy.radixDeployment.GetNamespace())); err != nil {
		return nil
	}

	for _, roleBinding := range roleBindings.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&roleBinding)
		if !ok {
			continue
		}

		if !componentName.ExistInDeploymentSpec(deploy.radixDeployment) {
			if err := deploy.dynamicClient.Delete(ctx, &roleBinding); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}
