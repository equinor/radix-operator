//nolint:staticcheck // PipelineArguments.Branch is deprecated but still used by these tests
package preparepipeline_test

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"testing"

	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/ownerreferences"
	"github.com/equinor/radix-operator/pipeline-runner/utils/git"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"go.uber.org/mock/gomock"
	"sigs.k8s.io/controller-runtime/pkg/client"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/labels"
	internalTest "github.com/equinor/radix-operator/pipeline-runner/steps/internal/test"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/validation"
	"github.com/equinor/radix-operator/pipeline-runner/steps/preparepipeline"
	prepareInternal "github.com/equinor/radix-operator/pipeline-runner/steps/preparepipeline/internal"
	operatorDefaults "github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixfake "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"github.com/stretchr/testify/suite"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonclient "github.com/tektoncd/pipeline/pkg/client/clientset/versioned"
	tektonfake "github.com/tektoncd/pipeline/pkg/client/clientset/versioned/fake"
	corev1 "k8s.io/api/core/v1"
	k8errs "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
)

const (
	sampleAppRadixConfigFileName = "/radixconfig.yaml"
	sampleAppWorkspace           = "../internal/test/testdata"
)

func Test_RunTestSuite(t *testing.T) {
	suite.Run(t, new(stepTestSuite))
}

type stepTestSuite struct {
	suite.Suite
	kubeClient    *kubefake.Clientset
	radixClient   *radixfake.Clientset
	kedaClient    *kedafake.Clientset
	dynamicClient client.Client
	tknClient     tektonclient.Interface
	ctrl          *gomock.Controller
}

func (s *stepTestSuite) SetupTest() {
	s.kubeClient = kubefake.NewSimpleClientset()
	s.radixClient = radixfake.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	s.dynamicClient = test.CreateClient()
	s.kedaClient = kedafake.NewSimpleClientset()
	s.tknClient = tektonfake.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	s.ctrl = gomock.NewController(s.T())
}

func (s *stepTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *stepTestSuite) Test_SetRadixConfig() {
	const (
		configBranch = "anycfgbranch"
	)
	rr := utils.NewRegistrationBuilder().WithConfigBranch(configBranch).BuildRR()
	ra := utils.NewRadixApplicationBuilder().WithAppName("anyapp").BuildRA()

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.ApplyConfig),
		},
	}
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(ra, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("", nil)
	mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
	s.Equal(ra, pipelineInfo.RadixApplication)
}

func (s *stepTestSuite) Test_SetRadixConfig_SetsMutatedRadixApplication() {
	const (
		configBranch = "anycfgbranch"
		appName      = "anyapp"
		mutatedLabel = "mutated-by-webhook"
	)
	rr := utils.NewRegistrationBuilder().WithConfigBranch(configBranch).BuildRR()
	ra := utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironment("dev", "main").BuildRA()

	scenarios := map[string]struct {
		verb       string
		existingRA *radixv1.RadixApplication
	}{
		"create": {verb: "create"},
		"update": {
			verb:       "update",
			existingRA: utils.NewRadixApplicationBuilder().WithAppName(appName).BuildRA(),
		},
	}

	for name, scenario := range scenarios {
		s.Run(name, func() {
			if scenario.existingRA != nil {
				_, err := s.radixClient.RadixV1().RadixApplications(utils.GetAppNamespace(appName)).Create(context.Background(), scenario.existingRA, metav1.CreateOptions{})
				s.Require().NoError(err)
			}

			var reactorCalled bool
			s.radixClient.PrependReactor(scenario.verb, "radixapplications", func(action k8stesting.Action) (bool, runtime.Object, error) {
				reactorCalled = true
				mutated := action.(k8stesting.CreateAction).GetObject().(*radixv1.RadixApplication).DeepCopy()
				mutated.Labels = map[string]string{mutatedLabel: "true"}
				return true, mutated, nil
			})

			pipelineInfo := &model.PipelineInfo{
				Definition: &pipeline.Definition{},
				PipelineArguments: model.PipelineArguments{
					PipelineType: string(radixv1.ApplyConfig),
				},
			}
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(ra, nil).Times(1)
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("", nil)
			mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)

			err := step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)
			s.True(reactorCalled)
			s.Require().NotNil(pipelineInfo.RadixApplication)
			s.Equal(map[string]string{mutatedLabel: "true"}, pipelineInfo.RadixApplication.Labels)
		})
	}
}

func (s *stepTestSuite) Test_SetRadixConfig_CheckoutError() {
	rr := utils.NewRegistrationBuilder().WithConfigBranch("anybranch").BuildRR()

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.ApplyConfig),
		},
	}
	expectedError := errors.New("a checkout error")
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).Times(1).Return(expectedError)
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)

	err := step.Run(ctx, pipelineInfo)
	s.ErrorIs(err, expectedError)
}

func (s *stepTestSuite) Test_SetRadixConfig_ReadError() {
	rr := utils.NewRegistrationBuilder().WithConfigBranch("anybranch").BuildRR()

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.ApplyConfig),
		},
	}
	expectedError := errors.New("a read error")
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).Times(1).Return(nil)
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(gomock.Any()).Times(1).Return(nil, expectedError)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)

	err := step.Run(ctx, pipelineInfo)
	s.ErrorIs(err, expectedError)
}

func (s *stepTestSuite) Test_TargetEnvironments_ApplyConfig() {
	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.ApplyConfig),
		},
	}
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
	s.Empty(pipelineInfo.TargetEnvironments)
}

func (s *stepTestSuite) Test_TargetEnvironments_Deploy() {
	const (
		appName   = "anyapp"
		targetEnv = "targetenv"
	)
	var (
		targetNs string                  = utils.GetEnvironmentNamespace(appName, targetEnv)
		activeRd radixv1.RadixDeployment = radixv1.RadixDeployment{Name: "rd3", Namespace: targetNs, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive}}
	)

	tests := map[string]struct {
		existingRDs                []radixv1.RadixDeployment
		expectedTargetEnvironments []model.TargetEnvironment
	}{
		"no deployments exist": {
			existingRDs:                nil,
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: targetEnv}},
		},
		"no active deployment exist in env namespace": {
			existingRDs: []radixv1.RadixDeployment{
				{Name: "rd1", Namespace: targetNs},
				{Name: "rd2", Namespace: targetNs, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
				{Name: "rd3", Namespace: "otherns", Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive}},
			},
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: targetEnv}},
		},
		" active deployment exist in env namespace": {
			existingRDs: []radixv1.RadixDeployment{
				{Name: "rd1", Namespace: targetNs},
				{Name: "rd2", Namespace: targetNs, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
				activeRd,
			},
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: targetEnv, ActiveRadixDeployment: &activeRd}},
		},
	}

	for testName, testSpec := range tests {
		s.Run(testName, func() {
			s.applyRadixDeployments(testSpec.existingRDs)
			pipelineInfo := &model.PipelineInfo{
				Definition: &pipeline.Definition{},
				PipelineArguments: model.PipelineArguments{
					AppName:       appName,
					PipelineType:  string(radixv1.Deploy),
					ToEnvironment: targetEnv,
				},
			}
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{}, nil).Times(1)
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("", nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

			err := step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)
			s.ElementsMatch(pipelineInfo.TargetEnvironments, testSpec.expectedTargetEnvironments)
		})
	}
}

