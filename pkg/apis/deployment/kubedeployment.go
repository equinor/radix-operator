package deployment

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/securitycontext"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	operatorUtils "github.com/equinor/radix-operator/pkg/apis/utils"
	radixannotations "github.com/equinor/radix-operator/pkg/apis/utils/annotations"
	"github.com/equinor/radix-operator/pkg/apis/utils/kubemerge"
	radixlabels "github.com/equinor/radix-operator/pkg/apis/utils/labels"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	corev1 "k8s.io/api/core/v1"
	k8sErrors "k8s.io/apimachinery/pkg/api/errors"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
)

func (deploy *Deployment) reconcileDeployComponent(ctx context.Context, deployComponent v1.RadixCommonDeployComponent, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) error {
	namespace := deploy.radixDeployment.Namespace
	currentDeployment, desiredDeployment, err := deploy.getCurrentAndDesiredDeployment(ctx, namespace, deployComponent, volumes, volumeMounts)
	if err != nil {
		return err
	}

	// If component has manual override or HorizontalScaling is nil then delete hpa if exists before updating deployment
	if deployComponent.GetReplicasOverride() != nil || deployComponent.GetHorizontalScaling() == nil {
		if err = deploy.deleteScaledObjectIfExists(ctx, deployComponent.GetName()); err != nil {
			return err
		}
		if err = deploy.deleteTargetAuthenticationIfExists(ctx, deployComponent.GetName()); err != nil {
			return err
		}
	}
	return deploy.kubeutil.ApplyDeployment(ctx, namespace, currentDeployment, desiredDeployment)
}

func (deploy *Deployment) getCurrentAndDesiredDeployment(ctx context.Context, namespace string, deployComponent v1.RadixCommonDeployComponent, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) (*appsv1.Deployment, *appsv1.Deployment, error) {
	currentDeployment, desiredDeployment, err := deploy.getDesiredDeployment(ctx, namespace, deployComponent, volumes, volumeMounts)
	if err != nil {
		return nil, nil, err
	}
	return currentDeployment, desiredDeployment, err
}

func (deploy *Deployment) getDesiredDeployment(ctx context.Context, namespace string, deployComponent v1.RadixCommonDeployComponent, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) (*appsv1.Deployment, *appsv1.Deployment, error) {
	currentDeployment, err := deploy.kubeutil.GetDeployment(ctx, namespace, deployComponent.GetName())

	if err == nil && currentDeployment != nil {
		desiredDeployment, err := deploy.getDesiredUpdatedDeploymentConfig(ctx, deployComponent, currentDeployment, volumes, volumeMounts)
		if err != nil {
			return nil, nil, err
		}
		log.Ctx(ctx).Debug().Msgf("Deployment object %s already exists in namespace %s, updating the object now", currentDeployment.GetName(), namespace)
		return currentDeployment, desiredDeployment, nil
	}

	if !k8sErrors.IsNotFound(err) {
		return nil, nil, err
	}

	desiredDeployment, err := deploy.getDesiredCreatedDeploymentConfig(ctx, deployComponent, volumes, volumeMounts)
	if err != nil {
		return nil, nil, err
	}
	log.Ctx(ctx).Debug().Msgf("Creating Deployment: %s in namespace %s", desiredDeployment.Name, namespace)
	return currentDeployment, desiredDeployment, nil
}

