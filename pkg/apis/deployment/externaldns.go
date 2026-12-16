package deployment

import (
	"context"
	"fmt"
	"slices"
	"time"

	cm "github.com/cert-manager/cert-manager/pkg/apis/certmanager"
	cmv1 "github.com/cert-manager/cert-manager/pkg/apis/certmanager/v1"
	cmmeta "github.com/cert-manager/cert-manager/pkg/apis/meta/v1"
	"github.com/equinor/radix-common/utils/slice"
	"github.com/equinor/radix-operator/pkg/apis/gateway"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	kubelabels "k8s.io/apimachinery/pkg/labels"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
	gatewayapiv1 "sigs.k8s.io/gateway-api/apis/v1"
)

const (
	minCertDuration    = 2160 * time.Hour
	minCertRenewBefore = 360 * time.Hour
)

func (deploy *Deployment) reconcileGatewayResourcesExternalDns(ctx context.Context) error {
	var fqdns []string

	for _, component := range deploy.radixDeployment.Spec.Components {
		if component.IsPublic() == false {
			continue
		}

		for _, ed := range component.GetExternalDNS() {
			fqdns = append(fqdns, ed.FQDN)
			ls, err := deploy.createOrUpdateListenerSetForExternalDns(ctx, ed)
			if err != nil {
				return fmt.Errorf("failed to reconcile ListenerSet for external DNS %s: %w", ed.FQDN, err)
			}
			if err := deploy.createOrUpdateHTTPRouteForExternalDns(ctx, &component, ed, ls); err != nil {
				return fmt.Errorf("failed to reconcile HTTPRoute for external DNS %s: %w", ed.FQDN, err)
			}
		}
	}

	// Garbage collect any ListenerSets and HTTPRoutes for external DNS that are no longer in the spec
	listenersSets := &gatewayapiv1.ListenerSetList{}
	if err := deploy.dynamicClient.List(ctx, listenersSets, client.InNamespace(deploy.radixDeployment.Namespace)); err != nil {
		return fmt.Errorf("failed to list ListenerSets: %w", err)
	}
	for _, ls := range listenersSets.Items {
		if ls.Labels[kube.RadixAppLabel] != deploy.registration.Name {
			continue
		}

		fqdn, exists := ls.Labels[kube.RadixExternalAliasFQDNLabel]
		if exists && !slices.Contains(fqdns, fqdn) {
			if err := deploy.dynamicClient.Delete(ctx, &ls); client.IgnoreNotFound(err) != nil {
				return fmt.Errorf("failed to delete ListenerSet %s: %w", ls.Name, err)
			}
			log.Ctx(ctx).Info().Str("listenerset", ls.Name).Msg("deleted ListenerSet for external DNS no longer in spec")
		}
	}

	// Garbage collect HTTPRoutes for external DNS that are no longer in the spec
	routes := &gatewayapiv1.HTTPRouteList{}
	if err := deploy.dynamicClient.List(ctx, routes, client.InNamespace(deploy.radixDeployment.Namespace)); err != nil {
		return fmt.Errorf("failed to list HTTPRoutes: %w", err)
	}
	for _, route := range routes.Items {
		if route.Labels[kube.RadixAppLabel] != deploy.registration.Name {
			continue
		}
		fqdn, exist := route.Labels[kube.RadixExternalAliasFQDNLabel]
		if exist && !slices.Contains(fqdns, fqdn) {
			if err := deploy.dynamicClient.Delete(ctx, &route); client.IgnoreNotFound(err) != nil {
				return fmt.Errorf("failed to delete HTTPRoute %s: %w", route.Name, err)
			}
			log.Ctx(ctx).Info().Str("httproute", route.Name).Msg("deleted HTTPRoute for external DNS no longer in spec")
		}
	}

	return nil
}

