package application

import (
	"testing"

	"github.com/equinor/radix-operator/operator/common"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/suite"
	"go.uber.org/mock/gomock"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

type controllerTestSuite struct {
	common.ControllerTestSuite
}

func TestControllerSuite(t *testing.T) {
	suite.Run(t, new(controllerTestSuite))
}

func (s *controllerTestSuite) Test_Controller_Calls_Handler() {
	appName := "any-app"
	namespace := utils.GetAppNamespace(appName)
	appNamespace := test.CreateAppNamespace(s.KubeClient, appName)

	sut := NewController(s.Ctx, s.KubeClient, s.RadixClient, s.Handler, s.KubeInformerFactory, s.RadixInformerFactory)
	s.RadixInformerFactory.Start(s.Ctx.Done())
	s.KubeInformerFactory.Start(s.Ctx.Done())

	go func() {
		err := sut.Run(s.Ctx, 1)
		s.Require().NoError(err)
	}()
	s.KubeInformerFactory.WaitForCacheSync(s.Ctx.Done())
	s.RadixInformerFactory.WaitForCacheSync(s.Ctx.Done())

	s.Handler.EXPECT().Sync(gomock.Any(), namespace, appName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	ra := utils.ARadixApplication().WithAppName(appName).WithEnvironment("dev", "master").BuildRA()
	_, err := s.RadixClient.RadixV1().RadixApplications(appNamespace).Create(s.Ctx, ra, metav1.CreateOptions{})
	s.Require().NoError(err)

	s.WaitForSynced("added app")
}

func (s *controllerTestSuite) Test_Controller_Calls_Handler_On_Admin_Or_Reader_Change() {
	appName := "any-app"
	namespace := utils.GetAppNamespace(appName)
	appNamespace := test.CreateAppNamespace(s.KubeClient, appName)
	rr := &v1.RadixRegistration{Name: appName, Spec: v1.RadixRegistrationSpec{AdGroups: []string{"first-admin"}, ReaderAdGroups: []string{"first-reader-group"}}}
	rr, err := s.RadixClient.RadixV1().RadixRegistrations().Create(s.Ctx, rr, metav1.CreateOptions{})
	if err != nil {
		s.Require().NoError(err)
	}

	sut := NewController(s.Ctx, s.KubeClient, s.RadixClient, s.Handler, s.KubeInformerFactory, s.RadixInformerFactory)
	s.RadixInformerFactory.Start(s.Ctx.Done())
	s.KubeInformerFactory.Start(s.Ctx.Done())

	go func() {
		err := sut.Run(s.Ctx, 1)
		s.Require().NoError(err)
	}()
	s.KubeInformerFactory.WaitForCacheSync(s.Ctx.Done())
	s.RadixInformerFactory.WaitForCacheSync(s.Ctx.Done())

	s.Handler.EXPECT().Sync(gomock.Any(), namespace, appName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	ra := utils.ARadixApplication().WithAppName(appName).WithEnvironment("dev", "master").BuildRA()
	_, err = s.RadixClient.RadixV1().RadixApplications(appNamespace).Create(s.Ctx, ra, metav1.CreateOptions{})
	s.Require().NoError(err)

	s.WaitForSynced("added app")

	s.Handler.EXPECT().Sync(gomock.Any(), namespace, appName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	rr.Spec.AdGroups = []string{"another-admin-group"}
	_, err = s.RadixClient.RadixV1().RadixRegistrations().Update(s.Ctx, rr, metav1.UpdateOptions{})
	s.Require().NoError(err)

	s.WaitForSynced("AdGroups changed")

	s.Handler.EXPECT().Sync(gomock.Any(), namespace, appName).DoAndReturn(s.SyncedChannelCallback()).Times(1)
	rr.Spec.ReaderAdGroups = []string{"another-reader-group"}
	_, err = s.RadixClient.RadixV1().RadixRegistrations().Update(s.Ctx, rr, metav1.UpdateOptions{})
	s.Require().NoError(err)

	s.WaitForSynced("ReaderAdGroups changed")
}
