//nolint:staticcheck // PipelineArguments.Branch is deprecated but still used by these tests
package applyconfig_test

import (
	"bytes"
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pipeline-runner/model"
	"github.com/equinor/radix-operator/pipeline-runner/steps/applyconfig"
	internaltest "github.com/equinor/radix-operator/pipeline-runner/steps/internal/test"
	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	radixfake "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	"github.com/rs/zerolog"
	"github.com/stretchr/testify/suite"
	"golang.org/x/exp/maps"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/runtime"
	kubefake "k8s.io/client-go/kubernetes/fake"
	k8stesting "k8s.io/client-go/testing"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func Test_RunApplyConfigTestSuite(t *testing.T) {
	suite.Run(t, new(applyConfigTestSuite))
}

type applyConfigTestSuite struct {
	suite.Suite
	kubeClient    *kubefake.Clientset
	radixClient   *radixfake.Clientset
	kedaClient    *kedafake.Clientset
	dynamicClient client.Client
}

func (s *applyConfigTestSuite) SetupTest() {
	s.kubeClient = kubefake.NewSimpleClientset()
	s.radixClient = radixfake.NewSimpleClientset() // nolint:staticcheck // SA1019: Ignore linting deprecated fields
	s.dynamicClient = test.CreateClient()
	s.kedaClient = kedafake.NewSimpleClientset()
}

func (s *applyConfigTestSuite) SetupSubTest() {
	s.SetupTest()
}

func (s *applyConfigTestSuite) Test_RadixConfigMap_WithoutPrepareBuildCtx_Processed() {
	const appName = "anyapp"
	rr := utils.ARadixRegistration().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	expectedRa := utils.ARadixApplication().WithAppName(appName).BuildRA()
	pipelineInfo := &model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			AppName: appName,
		},
		RadixApplication: expectedRa,
	}
	step := applyconfig.NewApplyConfigStep()
	step.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := step.Run(context.Background(), pipelineInfo)
	s.Require().NoError(err)
	s.Nil(pipelineInfo.BuildContext)
}

func (s *applyConfigTestSuite) Test_ApplyRadixApplication_SetsMutatedRadixApplication() {
	const (
		appName      = "anyapp"
		mutatedLabel = "mutated-by-webhook"
	)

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
			rr := utils.ARadixRegistration().WithName(appName).BuildRR()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
			s.Require().NoError(err)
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

			ra := utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironment("dev", "main").BuildRA()
			pipelineInfo := &model.PipelineInfo{
				PipelineArguments: model.PipelineArguments{
					AppName: appName,
				},
				RadixApplication: ra,
			}

			step := applyconfig.NewApplyConfigStep()
			step.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
			err = step.Run(context.Background(), pipelineInfo)
			s.Require().NoError(err)
			s.True(reactorCalled)
			s.Require().NotNil(pipelineInfo.RadixApplication)
			s.Equal(map[string]string{mutatedLabel: "true"}, pipelineInfo.RadixApplication.Labels)
		})
	}
}

func (s *applyConfigTestSuite) Test_ApplyRadixApplication_AnnotationChangesAndUnchanged() {
	const appName = "anyapp"

	newRA := func(annotations map[string]string) *radixv1.RadixApplication {
		ra := utils.NewRadixApplicationBuilder().WithAppName(appName).WithEnvironment("dev", "main").BuildRA()
		ra.SetAnnotations(annotations)
		return ra
	}

	scenarios := map[string]struct {
		existingAnnotations map[string]string
		newAnnotations      map[string]string
		expectedVerbs       []string
	}{
		"annotation-only change updates": {
			existingAnnotations: map[string]string{"a": "1"},
			newAnnotations:      map[string]string{"a": "2"},
			expectedVerbs:       []string{"update"},
		},
		"annotation added updates": {
			newAnnotations: map[string]string{"a": "1"},
			expectedVerbs:  []string{"update"},
		},
		"identical spec and annotations: no write": {
			existingAnnotations: map[string]string{"a": "1"},
			newAnnotations:      map[string]string{"a": "1"},
		},
	}

	for name, scenario := range scenarios {
		s.Run(name, func() {
			rr := utils.ARadixRegistration().WithName(appName).BuildRR()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixApplications(utils.GetAppNamespace(appName)).Create(context.Background(), newRA(scenario.existingAnnotations), metav1.CreateOptions{})
			s.Require().NoError(err)
			s.radixClient.ClearActions()

			pipelineInfo := &model.PipelineInfo{
				PipelineArguments: model.PipelineArguments{AppName: appName},
				RadixApplication:  newRA(scenario.newAnnotations),
			}
			step := applyconfig.NewApplyConfigStep()
			step.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
			s.Require().NoError(step.Run(context.Background(), pipelineInfo))

			var writeVerbs []string
			for _, action := range s.radixClient.Actions() {
				if action.GetResource().Resource == "radixapplications" && action.GetVerb() != "get" && action.GetVerb() != "list" && action.GetVerb() != "watch" {
					writeVerbs = append(writeVerbs, action.GetVerb())
				}
			}
			s.Equal(scenario.expectedVerbs, writeVerbs)
			s.Require().NotNil(pipelineInfo.RadixApplication)
			s.Equal(scenario.newAnnotations, pipelineInfo.RadixApplication.GetAnnotations())
		})
	}
}

func (s *applyConfigTestSuite) Test_BuildSecrets_SecretMissing() {
	const (
		anyAppName   = "any-app"
		mappedBranch = "master"
	)

	rr := utils.ARadixRegistration().WithName(anyAppName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})

	ra := utils.NewRadixApplicationBuilder().WithAppName(anyAppName).WithBuildSecrets("secret1", "secret2").BuildRA()

	pipelineInfo := &model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			AppName:      anyAppName,
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       mappedBranch,
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "test"}},
	}

	cli := applyconfig.NewApplyConfigStep()
	cli.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := cli.Run(context.Background(), pipelineInfo)
	s.Require().NoError(err)
	s.Empty(pipelineInfo.BuildSecret)
}

func (s *applyConfigTestSuite) Test_BuildSecrets_SecretExist() {
	const (
		anyAppName   = "any-app"
		mappedBranch = "master"
	)

	rr := utils.ARadixRegistration().WithName(anyAppName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().WithAppName(anyAppName).WithBuildSecrets("secret1", "secret2").BuildRA()
	secret := &corev1.Secret{
		Name: defaults.BuildSecretsName, Namespace: utils.GetAppNamespace(anyAppName),
		Data: map[string][]byte{"any": []byte("data")},
	}
	secret, _ = s.kubeClient.CoreV1().Secrets(utils.GetAppNamespace(anyAppName)).Create(context.Background(), secret, metav1.CreateOptions{})

	pipelineInfo := &model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			AppName:      anyAppName,
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       mappedBranch,
		},
		RadixApplication: ra,
	}

	cli := applyconfig.NewApplyConfigStep()
	cli.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := cli.Run(context.Background(), pipelineInfo)
	s.Require().NoError(err)
	s.Equal(secret, pipelineInfo.BuildSecret)
}

func (s *applyConfigTestSuite) Test_Deploy_BuildComponentInDeployPipelineShouldFail() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("buildcomp"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("deploycomp").WithImage("any:latest"),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := applyStep.Run(context.Background(), &pipeline)
	s.ErrorIs(err, applyconfig.ErrDeployOnlyPipelineDoesNotSupportBuild)
}

func (s *applyConfigTestSuite) Test_Deploy_BuildJobInDeployPipelineShouldFail() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("buildjob"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("deployjob").WithImage("any:latest"),
		).
		WithEnvironment("dev", "anybranch").
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := applyStep.Run(context.Background(), &pipeline)
	s.ErrorIs(err, applyconfig.ErrDeployOnlyPipelineDoesNotSupportBuild)
}