func (deploy *Deployment) getDesiredCreatedDeploymentConfig(ctx context.Context, deployComponent v1.RadixCommonDeployComponent, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) (*appsv1.Deployment, error) {
	appName := deploy.radixDeployment.Spec.AppName //nolint:staticcheck
	log.Ctx(ctx).Debug().Msgf("Get desired created deployment config for application: %s.", appName)

	runtime := deployComponent.GetRuntime()
	runtimeTemplate, err := deploy.cfg.Runtime.ResolveTemplate(runtime, config.ComponentTemplateSelector(), deployComponent.GetName())
	if err != nil {
		return nil, err
	}
	resources, err := utils.GetResourceRequirements(deploy.cfg, deployComponent)
	if err != nil {
		return nil, err
	}

	options := []securitycontext.ContainerOption{
		securitycontext.WithContainerSeccompProfileType(corev1.SeccompProfileTypeRuntimeDefault),
		securitycontext.WithReadOnlyRootFileSystem(deployComponent.GetReadOnlyFileSystem()),
	}

	if runAsUser := deployComponent.GetRunAsUser(); runAsUser != nil {
		options = append(options, securitycontext.WithContainerRunAsUser(*runAsUser))
	}
	containerSecurityCtx := securitycontext.Container(options...)

	environmentVariables, err := GetEnvironmentVariablesForRadixOperator(ctx, deploy.kubeutil, deploy.cfg, appName, deploy.radixDeployment, deployComponent)
	if err != nil {
		return nil, err
	}

	podTemplate, err := kubemerge.MergePodTemplate(runtimeTemplate, corev1.PodTemplateSpec{
		Labels:      deploy.getDeploymentPodLabels(deployComponent),
		Annotations: deploy.getDeploymentPodAnnotations(deployComponent),
		Spec: corev1.PodSpec{
			Containers: []corev1.Container{
				{
					Name:            deployComponent.GetName(),
					Image:           deployComponent.GetImage(),
					ImagePullPolicy: corev1.PullAlways,
					Env:             environmentVariables,
					Ports:           getContainerPorts(deployComponent),
					VolumeMounts:    volumeMounts,
					SecurityContext: containerSecurityCtx,
					Resources:       resources,
					Command:         deployComponent.GetCommand(),
					Args:            deployComponent.GetArgs(),
				},
			},
			ImagePullSecrets:             deploy.getDeploymentPodImagePullSecrets(),
			Affinity:                     utils.GetAffinityForDeployComponent(ctx, deployComponent, appName, deployComponent.GetName()),
			Tolerations:                  utils.GetDeploymentPodSpecTolerations(deployComponent),
			ServiceAccountName:           GetComponentServiceAccountName(deployComponent),
			AutomountServiceAccountToken: new(false),
			SecurityContext:              securitycontext.Pod(securitycontext.WithPodSeccompProfile(corev1.SeccompProfileTypeRuntimeDefault)),
			Volumes:                      volumes,
		},
	})
	if err != nil {
		return nil, fmt.Errorf("failed to merge pod spec for component deployment %s: %w", deployComponent.GetName(), err)
	}
	operatorUtils.SanitizePodResources(&podTemplate.Spec)
	//Sanitize ReadinessProbes:
	if hc := deployComponent.GetHealthChecks(); hc != nil {
		podTemplate.Spec.Containers[0].ReadinessProbe = hc.ReadinessProbe.MapToCoreProbe()
		podTemplate.Spec.Containers[0].LivenessProbe = hc.LivenessProbe.MapToCoreProbe()
		podTemplate.Spec.Containers[0].StartupProbe = hc.StartupProbe.MapToCoreProbe()
	} else {
		readinessProbe := getDefaultReadinessProbeForComponent(deploy.cfg, deployComponent)
		podTemplate.Spec.Containers[0].ReadinessProbe = readinessProbe
		podTemplate.Spec.Containers[0].LivenessProbe = nil
		podTemplate.Spec.Containers[0].StartupProbe = nil
	}

	desiredDeployment := &appsv1.Deployment{
		Name:            deployComponent.GetName(),
		Labels:          deploy.getDeploymentLabels(deployComponent),
		Annotations:     deploy.getDeploymentAnnotations(),
		OwnerReferences: []metav1.OwnerReference{getOwnerReferenceOfDeployment(deploy.radixDeployment)},
		Spec: appsv1.DeploymentSpec{
			Replicas:             new(getDeployComponentReplicas(deployComponent)),
			RevisionHistoryLimit: getRevisionHistoryLimit(deployComponent),
			Strategy:             getDeploymentStrategy(deploy.cfg),

			Selector: &metav1.LabelSelector{
				MatchLabels: radixlabels.ForComponentName(deployComponent.GetName()),
			},
			Template: corev1.PodTemplateSpec{
				ObjectMeta: metav1.ObjectMeta{Labels: make(map[string]string), Annotations: make(map[string]string)},
				Spec:       corev1.PodSpec{Containers: []corev1.Container{{Name: deployComponent.GetName()}}},
			},
		},
	}

	return desiredDeployment, err
}

