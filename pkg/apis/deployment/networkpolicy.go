package deployment

import (
	"context"
	"errors"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/api/networking/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (deploy *Deployment) setDefaultNetworkPolicies(ctx context.Context) error {
	return errors.Join(
		deploy.reconcileDefaultIngressNetworkPolicy(ctx),
		deploy.reconcileAllowJobSchedulerEgressNetworkPolicy(ctx),
		deploy.reconcileAllowOauthAuxEgressNetworkPolicy(ctx),
	)
}

func (deploy *Deployment) reconcileNetworkPolicy(ctx context.Context, name string, spec v1.NetworkPolicySpec) error {
	np := &v1.NetworkPolicy{
		Name:      name,
		Namespace: deploy.radixDeployment.GetNamespace(),
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, np, func() error {
		np.Labels = radixlabels.Merge(np.Labels, map[string]string{
			kube.RadixAppLabel: deploy.registration.GetName(),
			kube.RadixEnvLabel: deploy.radixDeployment.Spec.Environment,
		})
		np.Spec = spec
		np.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, np, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", np.Namespace).Str("networkpolicy", np.Name).Str("op", string(op)).Msg("reconcile NetworkPolicy")
	}
	return nil
}

// ref https://github.com/ahmetb/kubernetes-network-policy-recipes/blob/master/04-deny-traffic-from-other-namespaces.md
func (deploy *Deployment) reconcileDefaultIngressNetworkPolicy(ctx context.Context) error {
	gatewayName := deploy.cfg.Operator.Gateway.Name

	return deploy.reconcileNetworkPolicy(ctx, "radix-deny-traffic-from-other-ns", v1.NetworkPolicySpec{
		PodSelector: metav1.LabelSelector{},
		Ingress: []v1.NetworkPolicyIngressRule{
			{
				From: []v1.NetworkPolicyPeer{
					// active all pod in the namespace this nsp is created in
					{
						PodSelector: &metav1.LabelSelector{},
					},
					// namespace hosting prometheus and ingress-nginx need label "purpose:radix-base-ns"
					// TODO: Make this configurable in helm values
					createSelector(map[string]string{"app.kubernetes.io/name": "prometheus"}, map[string]string{"purpose": "radix-base-ns"}),
					createSelector(map[string]string{"gateway.networking.k8s.io/gateway-name": gatewayName}, map[string]string{"purpose": "radix-base-ns"}),
				},
			},
		},
	})
}

func (deploy *Deployment) reconcileAllowOauthAuxEgressNetworkPolicy(ctx context.Context) error {
	// We allow outbound to entire Internet from the Oauth aux component pods.
	// This is because egress rule must allow traffic to the login.microsoftonline.com FQDN.
	// This FQDN has IP ranges 20.190.128.0/18 and 40.126.0.0/18 as of April 2022,
	// but may change at some point in the future.
	return deploy.reconcileNetworkPolicy(
		ctx,
		"radix-allow-oauth-aux-egress",
		allowEgressNetworkByPortPolicySpec(kube.RadixAuxiliaryComponentTypeLabel, radixv1.OAuthProxyAuxiliaryComponentType, deploy.registration.GetName(), deploy.radixDeployment.Spec.Environment, []egressPortPolicy{
			{port: 53, protocol: corev1.ProtocolTCP},
			{port: 53, protocol: corev1.ProtocolUDP},
			{port: 443, protocol: corev1.ProtocolTCP},
			{port: 6379, protocol: corev1.ProtocolTCP}, // Redis Plain
			{port: 6380, protocol: corev1.ProtocolTCP}, // Redis TLS
		}),
	)
}

func (deploy *Deployment) reconcileAllowJobSchedulerEgressNetworkPolicy(ctx context.Context) error {
	// We allow outbound to entire Internet from the job scheduler server pods.
	// This is because egress rule must allow traffic to public IP of k8s API server,
	// and the public IP is dynamic.
	return deploy.reconcileNetworkPolicy(
		ctx,
		"radix-allow-job-scheduler-egress",
		allowEgressNetworkByPortPolicySpec(kube.RadixPodIsJobSchedulerLabel, "true", deploy.registration.GetName(), deploy.radixDeployment.Spec.Environment, []egressPortPolicy{
			{port: 53, protocol: corev1.ProtocolTCP},
			{port: 53, protocol: corev1.ProtocolUDP},
			{port: deploy.cfg.Operator.KubernetesAPIPort, protocol: corev1.ProtocolTCP},
		}),
	)
}

type egressPortPolicy struct {
	port     int32
	protocol corev1.Protocol
}

func allowEgressNetworkByPortPolicySpec(targetLabelKey, targetLabelValue, appName, envName string, egressPorts []egressPortPolicy) v1.NetworkPolicySpec {
	egressPortsV1 := make([]v1.NetworkPolicyPort, 0, len(egressPorts))
	for _, port := range egressPorts {
		egressPortsV1 = append(egressPortsV1, v1.NetworkPolicyPort{Port: &intstr.IntOrString{IntVal: port.port}, Protocol: &port.protocol})
	}

	return v1.NetworkPolicySpec{
		PolicyTypes: []v1.PolicyType{v1.PolicyTypeEgress},
		PodSelector: metav1.LabelSelector{
			MatchLabels: map[string]string{
				targetLabelKey: targetLabelValue,
			},
		},
		Egress: []v1.NetworkPolicyEgressRule{
			{
				Ports: egressPortsV1,
			},
			{
				To: []v1.NetworkPolicyPeer{{
					NamespaceSelector: &metav1.LabelSelector{
						MatchLabels: map[string]string{
							kube.RadixAppLabel: appName,
							kube.RadixEnvLabel: envName,
						},
					},
				}},
			},
		},
	}
}

func createSelector(podSelector, namespaceSelector map[string]string) v1.NetworkPolicyPeer {
	return v1.NetworkPolicyPeer{
		PodSelector: &metav1.LabelSelector{
			MatchLabels: podSelector,
		},
		NamespaceSelector: &metav1.LabelSelector{
			MatchLabels: namespaceSelector,
		},
	}
}