func (s *applyConfigTestSuite) Test_BuildComponentImages_AbsoluteDockerfileIsRelativeToContext() {
	appName, envName, otherEnvName, buildBranch := "anyapp", "dev", "other", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithEnvironment(otherEnvName, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-in-context").WithSourceFolder("./client/").WithDockerfileName("/client/sub/client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-outside-context").WithSourceFolder("./client/").WithDockerfileName("/docker/client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-root-context").WithDockerfileName("/docker/client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-env-override-source-and-dockerfile").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(otherEnvName).WithSourceFolder("./client2/").WithDockerfileName("/client2/sub/client2.Dockerfile"),
				),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-env-override-dockerfile").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(otherEnvName).WithDockerfileName("/docker/client2.Dockerfile"),
				),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-in-context").WithSourceFolder("./client/").WithDockerfileName("/client/sub/client.Dockerfile").WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-outside-context").WithSourceFolder("./client/").WithDockerfileName("/docker/client.Dockerfile").WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-root-context").WithDockerfileName("/docker/client.Dockerfile").WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-env-override-source-and-dockerfile").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(otherEnvName).WithSourceFolder("./client2/").WithDockerfileName("/client2/sub/client2.Dockerfile"),
				),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-env-override-dockerfile").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(otherEnvName).WithDockerfileName("/docker/client2.Dockerfile"),
				),
		).
		BuildRA()

	cfg := config.Config{
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry: "anycontainerregistry",
		},
	}

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       buildBranch,
			ImageTag:     "anytag",
			GitWorkspace: "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: envName}, {Environment: otherEnvName}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

	type contextAndDockerfile struct{ Context, Dockerfile string }
	expected := map[string]map[string]contextAndDockerfile{
		envName: {
			"comp-in-context":                         {Context: "/client/", Dockerfile: "sub/client.Dockerfile"},
			"comp-outside-context":                    {Context: "/client/", Dockerfile: "../docker/client.Dockerfile"},
			"comp-root-context":                       {Context: "/", Dockerfile: "docker/client.Dockerfile"},
			"comp-env-override-source-and-dockerfile": {Context: "/client/", Dockerfile: "client.Dockerfile"},
			"comp-env-override-dockerfile":            {Context: "/client/", Dockerfile: "client.Dockerfile"},
			"job-in-context":                          {Context: "/client/", Dockerfile: "sub/client.Dockerfile"},
			"job-outside-context":                     {Context: "/client/", Dockerfile: "../docker/client.Dockerfile"},
			"job-root-context":                        {Context: "/", Dockerfile: "docker/client.Dockerfile"},
			"job-env-override-source-and-dockerfile":  {Context: "/client/", Dockerfile: "client.Dockerfile"},
			"job-env-override-dockerfile":             {Context: "/client/", Dockerfile: "client.Dockerfile"},
		},
		otherEnvName: {
			"comp-in-context":                         {Context: "/client/", Dockerfile: "sub/client.Dockerfile"},
			"comp-outside-context":                    {Context: "/client/", Dockerfile: "../docker/client.Dockerfile"},
			"comp-root-context":                       {Context: "/", Dockerfile: "docker/client.Dockerfile"},
			"comp-env-override-source-and-dockerfile": {Context: "/client2/", Dockerfile: "sub/client2.Dockerfile"},
			"comp-env-override-dockerfile":            {Context: "/client/", Dockerfile: "../docker/client2.Dockerfile"},
			"job-in-context":                          {Context: "/client/", Dockerfile: "sub/client.Dockerfile"},
			"job-outside-context":                     {Context: "/client/", Dockerfile: "../docker/client.Dockerfile"},
			"job-root-context":                        {Context: "/", Dockerfile: "docker/client.Dockerfile"},
			"job-env-override-source-and-dockerfile":  {Context: "/client2/", Dockerfile: "sub/client2.Dockerfile"},
			"job-env-override-dockerfile":             {Context: "/client/", Dockerfile: "../docker/client2.Dockerfile"},
		},
	}

	actual := map[string]map[string]contextAndDockerfile{}
	for env, images := range pipelineInfo.BuildComponentImages {
		actual[env] = map[string]contextAndDockerfile{}
		for _, image := range images {
			actual[env][image.ComponentName] = contextAndDockerfile{Context: image.Context, Dockerfile: image.Dockerfile}
		}
	}
	s.Equal(expected, actual)
}

func (s *applyConfigTestSuite) Test_BuildAndDeployComponentImages() {
	appName, envName1, envName2, envName3, envName4, rjName, buildBranch := "anyapp", "dev1", "dev2", "dev3", "dev4", "anyrj", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName1, buildBranch).
		WithEnvironment(envName2, buildBranch).
		WithEnvironment(envName3, buildBranch).
		WithEnvironment(envName4, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("component-1").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image2:some-tag"),
				),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("component-2").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image3:some-tag"),
				),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("component-3").WithSourceFolder("./client/").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image4:some-tag"),
				),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("component-4").WithImage("some-image1:some-tag").
				WithEnvironmentConfigs(
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image5:some-tag"),
				),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-1").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image2:some-tag"),
				),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-2").WithDockerfileName("client.Dockerfile").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image3:some-tag"),
				),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-3").WithSourceFolder("./client/").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image4:some-tag"),
				),
			utils.NewApplicationJobComponentBuilder().WithPort("any", 8080).WithName("job-4").WithImage("some-image1:some-tag").WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfigs(
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName1),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName2).WithSourceFolder("./client2/"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName3).WithDockerfileName("client2.Dockerfile"),
					utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName4).WithImage("some-image5:some-tag"),
				),
		).
		BuildRA()

	cfg := config.Config{
		Common: config.CommonConfig{
			ClusterName: "clustername",
			ClusterType: "clustertype",
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry: "anycontainerregistry",
		},
	}

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       buildBranch,
			JobName:      rjName,
			ImageTag:     "imgtag",
			GitWorkspace: "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: envName1}, {Environment: envName2}, {Environment: envName3}, {Environment: envName4}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))
	imageNameFunc := func(env, comp string) string {
		return fmt.Sprintf("%s-%s", env, comp)
	}
	imagePathFunc := func(env, comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(env, comp), pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterTypeFunc := func(env, comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(env, comp), cfg.Common.ClusterType, pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterNameFunc := func(env, comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(env, comp), cfg.Common.ClusterName, pipelineInfo.PipelineArguments.ImageTag)
	}
	buildComponentImageFunc := func(env, component, context, dockerfile string) pipeline.BuildComponentImage {
		return pipeline.BuildComponentImage{
			ComponentName:        component,
			EnvName:              env,
			Context:              context,
			Dockerfile:           dockerfile,
			ImageName:            imageNameFunc(env, component),
			ImagePath:            imagePathFunc(env, component),
			ClusterTypeImagePath: imagePathClusterTypeFunc(env, component),
			ClusterNameImagePath: imagePathClusterNameFunc(env, component),
		}
	}
	expectedBuildComponentImages := pipeline.EnvironmentBuildComponentImages{
		envName1: []pipeline.BuildComponentImage{
			buildComponentImageFunc(envName1, "component-1", "/client/", "client.Dockerfile"),
			buildComponentImageFunc(envName1, "component-2", "/", "client.Dockerfile"),
			buildComponentImageFunc(envName1, "component-3", "/client/", "Dockerfile"),
			buildComponentImageFunc(envName1, "job-1", "/client/", "client.Dockerfile"),
			buildComponentImageFunc(envName1, "job-2", "/", "client.Dockerfile"),
			buildComponentImageFunc(envName1, "job-3", "/client/", "Dockerfile"),
		},
		envName2: []pipeline.BuildComponentImage{
			buildComponentImageFunc(envName2, "component-1", "/client2/", "client.Dockerfile"),
			buildComponentImageFunc(envName2, "component-2", "/client2/", "client.Dockerfile"),
			buildComponentImageFunc(envName2, "component-3", "/client2/", "Dockerfile"),
			buildComponentImageFunc(envName2, "component-4", "/client2/", "Dockerfile"),
			buildComponentImageFunc(envName2, "job-1", "/client2/", "client.Dockerfile"),
			buildComponentImageFunc(envName2, "job-2", "/client2/", "client.Dockerfile"),
			buildComponentImageFunc(envName2, "job-3", "/client2/", "Dockerfile"),
			buildComponentImageFunc(envName2, "job-4", "/client2/", "Dockerfile"),
		},
		envName3: []pipeline.BuildComponentImage{
			buildComponentImageFunc(envName3, "component-1", "/client/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "component-2", "/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "component-3", "/client/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "component-4", "/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "job-1", "/client/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "job-2", "/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "job-3", "/client/", "client2.Dockerfile"),
			buildComponentImageFunc(envName3, "job-4", "/", "client2.Dockerfile"),
		},
	}
	s.ElementsMatch(maps.Keys(expectedBuildComponentImages), maps.Keys(pipelineInfo.BuildComponentImages))
	for env, images := range pipelineInfo.BuildComponentImages {
		s.ElementsMatch(expectedBuildComponentImages[env], images)
	}

	expectedDeployEnvironmentComponentImages := pipeline.DeployEnvironmentComponentImages{
		envName1: pipeline.DeployComponentImages{
			"component-1": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "component-1"), Build: true},
			"component-2": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "component-2"), Build: true},
			"component-3": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "component-3"), Build: true},
			"component-4": pipeline.DeployComponentImage{ImagePath: "some-image1:some-tag", Build: false},
			"job-1":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "job-1"), Build: true},
			"job-2":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "job-2"), Build: true},
			"job-3":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName1, "job-3"), Build: true},
			"job-4":       pipeline.DeployComponentImage{ImagePath: "some-image1:some-tag", Build: false},
		},
		envName2: pipeline.DeployComponentImages{
			"component-1": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "component-1"), Build: true},
			"component-2": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "component-2"), Build: true},
			"component-3": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "component-3"), Build: true},
			"component-4": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "component-4"), Build: true},
			"job-1":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "job-1"), Build: true},
			"job-2":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "job-2"), Build: true},
			"job-3":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "job-3"), Build: true},
			"job-4":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName2, "job-4"), Build: true},
		},
		envName3: pipeline.DeployComponentImages{
			"component-1": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "component-1"), Build: true},
			"component-2": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "component-2"), Build: true},
			"component-3": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "component-3"), Build: true},
			"component-4": pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "component-4"), Build: true},
			"job-1":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "job-1"), Build: true},
			"job-2":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "job-2"), Build: true},
			"job-3":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "job-3"), Build: true},
			"job-4":       pipeline.DeployComponentImage{ImagePath: imagePathFunc(envName3, "job-4"), Build: true},
		},
		envName4: pipeline.DeployComponentImages{
			"component-1": pipeline.DeployComponentImage{ImagePath: "some-image2:some-tag", Build: false},
			"component-2": pipeline.DeployComponentImage{ImagePath: "some-image3:some-tag", Build: false},
			"component-3": pipeline.DeployComponentImage{ImagePath: "some-image4:some-tag", Build: false},
			"component-4": pipeline.DeployComponentImage{ImagePath: "some-image5:some-tag", Build: false},
			"job-1":       pipeline.DeployComponentImage{ImagePath: "some-image2:some-tag", Build: false},
			"job-2":       pipeline.DeployComponentImage{ImagePath: "some-image3:some-tag", Build: false},
			"job-3":       pipeline.DeployComponentImage{ImagePath: "some-image4:some-tag", Build: false},
			"job-4":       pipeline.DeployComponentImage{ImagePath: "some-image5:some-tag", Build: false},
		},
	}
	s.Equal(expectedDeployEnvironmentComponentImages, pipelineInfo.DeployEnvironmentComponentImages)
}

