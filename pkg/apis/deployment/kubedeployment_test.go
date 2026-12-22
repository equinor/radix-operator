package deployment

import (
	"testing"
	"time"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	"k8s.io/apimachinery/pkg/api/resource"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/types"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

type kubeDeploymentTestEnv struct {
	dynamicClient client.Client
	seq           int
}

func newKubeDeploymentTestEnv(t *testing.T) *kubeDeploymentTestEnv {
	t.Helper()
	return &kubeDeploymentTestEnv{
		dynamicClient: test.CreateClient(),
	}
}

func (e *kubeDeploymentTestEnv) sync(t *testing.T, rr *v1.RadixRegistration, rd *v1.RadixDeployment) {
	t.Helper()
	require.NoError(t, e.syncWithConfigErr(t, rr, rd, testConfig))
}

func (e *kubeDeploymentTestEnv) syncWithConfig(t *testing.T, rr *v1.RadixRegistration, rd *v1.RadixDeployment, cfg config.Config) {
	t.Helper()
	require.NoError(t, e.syncWithConfigErr(t, rr, rd, cfg))
}

func (e *kubeDeploymentTestEnv) syncWithConfigErr(t *testing.T, rr *v1.RadixRegistration, rd *v1.RadixDeployment, cfg config.Config) error {
	t.Helper()
	ctx := t.Context()

	ns := &corev1.Namespace{Name: rd.Namespace}
	require.NoError(t, client.IgnoreAlreadyExists(e.dynamicClient.Create(ctx, ns)))

	existingRR := &v1.RadixRegistration{}
	if err := e.dynamicClient.Get(ctx, client.ObjectKeyFromObject(rr), existingRR); k8serrors.IsNotFound(err) {
		require.NoError(t, e.dynamicClient.Create(ctx, rr.DeepCopy()))
	} else {
		require.NoError(t, err)
		updated := rr.DeepCopy()
		updated.ResourceVersion = existingRR.ResourceVersion
		require.NoError(t, e.dynamicClient.Update(ctx, updated))
	}

	e.seq++
	rdCopy := rd.DeepCopy()
	if rdCopy.CreationTimestamp.IsZero() {
		rdCopy.CreationTimestamp = metav1.NewTime(time.Now().UTC().Add(time.Duration(e.seq) * time.Second))
	}
	existingRD := &v1.RadixDeployment{}
	if err := e.dynamicClient.Get(ctx, client.ObjectKeyFromObject(rdCopy), existingRD); k8serrors.IsNotFound(err) {
		require.NoError(t, e.dynamicClient.Create(ctx, rdCopy))
	} else {
		require.NoError(t, err)
		rdCopy.ResourceVersion = existingRD.ResourceVersion
		require.NoError(t, e.dynamicClient.Update(ctx, rdCopy))
	}

	syncer := NewDeploymentSyncer(e.dynamicClient, rr.DeepCopy(), rdCopy, nil, cfg)
	return syncer.OnSync(ctx)
}

func (e *kubeDeploymentTestEnv) getDeployment(t *testing.T, namespace, name string) *appsv1.Deployment {
	t.Helper()
	var depl appsv1.Deployment
	require.NoError(t, e.dynamicClient.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: name}, &depl))
	return &depl
}

func (e *kubeDeploymentTestEnv) listDeployments(t *testing.T, namespace string) map[string]*appsv1.Deployment {
	t.Helper()
	var list appsv1.DeploymentList
	require.NoError(t, e.dynamicClient.List(t.Context(), &list, client.InNamespace(namespace)))
	result := make(map[string]*appsv1.Deployment, len(list.Items))
	for i := range list.Items {
		depl := list.Items[i]
		result[depl.Name] = &depl
	}
	return result
}

