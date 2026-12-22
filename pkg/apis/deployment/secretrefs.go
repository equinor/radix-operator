package deployment

import (
	"context"

	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	v1 "k8s.io/api/core/v1"
	"k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	secretsstorev1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
)

func (deploy *Deployment) createSecretRefs(ctx context.Context, namespace string, radixDeployComponent radixv1.RadixCommonDeployComponent) ([]string, error) {
	appName := deploy.registration.Name
	radixDeployComponentName := radixDeployComponent.GetName()
	radixDeploymentName := deploy.radixDeployment.GetName()
	var secretNames []string
	// TODO: Refactor to createOrUpdate
	for _, radixAzureKeyVault := range radixDeployComponent.GetSecretRefs().AzureKeyVaults {
		credsSecret, err := deploy.getAzureKeyVaultCredsSecret(ctx, namespace, appName, radixDeployComponentName, radixAzureKeyVault)
		if err != nil {
			return nil, err
		}
		if credsSecret != nil {
			secretNames = append(secretNames, credsSecret.Name)
		}
		secretProviderClass, err := deploy.getOrCreateSecretProviderClass(ctx, namespace, appName, radixDeployComponentName, radixDeploymentName, radixAzureKeyVault)
		if err != nil {
			return nil, err
		}
		if credsSecret != nil && !isOwnerReference(credsSecret.ObjectMeta, secretProviderClass.ObjectMeta) {
			updatedCredsSecret := credsSecret.DeepCopy()
			updatedCredsSecret.ObjectMeta.OwnerReferences = append(credsSecret.ObjectMeta.OwnerReferences, getOwnerReferenceOfSecretProviderClass(secretProviderClass))
			if err := deploy.dynamicClient.Update(ctx, updatedCredsSecret); err != nil {
				return nil, err
			}
		}
	}
	return secretNames, nil
}

func (deploy *Deployment) getOrCreateSecretProviderClass(ctx context.Context, namespace, appName, radixDeployComponentName, radixDeploymentName string, radixAzureKeyVault radixv1.RadixAzureKeyVault) (*secretsstorev1.SecretProviderClass, error) {
	className := kube.GetComponentSecretProviderClassName(radixDeploymentName, radixDeployComponentName, radixv1.RadixSecretRefTypeAzureKeyVault, radixAzureKeyVault.Name)
	secretProviderClass := &secretsstorev1.SecretProviderClass{}
	err := deploy.dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: className}, secretProviderClass)
	if err != nil {
		if errors.IsNotFound(err) {
			return deploy.CreateAzureKeyVaultSecretProviderClassForRadixDeployment(ctx, namespace, appName, radixDeployComponentName, radixAzureKeyVault)
		}
		return nil, err
	}
	return secretProviderClass, nil
}

func (deploy *Deployment) getAzureKeyVaultCredsSecret(ctx context.Context, namespace string, appName string, radixDeployComponentName string, azureKeyVault radixv1.RadixAzureKeyVault) (*v1.Secret, error) {
	if azureKeyVault.UseAzureIdentity != nil && *azureKeyVault.UseAzureIdentity {
		return nil, nil
	}
	return deploy.getOrCreateAzureKeyVaultCredsSecret(ctx, namespace, appName, radixDeployComponentName, azureKeyVault.Name)
}

func (deploy *Deployment) CreateAzureKeyVaultSecretProviderClassForRadixDeployment(ctx context.Context, namespace string, appName string, radixDeployComponentName string, azureKeyVault radixv1.RadixAzureKeyVault) (*secretsstorev1.SecretProviderClass, error) {
	radixDeploymentName := deploy.radixDeployment.GetName()
	tenantId := deploy.cfg.Operator.AzureKeyVaultTenantID
	identity := deploy.getIdentityFromRadixCommonDeployComponent(radixDeployComponentName)
	secretProviderClass, err := kube.BuildAzureKeyVaultSecretProviderClass(tenantId, appName, radixDeploymentName, radixDeployComponentName, azureKeyVault, identity)
	if err != nil {
		return nil, err
	}
	secretProviderClass.Namespace = namespace
	secretProviderClass.OwnerReferences = []metav1.OwnerReference{}
	if err := controllerutil.SetControllerReference(deploy.radixDeployment, secretProviderClass, deploy.dynamicClient.Scheme()); err != nil {
		return nil, err
	}
	if err := deploy.dynamicClient.Create(ctx, secretProviderClass); err != nil {
		return nil, err
	}
	return secretProviderClass, nil
}

func (deploy *Deployment) getIdentityFromRadixCommonDeployComponent(radixDeployComponentName string) *radixv1.Identity {
	if radixDeployComponent := deploy.radixDeployment.GetComponentByName(radixDeployComponentName); radixDeployComponent != nil {
		return radixDeployComponent.GetIdentity()
	}
	if radixJobDeployComponent := deploy.radixDeployment.GetJobComponentByName(radixDeployComponentName); radixJobDeployComponent != nil {
		return radixJobDeployComponent.GetIdentity()
	}
	return nil
}

func (deploy *Deployment) getOrCreateAzureKeyVaultCredsSecret(ctx context.Context, namespace, appName, componentName, azKeyVaultName string) (*v1.Secret, error) {
	secretName := defaults.GetCsiAzureKeyVaultCredsSecretName(componentName, azKeyVaultName)
	secret := &v1.Secret{}
	err := deploy.dynamicClient.Get(ctx, client.ObjectKey{Namespace: namespace, Name: secretName}, secret)
	if err != nil {
		if errors.IsNotFound(err) {
			secret = buildAzureKeyVaultCredentialsSecret(appName, componentName, secretName, azKeyVaultName)
			secret.Namespace = namespace
			if err := deploy.dynamicClient.Create(ctx, secret); err != nil {
				return nil, err
			}
			return secret, nil
		}
		return nil, err
	}
	return secret, nil
}
