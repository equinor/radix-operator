package volumemount

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func Test_GarbageCollectVolumeMountsSecretsNoLongerInSpecForComponent(t *testing.T) {
	const namespace = "anyapp-anyenv"
	secret := func(name, component, mountType string) *corev1.Secret {
		return &corev1.Secret{Name: name, Namespace: namespace, Labels: map[string]string{
			kube.RadixComponentLabel: component, kube.RadixMountTypeLabel: mountType,
		}}
	}
	dynamicClient := test.CreateClient(
		secret("removed-blobfuse2-creds", "web", string(radixv1.MountTypeBlobFuse2Fuse2CsiAzure)),
		secret("current-blobfuse2-creds", "web", string(radixv1.MountTypeBlobFuse2Fuse2CsiAzure)),
		secret("other-component-creds", "other", string(radixv1.MountTypeBlobFuse2Fuse2CsiAzure)),
	)

	err := GarbageCollectVolumeMountsSecretsNoLongerInSpecForComponent(context.Background(), dynamicClient, namespace, &radixv1.RadixDeployComponent{Name: "web"}, []string{"current-blobfuse2-creds"})
	require.NoError(t, err)

	exists := func(name string) bool {
		err := dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: namespace, Name: name}, &corev1.Secret{})
		return err == nil
	}
	assert.False(t, exists("removed-blobfuse2-creds"))
	assert.True(t, exists("current-blobfuse2-creds"))
	assert.True(t, exists("other-component-creds"))
}