func TestDeploymentDefaultReadinessProbe(t *testing.T) {
	scenarios := map[string]struct {
		ports        []v1.ComponentPort
		expectedPort *int32
	}{
		"no ports yields nil readiness probe": {
			ports:        nil,
			expectedPort: nil,
		},
		"port 80 uses default config values": {
			ports:        []v1.ComponentPort{{Name: "http", Port: 80}},
			expectedPort: new(int32(80)),
		},
		"port 5000 uses default config values": {
			ports:        []v1.ComponentPort{{Name: "http", Port: 5000}},
			expectedPort: new(int32(5000)),
		},
		"port 8000 uses default config values": {
			ports:        []v1.ComponentPort{{Name: "http", Port: 8000}},
			expectedPort: new(int32(8000)),
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			rd.Spec.Components[0].Ports = sc.ports

			env.sync(t, rr, rd)

			depl := env.getDeployment(t, rd.Namespace, "comp1")
			container := depl.Spec.Template.Spec.Containers[0]
			assert.Nil(t, container.LivenessProbe)
			assert.Nil(t, container.StartupProbe)
			if sc.expectedPort == nil {
				assert.Nil(t, container.ReadinessProbe)
				return
			}
			require.NotNil(t, container.ReadinessProbe, "readiness probe should be set")
			assert.Equal(t, testConfig.Operator.ReadinessProbeInitialDelaySeconds, container.ReadinessProbe.InitialDelaySeconds)
			assert.Equal(t, testConfig.Operator.ReadinessProbePeriodSeconds, container.ReadinessProbe.PeriodSeconds)
			require.NotNil(t, container.ReadinessProbe.TCPSocket, "readiness probe should be tcp")
			assert.Equal(t, *sc.expectedPort, container.ReadinessProbe.TCPSocket.Port.IntVal)
		})
	}
}

func TestComponentWithCustomHealthChecks(t *testing.T) {
	env := newKubeDeploymentTestEnv(t)
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	rd1 := test.Load[*v1.RadixDeployment]("testdata/rd-healthchecks.yaml")

	env.sync(t, rr, rd1)

	depl := env.getDeployment(t, rd1.Namespace, "comp1")
	c := depl.Spec.Template.Spec.Containers[0]
	require.NotNil(t, c.ReadinessProbe, "readiness probe should be set")
	require.NotNil(t, c.LivenessProbe, "liveness probe should be set")
	require.NotNil(t, c.StartupProbe, "startup probe should be set")
	assert.Equal(t, int32(10), c.ReadinessProbe.InitialDelaySeconds)
	require.NotNil(t, c.ReadinessProbe.HTTPGet)
	assert.Equal(t, int32(5000), c.ReadinessProbe.HTTPGet.Port.IntVal)
	assert.Equal(t, int32(20), c.LivenessProbe.InitialDelaySeconds)
	require.NotNil(t, c.LivenessProbe.TCPSocket)
	assert.Equal(t, int32(5000), c.LivenessProbe.TCPSocket.Port.IntVal)
	assert.Equal(t, int32(30), c.StartupProbe.InitialDelaySeconds)
	require.NotNil(t, c.StartupProbe.Exec)
	assert.Equal(t, []string{"echo", "hello"}, c.StartupProbe.Exec.Command)

	rd2 := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
	rd2.Name = "deployment2"
	rd2.Spec.Components[0].Ports = []v1.ComponentPort{{Name: "http", Port: 8000}}
	rd2.Spec.Components[0].PublicPort = "http"

	env.sync(t, rr, rd2)

	depl = env.getDeployment(t, rd2.Namespace, "comp1")
	c = depl.Spec.Template.Spec.Containers[0]
	require.NotNil(t, c.ReadinessProbe, "default readiness probe should be set")
	assert.Nil(t, c.LivenessProbe, "liveness probe should not be set")
	assert.Nil(t, c.StartupProbe, "startup probe should not be set")
	assert.Equal(t, testConfig.Operator.ReadinessProbeInitialDelaySeconds, c.ReadinessProbe.InitialDelaySeconds)
	require.NotNil(t, c.ReadinessProbe.TCPSocket, "default readiness probe should be tcp")
	assert.Equal(t, int32(8000), c.ReadinessProbe.TCPSocket.Port.IntVal)
}

