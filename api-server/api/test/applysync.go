package test

import (
	"context"

	certfake "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/fake"
	"github.com/equinor/radix-operator/pkg/apis/application"
	"github.com/equinor/radix-operator/pkg/apis/applicationconfig"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	commontest "github.com/equinor/radix-operator/pkg/apis/test"
	operatorutils "github.com/equinor/radix-operator/pkg/apis/utils"
	radixclient "github.com/equinor/radix-operator/pkg/client/clientset/versioned"
	kedav2 "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned"
	"k8s.io/client-go/kubernetes"
	dynamicclient "sigs.k8s.io/controller-runtime/pkg/client"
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
func ApplyDeploymentWithSync(client kubernetes.Interface, radixclient radixclient.Interface, kedaClient kedav2.Interface, dynamicClient dynamicclient.Client, commonTestUtils *commontest.Utils, secretproviderclient secretsstorevclient.Interface, certClient *certfake.Clientset, deploymentBuilder operatorutils.DeploymentBuilder) error {
	applicationBuilder := deploymentBuilder.GetApplicationBuilder()
	registrationBuilder := applicationBuilder.GetRegistrationBuilder()

	err := ApplyApplicationWithSync(client, radixclient, kedaClient, commonTestUtils, applicationBuilder)
	if err != nil {
		return err
	}

	kubeUtils, _ := kube.New(client, radixclient, kedaClient, secretproviderclient)
	rd, _ := commonTestUtils.ApplyDeployment(context.Background(), deploymentBuilder)
	rr := registrationBuilder.BuildRR()
	auxResourceManagers := []deployment.AuxiliaryResourceManager{
		deployment.NewOAuthProxyResourceManager(rd, rr, kubeUtils, dynamicClient, config.Config{}),
		deployment.NewOAuthRedisResourceManager(rd, rr, kubeUtils, dynamicClient, config.Config{}),
	}
	deploymentSyncer := deployment.NewDeploymentSyncer(client, kubeUtils, radixclient, dynamicClient, certClient, rr, rd, auxResourceManagers, config.Config{})
	return deploymentSyncer.OnSync(context.Background())
}
