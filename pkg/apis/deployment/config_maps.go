package deployment

import (
	"context"
	"errors"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (deploy *Deployment) garbageCollectConfigMapsNoLongerInSpec(ctx context.Context) error {
	namespace := deploy.radixDeployment.Namespace

	envVarConfigMaps := &corev1.ConfigMapList{}
	if err := deploy.dynamicClient.List(ctx, envVarConfigMaps,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForEnvVarsConfigMap()),
	); err != nil {
		return err
	}

	envVarMetadataConfigMaps := &corev1.ConfigMapList{}
	if err := deploy.dynamicClient.List(ctx, envVarMetadataConfigMaps,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForEnvVarsMetadataConfigMap()),
	); err != nil {
		return err
	}

	cms := append(envVarConfigMaps.Items, envVarMetadataConfigMaps.Items...)

	var errs []error

	// Iterate existing config maps. Check if any of them belong to components which no longer exist
	for _, cm := range cms {
		componentName, ok := RadixComponentNameFromComponentLabel(&cm)
		if !ok {
			return fmt.Errorf("could not determine component name from labels in config map %s", cm.Name)
		}

		if !componentName.ExistInDeploymentSpec(deploy.radixDeployment) {
			log.Ctx(ctx).Debug().Msgf("ConfigMap object %s in namespace %s belongs to deleted component %s, garbage collecting the configmap", cm.Name, namespace, componentName)
			if err := deploy.dynamicClient.Delete(ctx, &cm); client.IgnoreNotFound(err) != nil {
				errs = append(errs, err)
			}
		}
	}
	return errors.Join(errs...)
}