func TestDeploymentProbesTargetComponentContainerWhenSidecarIsFirst(t *testing.T) {
	sidecarProbe := &corev1.Probe{
		ProbeHandler: corev1.ProbeHandler{
			TCPSocket: &corev1.TCPSocketAction{Port: intstr.FromInt32(9999)},
		},
	}
	sidecar := corev1.Container{
		Name:           "sidecar",
		Image:          "sidecar:v1",
		ReadinessProbe: sidecarProbe,
		LivenessProbe:  sidecarProbe,
		StartupProbe:   sidecarProbe,
	}

	scenarios := map[string]struct {
		rdFile                 string
		ports                  []v1.ComponentPort
		customHealthChecks     bool
		expectedReadinessPort  int32
		expectedReadinessDelay int32
	}{
		"custom health checks": {
			rdFile:                 "testdata/rd-healthchecks.yaml",
			customHealthChecks:     true,
			expectedReadinessPort:  5000,
			expectedReadinessDelay: 10,
		},
		"default readiness probe": {
			rdFile:                 "testdata/rd-base.yaml",
			ports:                  []v1.ComponentPort{{Name: "http", Port: 8000}},
			customHealthChecks:     false,
			expectedReadinessPort:  8000,
			expectedReadinessDelay: testConfig.Operator.ReadinessProbeInitialDelaySeconds,
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment](sc.rdFile)
			if sc.ports != nil {
				rd.Spec.Components[0].Ports = sc.ports
			}

			cfg := testConfig
			cfg.Runtime.ComponentTemplate = config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{
							sidecar,
							{Name: config.WorkloadContainerName},
						},
					},
				},
			}

			env.syncWithConfig(t, rr, rd, cfg)

			depl := env.getDeployment(t, rd.Namespace, "comp1")
			containers := depl.Spec.Template.Spec.Containers
			require.Len(t, containers, 2)

			assert.Equal(t, sidecar, *getContainerByName("sidecar", containers), "sidecar probes must not be overwritten")

			c := getContainerByName("comp1", containers)
			require.NotNil(t, c)
			require.NotNil(t, c.ReadinessProbe)
			assert.Equal(t, sc.expectedReadinessDelay, c.ReadinessProbe.InitialDelaySeconds)
			if sc.customHealthChecks {
				require.NotNil(t, c.ReadinessProbe.HTTPGet)
				assert.Equal(t, sc.expectedReadinessPort, c.ReadinessProbe.HTTPGet.Port.IntVal)
				assert.NotNil(t, c.LivenessProbe)
				assert.NotNil(t, c.StartupProbe)
			} else {
				require.NotNil(t, c.ReadinessProbe.TCPSocket)
				assert.Equal(t, sc.expectedReadinessPort, c.ReadinessProbe.TCPSocket.Port.IntVal)
				assert.Nil(t, c.LivenessProbe)
				assert.Nil(t, c.StartupProbe)
			}
		})
	}
}

func Test_Sync_AppID(t *testing.T) {
	env := newKubeDeploymentTestEnv(t)
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")

	env.sync(t, rr, rd)

	depl := env.getDeployment(t, rd.Namespace, "comp1")
	assert.Equal(t, rr.Spec.AppID.String(), depl.Spec.Template.Labels["radix-app-id"], "radix-app-id label should be set")
}

