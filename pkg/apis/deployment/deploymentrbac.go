package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/defaults/k8s"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func configureRbacForRadixJobSchedulers(ctx context.Context, deploy *Deployment) error {
	namespace := deploy.radixDeployment.Namespace
	appName := deploy.radixDeployment.Spec.AppName //nolint:staticcheck

	serviceAccount := &corev1.ServiceAccount{
		Name:      defaults.RadixJobSchedulerServiceAccountName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, serviceAccount, func() error {
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to create service account for radix job scheduler: %w", err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", serviceAccount.Namespace).Str("serviceaccount", serviceAccount.Name).Str("op", string(op)).Msg("reconcile job scheduler ServiceAccount")
	}

	rb := &rbacv1.RoleBinding{
		Name:      defaults.RadixJobSchedulerRoleName,
		Namespace: namespace,
	}
	op, err = controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, rb, func() error {
		rb.Labels = labels.Merge(rb.Labels, labels.ForApplicationName(appName))
		rb.RoleRef = rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     k8s.KindClusterRole,
			Name:     defaults.RadixJobSchedulerRoleName,
		}
		rb.Subjects = []rbacv1.Subject{
			{
				Kind:      rbacv1.ServiceAccountKind,
				Name:      serviceAccount.Name,
				Namespace: serviceAccount.Namespace,
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", rb.Namespace).Str("rolebinding", rb.Name).Str("op", string(op)).Msg("reconcile job scheduler RoleBinding")
	}
	return nil
}