func (s *stepTestSuite) Test_TargetEnvironments_BuildDeploy() {
	const (
		appName    = "anyapp"
		branchName = "main"
		env1Name   = "env1"
		env2Name   = "env2"
	)

	var (
		env1Ns       string                  = utils.GetEnvironmentNamespace(appName, env1Name)
		env2Ns       string                  = utils.GetEnvironmentNamespace(appName, env2Name)
		activeRdEnv1 radixv1.RadixDeployment = radixv1.RadixDeployment{Name: "env1-active", Namespace: env1Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive}}
		activeRdEnv2 radixv1.RadixDeployment = radixv1.RadixDeployment{Name: "env2-active", Namespace: env2Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentActive}}
	)

	tests := map[string]struct {
		environments               []radixv1.Environment
		existingRDs                []radixv1.RadixDeployment
		expectedTargetEnvironments []model.TargetEnvironment
	}{
		"no deployments exist": {
			environments: []radixv1.Environment{
				{Name: env1Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: env2Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: "otherenv", Build: radixv1.EnvBuild{From: "other"}},
			},
			existingRDs:                nil,
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: env1Name}, {Environment: env2Name}},
		},
		"no active deployment exists in env namespaces": {
			environments: []radixv1.Environment{
				{Name: env1Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: env2Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: "otherenv", Build: radixv1.EnvBuild{From: "other"}},
			},
			existingRDs: []radixv1.RadixDeployment{
				{Name: "env1-inactive", Namespace: env1Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
				{Name: "env2-inactive", Namespace: env2Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
			},
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: env1Name}, {Environment: env2Name}},
		},
		"active deployment exists in env namespaces": {
			environments: []radixv1.Environment{
				{Name: env1Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: env2Name, Build: radixv1.EnvBuild{From: "main"}},
				{Name: "otherenv", Build: radixv1.EnvBuild{From: "other"}},
			},
			existingRDs: []radixv1.RadixDeployment{
				{Name: "env1-inactive", Namespace: env1Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
				activeRdEnv1,
				{Name: "env2-inactive", Namespace: env2Ns, Status: radixv1.RadixDeployStatus{Condition: radixv1.DeploymentInactive}},
				activeRdEnv2,
			},
			expectedTargetEnvironments: []model.TargetEnvironment{{Environment: env1Name, ActiveRadixDeployment: &activeRdEnv1}, {Environment: env2Name, ActiveRadixDeployment: &activeRdEnv2}},
		},
	}

	for testName, testSpec := range tests {
		s.Run(testName, func() {
			s.applyRadixDeployments(testSpec.existingRDs)
			pipelineInfo := &model.PipelineInfo{
				Definition: &pipeline.Definition{},
				PipelineArguments: model.PipelineArguments{
					AppName:      appName,
					PipelineType: string(radixv1.BuildDeploy),
					Branch:       branchName,
				},
			}
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{Spec: radixv1.RadixApplicationSpec{Environments: testSpec.environments}}, nil).Times(1)
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("", nil)
			mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

			err := step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)
			s.ElementsMatch(pipelineInfo.TargetEnvironments, testSpec.expectedTargetEnvironments)
		})
	}
}

func (s *stepTestSuite) Test_BuildDeploy_GitBuildInfo_CommitIDArgumentNotDefined() {
	const (
		branchName     = "buildbranch"
		branchCommitId = "anycommitid"
	)

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      "anyapp",
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       branchName,
		},
	}

	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{Spec: radixv1.RadixApplicationSpec{Environments: []radixv1.Environment{{Name: "anyenv", Build: radixv1.EnvBuild{From: branchName}}}}}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(branchName).Times(1).Return(branchCommitId, nil)
	mockGitRepo.EXPECT().IsAncestor(branchCommitId, branchName).Times(1).Return(true, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(branchCommitId).Times(1).Return([]string{"v1", "v2"}, nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Times(0)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
	s.Equal(branchCommitId, pipelineInfo.GitCommitHash)
	s.Equal("v1 v2", pipelineInfo.GitTags)
}

func (s *stepTestSuite) Test_BuildDeploy_GitBuildInfo_ResolveCommitForReferenceError() {
	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      "anyapp",
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       "anybranch",
		},
	}

	expectedError := errors.New("a resolve commit error")
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).Times(1).Return("", expectedError)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.ErrorIs(err, expectedError)
}

func (s *stepTestSuite) Test_BuildDeploy_GitBuildInfo_IsAncestorError() {
	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      "anyapp",
			PipelineType: string(radixv1.BuildDeploy),
			CommitID:     "anycommitid",
			Branch:       "anybranch",
		},
	}

	expectedError := errors.New("an is ancestor error")
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).Times(1).Return(false, expectedError)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.ErrorIs(err, expectedError)
}

func (s *stepTestSuite) Test_BuildDeploy_GitBuildInfo_ResolveTagsForCommitError() {
	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      "anyapp",
			PipelineType: string(radixv1.BuildDeploy),
			CommitID:     "anycommitid",
			Branch:       "anybranch",
		},
	}

	expectedError := errors.New("a resolve tags error")
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).Times(1).Return(true, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).Times(1).Return(nil, expectedError)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.ErrorIs(err, expectedError)
}

func (s *stepTestSuite) Test_BuildDeploy_GitBuildInfo_CommitIDArgumentDefined() {
	const (
		branchName     = "buildbranch"
		branchCommitId = "anycommitid"
	)

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      "anyapp",
			PipelineType: string(radixv1.BuildDeploy),
			CommitID:     branchCommitId,
			Branch:       branchName,
		},
	}

	expectedBuildContext := model.BuildContext{EnvironmentsToBuild: []model.EnvironmentToBuild{{Environment: "any"}}}
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(&radixv1.RadixApplication{Spec: radixv1.RadixApplicationSpec{Environments: []radixv1.Environment{{Name: "anyenv", Build: radixv1.EnvBuild{From: branchName}}}}}, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(branchName).Times(0)
	mockGitRepo.EXPECT().IsAncestor(branchCommitId, branchName).Times(1).Return(true, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(branchCommitId).Times(1).Return([]string{"v1", "v2"}, nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), pipelineInfo, mockGitRepo).Times(1).Return(&expectedBuildContext, nil)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
	s.Equal(branchCommitId, pipelineInfo.GitCommitHash)
	s.Equal("v1 v2", pipelineInfo.GitTags)
	s.Equal(&expectedBuildContext, pipelineInfo.BuildContext)
}

