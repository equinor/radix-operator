package deployment

import (
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	secretsstorev1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

func getOwnerReferenceOfSecretProviderClass(secretProviderClass *secretsstorev1.SecretProviderClass) metav1.OwnerReference {
	return metav1.OwnerReference{
		APIVersion: "secrets-store.csi.x-k8s.io/v1",
		Kind:       "SecretProviderClass",
		Name:       secretProviderClass.Name,
		UID:        secretProviderClass.UID,
		// Controller is not set due too only one OwnerReference's controller can be set as `true`
	}
}

func isOwnerReference(targetMeta, ownerMeta metav1.ObjectMeta) bool {
	for _, targetOwnerReference := range targetMeta.OwnerReferences {
		if targetOwnerReference.Name == ownerMeta.Name && targetOwnerReference.UID == ownerMeta.UID {
			return true
		}
	}
	return false
}
