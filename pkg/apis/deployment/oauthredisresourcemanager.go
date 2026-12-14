package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	oauthutil "github.com/equinor/radix-operator/pkg/apis/utils/oauth"
	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	kubeerrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/labels"
	"k8s.io/apimachinery/pkg/util/intstr"
	"k8s.io/client-go/tools/cache"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

const (
	redisPasswordEnvironmentVariable = "REDIS_PASSWORD"
	SessionStoreContainerName        = "session-store"
)

// NewOAuthRedisResourceManager creates a new RedisResourceManager
func NewOAuthRedisResourceManager(rd *v1.RadixDeployment, rr *v1.RadixRegistration, kubeutil *kube.Kube, dynamicClient client.Client, cfg config.Config) AuxiliaryResourceManager {
	return &oauthRedisResourceManager{
		rd:            rd,
		rr:            rr,
		kubeutil:      kubeutil,
		dynamicClient: dynamicClient,
		logger:        log.Logger.With().Str("resource_kind", v1.KindRadixDeployment).Str("resource_name", cache.MetaObjectToName(&rd.ObjectMeta).String()).Str("aux", "oauth-redis").Logger(),
		cfg:           cfg,
	}
}

type oauthRedisResourceManager struct {
	rd            *v1.RadixDeployment
	rr            *v1.RadixRegistration
	kubeutil      *kube.Kube
	dynamicClient client.Client
	logger        zerolog.Logger
	cfg           config.Config
}

func (o *oauthRedisResourceManager) Sync(ctx context.Context) error {
	for _, component := range o.rd.Spec.Components {
		if err := o.syncComponent(ctx, &component); err != nil {
			return fmt.Errorf("failed to sync oauth redis for component %s: %w", component.Name, err)
		}
	}
	return nil
}

func (o *oauthRedisResourceManager) syncComponent(ctx context.Context, component *v1.RadixDeployComponent) error {
	if auth := component.GetAuthentication(); component.IsPublic() && auth.GetOAuth2().IsSessionStoreTypeSystemManaged() {
		o.logger.Debug().Msgf("Sync system managed redis for the component %s", component.GetName())
		return o.install(ctx, component.DeepCopy())
	}
	return o.uninstall(ctx, component)
}

func (o *oauthRedisResourceManager) GarbageCollect(ctx context.Context) error {
	if err := o.garbageCollect(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect redis: %w", err)
	}
	return nil
}

func (o *oauthRedisResourceManager) garbageCollect(ctx context.Context) error {
	if err := o.garbageCollectDeployment(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect deployment: %w", err)
	}
	if err := o.garbageCollectServices(ctx); err != nil {
		return fmt.Errorf("failed to garbage collect services: %w", err)
	}
	return nil
}