func (s *stepTestSuite) Test_PipelineContext_CreatePipeline() {
	const (
		appName    = "anyapp"
		envName    = "anyenv"
		branchName = "anybranch"
	)

	type fields struct {
		radixApplicationBuilder utils.ApplicationBuilder
		targetEnvironments      []string
		hash                    string
	}
	type args struct {
		envName   string
		pipeline  *pipelinev1.Pipeline
		tasks     []pipelinev1.Task
		timestamp string
	}

	scenarios := map[string]struct {
		fields         fields
		args           args
		wantErr        func(t *testing.T, err error)
		assertScenario func(t *testing.T, step model.Step, pipelineName string)
	}{
		"one default task": {
			fields: fields{
				targetEnvironments: []string{envName},
				hash:               "anyhash",
			},
			args: args{envName: envName, pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
				pipeline.ObjectMeta.Name = "pipeline1"
				pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
			}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.ObjectMeta.Name = "task1"
					task.Spec = pipelinev1.TaskSpec{
						Steps:        []pipelinev1.Step{{Name: "step1"}},
						Sidecars:     []pipelinev1.Sidecar{{Name: "sidecar1"}},
						StepTemplate: &pipelinev1.StepTemplate{Image: "image1"},
					}
				})}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				expectedParamNames := []string{"pipeline-type", "environment", "git-ssh-url", "git-ref", "git-ref-type", "git-commit", "git-tags"}

				radixPipelineParam := requireParamSpecByName(t, pipeline.Spec.Params, "radix")
				assert.Equal(t, pipelinev1.ParamTypeObject, radixPipelineParam.Type)
				assert.ElementsMatch(t, expectedParamNames, slices.Collect(maps.Keys(radixPipelineParam.Properties)))

				radixPipelineTaskParam := requireParamByName(t, pipeline.Spec.Tasks[0].Params, "radix")
				assert.Equal(t, pipelinev1.ParamTypeObject, radixPipelineTaskParam.Value.Type)
				assert.ElementsMatch(t, expectedParamNames, slices.Collect(maps.Keys(radixPipelineTaskParam.Value.ObjectVal)))
				for _, propName := range expectedParamNames {
					assert.Equal(t, fmt.Sprintf("$(params.radix.%s)", propName), radixPipelineTaskParam.Value.ObjectVal[propName])
				}

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)
				require.Len(t, task.Spec.Sidecars, 1)

				radixTaskParam := requireParamSpecByName(t, task.Spec.Params, "radix")
				assert.Equal(t, pipelinev1.ParamTypeObject, radixTaskParam.Type)
				assert.Equal(t, radixPipelineParam, radixTaskParam)

				assert.Equal(t, "task1", task.ObjectMeta.Annotations[operatorDefaults.PipelineTaskNameAnnotation])
				assert.Equal(t, "step1", task.Spec.Steps[0].Name)
				assert.Equal(t, "sidecar1", task.Spec.Sidecars[0].Name)
				assert.Equal(t, "image1", task.Spec.StepTemplate.Image)
				assert.NotNilf(t, pipeline.ObjectMeta.OwnerReferences, "Expected owner reference to be set")

				require.Len(t, pipeline.ObjectMeta.OwnerReferences, 1)
				assert.Equal(t, "RadixApplication", pipeline.ObjectMeta.OwnerReferences[0].Kind)
				assert.Equal(t, appName, pipeline.ObjectMeta.OwnerReferences[0].Name)
			},
		},
		"set SecurityContexts in task step": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{
							{
								Name: "step1",
								SecurityContext: &corev1.SecurityContext{
									Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"None"}, Add: []corev1.Capability{"NET_ADMIN"}},
									Privileged:               new(true),
									SELinuxOptions:           &corev1.SELinuxOptions{},
									WindowsOptions:           &corev1.WindowsSecurityContextOptions{},
									RunAsUser:                new(int64(0)),
									RunAsGroup:               new(int64(0)),
									RunAsNonRoot:             new(false),
									AllowPrivilegeEscalation: new(true),
									ProcMount:                new(corev1.ProcMountType("Default")),
									SeccompProfile:           &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeUnconfined},
								},
							},
						},
					}
				})}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				require.NoError(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)
				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)
				taskStep := task.Spec.Steps[0]
				assert.NotNil(t, taskStep.SecurityContext)
				assert.Equal(t, new(true), taskStep.SecurityContext.RunAsNonRoot)
				assert.Equal(t, new(false), taskStep.SecurityContext.Privileged)
				assert.Equal(t, new(false), taskStep.SecurityContext.AllowPrivilegeEscalation)
				assert.Nil(t, taskStep.SecurityContext.RunAsUser)
				assert.Nil(t, taskStep.SecurityContext.RunAsGroup)
				assert.Nil(t, taskStep.SecurityContext.WindowsOptions)
				assert.Nil(t, taskStep.SecurityContext.SELinuxOptions)
				assert.NotNil(t, taskStep.SecurityContext.Capabilities)
				assert.Equal(t, []corev1.Capability{"ALL"}, taskStep.SecurityContext.Capabilities.Drop)
				assert.Empty(t, taskStep.SecurityContext.Capabilities.Add)
				assert.Equal(t, &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault}, taskStep.SecurityContext.SeccompProfile)
			},
		},
		"set SecurityContexts in task sidecar": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{{Name: "step1"}},
						Sidecars: []pipelinev1.Sidecar{
							{
								SecurityContext: &corev1.SecurityContext{
									Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"None"}},
									Privileged:               new(true),
									SELinuxOptions:           &corev1.SELinuxOptions{},
									WindowsOptions:           &corev1.WindowsSecurityContextOptions{},
									RunAsUser:                new(int64(0)),
									RunAsGroup:               new(int64(0)),
									RunAsNonRoot:             new(false),
									AllowPrivilegeEscalation: new(true),
									ProcMount:                new(corev1.ProcMountType("Default")),
									SeccompProfile:           &corev1.SeccompProfile{},
								},
							},
						},
					}
				},
				)}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				require.NoError(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)

				require.Len(t, task.Spec.Sidecars, 1)
				sidecar := task.Spec.Sidecars[0]
				assert.NotNil(t, sidecar.SecurityContext)
				assert.Equal(t, new(true), sidecar.SecurityContext.RunAsNonRoot)
				assert.Equal(t, new(false), sidecar.SecurityContext.Privileged)
				assert.Equal(t, new(false), sidecar.SecurityContext.AllowPrivilegeEscalation)
				assert.Nil(t, sidecar.SecurityContext.RunAsUser)
				assert.Nil(t, sidecar.SecurityContext.RunAsGroup)
				assert.Nil(t, sidecar.SecurityContext.WindowsOptions)
				assert.Nil(t, sidecar.SecurityContext.SELinuxOptions)
				assert.NotNil(t, sidecar.SecurityContext.Capabilities)
				assert.Equal(t, []corev1.Capability{"ALL"}, sidecar.SecurityContext.Capabilities.Drop)
			},
		},
		"set SecurityContexts in task stepTemplate": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{{Name: "step1"}},
						StepTemplate: &pipelinev1.StepTemplate{
							SecurityContext: &corev1.SecurityContext{
								Capabilities:             &corev1.Capabilities{Drop: []corev1.Capability{"None"}},
								Privileged:               new(true),
								SELinuxOptions:           &corev1.SELinuxOptions{},
								WindowsOptions:           &corev1.WindowsSecurityContextOptions{},
								RunAsUser:                new(int64(0)),
								RunAsGroup:               new(int64(0)),
								RunAsNonRoot:             new(false),
								AllowPrivilegeEscalation: new(true),
								ProcMount:                new(corev1.ProcMountType("Default")),
								SeccompProfile:           &corev1.SeccompProfile{},
							},
						},
					}
				})}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)
				stepTemplate := task.Spec.StepTemplate
				assert.NotNil(t, stepTemplate)
				assert.NotNil(t, stepTemplate.SecurityContext)
				assert.Equal(t, new(true), stepTemplate.SecurityContext.RunAsNonRoot)
				assert.Equal(t, new(false), stepTemplate.SecurityContext.Privileged)
				assert.Equal(t, new(false), stepTemplate.SecurityContext.AllowPrivilegeEscalation)
				assert.Nil(t, stepTemplate.SecurityContext.RunAsUser)
				assert.Nil(t, stepTemplate.SecurityContext.RunAsGroup)
				assert.Nil(t, stepTemplate.SecurityContext.WindowsOptions)
				assert.Nil(t, stepTemplate.SecurityContext.SELinuxOptions)
				assert.NotNil(t, stepTemplate.SecurityContext.Capabilities)
				assert.Equal(t, []corev1.Capability{"ALL"}, stepTemplate.SecurityContext.Capabilities.Drop)
			},
		},
		"allow in the SecurityContext in task step non-root RunAsUser and RunAsGroup": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{
							{
								Name: "step1",
								SecurityContext: &corev1.SecurityContext{
									RunAsUser:  new(int64(10)),
									RunAsGroup: new(int64(20)),
								},
							},
						},
					}
				})}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)

				require.Len(t, task.Spec.Steps, 1)
				taskStep := task.Spec.Steps[0]
				assert.Equal(t, int64(10), *taskStep.SecurityContext.RunAsUser)
				assert.Equal(t, int64(20), *taskStep.SecurityContext.RunAsGroup)
			},
		},
		"allow set SecurityContexts in task sidecar non-root RunAsUser and RunAsGroup": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{{Name: "step1"}},
						Sidecars: []pipelinev1.Sidecar{
							{
								SecurityContext: &corev1.SecurityContext{
									RunAsUser:  new(int64(10)),
									RunAsGroup: new(int64(20)),
								},
							},
						},
					}
				},
				)}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, task.Spec.Steps, 1)

				require.Len(t, task.Spec.Sidecars, 1)
				sidecar := task.Spec.Sidecars[0]
				assert.Equal(t, int64(10), *sidecar.SecurityContext.RunAsUser)
				assert.Equal(t, int64(20), *sidecar.SecurityContext.RunAsGroup)
			},
		},
		"allow set SecurityContexts in task stepTemplate non-root RunAsUser and RunAsGroup": {
			fields: fields{
				targetEnvironments: []string{envName},
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks: []pipelinev1.Task{*getTestTask(func(task *pipelinev1.Task) {
					task.Spec = pipelinev1.TaskSpec{
						Steps: []pipelinev1.Step{{Name: "step1"}},
						StepTemplate: &pipelinev1.StepTemplate{
							SecurityContext: &corev1.SecurityContext{
								RunAsUser:  new(int64(10)),
								RunAsGroup: new(int64(20)),
							},
						},
					}
				})}, timestamp: "2020-01-01T00:00:00Z"},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)

				stepTemplate := task.Spec.StepTemplate
				assert.Equal(t, int64(10), *stepTemplate.SecurityContext.RunAsUser)
				assert.Equal(t, int64(20), *stepTemplate.SecurityContext.RunAsGroup)
			},
		},
		"Test sanitizeAzureSkipContainersAnnotation in task stepTemplate": {
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = append(pipeline.Spec.Tasks, pipelinev1.PipelineTask{Name: "identity", TaskRef: &pipelinev1.TaskRef{Name: "task1"}})
				}),
				tasks: []pipelinev1.Task{{
					Name:        "task1",
					Annotations: map[string]string{"azure.workload.identity/skip-containers": "skip-id"},
					Labels:      map[string]string{labels.AzureWorkloadIdentityUse: "true"},
					Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{
						{Name: "get-secret"}, {Name: "skip-id"}},
					}},
				},
			},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				pipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, pipeline.Spec.Tasks, 1)
				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)

				skipContainers := strings.Split(task.Annotations["azure.workload.identity/skip-containers"], ";")
				assert.Len(t, skipContainers, 3)
				assert.Contains(t, skipContainers, "step-skip-id")
				assert.Contains(t, skipContainers, "place-scripts")
				assert.Contains(t, skipContainers, "prepare")
			},
		},
		"Test unknown steps is not allowed in sanitizeAzureSkipContainersAnnotation": {
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = append(pipeline.Spec.Tasks, pipelinev1.PipelineTask{Name: "identity", TaskRef: &pipelinev1.TaskRef{Name: "task1"}})
				}),
				tasks: []pipelinev1.Task{{
					Name:        "task1",
					Annotations: map[string]string{"azure.workload.identity/skip-containers": "skip-id;unknown-step"},
					Labels:      map[string]string{labels.AzureWorkloadIdentityUse: "true"},
					Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{
						{Name: "get-secret"}, {Name: "skip-id"}},
					}},
				},
			},
			wantErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, validation.ErrSkipStepNotFound)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {},
		},
		"Test illegal azure WI label value in task": {
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(pipeline *pipelinev1.Pipeline) {
					pipeline.ObjectMeta.Name = "pipeline1"
					pipeline.Spec.Tasks = append(pipeline.Spec.Tasks, pipelinev1.PipelineTask{Name: "identity", TaskRef: &pipelinev1.TaskRef{Name: "task1"}})
				}),
				tasks: []pipelinev1.Task{{
					ObjectMeta: metav1.ObjectMeta{
						Name:   "task1",
						Labels: map[string]string{labels.AzureWorkloadIdentityUse: "True"}, // must be lowercase 'true'
					},
					Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{}},
				}},
			},
			wantErr: func(t *testing.T, err error) {
				assert.ErrorIs(t, err, validation.ErrInvalidTaskLabelValue)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {},
		},
		"finally task gets a generated taskRef, reserved params and a hardened security context": {
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(p *pipelinev1.Pipeline) {
					p.ObjectMeta.Name = "pipeline1"
					p.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
					p.Spec.Finally = []pipelinev1.PipelineTask{{Name: "finally1", TaskRef: &pipelinev1.TaskRef{Name: "finallytask1"}}}
				}),
				tasks: []pipelinev1.Task{
					*getTestTask(nil),
					{
						Name: "finallytask1",
						Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{
							Name:            "cleanup",
							SecurityContext: &corev1.SecurityContext{RunAsUser: new(int64(0)), Privileged: new(true)},
						}}},
					},
				},
				timestamp: "2020-01-01T00:00:00Z",
			},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				tknPipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, tknPipeline.Spec.Finally, 1)

				finallyTaskRefName := tknPipeline.Spec.Finally[0].TaskRef.Name
				assert.NotEqual(t, "finallytask1", finallyTaskRefName, "the finally taskRef is rewritten to the generated task name")

				// the reserved params must be forwarded to the finally task, otherwise Tekton rejects the PipelineRun
				requireParamByName(t, tknPipeline.Spec.Finally[0].Params, "radix")

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), finallyTaskRefName, metav1.GetOptions{})
				require.NoError(t, err)
				requireParamSpecByName(t, task.Spec.Params, "radix")

				securityContext := task.Spec.Steps[0].SecurityContext
				require.NotNil(t, securityContext)
				assert.True(t, *securityContext.RunAsNonRoot)
				assert.False(t, *securityContext.Privileged)
				assert.False(t, *securityContext.AllowPrivilegeEscalation)
				assert.Nil(t, securityContext.RunAsUser, "root user is cleared")
				assert.Equal(t, []corev1.Capability{"ALL"}, securityContext.Capabilities.Drop)
			},
		},
		"radix-image param spec added to pipeline, task params and task reference when components exist": {
			fields: fields{
				radixApplicationBuilder: utils.NewRadixApplicationBuilder().
					WithAppName(appName).
					WithEnvironment(internalTest.Env1, branchName).
					WithComponent(utils.NewApplicationComponentBuilder().WithName("frontend")).
					WithJobComponent(utils.NewApplicationJobComponentBuilder().WithName("compute").WithSchedulerPort(new(int32(8888)))),
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(p *pipelinev1.Pipeline) {
					p.ObjectMeta.Name = "pipeline1"
					p.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks:     []pipelinev1.Task{*getTestTask(nil)},
				timestamp: "2020-01-01T00:00:00Z",
			},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				tknPipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, tknPipeline.Spec.Tasks, 1)

				expectedComponentNames := []string{"frontend", "compute"}

				// pipeline.Spec.Params must have a radix-image object param spec with component names as properties
				radixImagePipelineParamSpec := requireParamSpecByName(t, tknPipeline.Spec.Params, "radix-image")
				assert.Equal(t, pipelinev1.ParamTypeObject, radixImagePipelineParamSpec.Type)
				assert.ElementsMatch(t, expectedComponentNames, slices.Collect(maps.Keys(radixImagePipelineParamSpec.Properties)))

				// pipeline.Spec.Tasks[0].Params must forward radix-image as object references
				radixImageTaskParam := requireParamByName(t, tknPipeline.Spec.Tasks[0].Params, "radix-image")
				assert.Equal(t, pipelinev1.ParamTypeObject, radixImageTaskParam.Value.Type)
				assert.ElementsMatch(t, expectedComponentNames, slices.Collect(maps.Keys(radixImageTaskParam.Value.ObjectVal)))
				for _, compName := range expectedComponentNames {
					assert.Equal(t, fmt.Sprintf("$(params.radix-image.%s)", compName), radixImageTaskParam.Value.ObjectVal[compName])
				}

				// task.Spec.Params must have the same radix-image param spec
				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), tknPipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				radixImageTaskParamSpec := requireParamSpecByName(t, task.Spec.Params, "radix-image")
				assert.Equal(t, radixImagePipelineParamSpec, radixImageTaskParamSpec)
			},
		},
		"radix-image param spec not added when no components or jobs": {
			fields: fields{
				radixApplicationBuilder: utils.NewRadixApplicationBuilder().
					WithAppName(appName).
					WithEnvironment(internalTest.Env1, branchName),
			},
			args: args{
				envName: envName,
				pipeline: getTestPipeline(func(p *pipelinev1.Pipeline) {
					p.ObjectMeta.Name = "pipeline1"
					p.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
				}),
				tasks:     []pipelinev1.Task{*getTestTask(nil)},
				timestamp: "2020-01-01T00:00:00Z",
			},
			wantErr: func(t *testing.T, err error) {
				assert.Nil(t, err)
			},
			assertScenario: func(t *testing.T, step model.Step, pipelineName string) {
				tknPipeline, err := step.GetTektonClient().TektonV1().Pipelines(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), pipelineName, metav1.GetOptions{})
				require.NoError(t, err)
				require.Len(t, tknPipeline.Spec.Tasks, 1)

				for _, p := range tknPipeline.Spec.Params {
					assert.NotEqual(t, "radix-image", p.Name, "radix-image must not appear in pipeline params")
				}
				for _, p := range tknPipeline.Spec.Tasks[0].Params {
					assert.NotEqual(t, "radix-image", p.Name, "radix-image must not appear in pipeline task params")
				}

				task, err := step.GetTektonClient().TektonV1().Tasks(utils.GetAppNamespace(step.GetAppName())).Get(context.Background(), tknPipeline.Spec.Tasks[0].TaskRef.Name, metav1.GetOptions{})
				require.NoError(t, err)
				for _, p := range task.Spec.Params {
					assert.NotEqual(t, "radix-image", p.Name, "radix-image must not appear in task spec params")
				}
			},
		},
	}
	for testName, ts := range scenarios {
		s.Run(testName, func() {
			applicationBuilder := ts.fields.radixApplicationBuilder
			if applicationBuilder == nil {
				applicationBuilder = getRadixApplicationBuilder(appName, envName, branchName)
			}
			rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
			s.NoError(err, "Failed to create radix registration. Error %v", err)
			radixPipelineType := radixv1.Deploy
			pipelineType, err := pipeline.GetPipelineFromName(string(radixPipelineType))
			s.Require().NoError(err, "Failed to get pipeline type. Error %v", err)
			pipelineInfo := &model.PipelineInfo{
				Definition: pipelineType,
				PipelineArguments: model.PipelineArguments{
					AppName:         appName,
					ImageTag:        "anytag",
					JobName:         "anyjobname",
					GitRef:          branchName,
					GitRefType:      string(radixv1.GitRefBranch),
					PipelineType:    string(radixPipelineType),
					ToEnvironment:   internalTest.Env1,
					RadixConfigFile: sampleAppRadixConfigFileName,
					GitWorkspace:    sampleAppWorkspace,
				},
			}
			buildContext := &model.BuildContext{}
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("anycommitid", nil)
			mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(applicationBuilder.BuildRA(), nil).Times(1)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), pipelineInfo, mockGitRepo).Return(buildContext, nil).AnyTimes()
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, internalTest.Env1).Return(true, "tekton/pipeline.yaml", ts.args.pipeline, ts.args.tasks, nil).AnyTimes()
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{Kind: "RadixApplication", Name: appName}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
			err = step.Run(ctx, pipelineInfo)
			ts.wantErr(s.T(), err)
			ts.assertScenario(s.T(), step, ts.args.pipeline.ObjectMeta.Name)
		})
	}
}