func (deploy *Deployment) getDesiredUpdatedDeploymentConfig(ctx context.Context, deployComponent v1.RadixCommonDeployComponent, currentDeployment *appsv1.Deployment, volumes []corev1.Volume, volumeMounts []corev1.VolumeMount) (*appsv1.Deployment, error) {
	log.Ctx(ctx).Debug().Msgf("Get desired updated deployment config for application: %s.", deploy.radixDeployment.Spec.AppName) //nolint:staticcheck

	desiredDeployment := currentDeployment.DeepCopy()
	err := deploy.setDesiredDeploymentProperties(ctx, deployComponent, desiredDeployment, volumes, volumeMounts)

	// When HPA is enabled for a component, the HPA controller will scale the Deployment up/down by changing Replicas
	// We must keep this value as long as replicas >= 0.
	// Current replicas will be 0 if the component was previously stopped (replicas set explicitly to 0)
	// Do not override replicas if override is set
	hs := deployComponent.GetHorizontalScaling()
	override := deployComponent.GetReplicasOverride()
	if hs != nil && override == nil {
		if replicas := currentDeployment.Spec.Replicas; replicas != nil && *replicas > 0 {
			desiredDeployment.Spec.Replicas = currentDeployment.Spec.Replicas
		}
	}

	return desiredDeployment, err
}

func (deploy *Deployment) getDeploymentPodLabels(deployComponent v1.RadixCommonDeployComponent) map[string]string {
	commitID := getDeployComponentCommitId(deployComponent)
	lbs := radixlabels.Merge(
		radixlabels.ForApplicationName(deploy.radixDeployment.Spec.AppName), //nolint:staticcheck
		radixlabels.ForApplicationID(deploy.registration.Spec.AppID),
		radixlabels.ForComponentName(deployComponent.GetName()),
		radixlabels.ForCommitId(commitID),
		radixlabels.ForPodWithRadixIdentity(deployComponent.GetIdentity()),
	)

	return lbs
}

func (deploy *Deployment) getDeploymentPodAnnotations(deployComponent v1.RadixCommonDeployComponent) map[string]string {
	branch, _ := deploy.getRadixBranchAndCommitId()
	annotations := radixannotations.ForRadixBranch(branch)

	if deployComponent.IsAlwaysPullImageOnDeploy() {
		annotations = radixlabels.Merge(annotations, radixannotations.ForRadixDeploymentName(deploy.radixDeployment.Name))
	}

	return annotations
}

func (deploy *Deployment) getDeploymentPodImagePullSecrets() []corev1.LocalObjectReference {
	imagePullSecrets := deploy.radixDeployment.Spec.ImagePullSecrets
	if deploy.cfg.Common.ExternalRegistryAuthSecret != "" {
		imagePullSecrets = append(imagePullSecrets, corev1.LocalObjectReference{Name: deploy.cfg.Common.ExternalRegistryAuthSecret})
	}
	return imagePullSecrets
}

func (deploy *Deployment) getDeploymentLabels(deployComponent v1.RadixCommonDeployComponent) map[string]string {
	commitID := getDeployComponentCommitId(deployComponent)
	return radixlabels.Merge(
		radixlabels.ForApplicationName(deploy.radixDeployment.Spec.AppName), //nolint:staticcheck
		radixlabels.ForComponentName(deployComponent.GetName()),
		radixlabels.ForComponentType(deployComponent.GetType()),
		radixlabels.ForCommitId(commitID),
	)
}

func getDeployComponentCommitId(deployComponent v1.RadixCommonDeployComponent) string {
	return deployComponent.GetEnvironmentVariables()[defaults.RadixCommitHashEnvironmentVariable]
}

func (deploy *Deployment) getDeploymentAnnotations() map[string]string {
	branch, _ := deploy.getRadixBranchAndCommitId()
	return radixannotations.Merge(
		radixannotations.ForRadixBranch(branch),
		radixannotations.ForKubernetesDeploymentObservedGeneration(deploy.radixDeployment),
	)
}

func (deploy *Deployment) getRadixBranchAndCommitId() (string, string) {
	const branchKey, commitIDKey = "radix-branch", "radix-commit"
	rdLabels := deploy.radixDeployment.Labels
	var branch, commitID string
	if branchVal, exists := rdLabels[branchKey]; exists {
		branch = branchVal
	}
	if commitIDVal, exists := rdLabels[commitIDKey]; exists {
		commitID = commitIDVal
	}
	return branch, commitID
}

func isComponentStopped(deployComponent v1.RadixCommonDeployComponent) bool {
	replicas := deployComponent.GetReplicasOverride()
	return replicas != nil && *replicas == 0
}