func (s *applyConfigTestSuite) Test_BuildAndDeployComponentImages_ExpectedRuntime() {
	appName, envName, buildBranch := "anyapp", "dev", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithEnvironmentNoBranch("otherenv").
		WithComponents(
			utils.NewApplicationComponentBuilder().WithName("comp1-build"),
			utils.NewApplicationComponentBuilder().WithName("comp2-build").WithRuntime(&radixv1.Runtime{Architecture: ""}),
			utils.NewApplicationComponentBuilder().WithName("comp3-build").WithRuntime(&radixv1.Runtime{Architecture: "amd64"}),
			utils.NewApplicationComponentBuilder().WithName("comp4-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}),
			utils.NewApplicationComponentBuilder().WithName("comp5-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationComponentBuilder().WithName("comp6-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationComponentBuilder().WithName("comp7-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment("otherenv").WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationComponentBuilder().WithName("comp8-build").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}),
			utils.NewApplicationComponentBuilder().WithName("comp9-build").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationComponentBuilder().WithName("comp1-deploy").WithImage("any"),
			utils.NewApplicationComponentBuilder().WithName("comp2-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: ""}),
			utils.NewApplicationComponentBuilder().WithName("comp3-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "amd64"}),
			utils.NewApplicationComponentBuilder().WithName("comp4-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}),
			utils.NewApplicationComponentBuilder().WithName("comp5-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationComponentBuilder().WithName("comp6-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationComponentBuilder().WithName("comp7-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment("otherenv").WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationComponentBuilder().WithName("comp8-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}),
			utils.NewApplicationComponentBuilder().WithName("comp9-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithName("job1-build").WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job2-build").WithRuntime(&radixv1.Runtime{Architecture: ""}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job3-build").WithRuntime(&radixv1.Runtime{Architecture: "amd64"}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job4-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job5-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationJobComponentBuilder().WithName("job6-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationJobComponentBuilder().WithName("job7-build").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment("otherenv").WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationJobComponentBuilder().WithName("job8-build").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job9-build").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationJobComponentBuilder().WithName("job1-deploy").WithImage("any").WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job2-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: ""}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job3-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "amd64"}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job4-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job5-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
			utils.NewApplicationJobComponentBuilder().WithName("job6-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationJobComponentBuilder().WithName("job7-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{Architecture: "arm64"}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment("otherenv").WithRuntime(&radixv1.Runtime{Architecture: "amd64"})),
			utils.NewApplicationJobComponentBuilder().WithName("job8-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).WithSchedulerPort(new(int32(9999))),
			utils.NewApplicationJobComponentBuilder().WithName("job9-deploy").WithImage("any").WithRuntime(&radixv1.Runtime{NodeType: new("gpu")}).WithSchedulerPort(new(int32(9999))).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithRuntime(&radixv1.Runtime{})),
		).
		BuildRA()

	scenarios := map[string]struct {
		runtimeCfg        config.RuntimeConfig
		expectedNil       *radixv1.Runtime
		expectedEmpty     *radixv1.Runtime
		expectedLogSubstr []string
		forbiddenLogSub   []string
	}{
		"with default architecture configured": {
			runtimeCfg: config.RuntimeConfig{
				DefaultArchitecture: "defaultarch",
			},
			expectedNil:   &radixv1.Runtime{Architecture: "defaultarch"},
			expectedEmpty: &radixv1.Runtime{Architecture: "defaultarch"},
			expectedLogSubstr: []string{
				"- comp1-build (Arch: defaultarch) from build",
				"- comp8-build (Node type: gpu) from build",
			},
		},
		"with empty default architecture and no architectures or nodeTypes": {
			runtimeCfg:    config.RuntimeConfig{},
			expectedNil:   nil,
			expectedEmpty: &radixv1.Runtime{},
			expectedLogSubstr: []string{
				"- comp1-build from build",
				"- comp3-build (Arch: amd64) from build",
				"- comp8-build (Node type: gpu) from build",
			},
			forbiddenLogSub: []string{
				"Arch: )",
				"Arch: ,",
			},
		},
	}

	for name, sc := range scenarios {
		s.Run(name, func() {
			s.SetupTest()
			_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})

			cfg := config.Config{
				Common: config.CommonConfig{
					ClusterName: "anyclustername",
					ClusterType: "anyclustertype",
				},
				PipelineRunner: config.PipelineRunnerConfig{
					ContainerRegistry: "anycontainerregistry",
				},
				Runtime: sc.runtimeCfg,
			}

			pipelineInfo := model.PipelineInfo{
				PipelineArguments: model.PipelineArguments{
					PipelineType: string(radixv1.BuildDeploy),
					Branch:       buildBranch,
					ImageTag:     "anytag",
					GitWorkspace: "/some-workspace",
				},
				RadixApplication:   ra.DeepCopy(),
				TargetEnvironments: []model.TargetEnvironment{{Environment: envName}},
			}

			prevLogLevel := zerolog.GlobalLevel()
			zerolog.SetGlobalLevel(zerolog.InfoLevel)
			defer zerolog.SetGlobalLevel(prevLogLevel)

			var logBuf bytes.Buffer
			ctx := zerolog.New(&logBuf).Level(zerolog.InfoLevel).WithContext(context.Background())

			applyStep := applyconfig.NewApplyConfigStep()
			applyStep.Init(ctx, cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
			s.Require().NoError(applyStep.Run(ctx, &pipelineInfo))

			for _, expectedLog := range sc.expectedLogSubstr {
				s.Contains(logBuf.String(), expectedLog)
			}
			for _, forbiddenLog := range sc.forbiddenLogSub {
				s.NotContains(logBuf.String(), forbiddenLog)
			}

			imageNameFunc := func(comp string) string {
				return fmt.Sprintf("%s-%s", envName, comp)
			}
			imagePathFunc := func(comp string) string {
				return fmt.Sprintf("%s/%s-%s:%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), pipelineInfo.PipelineArguments.ImageTag)
			}
			imagePathClusterTypeFunc := func(comp string) string {
				return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterType, pipelineInfo.PipelineArguments.ImageTag)
			}
			imagePathClusterNameFunc := func(comp string) string {
				return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterName, pipelineInfo.PipelineArguments.ImageTag)
			}
			buildComponentImageFunc := func(component string, runtime *radixv1.Runtime) pipeline.BuildComponentImage {
				return pipeline.BuildComponentImage{
					ComponentName:        component,
					EnvName:              envName,
					Context:              "/",
					Dockerfile:           "Dockerfile",
					ImageName:            imageNameFunc(component),
					ImagePath:            imagePathFunc(component),
					ClusterTypeImagePath: imagePathClusterTypeFunc(component),
					ClusterNameImagePath: imagePathClusterNameFunc(component),
					Runtime:              runtime,
				}
			}
			expectedBuildComponentImages := pipeline.EnvironmentBuildComponentImages{
				"dev": []pipeline.BuildComponentImage{
					buildComponentImageFunc("comp1-build", sc.expectedNil),
					buildComponentImageFunc("comp2-build", sc.expectedEmpty),
					buildComponentImageFunc("comp3-build", &radixv1.Runtime{Architecture: "amd64"}),
					buildComponentImageFunc("comp4-build", &radixv1.Runtime{Architecture: "arm64"}),
					buildComponentImageFunc("comp5-build", sc.expectedEmpty),
					buildComponentImageFunc("comp6-build", &radixv1.Runtime{Architecture: "amd64"}),
					buildComponentImageFunc("comp7-build", &radixv1.Runtime{Architecture: "arm64"}),
					buildComponentImageFunc("comp8-build", &radixv1.Runtime{NodeType: new("gpu")}),
					buildComponentImageFunc("comp9-build", sc.expectedEmpty),
					buildComponentImageFunc("job1-build", sc.expectedNil),
					buildComponentImageFunc("job2-build", sc.expectedEmpty),
					buildComponentImageFunc("job3-build", &radixv1.Runtime{Architecture: "amd64"}),
					buildComponentImageFunc("job4-build", &radixv1.Runtime{Architecture: "arm64"}),
					buildComponentImageFunc("job5-build", sc.expectedEmpty),
					buildComponentImageFunc("job6-build", &radixv1.Runtime{Architecture: "amd64"}),
					buildComponentImageFunc("job7-build", &radixv1.Runtime{Architecture: "arm64"}),
					buildComponentImageFunc("job8-build", &radixv1.Runtime{NodeType: new("gpu")}),
					buildComponentImageFunc("job9-build", sc.expectedEmpty),
				},
			}
			s.ElementsMatch(maps.Keys(expectedBuildComponentImages), maps.Keys(pipelineInfo.BuildComponentImages), "BuildComponentImages keys should match")
			for env, images := range expectedBuildComponentImages {
				for i, image := range images {
					s.Equal(image, pipelineInfo.BuildComponentImages[env][i], "Not matched BuildComponentImage for component %s", image.ComponentName)
				}
			}

			expectedDeployEnvironmentComponentImages := pipeline.DeployEnvironmentComponentImages{
				"dev": pipeline.DeployComponentImages{
					"comp1-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp1-build"), ImageTagName: "", Runtime: sc.expectedNil, Build: true},
					"comp2-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp2-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"comp3-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp3-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: true},
					"comp4-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp4-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: true},
					"comp5-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp5-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"comp6-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp6-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: true},
					"comp7-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp7-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: true},
					"comp8-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp8-build"), ImageTagName: "", Runtime: &radixv1.Runtime{NodeType: new("gpu")}, Build: true},
					"comp9-build":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp9-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"comp1-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedNil, Build: false},
					"comp2-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
					"comp3-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: false},
					"comp4-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: false},
					"comp5-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
					"comp6-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: false},
					"comp7-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: false},
					"comp8-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{NodeType: new("gpu")}, Build: false},
					"comp9-deploy": pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
					"job1-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job1-build"), ImageTagName: "", Runtime: sc.expectedNil, Build: true},
					"job2-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job2-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"job3-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job3-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: true},
					"job4-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job4-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: true},
					"job5-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job5-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"job6-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job6-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: true},
					"job7-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job7-build"), ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: true},
					"job8-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job8-build"), ImageTagName: "", Runtime: &radixv1.Runtime{NodeType: new("gpu")}, Build: true},
					"job9-build":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("job9-build"), ImageTagName: "", Runtime: sc.expectedEmpty, Build: true},
					"job1-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedNil, Build: false},
					"job2-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
					"job3-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: false},
					"job4-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: false},
					"job5-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
					"job6-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "amd64"}, Build: false},
					"job7-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{Architecture: "arm64"}, Build: false},
					"job8-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: &radixv1.Runtime{NodeType: new("gpu")}, Build: false},
					"job9-deploy":  pipeline.DeployComponentImage{ImagePath: "any", ImageTagName: "", Runtime: sc.expectedEmpty, Build: false},
				},
			}
			if !s.Len(pipelineInfo.DeployEnvironmentComponentImages, len(expectedDeployEnvironmentComponentImages), "DeployEnvironmentComponentImages length should match") {
				return
			}
			for env, expectedComponentImages := range expectedDeployEnvironmentComponentImages {
				deployEnvironmentComponentImages, ok := pipelineInfo.DeployEnvironmentComponentImages[env]
				if !s.True(ok, "DeployEnvironmentComponentImages should contain environment %s", env) {
					continue
				}
				if !s.Len(deployEnvironmentComponentImages, len(expectedComponentImages), "DeployComponentImages length should match for environment %s", env) {
					continue
				}
				for componentName, expectedComponentImage := range expectedComponentImages {
					deployComponentImage, ok := deployEnvironmentComponentImages[componentName]
					if !s.True(ok, "DeployComponentImages should contain component %s in environment %s", componentName, env) {
						continue
					}
					if !s.Equal(expectedComponentImage, deployComponentImage, "Not matched DeployComponentImage for component %s in environment %s", componentName, env) {
						continue
					}
				}
			}
		})
	}
}

