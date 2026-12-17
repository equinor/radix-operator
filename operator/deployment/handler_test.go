package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/deployment"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type handlerSuite struct {
	suite.Suite
	dynamicClient client.Client
	eventRecorder *record.FakeRecorder
	config        config.Config
}

func Test_HandlerSuite(t *testing.T) {
	suite.Run(t, new(handlerSuite))
}

func (s *handlerSuite) SetupTest() {
	s.dynamicClient = test.CreateClient()
	s.config = config.Config{}
	s.eventRecorder = &record.FakeRecorder{}
}

func (s *handlerSuite) Test_NewHandler_DefaultValues() {
	h := NewHandler(s.dynamicClient, s.eventRecorder, s.config).(*handler)
	s.Same(s.dynamicClient, h.dynamicClient)
	s.Equal(s.config, h.config)
}

func (s *handlerSuite) Test_NewHandler_ConfigOptionsCalled() {
	var called bool
	configFunc := func(h *handler) { called = true }
	NewHandler(s.dynamicClient, s.eventRecorder, config.Config{}, configFunc)
	s.True(called)
}

func (s *handlerSuite) Test_Sync() {
	nonExistingRdName, inactiveRdName, activeRdMissingRrName, activeRdName := "nonexisting-rd", "inactive-rd", "missingrr-rd", "active-rd"
	appName := "any-app"
	namespace := "any-ns"

	s.Require().NoError(s.dynamicClient.Create(context.Background(), &radixv1.RadixDeployment{
		Name: inactiveRdName, Namespace: namespace,
		Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive},
	}))

	s.Require().NoError(s.dynamicClient.Create(context.Background(), &radixv1.RadixDeployment{
		Name: activeRdMissingRrName, Namespace: namespace,
		Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive},
	}))

	activeRd := &radixv1.RadixDeployment{
		Name: activeRdName, Namespace: namespace,
		Spec:   radixv1.RadixDeploymentSpec{AppName: appName}, //nolint:staticcheck
		Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive},
	}
	s.Require().NoError(s.dynamicClient.Create(context.Background(), activeRd))

	rr := &radixv1.RadixRegistration{
		Name: appName,
	}
	s.Require().NoError(s.dynamicClient.Create(context.Background(), rr))

	s.Run("non-existing RD should not call factory method", func() {
		ctrl := gomock.NewController(s.T())
		defer ctrl.Finish()
		factory := deployment.NewMockDeploymentSyncerFactory(ctrl)
		factory.
			EXPECT().
			CreateDeploymentSyncer(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Times(0)
		h := NewHandler(s.dynamicClient, s.eventRecorder, s.config, WithDeploymentSyncerFactory(factory))
		err := h.Sync(context.Background(), namespace, nonExistingRdName)
		s.NoError(err)
	})
	s.Run("inactive RD should not call factory method", func() {
		ctrl := gomock.NewController(s.T())
		defer ctrl.Finish()
		factory := deployment.NewMockDeploymentSyncerFactory(ctrl)
		factory.
			EXPECT().
			CreateDeploymentSyncer(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Times(0)
		h := NewHandler(s.dynamicClient, s.eventRecorder, s.config, WithDeploymentSyncerFactory(factory))
		err := h.Sync(context.Background(), namespace, inactiveRdName)
		s.NoError(err)
	})
	s.Run("active RD with missing RR should not call factory method", func() {
		ctrl := gomock.NewController(s.T())
		defer ctrl.Finish()
		factory := deployment.NewMockDeploymentSyncerFactory(ctrl)
		factory.
			EXPECT().
			CreateDeploymentSyncer(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Times(0)
		h := NewHandler(s.dynamicClient, s.eventRecorder, s.config, WithDeploymentSyncerFactory(factory))
		err := h.Sync(context.Background(), namespace, activeRdMissingRrName)
		s.NoError(err)
	})
	s.Run("active RD with existing RR calls factory with expected args", func() {
		ctrl := gomock.NewController(s.T())
		defer ctrl.Finish()
		syncer := deployment.NewMockDeploymentSyncer(ctrl)
		syncer.EXPECT().OnSync(gomock.Any()).Times(1)
		factory := deployment.NewMockDeploymentSyncerFactory(ctrl)

		expectedAuxResources := []deployment.AuxiliaryResourceManager{
			deployment.NewOAuthProxyResourceManager(activeRd, rr, s.dynamicClient, s.config),
			deployment.NewOAuthRedisResourceManager(activeRd, rr, s.dynamicClient, s.config),
		}
		factory.
			EXPECT().
			CreateDeploymentSyncer(s.dynamicClient, rr, activeRd, gomock.Eq(expectedAuxResources), s.config).
			Return(syncer).
			Times(1)
		h := NewHandler(s.dynamicClient, s.eventRecorder, s.config, WithDeploymentSyncerFactory(factory))
		err := h.Sync(context.Background(), namespace, activeRdName)
		s.NoError(err)
	})
	s.Run("active RD with exiting RR calls factory with non-root false", func() {
		ctrl := gomock.NewController(s.T())
		defer ctrl.Finish()
		syncer := deployment.NewMockDeploymentSyncer(ctrl)
		syncer.EXPECT().OnSync(gomock.Any()).Times(1)
		factory := deployment.NewMockDeploymentSyncerFactory(ctrl)
		factory.
			EXPECT().
			CreateDeploymentSyncer(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).
			Return(syncer).
			Times(1)
		h := NewHandler(s.dynamicClient, s.eventRecorder, s.config, WithDeploymentSyncerFactory(factory))
		err := h.Sync(context.Background(), namespace, activeRdName)
		s.NoError(err)
	})
}

func Test_WithDeploymentSyncerFactory(t *testing.T) {
	factory := deployment.DeploymentSyncerFactoryFunc(deployment.NewDeploymentSyncer)
	h := &handler{}
	WithDeploymentSyncerFactory(factory)(h)
	assert.NotNil(t, h.deploymentSyncerFactory) // HACK Currently no way to compare function pointers
}