func (o *oauthRedisResourceManager) garbageCollectDeployment(ctx context.Context) error {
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

func (o *oauthRedisResourceManager) garbageCollectServices(ctx context.Context) error {
	services, err := o.kubeutil.ListServices(ctx, o.rd.Namespace)
	if err != nil {
		return err
	}

	for _, service := range services {
		if o.isEligibleForGarbageCollection(service) {
			if err := o.kubeutil.KubeClient().CoreV1().Services(service.Namespace).Delete(ctx, service.Name, metav1.DeleteOptions{}); err != nil && !kubeerrors.IsNotFound(err) {
				return err
			}
		}
	}
	return nil
}

func (o *oauthRedisResourceManager) isEligibleForGarbageCollection(object metav1.Object) bool {
	if appName := object.GetLabels()[kube.RadixAppLabel]; appName != o.rd.Spec.AppName { //nolint:staticcheck
		return false
	}
	if auxType := object.GetLabels()[kube.RadixAuxiliaryComponentTypeLabel]; auxType != v1.OAuthRedisAuxiliaryComponentType {
		return false
	}
	auxTargetComponentName, nameExist := RadixComponentNameFromAuxComponentLabel(object)
	if !nameExist {
		return false
	}
	return !auxTargetComponentName.ExistInDeploymentSpec(o.rd)
}

func (o *oauthRedisResourceManager) install(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	o.logger.Debug().Msgf("install the Redis for the component %s", component.GetName())
	if err := o.createOrUpdateService(ctx, component); err != nil {
		return err
	}
	return o.createOrUpdateDeployment(ctx, component)
}

func (o *oauthRedisResourceManager) uninstall(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	o.logger.Debug().Msgf("uninstall oauth redis for the component %s", component.GetName())
	if err := o.deleteDeployment(ctx, component); err != nil {
		return err
	}

	if err := o.deleteServices(ctx, component); err != nil {
		return err
	}
	return nil
}

func (o *oauthRedisResourceManager) deleteDeployment(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	deployments := &appsv1.DeploymentList{}
	if err := o.dynamicClient.List(ctx, deployments,
		client.InNamespace(o.rd.Namespace),
		client.MatchingLabels(radixlabels.ForAuxOAuthRedisComponent(o.rd.Spec.AppName, component)), //nolint:staticcheck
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

func (o *oauthRedisResourceManager) deleteServices(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	selector := labels.SelectorFromValidatedSet(radixlabels.ForAuxOAuthRedisComponent(o.rd.Spec.AppName, component)).String() //nolint:staticcheck
	services, err := o.kubeutil.ListServicesWithSelector(ctx, o.rd.Namespace, selector)
	if err != nil {
		return err
	}

	for _, service := range services {
		if err := o.kubeutil.KubeClient().CoreV1().Services(service.Namespace).Delete(ctx, service.Name, metav1.DeleteOptions{}); err != nil {
			return err
		}
	}
	return nil
}

func (o *oauthRedisResourceManager) createOrUpdateService(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	service := o.buildServiceSpec(component)
	return o.kubeutil.ApplyService(ctx, o.rd.Namespace, service)
}

func (o *oauthRedisResourceManager) buildServiceSpec(component v1.RadixCommonDeployComponent) *corev1.Service {
	serviceName := utils.GetAuxOAuthRedisServiceName(component.GetName())
	service := &corev1.Service{
		Name:            serviceName,
		OwnerReferences: []metav1.OwnerReference{getOwnerReferenceOfDeployment(o.rd)},
		Spec: corev1.ServiceSpec{
			Type:     corev1.ServiceTypeClusterIP,
			Selector: radixlabels.ForAuxOAuthRedisComponent(o.rd.Spec.AppName, component), //nolint:staticcheck
			Ports: []corev1.ServicePort{
				{
					Port:       v1.OAuthRedisPortNumber,
					TargetPort: intstr.FromInt32(v1.OAuthRedisPortNumber),
					Protocol:   corev1.ProtocolTCP,
				},
			},
		},
	}
	oauthutil.MergeAuxOAuthRedisComponentResourceLabels(service, o.rd.Spec.AppName, component) //nolint:staticcheck
	return service
}

func (o *oauthRedisResourceManager) createOrUpdateDeployment(ctx context.Context, component v1.RadixCommonDeployComponent) error {
	componentName := component.GetName()
	deploymentName := utils.GetAuxiliaryComponentDeploymentName(componentName, v1.OAuthRedisAuxiliaryComponentSuffix)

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
		if o.cfg.Common.ExternalRegistryAuthSecret != "" {
			imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: o.cfg.Common.ExternalRegistryAuthSecret})
		}

		podTemplate, err := kubemerge.MergePodTemplate(o.cfg.Runtime.Oauth2SessionStoreTemplate.Base, o.cfg.Runtime.Oauth2SessionStoreTemplate.Overlay, corev1.PodTemplateSpec{
			Labels: radixlabels.Merge(
				radixlabels.ForAuxOAuthRedisComponent(o.rd.Spec.AppName, component), //nolint:staticcheck
			),
			Spec: corev1.PodSpec{
				ImagePullSecrets: imagePullSecrets,
				Containers: []corev1.Container{
					{
						Name: SessionStoreContainerName,
						Env:  o.getEnvVars(component),
					},
				},
			},
		})
		if err != nil {
			return fmt.Errorf("failed to merge pod spec for oauth2 session store: %w", err)
		}

		oauthutil.MergeAuxOAuthRedisComponentResourceLabels(depl, o.rd.Spec.AppName, component) //nolint:staticcheck
		depl.Annotations = annotations.ForKubernetesDeploymentObservedGeneration(o.rd)
		depl.Spec.Replicas = new(replicas)
		depl.Spec.Selector = &metav1.LabelSelector{
			MatchLabels: radixlabels.ForAuxOAuthRedisComponent(o.rd.Spec.AppName, component), //nolint:staticcheck
		}
		depl.Spec.Template = podTemplate
		depl.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(o.rd, depl, o.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		o.logger.Info().Str("namespace", depl.Namespace).Str("deployment", depl.Name).Str("op", string(op)).Msg("reconcile oauth2 session store Deployment")
	}

	return nil
}
func (o *oauthRedisResourceManager) getEnvVars(component v1.RadixCommonDeployComponent) []corev1.EnvVar {
	var envVars []corev1.EnvVar
	if v, ok := component.GetEnvironmentVariables()[defaults.RadixRestartEnvironmentVariable]; ok {
		envVars = append(envVars, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: v})
	}
	secretName := utils.GetAuxiliaryComponentSecretName(component.GetName(), v1.OAuthProxyAuxiliaryComponentSuffix)
	return append(envVars, o.createEnvVarWithSecretRef(redisPasswordEnvironmentVariable, secretName, defaults.OAuthRedisPasswordKeyName))
}

func (o *oauthRedisResourceManager) createEnvVarWithSecretRef(envVarName, secretName, key string) corev1.EnvVar {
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
