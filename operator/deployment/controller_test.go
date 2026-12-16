package deployment

import (
	"testing"

	"github.com/equinor/radix-operator/operator/common"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type controllerTestSuite struct {
	common.ControllerTestSuite
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(controllerTestSuite))
}

func (s *controllerTestSuite) Test_Controller_Calls_Handler() {
	appName, rdName, namespace := "any-app", "any-rd", "any-ns"

	sut := NewController(s.Ctx, s.DynamicClient, s.DynamicCache, s.Handler)
	go func() {
		_ = s.DynamicCache.Start(s.Ctx)
	}()
	go func() {
		err := sut.Run(s.Ctx, 5)
		s.Require().NoError(err)
	}()
	s.Require().True(s.DynamicCache.WaitForCacheSync(s.Ctx))

	rr := &radixv1.RadixRegistration{
		ObjectMeta: metav1.ObjectMeta{Name: appName, Annotations: map[string]string{}},
	}
	s.Require().NoError(s.DynamicClient.Create(s.Ctx, rr))

	// Create RD should sync
	rd := &radixv1.RadixDeployment{
		ObjectMeta: metav1.ObjectMeta{
			Name: rdName, Namespace: namespace, Labels: map[string]string{kube.RadixAppLabel: appName},
		},
		Spec: radixv1.RadixDeploymentSpec{
			Components: []radixv1.RadixDeployComponent{
				{Name: "any", PublicPort: "http"},
			},
		},
	}
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	s.Require().NoError(s.DynamicClient.Create(s.Ctx, rd))
	s.WaitForSynced("Sync should be called")

	// Update RD spec should sync.
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rd.Spec.Components[0].PublicPort = "metrics"
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rd))
	s.WaitForSynced("Sync should be called")

	// Update RD labels should sync.
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rd.Labels["key"] = "val"
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rd))
	s.WaitForSynced("Sync should be called")

	// Update RD annotations should sync.
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rd.Annotations = map[string]string{"key": "value"}
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rd))
	s.WaitForSynced("Sync should be called")

	// Update RD status condition should sync.
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rd.Status.Condition = radixv1.DeploymentActive
	s.Require().NoError(s.DynamicClient.Status().Update(s.Ctx, rd))
	s.WaitForSynced("Sync should be called")

	// Update RD other status props should not sync.
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(0).DoAndReturn(s.SyncedChannelCallback())
	rd.Status.Message = "any"
	s.Require().NoError(s.DynamicClient.Status().Update(s.Ctx, rd))
	s.WaitForNotSynced("Sync should not be called")

	// Create service should not trigger sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(0).DoAndReturn(s.SyncedChannelCallback())
	isController := true
	svc := &corev1.Service{
		ObjectMeta: metav1.ObjectMeta{
			Name:      "any-svc",
			Namespace: namespace,
			OwnerReferences: []metav1.OwnerReference{
				{APIVersion: "radix.equinor.com/v1", Kind: "RadixDeployment", Name: rd.Name, Controller: &isController},
			},
		},
	}
	s.Require().NoError(s.DynamicClient.Create(s.Ctx, svc))
	s.WaitForNotSynced("Sync should not be called")

	// Update service should sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, svc))
	s.WaitForSynced("Sync should be called")

	// Delete service should sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	s.Require().NoError(s.DynamicClient.Delete(s.Ctx, svc))
	s.WaitForSynced("Sync should be called")

	// Sync should trigger when AdGroups changes on RR
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rr.Spec.AdGroups = []string{"new-admin-group"}
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rr))
	s.WaitForSynced("Sync should be called")

	// Sync should trigger when AdUsers changes on RR
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rr.Spec.AdUsers = []string{"new-admin-user"}
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rr))
	s.WaitForSynced("Sync should be called")

	// Sync should trigger when ReaderAdGroups changes on RR
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rr.Spec.ReaderAdGroups = []string{"new-reader-group"}
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rr))
	s.WaitForSynced("Sync should be called")

	// Sync should trigger when ReaderAdUsers changes on RR
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, rdName).Times(1).DoAndReturn(s.SyncedChannelCallback())
	rr.Spec.ReaderAdUsers = []string{"new-reader-user"}
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, rr))
	s.WaitForSynced("Sync should be called")
}