func (s *applyConfigTestSuite) Test_BuildAndDeployComponentImages_IgnoreDisabled() {
	appName, envName, buildBranch := "anyapp", "dev", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithName("client-component-1").WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithName("client-component-2").WithEnabled(true).WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithName("client-component-3").WithEnabled(false).WithSourceFolder("./client/").WithDockerfileName("client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithName("client-component-4").WithSourceFolder("./client2/").WithDockerfileName("client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithName("client-component-5").WithEnabled(false).WithSourceFolder("./client2/").WithDockerfileName("client.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithName("client-component-6").WithEnabled(false).WithSourceFolder("./client3/").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(true)),
			utils.NewApplicationComponentBuilder().WithName("client-component-7").WithEnabled(true).WithSourceFolder("./client4/").WithDockerfileName("client.Dockerfile").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(false)),
			utils.NewApplicationComponentBuilder().WithName("client-component-8").WithImage("client-8-image"),
			utils.NewApplicationComponentBuilder().WithName("client-component-9").WithImage("client-9-image").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(false)),
			utils.NewApplicationComponentBuilder().WithName("client-component-10").WithImage("client-10-image").WithEnabled(false).
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(true)),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-1").WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc/"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-2").WithEnabled(true).WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc/"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-3").WithEnabled(false).WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc/"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-4").WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc2/"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-5").WithEnabled(false).WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc2/"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-6").WithEnabled(false).WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc3/").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(true)),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("calc-7").WithEnabled(true).WithDockerfileName("calc.Dockerfile").WithSourceFolder("./calc4/").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(false)),
			utils.NewApplicationJobComponentBuilder().WithName("calc-8").WithSchedulerPort(new(int32(9999))).WithImage("calc-8-image"),
			utils.NewApplicationJobComponentBuilder().WithName("calc-9").WithSchedulerPort(new(int32(9999))).WithImage("calc-9-image").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(false)),
			utils.NewApplicationJobComponentBuilder().WithName("calc-10").WithSchedulerPort(new(int32(9999))).WithImage("calc-10-image").WithEnabled(false).
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithEnabled(true)),
		).
		BuildRA()

	cfg := config.Config{
		Common: config.CommonConfig{
			ClusterName: "clustername",
			ClusterType: "clustertype",
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry: "registry",
		},
	}

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType: string(radixv1.BuildDeploy),
			Branch:       buildBranch,
			ImageTag:     "imgtag",
			GitWorkspace: "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: envName}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)

	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

	imageNameFunc := func(comp string) string {
		return fmt.Sprintf("%s-%s", envName, comp)
	}
	imagePathFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterTypeFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterType, pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterNameFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterName, pipelineInfo.PipelineArguments.ImageTag)
	}
	buildComponentImageFunc := func(component, context, dockerfile string) pipeline.BuildComponentImage {
		return pipeline.BuildComponentImage{
			ComponentName:        component,
			EnvName:              envName,
			Context:              context,
			Dockerfile:           dockerfile,
			ImageName:            imageNameFunc(component),
			ImagePath:            imagePathFunc(component),
			ClusterTypeImagePath: imagePathClusterTypeFunc(component),
			ClusterNameImagePath: imagePathClusterNameFunc(component),
		}
	}
	expectedBuildComponentImages := pipeline.EnvironmentBuildComponentImages{
		envName: []pipeline.BuildComponentImage{
			buildComponentImageFunc("client-component-1", "/client/", "client.Dockerfile"),
			buildComponentImageFunc("client-component-2", "/client/", "client.Dockerfile"),
			buildComponentImageFunc("client-component-4", "/client2/", "client.Dockerfile"),
			buildComponentImageFunc("client-component-6", "/client3/", "client.Dockerfile"),
			buildComponentImageFunc("calc-1", "/calc/", "calc.Dockerfile"),
			buildComponentImageFunc("calc-2", "/calc/", "calc.Dockerfile"),
			buildComponentImageFunc("calc-4", "/calc2/", "calc.Dockerfile"),
			buildComponentImageFunc("calc-6", "/calc3/", "calc.Dockerfile"),
		},
	}
	s.ElementsMatch(maps.Keys(expectedBuildComponentImages), maps.Keys(pipelineInfo.BuildComponentImages))
	for env, images := range pipelineInfo.BuildComponentImages {
		s.ElementsMatch(expectedBuildComponentImages[env], images)
	}

	expectedDeployEnvironmentComponentImages := pipeline.DeployEnvironmentComponentImages{
		envName: pipeline.DeployComponentImages{
			"client-component-1":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("client-component-1"), Build: true},
			"client-component-2":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("client-component-2"), Build: true},
			"client-component-4":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("client-component-4"), Build: true},
			"client-component-6":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("client-component-6"), Build: true},
			"client-component-8":  pipeline.DeployComponentImage{ImagePath: "client-8-image", Build: false},
			"client-component-10": pipeline.DeployComponentImage{ImagePath: "client-10-image", Build: false},
			"calc-1":              pipeline.DeployComponentImage{ImagePath: imagePathFunc("calc-1"), Build: true},
			"calc-2":              pipeline.DeployComponentImage{ImagePath: imagePathFunc("calc-2"), Build: true},
			"calc-4":              pipeline.DeployComponentImage{ImagePath: imagePathFunc("calc-4"), Build: true},
			"calc-6":              pipeline.DeployComponentImage{ImagePath: imagePathFunc("calc-6"), Build: true},
			"calc-8":              pipeline.DeployComponentImage{ImagePath: "calc-8-image", Build: false},
			"calc-10":             pipeline.DeployComponentImage{ImagePath: "calc-10-image", Build: false},
		},
	}
	s.Equal(expectedDeployEnvironmentComponentImages, pipelineInfo.DeployEnvironmentComponentImages)
}

