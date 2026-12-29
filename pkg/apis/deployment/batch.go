package deployment

import (
	"context"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func (deploy *Deployment) garbageCollectRadixBatchesNoLongerInSpec(ctx context.Context) error {
	batches := &v1.RadixBatchList{}
	if err := deploy.dynamicClient.List(ctx, batches, client.InNamespace(deploy.radixDeployment.GetNamespace())); err != nil {
		return err
	}

	for _, batch := range batches.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&batch)
		if !ok {
			continue
		}

		if !componentName.ExistInDeploymentSpecJobList(deploy.radixDeployment) {
			if err := deploy.dynamicClient.Delete(ctx, &batch); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}