func Test_UpdateResourcesInDeployment(t *testing.T) {
	origRequests := v1.ResourceList{"cpu": "10m", "memory": "100M"}
	origLimits := v1.ResourceList{"cpu": "100m", "memory": "1000M"}

	scenarios := map[string]struct {
		initialRequests v1.ResourceList
		initialLimits   v1.ResourceList
		updatedRequests v1.ResourceList
		updatedLimits   v1.ResourceList
	}{
		"set empty requests and limits": {
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
		"set empty requests and update limit": {
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
		"update requests and set empty limits": {
			initialRequests: origRequests,
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
		"update requests and limits": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
		"update requests memory without cpu": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"memory": "200M"},
			updatedLimits:   origLimits,
		},
		"update requests cpu without memory": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"cpu": "20m"},
			updatedLimits:   origLimits,
		},
		"keep requests and update limits": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: origRequests,
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
		"update requests and keep limits": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
			updatedLimits:   origLimits,
		},
		"remove requests and limits": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
		},
		"update requests and remove limit": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedRequests: v1.ResourceList{"cpu": "20m", "memory": "200M"},
		},
		"remove requests and update limit": {
			initialRequests: origRequests,
			initialLimits:   origLimits,
			updatedLimits:   v1.ResourceList{"cpu": "30m", "memory": "300M"},
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")

			rd1 := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			rd1.Spec.Components[0].Resources = v1.ResourceRequirements{
				Requests: sc.initialRequests,
				Limits:   sc.initialLimits,
			}
			env.sync(t, rr, rd1)

			rd2 := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			rd2.Name = "deployment2"
			rd2.Spec.Components[0].Resources = v1.ResourceRequirements{
				Requests: sc.updatedRequests,
				Limits:   sc.updatedLimits,
			}
			env.sync(t, rr, rd2)

			depl := env.getDeployment(t, rd2.Namespace, "comp1")
			res := depl.Spec.Template.Spec.Containers[0].Resources

			assert.Len(t, res.Requests, len(sc.updatedRequests))
			for k, v := range sc.updatedRequests {
				expected := parseQuantity(v)
				actual := res.Requests[corev1.ResourceName(k)]
				assert.Zero(t, expected.Cmp(actual), "request %s: expected %s, got %s", k, expected.String(), actual.String())
			}
			assert.Len(t, res.Limits, len(sc.updatedLimits))
			for k, v := range sc.updatedLimits {
				expected := parseQuantity(v)
				actual := res.Limits[corev1.ResourceName(k)]
				assert.Zero(t, expected.Cmp(actual), "limit %s: expected %s, got %s", k, expected.String(), actual.String())
			}
		})
	}
}

func Test_CommandAndArgs(t *testing.T) {
	scenarios := map[string]struct {
		command []string
		args    []string
	}{
		"command and args are not set": {
			command: nil,
			args:    nil,
		},
		"single command is set": {
			command: []string{"bash"},
			args:    nil,
		},
		"command with arguments is set": {
			command: []string{"sh", "-c", "echo hello"},
			args:    nil,
		},
		"command is set and args are set": {
			command: []string{"sh", "-c"},
			args:    []string{"echo hello"},
		},
		"only args are set": {
			command: nil,
			args:    []string{"--verbose", "--output=json"},
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			rd.Spec.Components = []v1.RadixDeployComponent{
				{Name: "comp1", Image: "any-image:latest", Command: sc.command, Args: sc.args},
				{Name: "comp2", Image: "any-image:latest"},
			}
			rd.Spec.Jobs = []v1.RadixDeployJobComponent{
				{Name: "job1", Image: "any-image:latest", Command: sc.command, Args: sc.args},
				{Name: "job2", Image: "any-image:latest"},
			}

			env.sync(t, rr, rd)

			deployments := env.listDeployments(t, rd.Namespace)

			if depl, ok := deployments["comp1"]; assert.True(t, ok, "deployment comp1 should exist") {
				assert.Equal(t, sc.command, depl.Spec.Template.Spec.Containers[0].Command)
				assert.Equal(t, sc.args, depl.Spec.Template.Spec.Containers[0].Args)
			}
			if depl, ok := deployments["comp2"]; assert.True(t, ok, "deployment comp2 should exist") {
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Command)
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Args)
			}
			if depl, ok := deployments["job1"]; assert.True(t, ok, "deployment job1 should exist") {
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Command)
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Args)
			}
			if depl, ok := deployments["job2"]; assert.True(t, ok, "deployment job2 should exist") {
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Command)
				assert.Empty(t, depl.Spec.Template.Spec.Containers[0].Args)
			}
		})
	}
}