func (deploy *Deployment) createOrUpdateHTTPRouteForExternalDns(ctx context.Context, component radixv1.RadixCommonDeployComponent, ed radixv1.RadixDeployExternalDNS, parentListenerSet gatewayapiv1.ListenerSet) error {
	logger := log.Ctx(ctx)

	oauth2enabled := component.GetAuthentication().GetOAuth2() != nil
	logger.Debug().Msgf("Reconciling HTTPRoute for external dns %s. OAuth2 enabled: %t", ed.FQDN, oauth2enabled)

	route := &gatewayapiv1.HTTPRoute{Name: ed.FQDN, Namespace: deploy.radixDeployment.Namespace}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, route, func() error {

		lsGVK, err := deploy.dynamicClient.GroupVersionKindFor(&parentListenerSet)
		if err != nil {
			return fmt.Errorf("failed to get GVK for ListenerSet %s: %w", parentListenerSet.Name, err)
		}

		route.Labels = kubelabels.Merge(route.Labels, labels.ForExternalDNSResource(deploy.registration.Name, ed))
		if route.Annotations == nil {
			route.Annotations = map[string]string{}
		}

		var backendRef gatewayapiv1.HTTPBackendRef
		if oauth2enabled {
			backendRef = gateway.BuildBackendRefForComponentOauth2Service(component)
		} else {
			var err error
			backendRef, err = gateway.BuildBackendRefForComponent(component)
			if err != nil {
				return fmt.Errorf("failed to build backend reference for component %s: %w", component.GetName(), err)
			}
		}

		route.Spec = gatewayapiv1.HTTPRouteSpec{
			Hostnames: []gatewayapiv1.Hostname{
				gatewayapiv1.Hostname(ed.FQDN),
			},
			Rules: []gatewayapiv1.HTTPRouteRule{
				{
					BackendRefs: []gatewayapiv1.HTTPBackendRef{backendRef},
					Matches: []gatewayapiv1.HTTPRouteMatch{
						{
							Path: &gatewayapiv1.HTTPPathMatch{Type: new(gatewayapiv1.PathMatchPathPrefix), Value: new("/")},
						},
					},
					Filters: []gatewayapiv1.HTTPRouteFilter{
						{
							Type: gatewayapiv1.HTTPRouteFilterResponseHeaderModifier,
							ResponseHeaderModifier: &gatewayapiv1.HTTPHeaderFilter{
								Add: []gatewayapiv1.HTTPHeader{{Name: "Strict-Transport-Security", Value: "max-age=31536000; includeSubDomains"}},
							},
						},
					},
				},
			},
			ParentRefs: []gatewayapiv1.ParentReference{
				{
					Group:     new(gatewayapiv1.Group(lsGVK.Group)),
					Kind:      new(gatewayapiv1.Kind(lsGVK.Kind)),
					Name:      gatewayapiv1.ObjectName(parentListenerSet.Name),
					Namespace: new(gatewayapiv1.Namespace(parentListenerSet.Namespace)),
				},
			},
		}

		route.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, route, deploy.dynamicClient.Scheme())
	})

	if err != nil {
		return fmt.Errorf("failed to create or update HTTPRoute '%s': %w", route.Name, err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("httproute", route.Name).Str("op", string(op)).Msg("reconcile HTTPRoute")
	}

	return nil
}

func (deploy *Deployment) createOrUpdateListenerSetForExternalDns(ctx context.Context, ed radixv1.RadixDeployExternalDNS) (gatewayapiv1.ListenerSet, error) {
	logger := log.Ctx(ctx)
	logger.Debug().Msgf("Reconciling ListenerSet for %s", ed.FQDN)

	ls := gatewayapiv1.ListenerSet{Name: ed.FQDN, Namespace: deploy.radixDeployment.Namespace}

	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, &ls, func() error {
		ls.Labels = kubelabels.Merge(ls.Labels, labels.ForExternalDNSResource(deploy.registration.Name, ed))
		ls.Spec = gatewayapiv1.ListenerSetSpec{
			ParentRef: gatewayapiv1.ParentGatewayReference{
				Group:     new(gatewayapiv1.Group(gatewayapiv1.GroupName)),
				Kind:      new(gatewayapiv1.Kind("Gateway")),
				Name:      gatewayapiv1.ObjectName(deploy.cfg.Operator.Gateway.Name),
				Namespace: new(gatewayapiv1.Namespace(deploy.cfg.Operator.Gateway.Namespace)),
			},
			Listeners: []gatewayapiv1.ListenerEntry{{
				Name:     gatewayapiv1.SectionName("https"),
				Hostname: new(gatewayapiv1.Hostname(ed.FQDN)),
				Protocol: gatewayapiv1.HTTPSProtocolType,
				Port:     443,
				AllowedRoutes: &gatewayapiv1.AllowedRoutes{
					Namespaces: &gatewayapiv1.RouteNamespaces{From: new(gatewayapiv1.NamespacesFromSame)},
				},
				TLS: &gatewayapiv1.ListenerTLSConfig{
					Mode: new(gatewayapiv1.TLSModeTerminate),
					CertificateRefs: []gatewayapiv1.SecretObjectReference{
						{
							Group: new(gatewayapiv1.Group("")),
							Kind:  new(gatewayapiv1.Kind("Secret")),
							Name:  gatewayapiv1.ObjectName(utils.GetExternalDnsTlsSecretName(ed)),
						},
					},
				},
			},
			},
		}

		ls.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, &ls, deploy.dynamicClient.Scheme())
	})

	if err != nil {
		return ls, fmt.Errorf("failed to create or update ListenerSet '%s': %w", ls.Name, err)
	}

	if op != controllerutil.OperationResultNone {
		logger.Info().Str("listenerset", ls.Name).Str("op", string(op)).Msg("reconcile ListenerSet")
	}

	return ls, nil
}

