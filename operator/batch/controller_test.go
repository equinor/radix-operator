package batch

import (
	"testing"

	"github.com/equinor/radix-operator/operator/common"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	_ "github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	batchv1 "k8s.io/api/batch/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type controllerTestSuite struct {
	common.ControllerTestSuite
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(controllerTestSuite))
}

func (s *controllerTestSuite) Test_RadixBatchEvents() {
	batchName, namespace := "a-batch-job", "a-ns"
	jobName := "a-job"

	sut := NewController(s.Ctx, s.DynamicClient, s.DynamicCache, s.Handler)
	go func() {
		_ = s.DynamicCache.Start(s.Ctx)
	}()
	go func() {
		err := sut.Run(s.Ctx, 5)
		if err != nil {
			s.Require().NoError(err)
		}
	}()
	s.Require().True(s.DynamicCache.WaitForCacheSync(s.Ctx))

	batch := &v1.RadixBatch{ObjectMeta: metav1.ObjectMeta{Name: batchName, Namespace: namespace}}

	// Adding a RadixBatch should trigger sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	s.Require().NoError(s.DynamicClient.Create(s.Ctx, batch))
	s.WaitForSynced("Sync should be called on add RadixBatch")

	// Updating the RadixBatch with changes should trigger a sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	batch.Spec.RadixDeploymentJobRef.Job = "newjob"
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, batch))
	s.WaitForSynced("Sync should be called on update RadixBatch")

	// Updating the RadixBatch with no spec changes should not trigger a sync
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(0)
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, batch))
	s.WaitForNotSynced("Sync should not be called when updating RadixBatch with no changes")

	// Add Kubernetes Job with ownerreference to RadixBatch should not trigger sync
	kubejob := &batchv1.Job{
		ObjectMeta: metav1.ObjectMeta{
			Name:      jobName,
			Namespace: namespace,
			OwnerReferences: []metav1.OwnerReference{
				{APIVersion: v1.SchemeGroupVersion.Identifier(), Kind: v1.KindRadixBatch, Name: batchName, Controller: new(true)},
			},
		},
	}
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(0)
	s.Require().NoError(s.DynamicClient.Create(s.Ctx, kubejob))
	s.WaitForNotSynced("Sync should not be called when adding k8s job")

	// Sync should trigger on job update (fake client increments resource version)
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	s.Require().NoError(s.DynamicClient.Update(s.Ctx, kubejob))
	s.WaitForSynced("Sync should be called on k8s job update with changed resource version")

	// Sync should trigger when deleting job
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	s.Require().NoError(s.DynamicClient.Delete(s.Ctx, kubejob))
	s.WaitForSynced("Sync should be called on k8s job deletion")

	// Sync should not trigger when deleting batch
	s.Handler.EXPECT().Sync(gomock.Any(), namespace, batchName).DoAndReturn(s.SyncedChannelCallback()).Times(0)
	s.Require().NoError(s.DynamicClient.Delete(s.Ctx, batch))
	s.WaitForNotSynced("Sync should not be called on batch deletion")
}