func TestDeployment_RuntimeTemplateMerge(t *testing.T) {
	env := newKubeDeploymentTestEnv(t)
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	rd := test.Load[*v1.RadixDeployment]("testdata/rd-template-merge.yaml")

	templateNodeAffinity := &corev1.NodeAffinity{
		RequiredDuringSchedulingIgnoredDuringExecution: &corev1.NodeSelector{
			NodeSelectorTerms: []corev1.NodeSelectorTerm{{
				MatchExpressions: []corev1.NodeSelectorRequirement{{
					Key:      corev1.LabelArchStable,
					Operator: corev1.NodeSelectorOpIn,
					Values:   []string{"amd64"},
				}},
			}},
		},
	}
	templateTolerations := []corev1.Toleration{{
		Key:      "template-taint",
		Operator: corev1.TolerationOpExists,
		Effect:   corev1.TaintEffectNoSchedule,
	}}
	templatePodSecCtx := &corev1.PodSecurityContext{
		SeccompProfile: &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}

	cfg := testConfig
	cfg.Common.ExternalRegistryAuthSecret = "ext-pull-secret"
	cfg.Runtime.ComponentTemplate = config.RuntimeBaseOverlayPodConfig{
		Base: corev1.PodTemplateSpec{
			ObjectMeta: metav1.ObjectMeta{
				Labels:      map[string]string{"from-template": "true"},
				Annotations: map[string]string{"from-template": "true"},
			},
			Spec: corev1.PodSpec{
				AutomountServiceAccountToken: new(false),
				SecurityContext:              templatePodSecCtx,
				Tolerations:                  templateTolerations,
				Affinity:                     &corev1.Affinity{NodeAffinity: templateNodeAffinity},
				Containers: []corev1.Container{
					{
						Name:            config.WorkloadContainerName,
						ImagePullPolicy: corev1.PullAlways,
						Env:             []corev1.EnvVar{{Name: "TEMPLATE_ENV", Value: "from-template"}},
						SecurityContext: &corev1.SecurityContext{
							ReadOnlyRootFilesystem: new(true),
							SeccompProfile:         &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
						},
						Resources: corev1.ResourceRequirements{
							Limits: corev1.ResourceList{
								corev1.ResourceCPU:    resource.MustParse("500m"),
								corev1.ResourceMemory: resource.MustParse("128Mi"),
							},
						},
					},
					{
						Name:  "sidecar",
						Image: "sidecar:v1",
					},
				},
			},
		},
	}

	env.syncWithConfig(t, rr, rd, cfg)

	depl := env.getDeployment(t, rd.Namespace, "comp1")

	assert.Equal(t, map[string]string{
		kube.RadixAppLabel:           "any-app",
		kube.RadixComponentLabel:     "comp1",
		kube.RadixComponentTypeLabel: string(v1.RadixComponentTypeComponent),
		kube.RadixCommitLabel:        "abc123",
	}, depl.Labels)
	assert.Equal(t, map[string]string{
		kube.RadixBranchAnnotation:             "main",
		kube.RadixDeploymentObservedGeneration: "7",
	}, depl.Annotations)
	assert.Equal(t, &metav1.LabelSelector{
		MatchLabels: map[string]string{kube.RadixComponentLabel: "comp1"},
	}, depl.Spec.Selector)
	assert.Equal(t, new(int32(10)), depl.Spec.RevisionHistoryLimit)
	assert.Equal(t, appsv1.DeploymentStrategy{
		Type: appsv1.RollingUpdateDeploymentStrategyType,
		RollingUpdate: &appsv1.RollingUpdateDeployment{
			MaxUnavailable: &intstr.IntOrString{Type: intstr.String, StrVal: cfg.Operator.DefaultRollingUpdateMaxUnavailable},
			MaxSurge:       &intstr.IntOrString{Type: intstr.String, StrVal: cfg.Operator.DefaultRollingUpdateMaxSurge},
		},
	}, depl.Spec.Strategy)
	require.Len(t, depl.OwnerReferences, 1)
	assert.Equal(t, rd.UID, depl.OwnerReferences[0].UID)

	podTemplate := depl.Spec.Template
	assert.Equal(t, map[string]string{
		"from-template":               "true",
		kube.RadixAppLabel:            "any-app",
		kube.RadixAppIDLabel:          rr.Spec.AppID.String(),
		kube.RadixComponentLabel:      "comp1",
		kube.RadixCommitLabel:         "abc123",
		"azure.workload.identity/use": "true",
	}, podTemplate.Labels)
	assert.Equal(t, map[string]string{
		"from-template":                    "true",
		kube.RadixBranchAnnotation:         "main",
		kube.RadixDeploymentNameAnnotation: "deployment1",
	}, podTemplate.Annotations)

	podSpec := podTemplate.Spec
	assert.Equal(t, new(false), podSpec.AutomountServiceAccountToken)
	assert.Equal(t, templatePodSecCtx, podSpec.SecurityContext)
	assert.Equal(t, templateTolerations, podSpec.Tolerations)
	assert.Equal(t, utils.GetComponentServiceAccountName("comp1"), podSpec.ServiceAccountName)
	assert.Equal(t, []corev1.LocalObjectReference{
		{Name: "rd-pull-secret"},
		{Name: "ext-pull-secret"},
	}, podSpec.ImagePullSecrets)

	require.NotNil(t, podSpec.Affinity)
	assert.Equal(t, templateNodeAffinity, podSpec.Affinity.NodeAffinity)
	assert.Equal(t, getComponentPodAntiAffinity("any-app", "comp1"), podSpec.Affinity.PodAntiAffinity)

	require.Len(t, podSpec.Containers, 2)
	c := podSpec.Containers[0]
	assert.Equal(t, "comp1", c.Name)
	assert.Equal(t, "any-image:v2", c.Image)
	assert.Equal(t, corev1.PullAlways, c.ImagePullPolicy)
	assert.Equal(t, []string{"sh", "-c"}, c.Command)
	assert.Equal(t, []string{"echo hello"}, c.Args)
	assert.Equal(t, []corev1.ContainerPort{{Name: "http", ContainerPort: 8080, Protocol: corev1.ProtocolTCP}}, c.Ports)
	assert.Contains(t, c.Env, corev1.EnvVar{Name: "TEMPLATE_ENV", Value: "from-template"})
	assert.Equal(t, &corev1.SecurityContext{
		RunAsUser:              new(int64(1000)),
		ReadOnlyRootFilesystem: new(true),
		SeccompProfile:         &corev1.SeccompProfile{Type: corev1.SeccompProfileTypeRuntimeDefault},
	}, c.SecurityContext)

	// Verify template limits merged with component requests and sanitized when request > template limit
	assert.True(t, c.Resources.Requests[corev1.ResourceCPU].Equal(resource.MustParse("100m")))
	assert.True(t, c.Resources.Requests[corev1.ResourceMemory].Equal(resource.MustParse("1Gi")))
	assert.True(t, c.Resources.Limits[corev1.ResourceCPU].Equal(resource.MustParse("500m")))
	assert.True(t, c.Resources.Limits[corev1.ResourceMemory].Equal(resource.MustParse("1Gi")), "memory limit should be raised to match request")

	assert.Equal(t, corev1.Container{Name: "sidecar", Image: "sidecar:v1"}, podSpec.Containers[1])
}

