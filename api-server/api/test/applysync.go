package test

import (
	"context"

	cmv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	certfake "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/fake"
	"github.com/equinor/radix-operator/pkg/apis/application"
	"github.com/equinor/radix-operator/pkg/apis/applicationconfig"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	commontest "github.com/equinor/radix-operator/pkg/apis/test"
	operatorutils "github.com/equinor/radix-operator/pkg/apis/utils"
	radixclient "github.com/equinor/radix-operator/pkg/client/clientset/versioned"
	kedav1 "github.com/kedacore/keda/v2/apis/keda/v1alpha1"
	kedav2 "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	networkingv1 "k8s.io/api/networking/v1"
	policyv1 "k8s.io/api/policy/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/client-go/kubernetes"
	dynamicclient "sigs.k8s.io/controller-runtime/pkg/client"
	secretsstorev1 "sigs.k8s.io/secrets-store-csi-driver/apis/v1"
	secretsstorevclient "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned"
)

// ApplyRegistrationWithSync syncs based on registration builder
func ApplyRegistrationWithSync(client kubernetes.Interface, radixclient radixclient.Interface, kedaClient kedav2.Interface, commonTestUtils *commontest.Utils, registrationBuilder operatorutils.RegistrationBuilder) error {
	kubeUtils, _ := kube.New(client, radixclient, kedaClient, nil)
	_, err := commonTestUtils.ApplyRegistration(registrationBuilder)
	if err != nil {
		return err
	}

	registration := application.NewApplication(client, kubeUtils, radixclient, registrationBuilder.BuildRR(), config.Config{})
	return registration.OnSync(context.Background())
}

// ApplyApplicationWithSync syncs based on application builder, and default builder for registration.
func ApplyApplicationWithSync(client kubernetes.Interface, radixclient radixclient.Interface, kedaClient kedav2.Interface, commonTestUtils *commontest.Utils, applicationBuilder operatorutils.ApplicationBuilder) error {
	registrationBuilder := applicationBuilder.GetRegistrationBuilder()

	err := ApplyRegistrationWithSync(client, radixclient, kedaClient, commonTestUtils, registrationBuilder)
	if err != nil {
		return err
	}

	kubeUtils, _ := kube.New(client, radixclient, kedaClient, nil)

	_, err = commonTestUtils.ApplyApplication(applicationBuilder)
	if err != nil {
		return err
	}

	applicationConfig := applicationconfig.NewApplicationConfig(client, kubeUtils, radixclient, registrationBuilder.BuildRR(), applicationBuilder.BuildRA(), config.Config{})
	return applicationConfig.OnSync(context.Background())
}

// ApplyDeploymentWithSync syncs based on deployment builder, and default builders for application and registration.
func ApplyDeploymentWithSync(kubeClient kubernetes.Interface, radixclient radixclient.Interface, kedaClient kedav2.Interface, dynamicClient dynamicclient.Client, commonTestUtils *commontest.Utils, secretproviderclient secretsstorevclient.Interface, certClient *certfake.Clientset, deploymentBuilder operatorutils.DeploymentBuilder) error {
	applicationBuilder := deploymentBuilder.GetApplicationBuilder()
	registrationBuilder := applicationBuilder.GetRegistrationBuilder()

	err := ApplyApplicationWithSync(kubeClient, radixclient, kedaClient, commonTestUtils, applicationBuilder)
	if err != nil {
		return err
	}

	ctx := context.Background()
	rd, _ := commonTestUtils.ApplyDeployment(ctx, deploymentBuilder)
	rr := registrationBuilder.BuildRR()
	if err := SyncRadixDeploymentToDynamic(ctx, dynamicClient, radixclient, rd.Namespace); err != nil {
		return err
	}
	if err := dynamicClient.Get(ctx, dynamicclient.ObjectKeyFromObject(rd), rd); err != nil {
		return err
	}

	auxResourceManagers := []deployment.AuxiliaryResourceManager{
		deployment.NewOAuthProxyResourceManager(rd, rr, dynamicClient, config.Config{}),
		deployment.NewOAuthRedisResourceManager(rd, rr, dynamicClient, config.Config{}),
	}
	deploymentSyncer := deployment.NewDeploymentSyncer(dynamicClient, rr, rd, auxResourceManagers, config.Config{})
	if err := deploymentSyncer.OnSync(ctx); err != nil {
		return err
	}
	return MirrorDynamicToStaticClients(ctx, rd.Namespace, dynamicClient, kubeClient, radixclient, kedaClient, secretproviderclient, certClient)
}

