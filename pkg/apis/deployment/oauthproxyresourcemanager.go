package deployment

import (
	"context"
	"encoding/base64"
	"errors"
	"fmt"
	"reflect"
	"strings"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/defaults/k8s"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	oauthutil "github.com/equinor/radix-operator/pkg/apis/utils/oauth"
	"github.com/equinor/radix-operator/pkg/apis/utils/random"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	rbacv1 "k8s.io/api/rbac/v1"
	kubeerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	oauth2ProxyClientSecretEnvironmentVariable              = "OAUTH2_PROXY_CLIENT_SECRET"
	oauth2ProxyCookieSecretEnvironmentVariable              = "OAUTH2_PROXY_COOKIE_SECRET"
	oauth2ProxyRedisPasswordEnvironmentVariable             = "OAUTH2_PROXY_REDIS_PASSWORD"
	oauth2ProxyEntraIdFederatedTokenAuthEnvironmentVariable = "OAUTH2_PROXY_ENTRA_ID_FEDERATED_TOKEN_AUTH"
	oauth2ProxySkipAuthRoutesEnvironmentVariable            = "OAUTH2_PROXY_SKIP_AUTH_ROUTES"
	oauth2ProxyAllowedGroupsEnvironmentVariable             = "OAUTH2_PROXY_ALLOWED_GROUPS"
	oauth2ProxyOIDCGroupsClaimEnvironmentVariable           = "OAUTH2_PROXY_OIDC_GROUPS_CLAIM"
	oauthProxyRedisConnectionUrlEnvironmentVariable         = "OAUTH2_PROXY_REDIS_CONNECTION_URL"
	ProxyContainerName                                      = "proxy"
)

// NewOAuthProxyResourceManager creates a new OAuthProxyResourceManager
func NewOAuthProxyResourceManager(rd *radixv1.RadixDeployment, rr *radixv1.RadixRegistration, dynamicClient client.Client, cfg config.Config) AuxiliaryResourceManager {
	return &oauthProxyResourceManager{
		rd:            rd,
		rr:            rr,
		dynamicClient: dynamicClient,
		config:        cfg,
		logger:        log.Logger.With().Str("resource_kind", radixv1.KindRadixDeployment).Str("resource_name", cache.MetaObjectToName(&rd.ObjectMeta).String()).Str("aux", "oauth2").Logger(),
	}
}

type oauthProxyResourceManager struct {
	rd            *radixv1.RadixDeployment
	rr            *radixv1.RadixRegistration
	dynamicClient client.Client
	config        config.Config
	logger        zerolog.Logger
}

func (o *oauthProxyResourceManager) Sync(ctx context.Context) error {
	for _, component := range o.rd.Spec.Components {
		if err := o.syncComponent(ctx, &component); err != nil {
			return fmt.Errorf("failed to sync oauth proxy for component %s: %w", component.Name, err)
		}
	}
	return nil
}

func (o *oauthProxyResourceManager) syncComponent(ctx context.Context, component *radixv1.RadixDeployComponent) error {
	if auth := component.GetAuthentication(); component.IsPublic() && auth != nil && auth.OAuth2 != nil {
		o.logger.Debug().Msgf("Sync oauth proxy for the component %s", component.GetName())
		component, err := o.buildComponentWithOAuthDefaults(component)
		if err != nil {
			return err
		}
		return o.install(ctx, component)
	}
	return o.uninstall(ctx, component)
}

func (o *oauthProxyResourceManager) buildComponentWithOAuthDefaults(component *radixv1.RadixDeployComponent) (*radixv1.RadixDeployComponent, error) {
	componentWithOAuthDefaults := component.DeepCopy()
	oauth, err := defaults.MergeOAuth2(o.config.Common.OAuth2Proxy.ProxyDefaults, *componentWithOAuthDefaults.Authentication.OAuth2)
	if err != nil {
		return nil, err
	}
	componentWithOAuthDefaults.Authentication.OAuth2 = &oauth
	return componentWithOAuthDefaults, nil
}

