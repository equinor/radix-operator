package batch

import (
	"context"
	"fmt"
	"testing"

	"github.com/equinor/radix-operator/operator/batch/internal"
	"github.com/equinor/radix-operator/pkg/apis/batch"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	"k8s.io/client-go/tools/record"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type handlerTestSuite struct {
	suite.Suite
	dynamicClient client.Client
	eventRecorder *record.FakeRecorder
	mockCtrl      *gomock.Controller
	syncerFactory *internal.MockSyncerFactory
	syncer        *batch.MockSyncer
}

func TestHandlerSuite(t *testing.T) {
	suite.Run(t, new(handlerTestSuite))
}

func (s *handlerTestSuite) SetupTest() {
	s.dynamicClient = test.CreateClient()
	s.eventRecorder = &record.FakeRecorder{}
	s.mockCtrl = gomock.NewController(s.T())
	s.syncerFactory = internal.NewMockSyncerFactory(s.mockCtrl)
	s.syncer = batch.NewMockSyncer(s.mockCtrl)
}

func (s *handlerTestSuite) TearDownTest() {
	s.mockCtrl.Finish()
}

func (s *handlerTestSuite) Test_RadixScheduleJobNotFound() {
	sut := NewHandler(s.dynamicClient, s.eventRecorder, config.Config{}, WithSyncerFactory(s.syncerFactory))
	s.syncerFactory.EXPECT().CreateSyncer(gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
	s.syncer.EXPECT().OnSync(gomock.Any()).Times(0)
	err := sut.Sync(context.Background(), "any-ns", "any-job")
	s.Nil(err)
}

func (s *handlerTestSuite) Test_RadixScheduledExist_SyncerError() {
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	s.Require().NoError(s.dynamicClient.Create(context.Background(), rr))
	jobName, namespace := "any-job", "ns"
	job := &v1.RadixBatch{Name: jobName, Namespace: namespace, Labels: map[string]string{kube.RadixAppLabel: rr.Name}}
	s.Require().NoError(s.dynamicClient.Create(context.Background(), job))
	expectedError := fmt.Errorf("error")

	sut := NewHandler(s.dynamicClient, s.eventRecorder, config.Config{}, WithSyncerFactory(s.syncerFactory))
	s.syncerFactory.EXPECT().CreateSyncer(s.dynamicClient, rr, job, config.Config{}).Return(s.syncer).Times(1)
	s.syncer.EXPECT().OnSync(gomock.Any()).Return(expectedError).Times(1)
	actualError := sut.Sync(context.Background(), namespace, jobName)
	s.Equal(expectedError, actualError)
}

func (s *handlerTestSuite) Test_RadixScheduledExist_SyncerNoError() {
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	s.Require().NoError(s.dynamicClient.Create(context.Background(), rr))

	jobName, namespace := "any-job", "ns"
	job := &v1.RadixBatch{Name: jobName, Namespace: namespace, Labels: map[string]string{kube.RadixAppLabel: rr.Name}}
	s.Require().NoError(s.dynamicClient.Create(context.Background(), job))

	sut := NewHandler(s.dynamicClient, s.eventRecorder, config.Config{}, WithSyncerFactory(s.syncerFactory))
	s.syncerFactory.EXPECT().CreateSyncer(s.dynamicClient, rr, job, config.Config{}).Return(s.syncer).Times(1)
	s.syncer.EXPECT().OnSync(gomock.Any()).Return(nil).Times(1)
	err := sut.Sync(context.Background(), namespace, jobName)
	s.Nil(err)
}
