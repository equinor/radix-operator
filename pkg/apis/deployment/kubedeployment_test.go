package deployment

import (
	"testing"
	"time"

	certfake "github.com/cert-manager/cert-manager/pkg/client/clientset/versioned/fake"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	radixfake "github.com/equinor/radix-operator/pkg/client/clientset/versioned/fake"
	kedafake "github.com/kedacore/keda/v2/pkg/generated/clientset/versioned/fake"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8serrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubefake "k8s.io/client-go/kubernetes/fake"
	"sigs.k8s.io/controller-runtime/pkg/client"
	secretproviderfake "sigs.k8s.io/secrets-store-csi-driver/pkg/client/clientset/versioned/fake"
)

type kubeDeploymentTestEnv struct {
	kubeClient    *kubefake.Clientset
	radixClient   *radixfake.Clientset
	kedaClient    *kedafake.Clientset
	dynamicClient client.Client
	certClient    *certfake.Clientset
	kubeUtil      *kube.Kube
	seq           int
}

func newKubeDeploymentTestEnv(t *testing.T) *kubeDeploymentTestEnv {
	t.Helper()
	kubeClient := kubefake.NewSimpleClientset()
	radixClient := radixfake.NewSimpleClientset() //nolint:staticcheck
	kedaClient := kedafake.NewSimpleClientset()
	secretProviderClient := secretproviderfake.NewSimpleClientset()
	dynamicClient := test.CreateClient()
	certClient := certfake.NewSimpleClientset()
	kubeUtil, err := kube.New(kubeClient, radixClient, kedaClient, secretProviderClient)
	require.NoError(t, err)

	tu := test.NewTestUtils(kubeClient, radixClient, kedaClient, secretProviderClient)
	require.NoError(t, tu.CreateClusterPrerequisites())

	return &kubeDeploymentTestEnv{
		kubeClient:    kubeClient,
		radixClient:   radixClient,
		kedaClient:    kedaClient,
		dynamicClient: dynamicClient,
		certClient:    certClient,
		kubeUtil:      kubeUtil,
	}
}

func (e *kubeDeploymentTestEnv) sync(t *testing.T, rr *v1.RadixRegistration, rd *v1.RadixDeployment) {
	t.Helper()
	ctx := t.Context()

	if _, err := e.kubeClient.CoreV1().Namespaces().Get(ctx, rd.Namespace, metav1.GetOptions{}); k8serrors.IsNotFound(err) {
		_, err = e.kubeClient.CoreV1().Namespaces().Create(ctx, &corev1.Namespace{ObjectMeta: metav1.ObjectMeta{Name: rd.Namespace}}, metav1.CreateOptions{})
		require.NoError(t, err)
	} else {
		require.NoError(t, err)
	}

	if _, err := e.radixClient.RadixV1().RadixRegistrations().Get(ctx, rr.Name, metav1.GetOptions{}); k8serrors.IsNotFound(err) {
		_, err = e.radixClient.RadixV1().RadixRegistrations().Create(ctx, rr.DeepCopy(), metav1.CreateOptions{})
		require.NoError(t, err)
	} else {
		require.NoError(t, err)
		_, err = e.radixClient.RadixV1().RadixRegistrations().Update(ctx, rr.DeepCopy(), metav1.UpdateOptions{})
		require.NoError(t, err)
	}

	e.seq++
	rdCopy := rd.DeepCopy()
	if rdCopy.CreationTimestamp.IsZero() {
		rdCopy.CreationTimestamp = metav1.NewTime(time.Now().UTC().Add(time.Duration(e.seq) * time.Second))
	}
	if _, err := e.radixClient.RadixV1().RadixDeployments(rdCopy.Namespace).Get(ctx, rdCopy.Name, metav1.GetOptions{}); k8serrors.IsNotFound(err) {
		_, err = e.radixClient.RadixV1().RadixDeployments(rdCopy.Namespace).Create(ctx, rdCopy, metav1.CreateOptions{})
		require.NoError(t, err)
	} else {
		require.NoError(t, err)
		_, err = e.radixClient.RadixV1().RadixDeployments(rdCopy.Namespace).Update(ctx, rdCopy, metav1.UpdateOptions{})
		require.NoError(t, err)
	}

	syncer := NewDeploymentSyncer(e.kubeClient, e.kubeUtil, e.radixClient, e.dynamicClient, e.certClient, rr.DeepCopy(), rdCopy, nil, testConfig)
	require.NoError(t, syncer.OnSync(ctx))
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
