package deployment

import (
	"context"
	"errors"
	"fmt"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	policyv1 "k8s.io/api/policy/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func componentShallHavePdb(component v1.RadixCommonDeployComponent) bool {
	return getDeployComponentReplicas(component, nil) > 1
}

func (deploy *Deployment) createOrUpdatePodDisruptionBudget(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	if !componentShallHavePdb(component) {
		return nil
	}
	namespace := deploy.radixDeployment.Namespace
	componentName := component.GetName()

	pdb := &policyv1.PodDisruptionBudget{
		Name:      GetPDBNameForComponent(componentName),
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, pdb, func() error {
		pdb.Labels = labels.Merge(pdb.Labels, labels.ForComponentName(componentName))
		pdb.Spec = policyv1.PodDisruptionBudgetSpec{
			MinAvailable: &intstr.IntOrString{
				IntVal: 1,
			},
			Selector: &metav1.LabelSelector{
				MatchLabels: labels.ForComponentName(componentName),
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("pdb", pdb.Name).Str("namespace", namespace).Str("op", string(op)).Msg("reconcile PodDisruptionBudget")
	}
	return nil
}

func (deploy *Deployment) garbageCollectPodDisruptionBudgetNoLongerInSpecForComponent(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	if componentShallHavePdb(component) {
		return nil
	}
	namespace := deploy.radixDeployment.Namespace
	componentName := component.GetName()

	pdbs := &policyv1.PodDisruptionBudgetList{}
	if err := deploy.dynamicClient.List(ctx, pdbs,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForComponentName(componentName)),
	); err != nil {
		return err
	}

	var errs []error
	for _, pdb := range pdbs.Items {
		if err := deploy.dynamicClient.Delete(ctx, &pdb); client.IgnoreNotFound(err) != nil {
			errs = append(errs, err)
		}
	}

	return errors.Join(errs...)
}

func (deploy *Deployment) garbageCollectPodDisruptionBudgetsNoLongerInSpec(ctx context.Context) error {
	namespace := deploy.radixDeployment.Namespace

	pdbs := &policyv1.PodDisruptionBudgetList{}
	if err := deploy.dynamicClient.List(ctx, pdbs, client.InNamespace(namespace)); err != nil {
		return err
	}

	var errs []error

	// Iterate existing PDBs. Check if any of them belong to components which no longer exist
	for _, pdb := range pdbs.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&pdb)
		if !ok {
			return fmt.Errorf("could not determine component name from labels in pdb %s", GetPDBNameForComponent(string(componentName)))
		}

		if !componentName.ExistInDeploymentSpecComponentList(deploy.radixDeployment) {
			log.Ctx(ctx).Debug().Msgf("PodDisruptionBudget object %s already exists in namespace %s, deleting the object now", componentName, namespace)
			if err := deploy.dynamicClient.Delete(ctx, &pdb); client.IgnoreNotFound(err) != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}

// GetPDBNameForComponent returns a PodDisruptionBudget name
func GetPDBNameForComponent(componentName string) string {
	return fmt.Sprintf("%s-pdb", componentName)
}
