package deployment

import (
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func syncNetworkPolicies(t *testing.T, cfg config.Config) (client.Client, *radixv1.RadixRegistration, *radixv1.RadixDeployment) {
	t.Helper()
	rr := test.Load[*radixv1.RadixRegistration]("testdata/rr.yaml")
	rd := test.Load[*radixv1.RadixDeployment]("testdata/rd-base.yaml")
	c := test.CreateClient(rr, rd)

	require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(rd), rd))
	syncer := NewDeploymentSyncer(c, rr, rd, nil, cfg)
	require.NoError(t, syncer.OnSync(t.Context()))
	require.NoError(t, c.Get(t.Context(), client.ObjectKeyFromObject(rd), rd))
	return c, rr, rd
}

func getNetworkPolicy(t *testing.T, c client.Client, namespace, name string) *v1.NetworkPolicy {
	t.Helper()
	np := &v1.NetworkPolicy{}
	require.NoError(t, c.Get(t.Context(), client.ObjectKey{Namespace: namespace, Name: name}, np))
	return np
}

func Test_NetworkPolicies_DefaultIngress(t *testing.T) {
	cfg := testConfig
	cfg.Operator.Gateway.Name = "my-gateway"

	c, rr, rd := syncNetworkPolicies(t, cfg)
	np := getNetworkPolicy(t, c, rd.Namespace, "radix-deny-traffic-from-other-ns")

	t.Run("metadata", func(t *testing.T) {
		assert.Equal(t, "radix-deny-traffic-from-other-ns", np.Name)
		assert.Equal(t, rr.Name, np.Labels[kube.RadixAppLabel])
		assert.Equal(t, rd.Spec.Environment, np.Labels[kube.RadixEnvLabel])
		assert.True(t, metav1.IsControlledBy(np, rd))
	})

	t.Run("pod selector selects all pods", func(t *testing.T) {
		assert.Empty(t, np.Spec.PodSelector.MatchLabels)
		assert.Empty(t, np.Spec.PodSelector.MatchExpressions)
	})

	t.Run("has single ingress rule", func(t *testing.T) {
		require.Len(t, np.Spec.Ingress, 1)
	})

	t.Run("ingress allows same namespace pods", func(t *testing.T) {
		rule := np.Spec.Ingress[0]
		require.Len(t, rule.From, 3)

		peer := rule.From[0]
		require.NotNil(t, peer.PodSelector)
		assert.Empty(t, peer.PodSelector.MatchLabels)
		assert.Nil(t, peer.NamespaceSelector)
	})

	t.Run("ingress allows prometheus from radix-base-ns", func(t *testing.T) {
		require.Len(t, np.Spec.Ingress[0].From, 3)
		peer := np.Spec.Ingress[0].From[1]
		require.NotNil(t, peer.PodSelector)
		assert.Equal(t, "prometheus", peer.PodSelector.MatchLabels["app.kubernetes.io/name"])
		require.NotNil(t, peer.NamespaceSelector)
		assert.Equal(t, "radix-base-ns", peer.NamespaceSelector.MatchLabels["purpose"])
	})

	t.Run("ingress allows gateway pods from radix-base-ns", func(t *testing.T) {
		require.Len(t, np.Spec.Ingress[0].From, 3)
		peer := np.Spec.Ingress[0].From[2]
		require.NotNil(t, peer.PodSelector)
		assert.Equal(t, "my-gateway", peer.PodSelector.MatchLabels["gateway.networking.k8s.io/gateway-name"])
		require.NotNil(t, peer.NamespaceSelector)
		assert.Equal(t, "radix-base-ns", peer.NamespaceSelector.MatchLabels["purpose"])
	})

	t.Run("no policy types specified means default ingress", func(t *testing.T) {
		assert.Empty(t, np.Spec.PolicyTypes, "default ingress policy should not explicitly set PolicyTypes")
	})
}

