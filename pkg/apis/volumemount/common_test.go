package volumemount

import (
	"context"

	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	operatorUtils "github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/suite"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type volumeMountTestScenario struct {
	name               string
	radixVolumeMount   radixv1.RadixVolumeMount
	expectedVolumeName string
	expectedError      string
	expectedPvcName    string
}

type testSuite struct {
	suite.Suite
	dynamicClient client.Client
}

func (s *testSuite) SetupTest() {
	s.setupTest()
}

func (s *testSuite) SetupSubTest() {
	s.setupTest()
}

func (s *testSuite) setupTest() {
	s.dynamicClient = test.CreateClient()
}

func (s *testSuite) createEnvNamespace(appName, envName string) string {
	ns := operatorUtils.GetEnvironmentNamespace(appName, envName)
	err := s.dynamicClient.Create(context.Background(), &corev1.Namespace{Name: ns})
	s.Require().NoError(client.IgnoreAlreadyExists(err))
	return ns
}

func (s *testSuite) getPVC(namespace, name string) (*corev1.PersistentVolumeClaim, error) {
	pvc := &corev1.PersistentVolumeClaim{}
	err := s.dynamicClient.Get(context.Background(), client.ObjectKey{Namespace: namespace, Name: name}, pvc)
	return pvc, err
}

func (s *testSuite) getPV(name string) (*corev1.PersistentVolume, error) {
	pv := &corev1.PersistentVolume{}
	err := s.dynamicClient.Get(context.Background(), client.ObjectKey{Name: name}, pv)
	return pv, err
}

func buildRd(appName string, environment string, componentName string, identityAzureClientId string, radixVolumeMounts []radixv1.RadixVolumeMount) *radixv1.RadixDeployment {
	return operatorUtils.ARadixDeployment().
		WithAppName(appName).
		WithEnvironment(environment).
		WithComponents(operatorUtils.NewDeployComponentBuilder().
			WithName(componentName).
			WithIdentity(&radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: identityAzureClientId}}).
			WithVolumeMounts(radixVolumeMounts...)).
		BuildRD()
}