func TestDeployment_CreateOrUpdateErrors(t *testing.T) {
	scenarios := map[string]struct {
		mutate        func(rd *v1.RadixDeployment)
		expectedError string
	}{
		"unknown runtime architecture returns error": {
			mutate: func(rd *v1.RadixDeployment) {
				rd.Spec.Components[0].Runtime = &v1.Runtime{Architecture: "unknown-arch"}
			},
			expectedError: "architecture unknown-arch not found",
		},
		"unknown runtime nodeType returns error": {
			mutate: func(rd *v1.RadixDeployment) {
				rd.Spec.Components[0].Runtime = &v1.Runtime{NodeType: new("unknown-node")}
			},
			expectedError: "node type unknown-node not found",
		},
		"invalid resource quantity returns error": {
			mutate: func(rd *v1.RadixDeployment) {
				rd.Spec.Components[0].Resources = v1.ResourceRequirements{
					Requests: v1.ResourceList{"memory": "not-a-quantity"},
				}
			},
			expectedError: "failed to get core resource requirements",
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			sc.mutate(rd)

			err := env.syncWithConfigErr(t, rr, rd, testConfig)
			require.Error(t, err)
			assert.ErrorContains(t, err, sc.expectedError)
			assert.Empty(t, env.listDeployments(t, rd.Namespace))
		})
	}
}

