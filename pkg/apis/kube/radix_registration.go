package kube

import (
	"context"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GetRegistration Gets registration using lister if present
func (kubeutil *Kube) GetRegistration(ctx context.Context, name string) (*v1.RadixRegistration, error) {
	var registration *v1.RadixRegistration
	var err error

	if kubeutil.RrLister != nil {
		registration, err = kubeutil.RrLister.Get(name)
		if err != nil {
			return nil, err
		}
	} else {
		registration, err = kubeutil.radixclient.RadixV1().RadixRegistrations().Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
	}

	return registration, nil
}