func (s *applyConfigTestSuite) Test_BuildAndDeployComponentImages_BuildChangedComponents() {
	appName, envName, buildBranch := "anyapp", "dev", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-changed").WithDockerfileName("comp-changed.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-new").WithDockerfileName("comp-new.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-unchanged").WithDockerfileName("comp-unchanged.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-common1-changed").WithDockerfileName("common1.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-common2-unchanged").WithDockerfileName("common2.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-common3-changed").WithDockerfileName("common3.Dockerfile"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp-deployonly").WithImage("comp-deployonly:anytag"),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-changed").WithDockerfileName("job-changed.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-new").WithDockerfileName("job-new.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-unchanged").WithDockerfileName("job-unchanged.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-common1-unchanged").WithDockerfileName("common1.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-common2-changed").WithDockerfileName("common2.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-common3-changed").WithDockerfileName("common3.Dockerfile"),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job-deployonly").WithImage("job-deployonly:anytag"),
		).
		BuildRA()
	currentRd := utils.NewDeploymentBuilder().
		WithDeploymentName("currentrd").
		WithAppName(appName).
		WithEnvironment(envName).
		WithAnnotations(map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(ra), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(nil)}).
		WithCondition(radixv1.DeploymentActive).
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp-changed").WithImage("dev-comp-changed-current:anytag"),
			utils.NewDeployComponentBuilder().WithName("comp-unchanged").WithImage("dev-comp-unchanged-current:anytag"),
			utils.NewDeployComponentBuilder().WithName("comp-common1-changed").WithImage("dev-comp-common1-changed:anytag"),
			utils.NewDeployComponentBuilder().WithName("comp-common2-unchanged").WithImage("dev-comp-common2-unchanged:anytag"),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName("job-changed").WithImage("dev-job-changed-current:anytag"),
			utils.NewDeployJobComponentBuilder().WithName("job-unchanged").WithImage("dev-job-unchanged-current:anytag"),
			utils.NewDeployJobComponentBuilder().WithName("job-common1-unchanged").WithImage("dev-job-common1-unchanged:anytag"),
			utils.NewDeployJobComponentBuilder().WithName("job-common2-changed").WithImage("dev-job-common2-changed:anytag"),
		).
		BuildRD()

	buildCtx := &model.BuildContext{
		EnvironmentsToBuild: []model.EnvironmentToBuild{
			{Environment: envName, Components: []string{"comp-changed", "comp-common1-changed", "comp-common3-changed", "job-changed", "job-common2-changed", "job-common3-changed"}},
		},
	}

	cfg := config.Config{
		Common: config.CommonConfig{
			ClusterName: "clustername",
			ClusterType: "clustertype",
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry: "registry",
		},
	}

	pipelineInfo := model.PipelineInfo{
		RadixApplication: ra,
		PipelineArguments: model.PipelineArguments{
			PipelineType: "build-deploy",
			Branch:       buildBranch,
			ImageTag:     "imgtag",
			GitWorkspace: "/some-workspace",
		},
		BuildContext:       buildCtx,
		TargetEnvironments: []model.TargetEnvironment{{Environment: envName, ActiveRadixDeployment: currentRd}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)

	// Run apply config step
	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

	imageNameFunc := func(comp string) string {
		return fmt.Sprintf("%s-%s", envName, comp)
	}
	imagePathFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterTypeFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterType, pipelineInfo.PipelineArguments.ImageTag)
	}
	imagePathClusterNameFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterName, pipelineInfo.PipelineArguments.ImageTag)
	}
	buildComponentImageFunc := func(component, dockerfile string) pipeline.BuildComponentImage {
		return pipeline.BuildComponentImage{
			ComponentName:        component,
			EnvName:              envName,
			Context:              "/",
			Dockerfile:           dockerfile,
			ImageName:            imageNameFunc(component),
			ImagePath:            imagePathFunc(component),
			ClusterTypeImagePath: imagePathClusterTypeFunc(component),
			ClusterNameImagePath: imagePathClusterNameFunc(component),
		}
	}
	expectedBuildComponentImages := pipeline.EnvironmentBuildComponentImages{
		envName: []pipeline.BuildComponentImage{
			buildComponentImageFunc("comp-changed", "comp-changed.Dockerfile"),
			buildComponentImageFunc("comp-new", "comp-new.Dockerfile"),
			buildComponentImageFunc("comp-common1-changed", "common1.Dockerfile"),
			buildComponentImageFunc("comp-common3-changed", "common3.Dockerfile"),
			buildComponentImageFunc("job-changed", "job-changed.Dockerfile"),
			buildComponentImageFunc("job-new", "job-new.Dockerfile"),
			buildComponentImageFunc("job-common2-changed", "common2.Dockerfile"),
			buildComponentImageFunc("job-common3-changed", "common3.Dockerfile"),
		},
	}
	s.ElementsMatch(maps.Keys(expectedBuildComponentImages), maps.Keys(pipelineInfo.BuildComponentImages))
	for env, images := range pipelineInfo.BuildComponentImages {
		s.ElementsMatch(expectedBuildComponentImages[env], images)
	}

	expectedDeployEnvironmentComponentImages := pipeline.DeployEnvironmentComponentImages{
		envName: pipeline.DeployComponentImages{
			"comp-changed":           pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp-changed"), Build: true},
			"comp-new":               pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp-new"), Build: true},
			"comp-unchanged":         pipeline.DeployComponentImage{ImagePath: "dev-comp-unchanged-current:anytag", Build: false},
			"comp-common1-changed":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp-common1-changed"), Build: true},
			"comp-common2-unchanged": pipeline.DeployComponentImage{ImagePath: "dev-comp-common2-unchanged:anytag", Build: false},
			"comp-common3-changed":   pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp-common3-changed"), Build: true},
			"comp-deployonly":        pipeline.DeployComponentImage{ImagePath: "comp-deployonly:anytag", Build: false},
			"job-changed":            pipeline.DeployComponentImage{ImagePath: imagePathFunc("job-changed"), Build: true},
			"job-new":                pipeline.DeployComponentImage{ImagePath: imagePathFunc("job-new"), Build: true},
			"job-unchanged":          pipeline.DeployComponentImage{ImagePath: "dev-job-unchanged-current:anytag", Build: false},
			"job-common1-unchanged":  pipeline.DeployComponentImage{ImagePath: "dev-job-common1-unchanged:anytag", Build: false},
			"job-common2-changed":    pipeline.DeployComponentImage{ImagePath: imagePathFunc("job-common2-changed"), Build: true},
			"job-common3-changed":    pipeline.DeployComponentImage{ImagePath: imagePathFunc("job-common3-changed"), Build: true},
			"job-deployonly":         pipeline.DeployComponentImage{ImagePath: "job-deployonly:anytag", Build: false},
		},
	}
	s.Equal(expectedDeployEnvironmentComponentImages, pipelineInfo.DeployEnvironmentComponentImages)
}

