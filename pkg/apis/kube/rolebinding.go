package kube

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/defaults/k8s"
	"github.com/rs/zerolog/log"
	rbacv1 "k8s.io/api/rbac/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/strategicpatch"
)

// GetRolebindingToRoleWithLabelsForSubjects Get rolebinding object with subjects as input
func GetRolebindingToRoleWithLabelsForSubjects(roleName string, subjects []rbacv1.Subject, labels map[string]string) *rbacv1.RoleBinding {
	return getRoleBindingForSubjects(roleName, k8s.KindRole, subjects, labels)
}

// GetRolebindingToClusterRoleForSubjects Get role binding object for list of subjects
func GetRolebindingToClusterRoleForSubjects(appName, roleName string, subjects []rbacv1.Subject) *rbacv1.RoleBinding {
	return GetRolebindingToClusterRoleForSubjectsWithLabels(roleName, subjects, map[string]string{
		RadixAppLabel: appName,
	})
}

// GetRolebindingToClusterRoleForSubjectsWithLabels Get role binding object for list of subjects with labels set
func GetRolebindingToClusterRoleForSubjectsWithLabels(roleName string, subjects []rbacv1.Subject, labels map[string]string) *rbacv1.RoleBinding {
	return getRoleBindingForSubjects(roleName, k8s.KindClusterRole, subjects, labels)
}

// GetRolebindingToRoleForServiceAccountWithLabels Get role binding object
func GetRolebindingToRoleForServiceAccountWithLabels(roleName, serviceAccountName, serviceAccountNamespace string, labels map[string]string) *rbacv1.RoleBinding {
	subjects := []rbacv1.Subject{
		{
			Kind:      rbacv1.ServiceAccountKind,
			Name:      serviceAccountName,
			Namespace: serviceAccountNamespace,
		}}

	return getRoleBindingForSubjects(roleName, k8s.KindRole, subjects, labels)
}

func getRoleBindingForSubjects(roleName, kind string, subjects []rbacv1.Subject, labels map[string]string) *rbacv1.RoleBinding {
	return &rbacv1.RoleBinding{
		APIVersion: rbacv1.SchemeGroupVersion.Identifier(),
		Kind:       k8s.KindRoleBinding,
		Name:       roleName,
		Labels:     labels,
		RoleRef: rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     kind,
			Name:     roleName,
		},
		Subjects: subjects,
	}
}

// ApplyRoleBinding Creates or updates role
func (kubeutil *Kube) ApplyRoleBinding(ctx context.Context, namespace string, role *rbacv1.RoleBinding) error {
	logger := log.Ctx(ctx)
	logger.Debug().Msgf("Apply role binding %s", role.Name)
	oldRoleBinding, err := kubeutil.GetRoleBinding(ctx, namespace, role.GetName())
	if err != nil && errors.IsNotFound(err) {
		createdRoleBinding, err := kubeutil.kubeClient.RbacV1().RoleBindings(namespace).Create(ctx, role, metav1.CreateOptions{})
		if err != nil {
			return fmt.Errorf("failed to create role binding object: %w", err)
		}

		logger.Debug().Msgf("Created role binding: %s in namespace %s", createdRoleBinding.Name, namespace)
		return nil

	} else if err != nil {
		return fmt.Errorf("failed to get role binding object: %w", err)
	}

	logger.Debug().Msgf("Role binding object %s already exists in namespace %s, updating the object now", role.GetName(), namespace)

	newRoleBinding := oldRoleBinding.DeepCopy()
	newRoleBinding.ObjectMeta.OwnerReferences = role.ObjectMeta.OwnerReferences
	newRoleBinding.ObjectMeta.Labels = role.Labels
	newRoleBinding.Subjects = role.Subjects

	oldRoleBindingJSON, err := json.Marshal(oldRoleBinding)
	if err != nil {
		return fmt.Errorf("failed to marshal old role binding object: %w", err)
	}

	newRoleBindingJSON, err := json.Marshal(newRoleBinding)
	if err != nil {
		return fmt.Errorf("failed to marshal new role binding object: %w", err)
	}

	patchBytes, err := strategicpatch.CreateTwoWayMergePatch(oldRoleBindingJSON, newRoleBindingJSON, rbacv1.RoleBinding{})
	if err != nil {
		return fmt.Errorf("failed to create two way merge patch role binding objects: %w", err)
	}

	if !IsEmptyPatch(patchBytes) {
		patchedRoleBinding, err := kubeutil.kubeClient.RbacV1().RoleBindings(namespace).Patch(ctx, role.GetName(), types.StrategicMergePatchType, patchBytes, metav1.PatchOptions{})
		if err != nil {
			return fmt.Errorf("failed to patch role binding object: %w", err)
		}
		logger.Debug().Msgf("Patched role binding: %s in namespace %s", patchedRoleBinding.Name, namespace)
	} else {
		logger.Debug().Msgf("No need to patch role binding: %s", role.GetName())
	}

	return nil
}