func TestDeployment_GarbageCollection(t *testing.T) {
	const existingUID = types.UID("existing-deployment-uid")

	scenarios := map[string]struct {
		existingDeployments []appsv1.Deployment
		mutateRD            func(rd *v1.RadixDeployment)
		assertResult        func(t *testing.T, deployments map[string]*appsv1.Deployment)
	}{
		"deletes deployment for component removed from spec": {
			existingDeployments: []appsv1.Deployment{{
				Name:      "removed-comp",
				Namespace: "any-app-test",
				Labels: map[string]string{
					kube.RadixComponentLabel:     "removed-comp",
					kube.RadixComponentTypeLabel: string(v1.RadixComponentTypeComponent),
				},
			}},
			assertResult: func(t *testing.T, deployments map[string]*appsv1.Deployment) {
				assert.NotContains(t, deployments, "removed-comp")
				assert.Contains(t, deployments, "comp1")
			},
		},
		"preserves deployment without component label": {
			existingDeployments: []appsv1.Deployment{{
				Name:      "unmanaged",
				Namespace: "any-app-test",
				Labels:    map[string]string{"app": "other"},
			}},
			assertResult: func(t *testing.T, deployments map[string]*appsv1.Deployment) {
				assert.Contains(t, deployments, "unmanaged")
				assert.Contains(t, deployments, "comp1")
			},
		},
		"replaces deployment when component type changes from component to job": {
			existingDeployments: []appsv1.Deployment{{
				Name:      "comp1",
				Namespace: "any-app-test",
				UID:       existingUID,
				Labels: map[string]string{
					kube.RadixComponentLabel:     "comp1",
					kube.RadixComponentTypeLabel: string(v1.RadixComponentTypeComponent),
				},
			}},
			mutateRD: func(rd *v1.RadixDeployment) {
				rd.Spec.Components = nil
				rd.Spec.Jobs = []v1.RadixDeployJobComponent{{Name: "comp1", Image: "any-image:latest"}}
			},
			assertResult: func(t *testing.T, deployments map[string]*appsv1.Deployment) {
				require.Contains(t, deployments, "comp1")
				assert.NotEqual(t, existingUID, deployments["comp1"].UID, "old component deployment should have been deleted before creating job deployment")
				assert.Equal(t, string(v1.RadixComponentTypeJob), deployments["comp1"].Labels[kube.RadixComponentTypeLabel])
			},
		},
		"preserves legacy deployment missing component-type label when still a component": {
			existingDeployments: []appsv1.Deployment{{
				Name:      "comp1",
				Namespace: "any-app-test",
				UID:       existingUID,
				Labels: map[string]string{
					kube.RadixComponentLabel: "comp1",
				},
			}},
			assertResult: func(t *testing.T, deployments map[string]*appsv1.Deployment) {
				require.Contains(t, deployments, "comp1")
				assert.Equal(t, existingUID, deployments["comp1"].UID, "legacy component deployment should be updated in place")
				assert.Equal(t, string(v1.RadixComponentTypeComponent), deployments["comp1"].Labels[kube.RadixComponentTypeLabel])
			},
		},
		"replaces legacy deployment missing component-type label when changed to job": {
			existingDeployments: []appsv1.Deployment{{
				Name:      "comp1",
				Namespace: "any-app-test",
				UID:       existingUID,
				Labels: map[string]string{
					kube.RadixComponentLabel: "comp1",
				},
			}},
			mutateRD: func(rd *v1.RadixDeployment) {
				rd.Spec.Components = nil
				rd.Spec.Jobs = []v1.RadixDeployJobComponent{{Name: "comp1", Image: "any-image:latest"}}
			},
			assertResult: func(t *testing.T, deployments map[string]*appsv1.Deployment) {
				require.Contains(t, deployments, "comp1")
				assert.NotEqual(t, existingUID, deployments["comp1"].UID, "legacy component deployment should have been deleted when changed to job")
				assert.Equal(t, string(v1.RadixComponentTypeJob), deployments["comp1"].Labels[kube.RadixComponentTypeLabel])
			},
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			if sc.mutateRD != nil {
				sc.mutateRD(rd)
			}

			require.NoError(t, env.dynamicClient.Create(t.Context(), &corev1.Namespace{Name: rd.Namespace}))
			for i := range sc.existingDeployments {
				require.NoError(t, env.dynamicClient.Create(t.Context(), sc.existingDeployments[i].DeepCopy()))
			}

			env.sync(t, rr, rd)

			sc.assertResult(t, env.listDeployments(t, rd.Namespace))
		})
	}
}