func (s *stepTestSuite) Test_PipelineContext_SetsEnvironmentSubPipelineParams_BuildDeploy() {
	const (
		appName    = "anyapp"
		envName1   = internalTest.Env1
		envName2   = internalTest.Env2
		branchName = "anybranch"
		gitCommit  = "anycommitid"
	)

	rr := utils.NewRegistrationBuilder().WithName(appName).WithCloneURL("git@github.com:equinor/radix-operator.git").BuildRR()
	_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
	s.Require().NoError(err)

	pipelineType, err := pipeline.GetPipelineFromName(string(radixv1.BuildDeploy))
	s.Require().NoError(err)

	pipelineInfo := &model.PipelineInfo{
		Definition: pipelineType,
		PipelineArguments: model.PipelineArguments{
			AppName:         appName,
			ImageTag:        "anytag",
			JobName:         "anyjobname",
			GitRef:          branchName,
			GitRefType:      string(radixv1.GitRefBranch),
			PipelineType:    string(radixv1.BuildDeploy),
			RadixConfigFile: sampleAppRadixConfigFileName,
			GitWorkspace:    sampleAppWorkspace,
		},
	}

	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return(gitCommit, nil)
	mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return([]string{"v1", "v2"}, nil)

	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName1, branchName).
		WithEnvironment(envName2, branchName).
		WithComponent(getComponentBuilder()).BuildRA(), nil).Times(1)

	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), pipelineInfo, mockGitRepo).Return(&model.BuildContext{}, nil).AnyTimes()

	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, envName1).Return(
		true,
		"tekton/pipeline.yaml",
		getTestPipeline(func(p *pipelinev1.Pipeline) {
			p.ObjectMeta.Name = "pipeline1"
			p.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
		}),
		[]pipelinev1.Task{*getTestTask(nil)},
		nil,
	).Times(1)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, envName2).Return(
		true,
		"tekton/pipeline.yaml",
		getTestPipeline(func(p *pipelinev1.Pipeline) {
			p.ObjectMeta.Name = "pipeline2"
			p.Spec.Tasks = []pipelinev1.PipelineTask{{Name: "task1", TaskRef: &pipelinev1.TaskRef{Name: "task1"}}}
		}),
		[]pipelinev1.Task{*getTestTask(nil)},
		nil,
	).Times(1)

	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{Kind: "RadixApplication", Name: appName}).AnyTimes()

	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)

	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
	err = step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)

	s.Require().Len(pipelineInfo.EnvironmentSubPipelineParams, 2)
	s.Require().Contains(pipelineInfo.EnvironmentSubPipelineParams, envName1)
	s.Require().Contains(pipelineInfo.EnvironmentSubPipelineParams, envName2)

	s.Equal(model.SubPipelineParams{
		PipelineType: string(radixv1.BuildDeploy),
		Environment:  envName1,
		GitSSHUrl:    rr.Spec.CloneURL,
		GitRef:       branchName,
		GitRefType:   string(radixv1.GitRefBranch),
		GitCommit:    gitCommit,
		GitTags:      "v1 v2",
	}, pipelineInfo.EnvironmentSubPipelineParams[envName1])

	s.Equal(model.SubPipelineParams{
		PipelineType: string(radixv1.BuildDeploy),
		Environment:  envName2,
		GitSSHUrl:    rr.Spec.CloneURL,
		GitRef:       branchName,
		GitRefType:   string(radixv1.GitRefBranch),
		GitCommit:    gitCommit,
		GitTags:      "v1 v2",
	}, pipelineInfo.EnvironmentSubPipelineParams[envName2])
}