func (s *applyConfigTestSuite) Test_BuildAndDeployComponentImages_DetectComponentsToBuild() {
	appName, envName, buildBranch, buildSecretName := "anyapp", "dev", "anybranch", "SECRET1"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	raBuilder := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp"),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job"),
		)
	defaultRa := raBuilder.WithBuildSecrets(buildSecretName).BuildRA()
	raWithoutSecret := raBuilder.WithBuildSecrets().BuildRA()
	oldRa := defaultRa.DeepCopy()
	oldRa.Spec.Components[0].Variables = radixv1.EnvVarsMap{"anyvar": "anyvalue"}
	currentBuildSecret := &corev1.Secret{Name: defaults.BuildSecretsName, Data: map[string][]byte{buildSecretName: []byte("anydata")}}
	oldBuildSecret := currentBuildSecret.DeepCopy()
	oldBuildSecret.Data[buildSecretName] = []byte("newdata")
	radixDeploymentFactory := func(annotations map[string]string, condition radixv1.RadixDeployCondition, componentBuilders []utils.DeployComponentBuilder, jobBuilders []utils.DeployJobComponentBuilder) *radixv1.RadixDeployment {
		builder := utils.NewDeploymentBuilder().
			WithDeploymentName("currentrd").
			WithAppName(appName).
			WithEnvironment(envName).
			WithAnnotations(annotations).
			WithCondition(condition).
			WithActiveFrom(time.Now().Add(-1 * time.Hour)).
			WithComponents(componentBuilders...).
			WithJobComponents(jobBuilders...)

		if condition == radixv1.DeploymentInactive {
			builder = builder.WithActiveTo(time.Now().Add(1 * time.Hour))
		}

		return builder.BuildRD()
	}
	pipelineArgs := model.PipelineArguments{
		PipelineType: string(radixv1.BuildDeploy),
		Branch:       buildBranch,
		ImageTag:     "imgtag",
		GitWorkspace: "/some-workspace",
	}
	cfg := config.Config{
		Common: config.CommonConfig{
			ClusterName: "clustername",
			ClusterType: "clustertype",
		},
		PipelineRunner: config.PipelineRunnerConfig{
			ContainerRegistry: "registry",
		},
	}
	type testSpec struct {
		name                          string
		existingRd                    *radixv1.RadixDeployment
		customRa                      *radixv1.RadixApplication
		prepareBuildCtx               *model.BuildContext
		expectedBuildComponentNames   []string
		expectedDeployComponentImages pipeline.DeployComponentImages
	}
	imageNameFunc := func(comp string) string {
		return fmt.Sprintf("%s-%s", envName, comp)
	}
	imagePathFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), pipelineArgs.ImageTag)
	}
	imagePathClusterTypeFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterType, pipelineArgs.ImageTag)
	}
	imagePathClusterNameFunc := func(comp string) string {
		return fmt.Sprintf("%s/%s-%s:%s-%s", cfg.PipelineRunner.ContainerRegistry, appName, imageNameFunc(comp), cfg.Common.ClusterName, pipelineArgs.ImageTag)
	}
	buildComponentImageFunc := func(component string) pipeline.BuildComponentImage {
		return pipeline.BuildComponentImage{
			ComponentName:        component,
			EnvName:              envName,
			Context:              "/",
			Dockerfile:           "Dockerfile",
			ImageName:            imageNameFunc(component),
			ImagePath:            imagePathFunc(component),
			ClusterTypeImagePath: imagePathClusterTypeFunc(component),
			ClusterNameImagePath: imagePathClusterNameFunc(component),
		}
	}
	tests := []testSpec{
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, component changed, job changed - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-changed-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{"comp", "job"},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, component changed - build component",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{"comp"},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: "job-current:anytag", Build: false},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, job changed - build job",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{"job"},
					},
				},
			},
			expectedBuildComponentNames: []string{"job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: "comp-current:anytag", Build: false},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, component unchanged, job unchanged - no build job",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: "comp-current:anytag", Build: false},
				"job":  pipeline.DeployComponentImage{ImagePath: "job-current:anytag", Build: false},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, component unchanged, job unchanged, existing RD missing - build all",
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, missing prepare context for environment - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: "otherenv",
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash unchanged, component unchanged, job unchanged - no build job",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: "comp-current:anytag", Build: false},
				"job":  pipeline.DeployComponentImage{ImagePath: "job-current:anytag", Build: false},
			},
		},
		{
			name: "radixconfig hash changed, buildsecret hash unchanged, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(oldRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash missing, buildsecret hash unchanged, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash changed, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(oldBuildSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret magic hash, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(nil)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret magic hash, no build secret, component unchanged, job unchanged - no build job",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(raWithoutSecret), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(nil)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			customRa: raWithoutSecret,
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: "comp-current:anytag", Build: false},
				"job":  pipeline.DeployComponentImage{ImagePath: "job-current:anytag", Build: false},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret missing, no build secret, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(raWithoutSecret)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			customRa: raWithoutSecret,
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "radixconfig hash unchanged, buildsecret hash missing, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa)},
				radixv1.DeploymentActive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "missing current RD, component unchanged, job unchanged - build all",
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
		{
			name: "no current RD, component unchanged, job unchanged - build all",
			existingRd: radixDeploymentFactory(
				map[string]string{kube.RadixConfigHash: internaltest.GetRadixApplicationHash(defaultRa), kube.RadixBuildSecretHash: internaltest.GetBuildSecretHash(currentBuildSecret)},
				radixv1.DeploymentInactive,
				[]utils.DeployComponentBuilder{utils.NewDeployComponentBuilder().WithName("comp").WithImage("comp-current:anytag")},
				[]utils.DeployJobComponentBuilder{utils.NewDeployJobComponentBuilder().WithName("job").WithImage("job-current:anytag")},
			),
			prepareBuildCtx: &model.BuildContext{
				EnvironmentsToBuild: []model.EnvironmentToBuild{
					{
						Environment: envName,
						Components:  []string{},
					},
				},
			},
			expectedBuildComponentNames: []string{"comp", "job"},
			expectedDeployComponentImages: pipeline.DeployComponentImages{
				"comp": pipeline.DeployComponentImage{ImagePath: imagePathFunc("comp"), Build: true},
				"job":  pipeline.DeployComponentImage{ImagePath: imagePathFunc("job"), Build: true},
			},
		},
	}

	for _, test := range tests {

		s.Run(test.name, func() {
			s.T().Logf("Test case: %s", test.name)
			ra := defaultRa
			if test.customRa != nil {
				ra = test.customRa
			}
			_, _ = s.kubeClient.CoreV1().Secrets(utils.GetAppNamespace(appName)).Create(context.Background(), currentBuildSecret, metav1.CreateOptions{})
			_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})

			var existingRd *radixv1.RadixDeployment
			if test.existingRd != nil && test.existingRd.Status.Condition == radixv1.DeploymentActive {
				existingRd = test.existingRd
			}
			pipelineInfo := model.PipelineInfo{
				PipelineArguments:  pipelineArgs,
				RadixApplication:   ra,
				BuildContext:       test.prepareBuildCtx,
				TargetEnvironments: []model.TargetEnvironment{{Environment: envName, ActiveRadixDeployment: existingRd}},
			}
			applyStep := applyconfig.NewApplyConfigStep()
			applyStep.Init(context.Background(), cfg, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)

			// Run applyconfig step
			s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

			expectedBuildComponentImages := pipeline.EnvironmentBuildComponentImages{}
			if len(test.expectedBuildComponentNames) > 0 {
				expectedBuildComponentImages[envName] = slice.Map(test.expectedBuildComponentNames, buildComponentImageFunc)
			}
			s.ElementsMatch(maps.Keys(expectedBuildComponentImages), maps.Keys(pipelineInfo.BuildComponentImages))
			for env, images := range pipelineInfo.BuildComponentImages {
				s.ElementsMatch(expectedBuildComponentImages[env], images, "not matching expectedBuildComponentImages")
			}

			s.Equal(pipeline.DeployEnvironmentComponentImages{envName: test.expectedDeployComponentImages}, pipelineInfo.DeployEnvironmentComponentImages, "not matching expectedDeployComponentImages")
		})
	}
}