// SyncRadixDeploymentToDynamic ensures RadixDeployments in radixClient exist in dynamicClient before OnSync.
func SyncRadixDeploymentToDynamic(ctx context.Context, dynamicClient dynamicclient.Client, radixClient radixclient.Interface, namespace string) error {
	rdList, err := radixClient.RadixV1().RadixDeployments(namespace).List(ctx, metav1.ListOptions{})
	if err != nil {
		return err
	}
	for i := range rdList.Items {
		rd := rdList.Items[i].DeepCopy()
		rd.ResourceVersion = ""
		existing := &radixv1.RadixDeployment{}
		err := dynamicClient.Get(ctx, dynamicclient.ObjectKeyFromObject(rd), existing)
		if k8serrors.IsNotFound(err) {
			if err := dynamicClient.Create(ctx, rd); err != nil {
				return err
			}
		} else if err != nil {
			return err
		} else {
			existing.Spec = rd.Spec
			existing.Labels = rd.Labels
			existing.Annotations = rd.Annotations
			if err := dynamicClient.Update(ctx, existing); err != nil {
				return err
			}
		}
	}
	return nil
}

// MirrorDynamicToStaticClients mirrors resources written by DeploymentSyncer into legacy fake clients used by api-server tests.
func MirrorDynamicToStaticClients(ctx context.Context, namespace string, dynClient dynamicclient.Client, kubeClient kubernetes.Interface, radixClient radixclient.Interface, kedaClient kedav2.Interface, secretProviderClient secretsstorevclient.Interface, certClient *certfake.Clientset) error {
	rds := &radixv1.RadixDeploymentList{}
	if err := dynClient.List(ctx, rds, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range rds.Items {
		rd := rds.Items[i].DeepCopy()
		if _, err := radixClient.RadixV1().RadixDeployments(namespace).UpdateStatus(ctx, rd, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := radixClient.RadixV1().RadixDeployments(namespace).Create(ctx, rd, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	deploys := &appsv1.DeploymentList{}
	if err := dynClient.List(ctx, deploys, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range deploys.Items {
		d := deploys.Items[i].DeepCopy()
		if _, err := kubeClient.AppsV1().Deployments(namespace).Update(ctx, d, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.AppsV1().Deployments(namespace).Create(ctx, d, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	cms := &corev1.ConfigMapList{}
	if err := dynClient.List(ctx, cms, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range cms.Items {
		cm := cms.Items[i].DeepCopy()
		if _, err := kubeClient.CoreV1().ConfigMaps(namespace).Update(ctx, cm, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.CoreV1().ConfigMaps(namespace).Create(ctx, cm, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	secrets := &corev1.SecretList{}
	if err := dynClient.List(ctx, secrets, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range secrets.Items {
		s := secrets.Items[i].DeepCopy()
		if _, err := kubeClient.CoreV1().Secrets(namespace).Update(ctx, s, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.CoreV1().Secrets(namespace).Create(ctx, s, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	svcs := &corev1.ServiceList{}
	if err := dynClient.List(ctx, svcs, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range svcs.Items {
		s := svcs.Items[i].DeepCopy()
		if _, err := kubeClient.CoreV1().Services(namespace).Update(ctx, s, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.CoreV1().Services(namespace).Create(ctx, s, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	sas := &corev1.ServiceAccountList{}
	if err := dynClient.List(ctx, sas, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range sas.Items {
		sa := sas.Items[i].DeepCopy()
		if _, err := kubeClient.CoreV1().ServiceAccounts(namespace).Update(ctx, sa, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.CoreV1().ServiceAccounts(namespace).Create(ctx, sa, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	roles := &rbacv1.RoleList{}
	if err := dynClient.List(ctx, roles, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range roles.Items {
		r := roles.Items[i].DeepCopy()
		if _, err := kubeClient.RbacV1().Roles(namespace).Update(ctx, r, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.RbacV1().Roles(namespace).Create(ctx, r, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	rbs := &rbacv1.RoleBindingList{}
	if err := dynClient.List(ctx, rbs, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range rbs.Items {
		rb := rbs.Items[i].DeepCopy()
		if _, err := kubeClient.RbacV1().RoleBindings(namespace).Update(ctx, rb, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.RbacV1().RoleBindings(namespace).Create(ctx, rb, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	pdbs := &policyv1.PodDisruptionBudgetList{}
	if err := dynClient.List(ctx, pdbs, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range pdbs.Items {
		p := pdbs.Items[i].DeepCopy()
		if _, err := kubeClient.PolicyV1().PodDisruptionBudgets(namespace).Update(ctx, p, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.PolicyV1().PodDisruptionBudgets(namespace).Create(ctx, p, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	nps := &networkingv1.NetworkPolicyList{}
	if err := dynClient.List(ctx, nps, dynamicclient.InNamespace(namespace)); err != nil {
		return err
	}
	for i := range nps.Items {
		np := nps.Items[i].DeepCopy()
		if _, err := kubeClient.NetworkingV1().NetworkPolicies(namespace).Update(ctx, np, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
			if _, err := kubeClient.NetworkingV1().NetworkPolicies(namespace).Create(ctx, np, metav1.CreateOptions{}); err != nil {
				return err
			}
		} else if err != nil {
			return err
		}
	}

	if kedaClient != nil {
		sos := &kedav1.ScaledObjectList{}
		if err := dynClient.List(ctx, sos, dynamicclient.InNamespace(namespace)); err != nil {
			return err
		}
		for i := range sos.Items {
			so := sos.Items[i].DeepCopy()
			if _, err := kedaClient.KedaV1alpha1().ScaledObjects(namespace).Update(ctx, so, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
				if _, err := kedaClient.KedaV1alpha1().ScaledObjects(namespace).Create(ctx, so, metav1.CreateOptions{}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
	}

	if secretProviderClient != nil {
		spcs := &secretsstorev1.SecretProviderClassList{}
		if err := dynClient.List(ctx, spcs, dynamicclient.InNamespace(namespace)); err != nil {
			return err
		}
		for i := range spcs.Items {
			spc := spcs.Items[i].DeepCopy()
			if _, err := secretProviderClient.SecretsstoreV1().SecretProviderClasses(namespace).Update(ctx, spc, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
				if _, err := secretProviderClient.SecretsstoreV1().SecretProviderClasses(namespace).Create(ctx, spc, metav1.CreateOptions{}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
	}

	if certClient != nil {
		certs := &cmv1.CertificateList{}
		if err := dynClient.List(ctx, certs, dynamicclient.InNamespace(namespace)); err != nil {
			return err
		}
		for i := range certs.Items {
			c := certs.Items[i].DeepCopy()
			if _, err := certClient.CertmanagerV1().Certificates(namespace).Update(ctx, c, metav1.UpdateOptions{}); k8serrors.IsNotFound(err) {
				if _, err := certClient.CertmanagerV1().Certificates(namespace).Create(ctx, c, metav1.CreateOptions{}); err != nil {
					return err
				}
			} else if err != nil {
				return err
			}
		}
	}

	return nil
}