func (s *stepTestSuite) Test_PipelineContext_SetsEnvironmentSubPipelineParams_Promote() {
	const (
		appName         = "anyapp"
		fromEnvironment = "dev"
		toEnvironment   = "prod"
		deploymentName  = "rd-dev"
		gitRef          = "release-1"
		gitRefType      = string(radixv1.GitRefTag)
		gitCommit       = "sourcecommit"
		gitTags         = "v1 v2"
		cloneURL        = "git@github.com:equinor/radix-operator.git"
		configBranch    = "configbranch"
	)

	rr := utils.NewRegistrationBuilder().WithName(appName).WithCloneURL(cloneURL).WithConfigBranch(configBranch).BuildRR()
	_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.applyRadixDeployments([]radixv1.RadixDeployment{*utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(fromEnvironment).
		WithDeploymentName(deploymentName).
		WithAnnotations(map[string]string{
			kube.RadixGitRefAnnotation:     gitRef,
			kube.RadixGitRefTypeAnnotation: gitRefType,
			kube.RadixCommitAnnotation:     gitCommit,
			kube.RadixGitTagsAnnotation:    gitTags,
		}).BuildRD()})

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:                appName,
			PipelineType:           string(radixv1.Promote),
			PromoteFromEnvironment: fromEnvironment,
			ToEnvironment:          toEnvironment,
			PromoteDeploymentName:  deploymentName,
		},
	}

	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironmentNoBranch(toEnvironment).BuildRA(), nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
	mockGitRepo.EXPECT().Checkout(gitCommit).Times(1).Return(nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, toEnvironment).Return(false, "", nil, nil, nil).Times(1)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)

	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
	err = step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)

	s.Equal(map[string]model.SubPipelineParams{
		toEnvironment: {
			PipelineType: string(radixv1.Promote),
			Environment:  toEnvironment,
			GitSSHUrl:    cloneURL,
			GitRef:       gitRef,
			GitRefType:   gitRefType,
			GitCommit:    gitCommit,
			GitTags:      gitTags,
		},
	}, pipelineInfo.EnvironmentSubPipelineParams)
}