func (deploy *Deployment) syncExternalDnsResources(ctx context.Context) error {
	if err := deploy.garbageCollectExternalDnsResourcesNoLongerInSpec(ctx); err != nil {
		return err
	}

	var secretNames []string
	externalDnsList := deploy.getExternalDnsFromAllComponents()

	for _, externalDns := range externalDnsList {
		if externalDns.UseCertificateAutomation {
			if err := deploy.createOrUpdateExternalDnsCertificate(ctx, externalDns); err != nil {
				return err
			}
			continue
		}

		if err := deploy.garbageCollectExternalDnsCertificate(ctx, externalDns); err != nil {
			return err
		}

		secretName := utils.GetExternalDnsTlsSecretName(externalDns)
		if err := deploy.createOrUpdateExternalDnsTlsSecret(ctx, externalDns, secretName); err != nil {
			return err
		}
		secretNames = append(secretNames, secretName)
	}

	return deploy.grantAccessToExternalDnsSecrets(ctx, secretNames)
}

func (deploy *Deployment) garbageCollectExternalDnsResourcesNoLongerInSpec(ctx context.Context) error {
	if err := deploy.garbageCollectExternalDnsCertificatesNoLongerInSpec(ctx); err != nil {
		return err
	}

	return deploy.garbageCollectExternalDnsSecretsNoLongerInSpec(ctx)
}