func getDeployComponentReplicas(deployComponent v1.RadixCommonDeployComponent) int32 {
	if override := deployComponent.GetReplicasOverride(); override != nil {
		return int32(*override)
	}

	componentReplicas := defaults.DefaultReplicas
	if replicas := deployComponent.GetReplicas(); replicas != nil {
		componentReplicas = int32(*replicas)
	}

	if hs := deployComponent.GetHorizontalScaling(); hs != nil {
		if hs.MinReplicas != nil && *hs.MinReplicas > componentReplicas {
			return *hs.MinReplicas
		}
		if hs.MaxReplicas < componentReplicas {
			return hs.MaxReplicas
		}
	}

	return componentReplicas
}

func getRevisionHistoryLimit(deployComponent v1.RadixCommonDeployComponent) *int32 {
	if len(deployComponent.GetSecretRefs().AzureKeyVaults) > 0 {
		return new(int32(0))
	}
	return new(int32(10))
}

func getDeploymentStrategy(cfg config.Config) appsv1.DeploymentStrategy {
	return appsv1.DeploymentStrategy{
		Type: appsv1.RollingUpdateDeploymentStrategyType,
		RollingUpdate: &appsv1.RollingUpdateDeployment{
			MaxUnavailable: &intstr.IntOrString{
				Type:   intstr.String,
				StrVal: cfg.Operator.DefaultRollingUpdateMaxUnavailable,
			},
			MaxSurge: &intstr.IntOrString{
				Type:   intstr.String,
				StrVal: cfg.Operator.DefaultRollingUpdateMaxSurge,
			},
		},
	}
}

func (deploy *Deployment) garbageCollectDeploymentsNoLongerInSpec(ctx context.Context) error {
	deployments, err := deploy.kubeutil.ListDeployments(ctx, deploy.radixDeployment.GetNamespace())
	if err != nil {
		return err
	}

	for _, deployment := range deployments {
		componentName, ok := RadixComponentNameFromComponentLabel(deployment)
		if !ok {
			continue
		}

		if deploy.isEligibleForGarbageCollectComponent(componentName, deployment) {
			propagationPolicy := metav1.DeletePropagationForeground
			deleteOption := metav1.DeleteOptions{
				PropagationPolicy: &propagationPolicy,
			}
			err = deploy.kubeclient.AppsV1().Deployments(deploy.radixDeployment.GetNamespace()).Delete(ctx, deployment.Name, deleteOption)
			if err != nil {
				return err
			}
		}
	}

	return nil
}

func (deploy *Deployment) isEligibleForGarbageCollectComponent(componentName RadixComponentName, deployment *appsv1.Deployment) bool {
	if !componentName.ExistInDeploymentSpec(deploy.radixDeployment) {
		return true
	}
	var componentType v1.RadixComponentType
	// If component type label is not set on the deployment, we default to "component"
	if componentTypeString, ok := deployment.Labels[kube.RadixComponentTypeLabel]; !ok {
		componentType = v1.RadixComponentTypeComponent
	} else {
		componentType = v1.RadixComponentType(componentTypeString)
	}

	commonComponent := componentName.GetCommonDeployComponent(deploy.radixDeployment)
	// Garbage collect if component type has changed.
	return componentType != commonComponent.GetType()
}

func getDefaultReadinessProbeForComponent(cfg config.Config, component v1.RadixCommonDeployComponent) *corev1.Probe {
	if len(component.GetPorts()) == 0 {
		return nil
	}

	return getReadinessProbeWithDefaultsFromEnv(cfg, component.GetPorts()[0].Port)
}

func getReadinessProbeWithDefaultsFromEnv(cfg config.Config, componentPort int32) *corev1.Probe {
	return &corev1.Probe{
		TCPSocket: &corev1.TCPSocketAction{
			Port: intstr.IntOrString{
				IntVal: componentPort,
			},
		},
		InitialDelaySeconds: cfg.Operator.ReadinessProbeInitialDelaySeconds,
		PeriodSeconds:       cfg.Operator.ReadinessProbePeriodSeconds,
		TimeoutSeconds:      1,
		FailureThreshold:    3,
		SuccessThreshold:    1,
	}
}

func getContainerPorts(deployComponent v1.RadixCommonDeployComponent) []corev1.ContainerPort {
	componentPorts := deployComponent.GetPorts()
	var ports []corev1.ContainerPort
	for _, v := range componentPorts {
		containerPort := corev1.ContainerPort{
			Name:          v.Name,
			ContainerPort: v.Port,
			Protocol:      corev1.ProtocolTCP,
		}
		ports = append(ports, containerPort)
	}
	return ports
}