func TestDeployment_PreservesExistingAnnotationsOnUpdate(t *testing.T) {
	env := newKubeDeploymentTestEnv(t)
	rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
	rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")

	env.sync(t, rr, rd)

	// Simulate kube-controller-manager adding the deployment revision annotation
	depl := env.getDeployment(t, rd.Namespace, "comp1")
	depl.Annotations["deployment.kubernetes.io/revision"] = "1"
	require.NoError(t, env.dynamicClient.Update(t.Context(), depl))

	rd.Generation = 2
	env.sync(t, rr, rd)

	updated := env.getDeployment(t, rd.Namespace, "comp1")
	assert.Equal(t, "1", updated.Annotations["deployment.kubernetes.io/revision"], "kubernetes-managed deployment annotations must be preserved")
	assert.Equal(t, "2", updated.Annotations[kube.RadixDeploymentObservedGeneration])
}

func TestDeployment_ReadOnlyRootFilesystem(t *testing.T) {
	scenarios := map[string]struct {
		templateReadOnly  *bool
		componentReadOnly *bool
		expected          *bool
	}{
		"nil component setting preserves template default true": {
			templateReadOnly:  new(true),
			componentReadOnly: nil,
			expected:          new(true),
		},
		"nil component setting preserves template default nil": {
			templateReadOnly:  nil,
			componentReadOnly: nil,
			expected:          nil,
		},
		"explicit true sets readOnlyRootFilesystem true": {
			templateReadOnly:  nil,
			componentReadOnly: new(true),
			expected:          new(true),
		},
		"explicit false overrides template default true": {
			templateReadOnly:  new(true),
			componentReadOnly: new(false),
			expected:          new(false),
		},
	}

	for name, sc := range scenarios {
		t.Run(name, func(t *testing.T) {
			env := newKubeDeploymentTestEnv(t)
			rr := test.Load[*v1.RadixRegistration]("testdata/rr.yaml")
			rd := test.Load[*v1.RadixDeployment]("testdata/rd-base.yaml")
			rd.Spec.Components[0].ReadOnlyFileSystem = sc.componentReadOnly

			cfg := testConfig
			cfg.Runtime.ComponentTemplate = config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name: config.WorkloadContainerName,
							SecurityContext: &corev1.SecurityContext{
								ReadOnlyRootFilesystem: sc.templateReadOnly,
							},
						}},
					},
				},
			}

			env.syncWithConfig(t, rr, rd, cfg)

			depl := env.getDeployment(t, rd.Namespace, "comp1")
			require.Len(t, depl.Spec.Template.Spec.Containers, 1)
			require.NotNil(t, depl.Spec.Template.Spec.Containers[0].SecurityContext)
			assert.Equal(t, sc.expected, depl.Spec.Template.Spec.Containers[0].SecurityContext.ReadOnlyRootFilesystem)
		})
	}
}