func (s *applyConfigTestSuite) Test_Deploy_ComponentImageTagName() {
	appName := "anyapp"
	scenarios := map[string]struct {
		componentTagName           string
		hasEnvironmentConfig       bool
		environmentTagName         string
		pipelineTypeExpectedErrors map[radixv1.RadixPipelineType]error
	}{
		"deploy: imageTagName not set on component, missing environmentConfig": {
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       applyconfig.ErrMissingRequiredImageTagName,
				radixv1.BuildDeploy: applyconfig.ErrMissingRequiredImageTagName,
				radixv1.Deploy:      applyconfig.ErrMissingRequiredImageTagName,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
		"deploy: imageTagName set on component, missing environmentConfig": {
			componentTagName: "some-component-tag",
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       nil,
				radixv1.BuildDeploy: nil,
				radixv1.Deploy:      nil,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
		"deploy: imageTagName not set on component, not set in environmentConfig": {
			hasEnvironmentConfig: true,
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       applyconfig.ErrMissingRequiredImageTagName,
				radixv1.BuildDeploy: applyconfig.ErrMissingRequiredImageTagName,
				radixv1.Deploy:      applyconfig.ErrMissingRequiredImageTagName,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
		"deploy: imageTagName not set on component, set in environmentConfig": {
			hasEnvironmentConfig: true,
			environmentTagName:   "some-env-tag",
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       nil,
				radixv1.BuildDeploy: nil,
				radixv1.Deploy:      nil,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
		"deploy: imageTagName set on component, not set in environmentConfig": {
			componentTagName:     "some-component-tag",
			hasEnvironmentConfig: true,
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       nil,
				radixv1.BuildDeploy: nil,
				radixv1.Deploy:      nil,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
		"deploy: imageTagName set on component, set in environmentConfig": {
			componentTagName:     "some-component-tag",
			hasEnvironmentConfig: true,
			environmentTagName:   "some-env-tag",
			pipelineTypeExpectedErrors: map[radixv1.RadixPipelineType]error{
				radixv1.Build:       nil,
				radixv1.BuildDeploy: nil,
				radixv1.Deploy:      nil,
				radixv1.Promote:     nil,
				radixv1.ApplyConfig: nil,
			},
		},
	}
	for scenarioName, scenario := range scenarios {
		s.Run(scenarioName, func() {
			rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
			_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})

			componentBuilder := utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("deploycomp").WithImage("any:{imageTagName}").WithImageTagName(scenario.componentTagName)
			if scenario.hasEnvironmentConfig || scenario.environmentTagName != "" {
				componentBuilder = componentBuilder.WithEnvironmentConfig(utils.AnEnvironmentConfig().WithEnvironment("dev").WithImageTagName(scenario.environmentTagName))
			}
			ra := utils.NewRadixApplicationBuilder().
				WithAppName(appName).
				WithEnvironment("dev", "anybranch").
				WithComponents(componentBuilder).BuildRA()

			for pipelineType, expectedError := range scenario.pipelineTypeExpectedErrors {
				pipelineInfo := model.PipelineInfo{
					PipelineArguments: model.PipelineArguments{
						PipelineType:  string(pipelineType),
						ToEnvironment: "dev",
						GitWorkspace:  "/some-workspace",
					},
					RadixApplication:   ra,
					TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
				}

				applyStep := applyconfig.NewApplyConfigStep()
				applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
				err := applyStep.Run(context.Background(), &pipelineInfo)
				if expectedError == nil {
					s.NoError(err, "pipeline type %s", pipelineType)
				} else {
					s.ErrorIs(err, applyconfig.ErrMissingRequiredImageTagName, "pipeline type %s", pipelineType)
				}
			}

		})
	}
}

func (s *applyConfigTestSuite) Test_Deploy_ComponentWithImageTagNameInRAShouldSucceed() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("deploycomp").WithImage("any:{imageTagName}").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment("dev").WithImageTagName("anytag")),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.NoError(applyStep.Run(context.Background(), &pipeline))
}

func (s *applyConfigTestSuite) Test_Deploy_ComponentWithImageTagNameInPipelineArgShouldSucceed() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("deploycomp").WithImage("any:{imageTagName}"),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
			ImageTagNames: map[string]string{"deploycomp": "tag"},
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.NoError(applyStep.Run(context.Background(), &pipeline))
}

func (s *applyConfigTestSuite) Test_Deploy_JobWithMissingImageTagNameShouldFail() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("deployjob").WithImage("any:{imageTagName}"),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	err := applyStep.Run(context.Background(), &pipeline)
	s.ErrorIs(err, applyconfig.ErrMissingRequiredImageTagName)
	s.ErrorContains(err, "deployjob")
	s.ErrorContains(err, "dev")
}

func (s *applyConfigTestSuite) Test_Deploy_JobWithImageTagNameInRAShouldSucceed() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("deployjob").WithImage("any:{imageTagName}").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment("dev").WithImageTagName("anytag")),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.NoError(applyStep.Run(context.Background(), &pipeline))
}

func (s *applyConfigTestSuite) Test_DeployComponentWitImageTagNameInPipelineArgShouldSucceed() {
	appName := "anyapp"
	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment("dev", "anybranch").
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("deployjob").WithImage("any:{imageTagName}"),
		).
		BuildRA()

	pipeline := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  string(radixv1.Deploy),
			ToEnvironment: "dev",
			ImageTagNames: map[string]string{"deployjob": "anytag"},
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.NoError(applyStep.Run(context.Background(), &pipeline))
}

func (s *applyConfigTestSuite) Test_Deploy_ComponentsToDeployValidation() {
	raBuilder := utils.ARadixApplication().
		WithEnvironment("dev", "main").
		WithComponents(
			utils.AnApplicationComponent().WithName("comp1").WithImage("some-image"),
			utils.AnApplicationComponent().WithName("comp2").WithImage("some-image"),
		).
		WithJobComponents(
			utils.AnApplicationJobComponent().WithName("job1").WithImage("some-image").WithSchedulerPort(new(int32(8080))),
			utils.AnApplicationJobComponent().WithName("job2").WithImage("some-image").WithSchedulerPort(new(int32(8080))),
		)
	const appName = "anyapp"
	rdBuilder := utils.NewDeploymentBuilder().WithAppName(appName).WithEnvironment("dev").
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithImage("some-image"),
			utils.NewDeployComponentBuilder().WithName("comp2").WithImage("some-image")).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName("job1").WithImage("some-image").WithSchedulerPort(new(int32(8080))),
			utils.NewDeployJobComponentBuilder().WithName("job2").WithImage("some-image").WithSchedulerPort(new(int32(8080))))
	activeRadixDeployment := rdBuilder.BuildRD()
	ra := raBuilder.BuildRA()
	rr := raBuilder.GetRegistrationBuilder().BuildRR()

	scenarios := []struct {
		name               string
		pipelineType       radixv1.RadixPipelineType
		componentsToDeploy []string
		expectedError      string
	}{
		{name: "Deploy No componentToDeploy", pipelineType: radixv1.Deploy, componentsToDeploy: nil, expectedError: ""},
		{name: "BuildDeploy No componentToDeploy", pipelineType: radixv1.BuildDeploy, componentsToDeploy: nil, expectedError: ""},
		{name: "Promote No componentToDeploy", pipelineType: radixv1.Promote, componentsToDeploy: nil, expectedError: ""},
		{name: "Deploy ComponentToDeploy exist in RA", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"comp1", "job1"}, expectedError: ""},
		{name: "BuildDeploy ComponentToDeploy exist in RA", pipelineType: radixv1.BuildDeploy, componentsToDeploy: []string{"comp1", "job1"}, expectedError: ""},
		{name: "Promote ComponentToDeploy exist in RA", pipelineType: radixv1.Promote, componentsToDeploy: []string{"comp1", "job1"}, expectedError: ""},
		{name: "Deploy ComponentToDeploy with spaces exist in RA", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"comp1  ", "  job1  "}, expectedError: ""},
		{name: "Deploy All ComponentToDeploy exist in RA", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"comp1", "comp2", "job1", "job2"}, expectedError: ""},
		{name: "Deploy Some ComponentToDeploy do not exist in RA", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"comp1", "not-existing-comp", "job1"}, expectedError: "requested component not-existing-comp does not exist"},
		{name: "Deploy None of ComponentToDeploy exist in RA", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"not-existing-comp", "not-existing-job"}, expectedError: "requested component not-existing-comp does not exist\nrequested component not-existing-job does not exist"},
		{name: "Deploy Empty line as ComponentToDeploy no error", pipelineType: radixv1.Deploy, componentsToDeploy: []string{"", "  "}, expectedError: ""},
	}

	for _, ts := range scenarios {
		s.T().Run(ts.name, func(t *testing.T) {
			s.SetupTest()
			_, err := s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
			s.Require().NoError(err)
			_, err = s.radixClient.RadixV1().RadixDeployments("anyapp-dev").Create(context.Background(), activeRadixDeployment, metav1.CreateOptions{})
			s.Require().NoError(err)

			for _, env := range []string{"anyapp-app", "anyapp-dev"} {
				_, err = s.kubeClient.CoreV1().Namespaces().Create(context.Background(), &corev1.Namespace{Name: env}, metav1.CreateOptions{})
				s.Require().NoError(err, "create env %s", env)
			}

			pipeline := model.PipelineInfo{
				PipelineArguments: model.PipelineArguments{
					PipelineType:       string(ts.pipelineType),
					ComponentsToDeploy: ts.componentsToDeploy,
					GitWorkspace:       "/some-workspace",
				},
				RadixApplication:   ra,
				TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
			}
			switch ts.pipelineType {
			case radixv1.Deploy:
				pipeline.PipelineArguments.ToEnvironment = "dev"
			case radixv1.BuildDeploy:
				pipeline.PipelineArguments.GitRef = "main"
				pipeline.PipelineArguments.GitRefType = "tag"
			case radixv1.Promote:
				pipeline.PipelineArguments.PromoteFromEnvironment = "dev"
				pipeline.PipelineArguments.ToEnvironment = "dev"
				pipeline.PipelineArguments.PromoteDeploymentName = "depl"
			}

			applyStep := applyconfig.NewApplyConfigStep()
			applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
			err = applyStep.Run(context.Background(), &pipeline)
			if len(ts.expectedError) > 0 {
				s.Assert().EqualError(err, ts.expectedError, "missing error '%s'", ts.expectedError)
			} else {
				s.Assert().NoError(err)
			}
		})
	}
}