func (deploy *Deployment) garbageCollectExternalDnsSecretsNoLongerInSpec(ctx context.Context) error {
	secrets := &corev1.SecretList{}
	if err := deploy.dynamicClient.List(ctx, secrets,
		client.InNamespace(deploy.radixDeployment.Namespace),
		client.MatchingLabels(labels.ForApplicationName(deploy.registration.Name)),
	); err != nil {
		return err
	}

	externalDnsAliases := deploy.getExternalDnsFromAllComponents()
	for _, secret := range secrets.Items {
		fqdn, ok := secret.Labels[kube.RadixExternalAliasFQDNLabel]
		if !ok {
			continue
		}

		if slice.Any(externalDnsAliases, func(rded radixv1.RadixDeployExternalDNS) bool { return rded.FQDN == fqdn }) {
			continue
		}
		if err := deploy.dynamicClient.Delete(ctx, &secret); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	return nil
}

func (deploy *Deployment) garbageCollectExternalDnsCertificatesNoLongerInSpec(ctx context.Context) error {
	certificates := &cmv1.CertificateList{}
	if err := deploy.dynamicClient.List(ctx, certificates,
		client.InNamespace(deploy.radixDeployment.Namespace),
		client.MatchingLabels(labels.ForApplicationName(deploy.registration.Name)),
	); err != nil {
		return err
	}

	externalDnsAliases := deploy.getExternalDnsFromAllComponents()
	for _, cert := range certificates.Items {
		fqdn, ok := cert.Labels[kube.RadixExternalAliasFQDNLabel]
		if !ok {
			continue
		}

		if slice.Any(externalDnsAliases, func(rded radixv1.RadixDeployExternalDNS) bool { return rded.FQDN == fqdn }) {
			continue
		}

		if err := deploy.dynamicClient.Delete(ctx, &cert); client.IgnoreNotFound(err) != nil {
			return err
		}
	}
	return nil
}

func (deploy *Deployment) garbageCollectExternalDnsCertificate(ctx context.Context, externalDns radixv1.RadixDeployExternalDNS) error {
	certs := &cmv1.CertificateList{}
	if err := deploy.dynamicClient.List(ctx, certs,
		client.InNamespace(deploy.radixDeployment.Namespace),
		client.MatchingLabels(labels.ForExternalDNSResource(deploy.registration.Name, externalDns)),
	); err != nil {
		return err
	}

	for _, cert := range certs.Items {
		if err := deploy.dynamicClient.Delete(ctx, &cert); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (deploy *Deployment) createOrUpdateExternalDnsCertificate(ctx context.Context, externalDns radixv1.RadixDeployExternalDNS) error {
	if len(deploy.cfg.Common.CertificateAutomation.Issuers) == 0 {
		return fmt.Errorf("external DNS %s: list of issuers is empty in certificate automation config", externalDns.FQDN)
	}
	if externalDns.CertificateAutomation == nil && deploy.cfg.Common.CertificateAutomation.DefaultIssuer == "" {
		return fmt.Errorf("external DNS %s: issuer is not set and no default issuer is available in certificate automation config", externalDns.FQDN)
	}

	issuer := deploy.cfg.Common.CertificateAutomation.DefaultIssuer
	if externalDns.CertificateAutomation != nil {
		issuer = externalDns.CertificateAutomation.Issuer
	}

	selectedIssuer, ok := deploy.cfg.Common.CertificateAutomation.Issuers[issuer]
	if !ok {
		return fmt.Errorf("external DNS %s: selected issuer %q is not found in the list of issuers in certificate automation config", externalDns.FQDN, issuer)
	}

	duration := max(selectedIssuer.Duration, minCertDuration)
	renewBefore := max(selectedIssuer.RenewBefore, minCertRenewBefore)

	cert := &cmv1.Certificate{
		Name:      externalDns.FQDN,
		Namespace: deploy.radixDeployment.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, cert, func() error {
		cert.Labels = labels.Merge(cert.Labels, labels.ForExternalDNSResource(deploy.registration.Name, externalDns))
		cert.Spec = cmv1.CertificateSpec{
			DNSNames: []string{externalDns.FQDN},
			IssuerRef: cmmeta.IssuerReference{
				Group: cm.GroupName,
				Kind:  cmv1.ClusterIssuerKind,
				Name:  selectedIssuer.ClusterIssuerName,
			},
			Duration:    &metav1.Duration{Duration: duration},
			RenewBefore: &metav1.Duration{Duration: renewBefore},
			SecretName:  utils.GetExternalDnsTlsSecretName(externalDns),
			SecretTemplate: &cmv1.CertificateSecretTemplate{
				Labels: labels.ForExternalDNSResource(deploy.registration.Name, externalDns),
			},
			PrivateKey: &cmv1.CertificatePrivateKey{
				RotationPolicy: cmv1.RotationPolicyAlways,
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", cert.Namespace).Str("certificate", cert.Name).Str("op", string(op)).Msg("reconcile Certificate")
	}
	return nil
}

func (deploy *Deployment) createOrUpdateExternalDnsTlsSecret(ctx context.Context, externalDns radixv1.RadixDeployExternalDNS, secretName string) error {
	secret := &corev1.Secret{
		Name:      secretName,
		Namespace: deploy.radixDeployment.Namespace,
	}

	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, secret, func() error {
		if secret.Type == "" {
			secret.Type = corev1.SecretTypeTLS
		}
		if secret.Data == nil {
			secret.Data = map[string][]byte{
				corev1.TLSCertKey:       nil,
				corev1.TLSPrivateKeyKey: nil,
			}
		}
		secret.Labels = labels.Merge(secret.Labels, labels.ForExternalDNSResource(deploy.registration.Name, externalDns))
		return nil
	})
	if err != nil {
		return fmt.Errorf("failed to create or update external DNS secret: %w", err)
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", secret.Namespace).Str("secret", secret.Name).Str("op", string(op)).Msg("reconcile external DNS Secret")
	}

	return nil
}

func (deploy *Deployment) getExternalDnsFromAllComponents() []radixv1.RadixDeployExternalDNS {
	var externalDns []radixv1.RadixDeployExternalDNS

	for _, comp := range deploy.radixDeployment.Spec.Components {
		externalDns = append(externalDns, comp.GetExternalDNS()...)
	}

	return externalDns
}
