package kube

import (
	"context"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GetRadixAlert Gets radix alert using lister if present
func (kubeutil *Kube) GetRadixAlert(ctx context.Context, namespace, name string) (*v1.RadixAlert, error) {
	var alert *v1.RadixAlert
	var err error

	if kubeutil.RadixAlertLister != nil {
		alert, err = kubeutil.RadixAlertLister.RadixAlerts(namespace).Get(name)
		if err != nil {
			return nil, err
		}
	} else {
		alert, err = kubeutil.radixclient.RadixV1().RadixAlerts(namespace).Get(ctx, name, metav1.GetOptions{})
		if err != nil {
			return nil, err
		}
	}

	return alert, nil
}