func (s *stepTestSuite) Test_PipelineContext_SetsEnvironmentSubPipelineParams_Promote_ResolveGitInfoFromGitRef() {
	const (
		appName         = "anyapp"
		fromEnvironment = "dev"
		toEnvironment   = "prod"
		deploymentName  = "rd-dev"
		gitRef          = "main"
		gitCommit       = "resolvedcommit"
		cloneURL        = "git@github.com:equinor/radix-operator.git"
		configBranch    = "configbranch"
	)

	rr := utils.NewRegistrationBuilder().WithName(appName).WithCloneURL(cloneURL).WithConfigBranch(configBranch).BuildRR()
	_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
	s.Require().NoError(err)
	s.applyRadixDeployments([]radixv1.RadixDeployment{*utils.NewDeploymentBuilder().
		WithAppName(appName).
		WithEnvironment(fromEnvironment).
		WithDeploymentName(deploymentName).
		WithAnnotations(map[string]string{
			kube.RadixGitRefAnnotation: gitRef,
		}).BuildRD()})

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:                appName,
			PipelineType:           string(radixv1.Promote),
			PromoteFromEnvironment: fromEnvironment,
			ToEnvironment:          toEnvironment,
			PromoteDeploymentName:  deploymentName,
		},
	}

	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironmentNoBranch(toEnvironment).BuildRA(), nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
	mockGitRepo.EXPECT().ResolveCommitForReference(gitRef).Times(1).Return(gitCommit, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(gitCommit).Times(1).Return([]string{"v1", "v2"}, nil)
	mockGitRepo.EXPECT().Checkout(gitCommit).Times(1).Return(nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, toEnvironment).Return(false, "", nil, nil, nil).Times(1)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)

	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
	err = step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)

	s.Equal(map[string]model.SubPipelineParams{
		toEnvironment: {
			PipelineType: string(radixv1.Promote),
			Environment:  toEnvironment,
			GitSSHUrl:    cloneURL,
			GitRef:       gitRef,
			GitRefType:   string(radixv1.GitRefBranch),
			GitCommit:    gitCommit,
			GitTags:      "v1 v2",
		},
	}, pipelineInfo.EnvironmentSubPipelineParams)
}

func (s *stepTestSuite) Test_PipelineContext_SetsEnvironmentSubPipelineParams_Deploy() {
	const (
		appName       = "anyapp"
		toEnvironment = "dev"
		cloneURL      = "git@github.com:equinor/radix-operator.git"
		configBranch  = "configbranch"
	)

	tests := map[string]struct {
		ra              *radixv1.RadixApplication
		expectedGitRef  string
		expectedRefType string
		expectedCommit  string
		expectedGitTags string
	}{
		"environment without build from uses config branch": {
			ra:              utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironmentNoBranch(toEnvironment).BuildRA(),
			expectedGitRef:  configBranch,
			expectedRefType: string(radixv1.GitRefBranch),
			expectedCommit:  "configbranchcommit",
			expectedGitTags: "v1 v2",
		},
		"environment build from type is ignored when build from is empty": {
			ra: utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironmentByBuild(toEnvironment, radixv1.EnvBuild{
				FromType: string(radixv1.GitRefTag),
			}).BuildRA(),
			expectedGitRef:  configBranch,
			expectedRefType: string(radixv1.GitRefBranch),
			expectedCommit:  "configbranchcommit",
			expectedGitTags: "v1 v2",
		},
		"environment build from tag uses environment git ref and type": {
			ra: utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironmentByBuild(toEnvironment, radixv1.EnvBuild{
				From:     "v3",
				FromType: string(radixv1.GitRefTag),
			}).BuildRA(),
			expectedGitRef:  "v3",
			expectedRefType: string(radixv1.GitRefTag),
			expectedCommit:  "tagcommit",
			expectedGitTags: "v3",
		},
	}

	for testName, testSpec := range tests {
		s.Run(testName, func() {
			rr := utils.NewRegistrationBuilder().WithName(appName).WithCloneURL(cloneURL).WithConfigBranch(configBranch).BuildRR()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
			s.Require().NoError(err)

			pipelineInfo := &model.PipelineInfo{
				Definition: &pipeline.Definition{},
				PipelineArguments: model.PipelineArguments{
					AppName:       appName,
					PipelineType:  string(radixv1.Deploy),
					ToEnvironment: toEnvironment,
				},
			}

			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(testSpec.ra, nil).Times(1)
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(testSpec.expectedGitRef).Times(1).Return(testSpec.expectedCommit, nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(testSpec.expectedCommit).Times(1).Return(strings.Fields(testSpec.expectedGitTags), nil)
			mockGitRepo.EXPECT().Checkout(testSpec.expectedCommit).Times(1).Return(nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, toEnvironment).Return(false, "", nil, nil, nil).Times(1)
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)

			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
			err = step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)

			s.Equal(map[string]model.SubPipelineParams{
				toEnvironment: {
					PipelineType: string(radixv1.Deploy),
					Environment:  toEnvironment,
					GitSSHUrl:    cloneURL,
					GitRef:       testSpec.expectedGitRef,
					GitRefType:   testSpec.expectedRefType,
					GitCommit:    testSpec.expectedCommit,
					GitTags:      testSpec.expectedGitTags,
				},
			}, pipelineInfo.EnvironmentSubPipelineParams)
		})
	}
}