// ApplyClusterRoleBinding Creates or updates cluster-role-binding
func (kubeutil *Kube) ApplyClusterRoleBinding(ctx context.Context, clusterrolebinding *rbacv1.ClusterRoleBinding) error {
	logger := log.Ctx(ctx)
	logger.Debug().Msgf("Apply clusterrolebinding %s", clusterrolebinding.Name)
	oldClusterRoleBinding, err := kubeutil.kubeClient.RbacV1().ClusterRoleBindings().Get(ctx, clusterrolebinding.Name, metav1.GetOptions{})
	if err != nil && errors.IsNotFound(err) {
		createdClusterRoleBinding, err := kubeutil.kubeClient.RbacV1().ClusterRoleBindings().Create(ctx, clusterrolebinding, metav1.CreateOptions{})
		if err != nil {
			return fmt.Errorf("failed to create cluster role binding object: %w", err)
		}

		logger.Debug().Msgf("Created cluster role binding: %s", createdClusterRoleBinding.Name)
		return nil

	} else if err != nil {
		return fmt.Errorf("failed to get cluster role binding object: %w", err)
	}

	logger.Debug().Msgf("Role binding object %s already exists, updating the object now", clusterrolebinding.GetName())

	newClusterRoleBinding := oldClusterRoleBinding.DeepCopy()
	newClusterRoleBinding.ObjectMeta.OwnerReferences = clusterrolebinding.OwnerReferences
	newClusterRoleBinding.ObjectMeta.Labels = clusterrolebinding.Labels
	newClusterRoleBinding.Subjects = clusterrolebinding.Subjects

	oldClusterRoleBindingJSON, err := json.Marshal(oldClusterRoleBinding)
	if err != nil {
		return fmt.Errorf("failed to marshal old cluster role binding object: %w", err)
	}

	newClusterRoleBindingJSON, err := json.Marshal(newClusterRoleBinding)
	if err != nil {
		return fmt.Errorf("failed to marshal new cluster role binding object: %w", err)
	}

	patchBytes, err := strategicpatch.CreateTwoWayMergePatch(oldClusterRoleBindingJSON, newClusterRoleBindingJSON, rbacv1.ClusterRoleBinding{})
	if err != nil {
		return fmt.Errorf("failed to create two way merge patch cluster role binding objects: %w", err)
	}

	if !IsEmptyPatch(patchBytes) {
		patchedClusterRoleBinding, err := kubeutil.kubeClient.RbacV1().ClusterRoleBindings().Patch(ctx, clusterrolebinding.GetName(), types.StrategicMergePatchType, patchBytes, metav1.PatchOptions{})
		if err != nil {
			return fmt.Errorf("failed to patch cluster role binding object: %w", err)
		}
		logger.Debug().Msgf("Patched cluster role binding: %s", patchedClusterRoleBinding.Name)
	} else {
		logger.Debug().Msgf("No need to patch cluster role binding: %s", clusterrolebinding.GetName())
	}

	return nil
}

// GetRoleBinding Gets rolebinding
func (kubeutil *Kube) GetRoleBinding(ctx context.Context, namespace, name string) (*rbacv1.RoleBinding, error) {
	var role *rbacv1.RoleBinding
	var err error

	if kubeutil.RoleBindingLister != nil {
		role, err = kubeutil.RoleBindingLister.RoleBindings(namespace).Get(name)
		if err != nil {
			return nil, err
		}
	} else {
		role, err = kubeutil.kubeClient.RbacV1().RoleBindings(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
	}

	return role, nil
}

// DeleteRoleBinding Deletes a rolebinding in a namespace
func (kubeutil *Kube) DeleteRoleBinding(ctx context.Context, namespace, name string) error {
	_, err := kubeutil.GetRoleBinding(ctx, namespace, name)
	if err != nil && errors.IsNotFound(err) {
		return nil
	} else if err != nil {
		return fmt.Errorf("failed to get rolebinding object: %w", err)
	}
	err = kubeutil.kubeClient.RbacV1().RoleBindings(namespace).Delete(ctx, name, metav1.DeleteOptions{})
	if err != nil {
		return fmt.Errorf("failed to delete rolebinding object: %w", err)
	}
	return nil
}