func (s *applyConfigTestSuite) Test_DeployComponentImages_ImageTagNames() {
	appName, envName, rjName, buildBranch := "anyapp", "dev", "anyrj", "anybranch"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	rj := utils.ARadixBuildDeployJob().WithJobName(rjName).WithAppName(appName).BuildRJ()
	_, _ = s.radixClient.RadixV1().RadixJobs(utils.GetAppNamespace(appName)).Create(context.Background(), rj, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironment(envName, buildBranch).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp1").WithImage("comp1img:{imageTagName}").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithImageTagName("comp1envtag")),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp2").WithImage("comp2img:{imageTagName}").
				WithEnvironmentConfig(utils.NewComponentEnvironmentBuilder().WithEnvironment(envName).WithImageTagName("comp2envtag")),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job1").WithImage("job1img:{imageTagName}").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithImageTagName("job1envtag")),
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job2").WithImage("job2img:{imageTagName}").
				WithEnvironmentConfig(utils.NewJobComponentEnvironmentBuilder().WithEnvironment(envName).WithImageTagName("job2envtag")),
		).
		BuildRA()

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			PipelineType:  "deploy",
			ToEnvironment: envName,
			JobName:       rjName,
			ImageTagNames: map[string]string{"comp1": "comp1customtag", "job1": "job1customtag"},
			GitWorkspace:  "/some-workspace",
		},
		RadixApplication:   ra,
		TargetEnvironments: []model.TargetEnvironment{{Environment: "dev"}},
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)

	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

	expectedDeployComponentImages := pipeline.DeployEnvironmentComponentImages{
		envName: pipeline.DeployComponentImages{
			"comp1": pipeline.DeployComponentImage{ImagePath: "comp1img:{imageTagName}", ImageTagName: "comp1customtag"},
			"comp2": pipeline.DeployComponentImage{ImagePath: "comp2img:{imageTagName}"},
			"job1":  pipeline.DeployComponentImage{ImagePath: "job1img:{imageTagName}", ImageTagName: "job1customtag"},
			"job2":  pipeline.DeployComponentImage{ImagePath: "job2img:{imageTagName}"},
		},
	}

	s.Equal(expectedDeployComponentImages, pipelineInfo.DeployEnvironmentComponentImages)
}

func (s *applyConfigTestSuite) Test_Promote_DeployImagesSetFromSourceDeployment() {
	appName, fromEnv, toEnv, deploymentName := "anyapp", "dev", "prod", "source-deployment"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironmentNoBranch(fromEnv).
		WithEnvironmentNoBranch(toEnv).
		WithComponents(
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp1").WithImage("any"),
			utils.NewApplicationComponentBuilder().WithPort("any", 8080).WithName("comp2").WithImage("any"),
		).
		WithJobComponents(
			utils.NewApplicationJobComponentBuilder().WithSchedulerPort(new(int32(9999))).WithName("job1").WithImage("any"),
		).
		BuildRA()

	sourceRd := utils.NewDeploymentBuilder().
		WithDeploymentName(deploymentName).
		WithAppName(appName).
		WithEnvironment(fromEnv).
		WithComponents(
			utils.NewDeployComponentBuilder().WithName("comp1").WithImage("comp1:tag-from-source"),
			utils.NewDeployComponentBuilder().WithName("comp2").WithImage("comp2:tag-from-source"),
		).
		WithJobComponents(
			utils.NewDeployJobComponentBuilder().WithName("job1").WithImage("job1:tag-from-source"),
		).
		BuildRD()

	fromNs := utils.GetEnvironmentNamespace(appName, fromEnv)
	_, _ = s.radixClient.RadixV1().RadixDeployments(fromNs).Create(context.Background(), sourceRd, metav1.CreateOptions{})

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			AppName:                appName,
			PipelineType:           string(radixv1.Promote),
			PromoteFromEnvironment: fromEnv,
			ToEnvironment:          toEnv,
			PromoteDeploymentName:  deploymentName,
		},
		RadixApplication: ra,
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))

	expectedDeployImages := pipeline.DeployEnvironmentComponentImages{
		toEnv: pipeline.DeployComponentImages{
			"comp1": pipeline.DeployComponentImage{ImagePath: "comp1:tag-from-source"},
			"comp2": pipeline.DeployComponentImage{ImagePath: "comp2:tag-from-source"},
			"job1":  pipeline.DeployComponentImage{ImagePath: "job1:tag-from-source"},
		},
	}
	s.Equal(expectedDeployImages, pipelineInfo.DeployEnvironmentComponentImages)
}

func (s *applyConfigTestSuite) Test_Promote_DeployImages_MissingFromEnvironmentOrDeploymentName_IsNoop() {
	appName := "anyapp"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironmentNoBranch("dev").
		WithEnvironmentNoBranch("prod").
		BuildRA()

	tests := []struct {
		name            string
		fromEnvironment string
		deploymentName  string
	}{
		{name: "missing fromEnvironment", fromEnvironment: "", deploymentName: "some-deployment"},
		{name: "missing deploymentName", fromEnvironment: "dev", deploymentName: ""},
		{name: "missing both", fromEnvironment: "", deploymentName: ""},
	}

	for _, ts := range tests {
		s.Run(ts.name, func() {
			pipelineInfo := model.PipelineInfo{
				PipelineArguments: model.PipelineArguments{
					AppName:                appName,
					PipelineType:           string(radixv1.Promote),
					PromoteFromEnvironment: ts.fromEnvironment,
					ToEnvironment:          "prod",
					PromoteDeploymentName:  ts.deploymentName,
				},
				RadixApplication: ra,
			}

			applyStep := applyconfig.NewApplyConfigStep()
			applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
			s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))
			s.Empty(pipelineInfo.DeployEnvironmentComponentImages)
		})
	}
}

func (s *applyConfigTestSuite) Test_Promote_DeployImages_SourceDeploymentNotFound_IsNoop() {
	appName, fromEnv, toEnv := "anyapp", "dev", "prod"

	rr := utils.NewRegistrationBuilder().WithName(appName).BuildRR()
	_, _ = s.radixClient.RadixV1().RadixRegistrations().Create(context.Background(), rr, metav1.CreateOptions{})
	ra := utils.NewRadixApplicationBuilder().
		WithAppName(appName).
		WithEnvironmentNoBranch(fromEnv).
		WithEnvironmentNoBranch(toEnv).
		BuildRA()

	pipelineInfo := model.PipelineInfo{
		PipelineArguments: model.PipelineArguments{
			AppName:                appName,
			PipelineType:           string(radixv1.Promote),
			PromoteFromEnvironment: fromEnv,
			ToEnvironment:          toEnv,
			PromoteDeploymentName:  "nonexistent-deployment",
		},
		RadixApplication: ra,
	}

	applyStep := applyconfig.NewApplyConfigStep()
	applyStep.Init(context.Background(), config.Config{}, s.kubeClient, s.radixClient, s.dynamicClient, nil, rr)
	s.Require().NoError(applyStep.Run(context.Background(), &pipelineInfo))
	s.Empty(pipelineInfo.DeployEnvironmentComponentImages)
}