func (s *stepTestSuite) Test_PipelineContext_SetsEnvironmentSubPipelineParams_ApplyConfig() {
	const (
		appName      = "anyapp"
		configBranch = "configbranch"
	)

	rr := utils.NewRegistrationBuilder().WithName(appName).WithConfigBranch(configBranch).BuildRR()
	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			AppName:      appName,
			PipelineType: string(radixv1.ApplyConfig),
		},
	}

	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(utils.NewRadixApplicationBuilder().WithAppName(appName).BuildRA(), nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil)
	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)

	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
	s.Empty(pipelineInfo.EnvironmentSubPipelineParams)
}

func (s *stepTestSuite) Test_SubPipeline_ResolveAndCheckoutCommit_Deploy_EnvironmentMissingBuildFrom() {
	const (
		configBranch       = "cfgbranch"
		toEnvironment      = "dev"
		configBranchCommit = "cfgbranchcommit"
	)

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: toEnvironment,
		},
	}
	ra := utils.NewRadixApplicationBuilder().WithEnvironmentNoBranch(toEnvironment).BuildRA()
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(ra, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil) // Get radixconfig
	mockGitRepo.EXPECT().ResolveCommitForReference(configBranch).Times(1).Return(configBranchCommit, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(configBranchCommit).Times(1).Return(nil, nil)
	mockGitRepo.EXPECT().Checkout(configBranchCommit).Times(1).Return(nil)

	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().WithConfigBranch(configBranch).BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
}

func (s *stepTestSuite) Test_SubPipeline_ResolveAndCheckoutCommit_Deploy_EnvironmentWithBuildFrom() {
	const (
		configBranch    = "cfgbranch"
		toEnvironment   = "dev"
		envBranch       = "devbranch"
		envBranchCommit = "devbranchcommit"
	)

	pipelineInfo := &model.PipelineInfo{
		Definition: &pipeline.Definition{},
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: toEnvironment,
		},
	}
	ra := utils.NewRadixApplicationBuilder().WithEnvironment(toEnvironment, envBranch).BuildRA()
	mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
	mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(ra, nil).Times(1)
	mockGitRepo := git.NewMockRepository(s.ctrl)
	mockGitRepo.EXPECT().Checkout(configBranch).Times(1).Return(nil) // Get radixconfig
	mockGitRepo.EXPECT().ResolveCommitForReference(envBranch).Times(1).Return(envBranchCommit, nil)
	mockGitRepo.EXPECT().ResolveTagsForCommit(envBranchCommit).Times(1).Return(nil, nil)
	mockGitRepo.EXPECT().Checkout(envBranchCommit).Times(1).Return(nil)

	mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
	mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), gomock.Any(), gomock.Any()).Return(nil, nil).AnyTimes()
	mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
	mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
	mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
	mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
	step := preparepipeline.NewPreparePipelinesStep(
		preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
		preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
		preparepipeline.WithBuildContextBuilder(mockContextBuilder),
		preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
		preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
	)
	ctx := context.Background()
	step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().WithConfigBranch(configBranch).BuildRR())

	err := step.Run(ctx, pipelineInfo)
	s.Require().NoError(err)
}

func (s *stepTestSuite) Test_Prepare_WebhookEnabled() {
	const (
		appName    = "anyapp"
		branchName = "anybranch"
	)

	scenarios := map[string]struct {
		raEnvs               []radixv1.Environment
		triggeredFromWebhook bool
		expectedTargetEnvs   []string
	}{
		"one env, WebhookEnabled nil, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: nil,
				},
			}},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1},
		},
		"one env, WebhookEnabled true, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(true),
				},
			}},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1},
		},
		"one env, WebhookEnabled false, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(false),
				},
			},
			},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1},
		},
		"one env, WebhookEnabled false, triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(false),
				},
			},
			},
			triggeredFromWebhook: true,
			expectedTargetEnvs:   nil,
		},
		"multiple envs, WebhookEnabled nil, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: nil,
				},
			},
				{
					Name: internalTest.Env2,
					Build: radixv1.EnvBuild{
						From:           branchName,
						WebhookEnabled: nil,
					},
				}},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1, internalTest.Env2},
		},
		"multiple envs, WebhookEnabled true, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(true),
				},
			},
				{
					Name: internalTest.Env2,
					Build: radixv1.EnvBuild{
						From:           branchName,
						WebhookEnabled: nil,
					},
				}},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1, internalTest.Env2},
		},
		"multiple envs, WebhookEnabled false, not triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(false),
				},
			},
				{
					Name: internalTest.Env2,
					Build: radixv1.EnvBuild{
						From:           branchName,
						WebhookEnabled: nil,
					},
				},
			},
			triggeredFromWebhook: false,
			expectedTargetEnvs:   []string{internalTest.Env1, internalTest.Env2},
		},
		"multiple envs, WebhookEnabled false, triggered from webhook": {
			raEnvs: []radixv1.Environment{{
				Name: internalTest.Env1,
				Build: radixv1.EnvBuild{
					From:           branchName,
					WebhookEnabled: new(false),
				},
			},
				{
					Name: internalTest.Env2,
					Build: radixv1.EnvBuild{
						From:           branchName,
						WebhookEnabled: nil,
					},
				},
			},
			triggeredFromWebhook: true,
			expectedTargetEnvs:   []string{internalTest.Env2},
		},
	}
	for testName, ts := range scenarios {
		s.Run(testName, func() {
			rrBuilder := utils.NewRegistrationBuilder().WithName(appName)
			rr := rrBuilder.BuildRR()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.TODO(), rr, metav1.CreateOptions{})
			s.Require().NoError(err, "Failed to create radix registration. Error %v", err)

			var envBuilders []utils.ApplicationEnvironmentBuilder
			for _, env := range ts.raEnvs {
				envBuilders = append(envBuilders,
					utils.NewApplicationEnvironmentBuilder().
						WithName(env.Name).
						WithBuildFrom(env.Build.From).
						WithWebhookEnabled(env.Build.WebhookEnabled))
			}
			ra := utils.NewRadixApplicationBuilder().WithAppName(appName).
				WithRadixRegistration(rrBuilder).
				WithComponent(getComponentBuilder()).
				WithApplicationEnvironmentBuilders(envBuilders...).BuildRA()

			radixPipelineType := radixv1.BuildDeploy
			pipelineType, err := pipeline.GetPipelineFromName(string(radixPipelineType))
			s.Require().NoError(err, "Failed to get pipeline type. Error %v", err)
			pipelineInfo := &model.PipelineInfo{
				Definition: pipelineType,
				PipelineArguments: model.PipelineArguments{
					AppName:              appName,
					ImageTag:             "anytag",
					JobName:              "anyjobname",
					GitRef:               branchName,
					GitRefType:           string(radixv1.GitRefBranch),
					PipelineType:         string(radixPipelineType),
					RadixConfigFile:      sampleAppRadixConfigFileName,
					GitWorkspace:         sampleAppWorkspace,
					TriggeredFromWebhook: ts.triggeredFromWebhook,
				},
			}
			buildContext := &model.BuildContext{}
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("anycommitid", nil)
			mockGitRepo.EXPECT().IsAncestor(gomock.Any(), gomock.Any()).AnyTimes().Return(true, nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return(nil, nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockContextBuilder.EXPECT().GetBuildContext(gomock.Any(), pipelineInfo, mockGitRepo).Return(buildContext, nil).AnyTimes()
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(ra, nil).AnyTimes()
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			for _, env := range ts.expectedTargetEnvs {
				mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(pipelineInfo, env).Return(false, "", nil, nil, nil).Times(1)
			}
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{Kind: "RadixApplication", Name: appName}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, rr)
			err = step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)
			s.ElementsMatch(pipelineInfo.TargetEnvironments, slice.Map(ts.expectedTargetEnvs, func(n string) model.TargetEnvironment { return model.TargetEnvironment{Environment: n} }))
		})
	}
}