func (o *oauthProxyResourceManager) GarbageCollect(ctx context.Context) error {
	if err := o.garbageCollect(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect oauth2 proxy: %w", err)
	}
	return nil
}

func (o *oauthProxyResourceManager) garbageCollect(ctx context.Context) error {
	if err := o.garbageCollectDeployment(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect deployment no longer in spec: %w", err)
	}

	if err := o.garbageCollectSecrets(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect secrets no longer in spec: %w", err)
	}

	if err := o.garbageCollectRoles(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect roles no longer in spec: %w", err)
	}

	if err := o.garbageCollectRoleBinding(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect role bindings no longer in spec: %w", err)
	}

	if err := o.garbageCollectServices(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect services no longer in spec: %w", err)
	}

	return nil
}

func (o *oauthProxyResourceManager) garbageCollectDeployment(ctx context.Context) error {
	deployments := &appsv1.DeploymentList{}
	if err := o.dynamicClient.List(ctx, deployments, client.InNamespace(o.rd.Namespace)); err != nil {
		return err
	}

	for _, deployment := range deployments.Items {
		if o.isEligibleForGarbageCollection(&deployment) {
			if err := o.dynamicClient.Delete(ctx, &deployment); client.IgnoreNotFound(err) != nil {
				return err
			}
			o.logger.Info().Msgf("Deleted deployment: %s in namespace %s", deployment.GetName(), deployment.Namespace)
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) garbageCollectSecrets(ctx context.Context) error {
	secrets := &corev1.SecretList{}
	if err := o.dynamicClient.List(ctx, secrets, client.InNamespace(o.rd.Namespace)); err != nil {
		return err
	}

	for _, secret := range secrets.Items {
		if o.isEligibleForGarbageCollection(&secret) {
			if err := o.dynamicClient.Delete(ctx, &secret); client.IgnoreNotFound(err) != nil {
				return err
			}
			o.logger.Info().Msgf("Deleted secret: %s in namespace %s", secret.GetName(), secret.Namespace)
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) garbageCollectServices(ctx context.Context) error {
	services := &corev1.ServiceList{}
	if err := o.dynamicClient.List(ctx, services, client.InNamespace(o.rd.Namespace)); err != nil {
		return err
	}

	for _, service := range services.Items {
		if o.isEligibleForGarbageCollection(&service) {
			if err := o.dynamicClient.Delete(ctx, &service); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) garbageCollectRoles(ctx context.Context) error {
	roles := &rbacv1.RoleList{}
	if err := o.dynamicClient.List(ctx, roles, client.InNamespace(o.rd.Namespace)); err != nil {
		return err
	}

	for _, role := range roles.Items {
		if o.isEligibleForGarbageCollection(&role) {
			if err := o.dynamicClient.Delete(ctx, &role); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) garbageCollectRoleBinding(ctx context.Context) error {
	roleBindings := &rbacv1.RoleBindingList{}
	if err := o.dynamicClient.List(ctx, roleBindings, client.InNamespace(o.rd.Namespace)); err != nil {
		return err
	}

	for _, rolebinding := range roleBindings.Items {
		if o.isEligibleForGarbageCollection(&rolebinding) {
			if err := o.dynamicClient.Delete(ctx, &rolebinding); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) isEligibleForGarbageCollection(object metav1.Object) bool {
	if appName := object.GetLabels()[kube.RadixAppLabel]; appName != o.rd.Spec.AppName { //nolint:staticcheck
		return false
	}
	if auxType := object.GetLabels()[kube.RadixAuxiliaryComponentTypeLabel]; auxType != radixv1.OAuthProxyAuxiliaryComponentType {
		return false
	}
	auxTargetComponentName, nameExist := RadixComponentNameFromAuxComponentLabel(object)
	if !nameExist {
		return false
	}
	return !auxTargetComponentName.ExistInDeploymentSpec(o.rd)
}

func (o *oauthProxyResourceManager) install(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	o.logger.Debug().Msgf("install the oauth proxy for the component %s", component.GetName())
	if err := o.createOrUpdateSecret(ctx, component); err != nil {
		return err
	}

	if err := o.createOrUpdateRbac(ctx, component); err != nil {
		return err
	}

	if err := o.createOrUpdateService(ctx, component); err != nil {
		return err
	}

	if err := o.createOrUpdateServiceAccount(ctx, component); err != nil {
		return fmt.Errorf("failed to create OAuth proxy service account: %w", err)
	}
	if err := garbageCollectServiceAccountNoLongerInSpecForOAuthProxyComponent(ctx, o.dynamicClient, o.rd, component); err != nil {
		return fmt.Errorf("failed to garbage collect service account no longer in spec for OAuth proxy component: %w", err)
	}
	return o.createOrUpdateDeployment(ctx, component)
}

func (o *oauthProxyResourceManager) uninstall(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	o.logger.Debug().Msgf("uninstall oauth proxy for the component %s", component.GetName())
	if err := o.deleteDeployment(ctx, component); err != nil {
		return err
	}

	if err := o.deleteServices(ctx, component); err != nil {
		return err
	}

	if err := deleteOAuthProxyServiceAccounts(ctx, o.dynamicClient, o.rd.Namespace, component); err != nil {
		return err
	}

	if err := o.deleteSecrets(ctx, component); err != nil {
		return err
	}

	if err := o.deleteRoleBindings(ctx, component); err != nil {
		return err
	}

	return o.deleteRoles(ctx, component)
}

func (o *oauthProxyResourceManager) deleteDeployment(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	deployments := &appsv1.DeploymentList{}
	if err := o.dynamicClient.List(ctx, deployments,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
	); err != nil {
		return err
	}

	for _, deployment := range deployments.Items {
		if err := o.dynamicClient.Delete(ctx, &deployment); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) deleteServices(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	services := &corev1.ServiceList{}
	if err := o.dynamicClient.List(ctx, services,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
	); err != nil {
		return err
	}

	for _, service := range services.Items {
		if err := o.dynamicClient.Delete(ctx, &service); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) deleteSecrets(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	secrets := &corev1.SecretList{}
	if err := o.dynamicClient.List(ctx, secrets,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
	); err != nil {
		return err
	}

	for _, secret := range secrets.Items {
		if err := o.dynamicClient.Delete(ctx, &secret); client.IgnoreNotFound(err) != nil {
			return err
		}
		o.logger.Info().Msgf("Deleted secret: %s in namespace %s", secret.GetName(), secret.Namespace)
	}

	return nil
}

func (o *oauthProxyResourceManager) deleteRoleBindings(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	roleBindings := &rbacv1.RoleBindingList{}
	if err := o.dynamicClient.List(ctx, roleBindings,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
	); err != nil {
		return err
	}

	for _, rolebinding := range roleBindings.Items {
		if err := o.dynamicClient.Delete(ctx, &rolebinding); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) deleteRoles(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	roles := &rbacv1.RoleList{}
	if err := o.dynamicClient.List(ctx, roles,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
	); err != nil {
		return err
	}

	for _, role := range roles.Items {
		if err := o.dynamicClient.Delete(ctx, &role); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (o *oauthProxyResourceManager) createOrUpdateService(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	svc := &corev1.Service{
		Name:      utils.GetAuxOAuthProxyComponentServiceName(component.GetName()),
		Namespace: o.rd.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, o.dynamicClient, svc, func() error {
		oauthutil.MergeAuxOAuthProxyComponentResourceLabels(svc, o.rd.Spec.AppName, component) //nolint:staticcheck
		svc.Spec.Type = corev1.ServiceTypeClusterIP
		svc.Spec.Selector = radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component) //nolint:staticcheck
		svc.Spec.Ports = []corev1.ServicePort{
			{
				Port:       defaults.OAuthProxyPortNumber,
				TargetPort: intstr.FromInt32(defaults.OAuthProxyPortNumber),
				Protocol:   corev1.ProtocolTCP,
			},
		}
		svc.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(o.rd, svc, o.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", svc.Namespace).Str("service", svc.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy Service")
	}
	return nil
}

func (o *oauthProxyResourceManager) createOrUpdateServiceAccount(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	oauth2 := component.GetAuthentication().GetOAuth2()
	if !oauth2.GetUseAzureIdentity() {
		return nil
	}

	sa := &corev1.ServiceAccount{
		Name:      oauth2.GetServiceAccountName(component.GetName()),
		Namespace: o.rd.Namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, o.dynamicClient, sa, func() error {
		sa.Labels = radixlabels.Merge(sa.Labels, radixlabels.ForOAuthProxyComponentServiceAccount(component))
		sa.Annotations = annotations.Merge(sa.Annotations, annotations.AzureWorkloadIdentityAnnotation(oauth2.GetClientID()))
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", sa.Namespace).Str("serviceaccount", sa.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy ServiceAccount")
	}
	return nil
}

func (o *oauthProxyResourceManager) createOrUpdateSecret(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
	existingSecret := &corev1.Secret{}
	err := o.dynamicClient.Get(ctx, client.ObjectKey{Namespace: o.rd.Namespace, Name: secretName}, existingSecret)
	if err != nil {
		if !kubeerrors.IsNotFound(err) {
			return err
		}
		secret, err := o.buildOAuthProxySecret(o.rd.Spec.AppName, component) //nolint:staticcheck
		if err != nil {
			return err
		}
		secret.Namespace = o.rd.Namespace
		return o.dynamicClient.Create(ctx, secret)
	}

	secret := existingSecret.DeepCopy()
	oauthutil.MergeAuxOAuthProxyComponentResourceLabels(secret, o.rd.Spec.AppName, component) //nolint:staticcheck

	redisPassword, redisPasswordExists := secret.Data[defaults.OAuthRedisPasswordKeyName]
	if redisPasswordExists && !component.GetAuthentication().GetOAuth2().IsSessionStoreTypeRedis() {
		delete(secret.Data, defaults.OAuthRedisPasswordKeyName)
	}
	if component.GetAuthentication().GetOAuth2().IsSessionStoreTypeSystemManaged() &&
		(!redisPasswordExists || len(redisPassword) == 0) {
		redisPassword, err = o.generateRandomSecretValue()
		if err != nil {
			return err
		}
		secret.Data[defaults.OAuthRedisPasswordKeyName] = redisPassword
	}

	if _, ok := secret.Data[defaults.OAuthClientSecretKeyName]; ok && component.GetAuthentication().GetOAuth2().GetUseAzureIdentity() {
		delete(secret.Data, defaults.OAuthClientSecretKeyName)
	}
	return o.dynamicClient.Update(ctx, secret)
}

func (o *oauthProxyResourceManager) createOrUpdateRbac(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	if err := o.createOrUpdateAppAdminRbac(ctx, component); err != nil {
		return err
	}

	return o.createOrUpdateAppReaderRbac(ctx, component)
}

func (o *oauthProxyResourceManager) createOrUpdateAppAdminRbac(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
	roleName := o.getRoleAndRoleBindingName("radix-app-adm", component.GetName())
	namespace := o.rd.Namespace
	roleLabels := radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component) //nolint:staticcheck

	role := &rbacv1.Role{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, o.dynamicClient, role, func() error {
		role.Labels = radixlabels.Merge(role.Labels, roleLabels)
		role.Rules = []rbacv1.PolicyRule{
			{
				APIGroups:     []string{""},
				Resources:     []string{"secrets"},
				ResourceNames: []string{secretName},
				Verbs:         []string{"get", "list", "watch", "update", "patch", "delete"},
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", role.Namespace).Str("role", role.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy Role")
	}

	rb := &rbacv1.RoleBinding{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err = controllerutil.CreateOrUpdate(ctx, o.dynamicClient, rb, func() error {
		rb.Labels = radixlabels.Merge(rb.Labels, roleLabels)
		rb.RoleRef = rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     k8s.KindRole,
			Name:     roleName,
		}
		rb.Subjects = utils.GetAppAdminRbacSubjects(o.config, o.rr)
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", rb.Namespace).Str("rolebinding", rb.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy RoleBinding")
	}
	return nil
}

func (o *oauthProxyResourceManager) createOrUpdateAppReaderRbac(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
	roleName := o.getRoleAndRoleBindingName("radix-app-reader", component.GetName())
	namespace := o.rd.Namespace
	roleLabels := radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component) //nolint:staticcheck

	role := &rbacv1.Role{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, o.dynamicClient, role, func() error {
		role.Labels = radixlabels.Merge(role.Labels, roleLabels)
		role.Rules = []rbacv1.PolicyRule{
			{
				APIGroups:     []string{""},
				Resources:     []string{"secrets"},
				ResourceNames: []string{secretName},
				Verbs:         []string{"get", "list", "watch"},
			},
		}
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", role.Namespace).Str("role", role.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy Role")
	}

	rb := &rbacv1.RoleBinding{
		Name:      roleName,
		Namespace: namespace,
	}
	op, err = controllerutil.CreateOrUpdate(ctx, o.dynamicClient, rb, func() error {
		rb.Labels = radixlabels.Merge(rb.Labels, roleLabels)
		rb.RoleRef = rbacv1.RoleRef{
			APIGroup: rbacv1.GroupName,
			Kind:     k8s.KindRole,
			Name:     roleName,
		}
		rb.Subjects = utils.GetAppReaderRbacSubjects(o.rr)
		return nil
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", rb.Namespace).Str("rolebinding", rb.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy RoleBinding")
	}
	return nil
}

func (o *oauthProxyResourceManager) getRoleAndRoleBindingName(prefix, componentName string) string {
	deploymentName := utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)
	return fmt.Sprintf("%s-%s", prefix, deploymentName)
}

func (o *oauthProxyResourceManager) buildOAuthProxySecret(appName string, component radixv1.RadixCommonDeployComponent) (*corev1.Secret, error) {
	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
	secret := &corev1.Secret{
		Type: corev1.SecretTypeOpaque,
		Name: secretName,
		Data: make(map[string][]byte),
	}
	oauthutil.MergeAuxOAuthProxyComponentResourceLabels(secret, appName, component)
	cookieSecret, err := o.generateRandomSecretValue()
	if err != nil {
		return nil, err
	}
	secret.Data[defaults.OAuthCookieSecretKeyName] = cookieSecret
	if component.GetAuthentication().GetOAuth2().IsSessionStoreTypeSystemManaged() {
		redisPassword, err := o.generateRandomSecretValue()
		if err != nil {
			return nil, err
		}
		secret.Data[defaults.OAuthRedisPasswordKeyName] = redisPassword
	}
	return secret, nil
}

func (o *oauthProxyResourceManager) generateRandomSecretValue() ([]byte, error) {
	randomBytes := random.GenerateRandomKey(32)
	// Extra check to make sure correct number of bytes are returned for the random key
	if len(randomBytes) != 32 {
		return nil, errors.New("failed to generate value with correct length")
	}
	encoding := base64.URLEncoding
	encodedBytes := make([]byte, encoding.EncodedLen(len(randomBytes)))
	encoding.Encode(encodedBytes, randomBytes)
	return encodedBytes, nil
}

func (o *oauthProxyResourceManager) createOrUpdateDeployment(ctx context.Context, component radixv1.RadixCommonDeployComponent) error {
	componentName := component.GetName()
	deploymentName := utils.GetAuxiliaryComponentDeploymentName(componentName, radixv1.OAuthProxyAuxiliaryComponentSuffix)
	oauth2 := component.GetAuthentication().GetOAuth2()

	depl := &appsv1.Deployment{
		Name:      deploymentName,
		Namespace: o.rd.Namespace,
	}

	op, err := controllerutil.CreateOrUpdate(ctx, o.dynamicClient, depl, func() error {
		var replicas int32 = 1
		if isComponentStopped(component) || component.HasZeroReplicas() {
			replicas = 0
		}

		var imagePullSecrets []corev1.LocalObjectReference
		if o.config.Common.ExternalRegistryAuthSecret != "" {
			imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: o.config.Common.ExternalRegistryAuthSecret})
		}

		// Spec.Strategy defaults to RollingUpdate, ref https://kubernetes.io/docs/concepts/workloads/controllers/deployment/#strategy
		envVars, err := o.getEnvVars(component)
		if err != nil {
			return err
		}

		podTemplate, err := kubemerge.MergePodTemplate(o.config.Runtime.Oauth2ProxyTemplate.Base, o.config.Runtime.Oauth2ProxyTemplate.Overlay, corev1.PodTemplateSpec{
			Labels: radixlabels.Merge(
				radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component), //nolint:staticcheck
				radixlabels.ForApplicationID(o.rr.Spec.AppID),
				radixlabels.ForOAuthProxyPodWithRadixIdentity(oauth2),
			),
			Spec: corev1.PodSpec{
				ImagePullSecrets: imagePullSecrets,
				Containers: []corev1.Container{
					{
						Name: ProxyContainerName,
						Env:  envVars,
					},
				},
				ServiceAccountName:       oauth2.GetServiceAccountName(componentName),
				DeprecatedServiceAccount: oauth2.GetServiceAccountName(componentName), //nolint:staticcheck // the API server mirrors serviceAccountName here; set it to avoid an Update on every sync
			},
		})
		if err != nil {
			return fmt.Errorf("failed to merge pod spec for oauth2proxy: %w", err)
		}

		oauthutil.MergeAuxOAuthProxyComponentResourceLabels(depl, o.rd.Spec.AppName, component) //nolint:staticcheck
		depl.Annotations = annotations.Merge(depl.Annotations, annotations.ForKubernetesDeploymentObservedGeneration(o.rd))
		depl.Spec.Replicas = new(replicas)
		depl.Spec.Selector = &metav1.LabelSelector{
			MatchLabels: radixlabels.ForAuxOAuthProxyComponent(o.rd.Spec.AppName, component), //nolint:staticcheck
		}
		depl.Spec.Template = podTemplate
		depl.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(o.rd, depl, o.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", depl.Namespace).Str("deployment", depl.Name).Str("op", string(op)).Msg("reconcile oauth2 proxy Deployment")
	}

	return nil
}

func (o *oauthProxyResourceManager) getEnvVars(component radixv1.RadixCommonDeployComponent) ([]corev1.EnvVar, error) {
	var envVars []corev1.EnvVar
	var err error

	addEnvVarIfSet := func(envVar string, value any) {
		rval := reflect.ValueOf(value)
		if !rval.IsZero() {
			switch rval.Kind() {
			case reflect.String:
				envVars = append(envVars, corev1.EnvVar{Name: envVar, Value: fmt.Sprint(rval)})
			case reflect.Pointer:
				envVars = append(envVars, corev1.EnvVar{Name: envVar, Value: fmt.Sprint(rval.Elem())})
			}
		}
	}

	oauth := component.GetAuthentication().OAuth2

	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_PROVIDER", Value: getOAuthProxyProvider(oauth)})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_COOKIE_HTTPONLY", Value: "true"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_COOKIE_SECURE", Value: "true"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_PASS_BASIC_AUTH", Value: "false"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_SKIP_PROVIDER_BUTTON", Value: "true"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_EMAIL_DOMAINS", Value: "*"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_SKIP_CLAIMS_FROM_PROFILE_URL", Value: "true"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_HTTP_ADDRESS", Value: fmt.Sprintf("%s://:%v", "http", defaults.OAuthProxyPortNumber)})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_UPSTREAM_TIMEOUT", Value: "0s"})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_REDIRECT_URL", Value: fmt.Sprintf("%s/callback", oauthutil.SanitizePathPrefix(oauth.ProxyPrefix))})
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_APPROVAL_PROMPT", Value: "auto"})

	upstreamPort, err := getUpstreamComponentPort(component)
	if err != nil {
		return nil, err
	}
	envVars = append(envVars, corev1.EnvVar{Name: "OAUTH2_PROXY_UPSTREAMS", Value: fmt.Sprintf("%s://%s:%v", "http", component.GetName(), upstreamPort)})

	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), radixv1.OAuthProxyAuxiliaryComponentSuffix)
	envVars = append(envVars, o.createEnvVarWithSecretRef(oauth2ProxyCookieSecretEnvironmentVariable, secretName, defaults.OAuthCookieSecretKeyName))

	if oauth.GetUseAzureIdentity() {
		envVars = append(envVars, corev1.EnvVar{Name: oauth2ProxyEntraIdFederatedTokenAuthEnvironmentVariable, Value: "true"})
	} else {
		envVars = append(envVars, o.createEnvVarWithSecretRef(oauth2ProxyClientSecretEnvironmentVariable, secretName, defaults.OAuthClientSecretKeyName))
	}

	if oauth.IsSessionStoreTypeRedis() {
		envVars = append(envVars, o.createEnvVarWithSecretRef(oauth2ProxyRedisPasswordEnvironmentVariable, secretName, defaults.OAuthRedisPasswordKeyName))
	}

	addEnvVarIfSet("OAUTH2_PROXY_CLIENT_ID", oauth.ClientID)
	addEnvVarIfSet("OAUTH2_PROXY_SCOPE", oauth.Scope)
	if oauth.SetUserHeaders != nil {
		addEnvVarIfSet("OAUTH2_PROXY_PASS_USER_HEADERS", oauth.SetUserHeaders)
	} else {
		addEnvVarIfSet("OAUTH2_PROXY_PASS_USER_HEADERS", oauth.SetXAuthRequestHeaders)
	}
	addEnvVarIfSet("OAUTH2_PROXY_PASS_ACCESS_TOKEN", oauth.SetXAuthRequestHeaders)
	addEnvVarIfSet("OAUTH2_PROXY_PASS_AUTHORIZATION_HEADER", oauth.SetAuthorizationHeader)
	addEnvVarIfSet("OAUTH2_PROXY_PROXY_PREFIX", oauthutil.SanitizePathPrefix(oauth.ProxyPrefix))
	addEnvVarIfSet("OAUTH2_PROXY_LOGIN_URL", oauth.LoginURL)
	addEnvVarIfSet("OAUTH2_PROXY_REDEEM_URL", oauth.RedeemURL)
	addEnvVarIfSet("OAUTH2_PROXY_SESSION_STORE_TYPE", getSessionStoreType(oauth))

	if oidc := oauth.OIDC; oidc != nil {
		addEnvVarIfSet("OAUTH2_PROXY_OIDC_ISSUER_URL", oidc.IssuerURL)
		addEnvVarIfSet("OAUTH2_PROXY_OIDC_JWKS_URL", oidc.JWKSURL)
		addEnvVarIfSet("OAUTH2_PROXY_SKIP_OIDC_DISCOVERY", oidc.SkipDiscovery)
		addEnvVarIfSet("OAUTH2_PROXY_INSECURE_OIDC_SKIP_NONCE", oidc.InsecureSkipVerifyNonce)
	}

	if cookie := oauth.Cookie; cookie != nil {
		addEnvVarIfSet("OAUTH2_PROXY_COOKIE_NAME", cookie.Name)
		addEnvVarIfSet("OAUTH2_PROXY_COOKIE_EXPIRE", cookie.Expire)
		addEnvVarIfSet("OAUTH2_PROXY_COOKIE_REFRESH", cookie.Refresh)
		addEnvVarIfSet("OAUTH2_PROXY_COOKIE_SAMESITE", cookie.SameSite)
	}

	if cookieStore := oauth.CookieStore; cookieStore != nil {
		addEnvVarIfSet("OAUTH2_PROXY_SESSION_COOKIE_MINIMAL", cookieStore.Minimal)
	}

	if oauth.IsSessionStoreTypeSystemManaged() {
		addEnvVarIfSet(oauthProxyRedisConnectionUrlEnvironmentVariable, o.getSystemManagedRedisStoreConnectionURL(component))
	} else if oauth.IsSessionStoreTypeRedis() {
		addEnvVarIfSet(oauthProxyRedisConnectionUrlEnvironmentVariable, oauth.GetRedisStoreConnectionURL())
	}

	if len(oauth.SkipAuthRoutes) > 0 {
		addEnvVarIfSet(oauth2ProxySkipAuthRoutesEnvironmentVariable, strings.Join(oauth.SkipAuthRoutes, ","))
	}

	addEnvVarIfSet(oauth2ProxyOIDCGroupsClaimEnvironmentVariable, oauth.GroupClaim)
	if len(oauth.AllowedGroups) > 0 {
		addEnvVarIfSet(oauth2ProxyAllowedGroupsEnvironmentVariable, strings.Join(oauth.AllowedGroups, ","))
	}

	if v, ok := component.GetEnvironmentVariables()[defaults.RadixRestartEnvironmentVariable]; ok {
		envVars = append(envVars, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: v})
	}

	return envVars, nil
}

func getUpstreamComponentPort(component radixv1.RadixCommonDeployComponent) (int32, error) {
	if portList := component.GetPorts(); len(portList) == 0 {
		return 0, fmt.Errorf("no ports defined for component '%s'", component.GetName())
	}

	if pubPort := component.GetPublicPort(); pubPort != "" {
		for _, port := range component.GetPorts() {
			if port.Name == pubPort {
				return port.Port, nil
			}
		}

		return 0, fmt.Errorf("public port not found in list of ports for component '%s'", component.GetName())
	} else {
		return component.GetPorts()[0].Port, nil
	}
}

func getSessionStoreType(oauth2 *radixv1.OAuth2) radixv1.SessionStoreType {
	if oauth2 == nil {
		return radixv1.SessionStoreCookie
	}
	if oauth2.IsSessionStoreTypeSystemManaged() {
		return radixv1.SessionStoreRedis
	}
	return oauth2.SessionStoreType
}

func (o *oauthProxyResourceManager) getSystemManagedRedisStoreConnectionURL(component radixv1.RadixCommonDeployComponent) string {
	return fmt.Sprintf("redis://%s:%d", utils.GetAuxOAuthRedisServiceName(component.GetName()), radixv1.OAuthRedisPortNumber)
}

func getOAuthProxyProvider(oauth *radixv1.OAuth2) string {
	if oauth.GetUseAzureIdentity() {
		return defaults.OAuthProxyProviderEntraId
	}
	return defaults.OAuthProxyProviderOIDC
}

func (o *oauthProxyResourceManager) createEnvVarWithSecretRef(envVarName, secretName, key string) corev1.EnvVar {
	return corev1.EnvVar{
		Name: envVarName,
		ValueFrom: &corev1.EnvVarSource{
			SecretKeyRef: &corev1.SecretKeySelector{
				Name: secretName,
				Key:  key,
			},
		},
	}
}