func Test_NetworkPolicies_AllowOauthAuxEgress(t *testing.T) {
	c, rr, rd := syncNetworkPolicies(t, testConfig)
	np := getNetworkPolicy(t, c, rd.Namespace, "radix-allow-oauth-aux-egress")

	t.Run("metadata", func(t *testing.T) {
		assert.Equal(t, "radix-allow-oauth-aux-egress", np.Name)
		assert.Equal(t, rr.Name, np.Labels[kube.RadixAppLabel])
		assert.Equal(t, rd.Spec.Environment, np.Labels[kube.RadixEnvLabel])
		assert.True(t, metav1.IsControlledBy(np, rd))
	})

	t.Run("policy type is egress only", func(t *testing.T) {
		require.Len(t, np.Spec.PolicyTypes, 1)
		assert.Equal(t, v1.PolicyTypeEgress, np.Spec.PolicyTypes[0])
	})

	t.Run("pod selector targets oauth auxiliary component", func(t *testing.T) {
		expected := map[string]string{
			kube.RadixAuxiliaryComponentTypeLabel: radixv1.OAuthProxyAuxiliaryComponentType,
		}
		assert.Equal(t, expected, np.Spec.PodSelector.MatchLabels)
	})

	t.Run("egress has two rules", func(t *testing.T) {
		require.Len(t, np.Spec.Egress, 2)
	})

	t.Run("egress ports include DNS TCP, DNS UDP, HTTPS, Redis plain and Redis TLS", func(t *testing.T) {
		portRule := np.Spec.Egress[0]
		require.Len(t, portRule.Ports, 5)

		expectedPorts := []struct {
			port     int32
			protocol corev1.Protocol
		}{
			{53, corev1.ProtocolTCP},
			{53, corev1.ProtocolUDP},
			{443, corev1.ProtocolTCP},
			{6379, corev1.ProtocolTCP},
			{6380, corev1.ProtocolTCP},
		}

		for i, expected := range expectedPorts {
			assert.Equal(t, intstr.IntOrString{IntVal: expected.port}, *portRule.Ports[i].Port, "port %d", i)
			assert.Equal(t, expected.protocol, *portRule.Ports[i].Protocol, "protocol for port %d", expected.port)
		}
	})

	t.Run("egress allows traffic to same app namespace", func(t *testing.T) {
		nsRule := np.Spec.Egress[1]
		require.Len(t, nsRule.To, 1)
		require.NotNil(t, nsRule.To[0].NamespaceSelector)
		assert.Equal(t, rr.Name, nsRule.To[0].NamespaceSelector.MatchLabels[kube.RadixAppLabel])
		assert.Equal(t, rd.Spec.Environment, nsRule.To[0].NamespaceSelector.MatchLabels[kube.RadixEnvLabel])
	})
}

func Test_NetworkPolicies_AllowJobSchedulerEgress(t *testing.T) {
	cfg := testConfig
	cfg.Operator.KubernetesAPIPort = 6443

	c, rr, rd := syncNetworkPolicies(t, cfg)
	np := getNetworkPolicy(t, c, rd.Namespace, "radix-allow-job-scheduler-egress")

	t.Run("metadata", func(t *testing.T) {
		assert.Equal(t, "radix-allow-job-scheduler-egress", np.Name)
		assert.Equal(t, rr.Name, np.Labels[kube.RadixAppLabel])
		assert.Equal(t, rd.Spec.Environment, np.Labels[kube.RadixEnvLabel])
		assert.True(t, metav1.IsControlledBy(np, rd))
	})

	t.Run("policy type is egress only", func(t *testing.T) {
		require.Len(t, np.Spec.PolicyTypes, 1)
		assert.Equal(t, v1.PolicyTypeEgress, np.Spec.PolicyTypes[0])
	})

	t.Run("pod selector targets job scheduler pods", func(t *testing.T) {
		expected := map[string]string{
			kube.RadixPodIsJobSchedulerLabel: "true",
		}
		assert.Equal(t, expected, np.Spec.PodSelector.MatchLabels)
	})

	t.Run("egress has two rules", func(t *testing.T) {
		require.Len(t, np.Spec.Egress, 2)
	})

	t.Run("egress ports include DNS TCP, DNS UDP, and Kubernetes API port", func(t *testing.T) {
		portRule := np.Spec.Egress[0]
		require.Len(t, portRule.Ports, 3)

		expectedPorts := []struct {
			port     int32
			protocol corev1.Protocol
		}{
			{53, corev1.ProtocolTCP},
			{53, corev1.ProtocolUDP},
			{6443, corev1.ProtocolTCP},
		}

		for i, expected := range expectedPorts {
			assert.Equal(t, intstr.IntOrString{IntVal: expected.port}, *portRule.Ports[i].Port, "port %d", i)
			assert.Equal(t, expected.protocol, *portRule.Ports[i].Protocol, "protocol for port %d", expected.port)
		}
	})

	t.Run("no ingress rules", func(t *testing.T) {
		assert.Empty(t, np.Spec.Ingress)
	})

	t.Run("egress allows traffic to same app namespace", func(t *testing.T) {
		nsRule := np.Spec.Egress[1]
		require.Len(t, nsRule.To, 1)
		require.NotNil(t, nsRule.To[0].NamespaceSelector)
		assert.Equal(t, rr.Name, nsRule.To[0].NamespaceSelector.MatchLabels[kube.RadixAppLabel])
		assert.Equal(t, rd.Spec.Environment, nsRule.To[0].NamespaceSelector.MatchLabels[kube.RadixEnvLabel])
	})

	t.Run("kubernetes API port is updated on re-sync", func(t *testing.T) {
		updatedCfg := cfg
		updatedCfg.Operator.KubernetesAPIPort = 8443
		require.NoError(t, NewDeploymentSyncer(c, rr, rd, nil, updatedCfg).OnSync(t.Context()))
		np2 := getNetworkPolicy(t, c, rd.Namespace, "radix-allow-job-scheduler-egress")
		portRule := np2.Spec.Egress[0]
		lastPort := portRule.Ports[len(portRule.Ports)-1]
		assert.Equal(t, intstr.IntOrString{IntVal: 8443}, *lastPort.Port)
	})
}