func (s *stepTestSuite) Test_EnvironmentSubPipelineComponentNames() {
	tests := map[string]struct {
		ra       *radixv1.RadixApplication
		expected model.EnvironmentComponentNames
	}{
		"no components and no jobs": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Environments: []radixv1.Environment{{Name: "dev"}},
				},
			},
			expected: nil,
		},
		"no environments with components": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Components: []radixv1.RadixComponent{{Name: "frontend"}},
				},
			},
			expected: model.EnvironmentComponentNames{},
		},
		"single component single environment": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Components:   []radixv1.RadixComponent{{Name: "frontend"}},
					Environments: []radixv1.Environment{{Name: "dev"}},
				},
			},
			expected: model.EnvironmentComponentNames{
				"dev": {"frontend"},
			},
		},
		"multiple components multiple environments": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Components:   []radixv1.RadixComponent{{Name: "frontend"}, {Name: "backend"}},
					Environments: []radixv1.Environment{{Name: "dev"}, {Name: "prod"}},
				},
			},
			expected: model.EnvironmentComponentNames{
				"dev":  {"frontend", "backend"},
				"prod": {"frontend", "backend"},
			},
		},
		"only job components": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Jobs:         []radixv1.RadixJobComponent{{Name: "compute"}},
					Environments: []radixv1.Environment{{Name: "dev"}},
				},
			},
			expected: model.EnvironmentComponentNames{
				"dev": {"compute"},
			},
		},
		"components and job components are merged": {
			ra: &radixv1.RadixApplication{
				Spec: radixv1.RadixApplicationSpec{
					Components:   []radixv1.RadixComponent{{Name: "frontend"}},
					Jobs:         []radixv1.RadixJobComponent{{Name: "compute"}},
					Environments: []radixv1.Environment{{Name: "dev"}, {Name: "prod"}},
				},
			},
			expected: model.EnvironmentComponentNames{
				"dev":  {"frontend", "compute"},
				"prod": {"frontend", "compute"},
			},
		},
	}

	for testName, testSpec := range tests {
		s.Run(testName, func() {
			pipelineInfo := &model.PipelineInfo{
				Definition: &pipeline.Definition{},
				PipelineArguments: model.PipelineArguments{
					PipelineType:  string(radixv1.Deploy),
					ToEnvironment: "dev",
				},
			}
			mockRadixConfigReader := prepareInternal.NewMockRadixConfigReader(s.ctrl)
			mockRadixConfigReader.EXPECT().Read(pipelineInfo).Return(testSpec.ra, nil).Times(1)
			mockGitRepo := git.NewMockRepository(s.ctrl)
			mockGitRepo.EXPECT().Checkout(gomock.Any()).AnyTimes().Return(nil)
			mockGitRepo.EXPECT().ResolveCommitForReference(gomock.Any()).AnyTimes().Return("somecommit", nil)
			mockGitRepo.EXPECT().ResolveTagsForCommit(gomock.Any()).AnyTimes().Return([]string{"v1", "v2"}, nil)
			mockContextBuilder := prepareInternal.NewMockContextBuilder(s.ctrl)
			mockSubPipelineReader := prepareInternal.NewMockSubPipelineReader(s.ctrl)
			mockSubPipelineReader.EXPECT().ReadPipelineAndTasks(gomock.Any(), gomock.Any()).Return(false, "", nil, nil, nil).AnyTimes()
			mockOwnerReferenceFactory := ownerreferences.NewMockOwnerReferenceFactory(s.ctrl)
			mockOwnerReferenceFactory.EXPECT().Create().Return(&metav1.OwnerReference{}).AnyTimes()
			step := preparepipeline.NewPreparePipelinesStep(
				preparepipeline.WithRadixConfigReader(mockRadixConfigReader),
				preparepipeline.WithSubPipelineReader(mockSubPipelineReader),
				preparepipeline.WithBuildContextBuilder(mockContextBuilder),
				preparepipeline.WithOwnerReferenceFactory(mockOwnerReferenceFactory),
				preparepipeline.WithOpenGitRepoFunc(func(_ string) (git.Repository, error) { return mockGitRepo, nil }),
			)
			ctx := context.Background()
			step.Init(ctx, s.kubeClient, s.radixClient, s.dynamicClient, s.tknClient, utils.NewRegistrationBuilder().BuildRR())

			err := step.Run(ctx, pipelineInfo)
			s.Require().NoError(err)
			s.Equal(testSpec.expected, pipelineInfo.EnvironmentSubPipelineComponentNames)
		})
	}
}

func (s *stepTestSuite) applyRadixDeployments(rdList []radixv1.RadixDeployment) {
	for _, rd := range rdList {
		_, err := s.kubeClient.CoreV1().Namespaces().Create(context.Background(), &corev1.Namespace{Name: rd.GetNamespace()}, metav1.CreateOptions{})
		if err != nil {
			s.True(k8errs.IsAlreadyExists(err))
		}

		_, err = s.radixClient.RadixV1().RadixDeployments(rd.GetNamespace()).Create(context.Background(), &rd, metav1.CreateOptions{})
		s.Require().NoError(err)
	}
}

func getTestPipeline(modify func(pipeline *pipelinev1.Pipeline)) *pipelinev1.Pipeline {
	pl := &pipelinev1.Pipeline{
		Name: "pipeline1",
		Spec: pipelinev1.PipelineSpec{
			Tasks: []pipelinev1.PipelineTask{},
		},
	}
	if modify != nil {
		modify(pl)
	}
	return pl
}

func getRadixApplicationBuilder(appName, environment, buildFrom string) utils.ApplicationBuilder {
	return utils.NewRadixApplicationBuilder().WithAppName(appName).
		WithEnvironment(environment, buildFrom).
		WithComponent(getComponentBuilder())
}

func getComponentBuilder() utils.RadixApplicationComponentBuilder {
	return utils.NewApplicationComponentBuilder().WithName("comp1").WithPort("http", 8080).WithPublicPort("http")
}

func getTestTask(modify func(task *pipelinev1.Task)) *pipelinev1.Task {
	task := &pipelinev1.Task{
		Name: "task1",
		Spec: pipelinev1.TaskSpec{
			Steps: []pipelinev1.Step{{Name: "step1"}},
		},
	}
	if modify != nil {
		modify(task)
	}
	return task
}

func requireParamSpecByName(t *testing.T, params []pipelinev1.ParamSpec, name string) pipelinev1.ParamSpec {
	t.Helper()
	for _, param := range params {
		if param.Name == name {
			return param
		}
	}
	require.FailNowf(t, "missing param spec", "param spec %q was not found", name)
	return pipelinev1.ParamSpec{}
}

func requireParamByName(t *testing.T, params []pipelinev1.Param, name string) pipelinev1.Param {
	t.Helper()
	for _, param := range params {
		if param.Name == name {
			return param
		}
	}
	require.FailNowf(t, "missing param", "param %q was not found", name)
	return pipelinev1.Param{}
}
