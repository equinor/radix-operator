package deployment

import (
	"context"
	"fmt"
	"slices"
	"strconv"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/equinor/radix-operator/pkg/apis/utils/labels"
	kedav1 "github.com/kedacore/keda/v2/apis/keda/v1alpha1"
	"github.com/rs/zerolog/log"
	appsv1 "k8s.io/api/apps/v1"
	autoscalingv2 "k8s.io/api/autoscaling/v2"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
	"sigs.k8s.io/controller-runtime/pkg/controller/controllerutil"
)

func (deploy *Deployment) createOrUpdateScaledObject(ctx context.Context, deployComponent radixv1.RadixCommonDeployComponent) error {
	namespace := deploy.radixDeployment.Namespace
	componentName := deployComponent.GetName()

	if deployComponent.GetReplicasOverride() != nil {
		log.Ctx(ctx).Debug().Msgf("Skip creating ScaledObject %s in namespace %s: manuall override is set", componentName, namespace)
		return nil
	}

	// Check if scaler config exists
	horizontalScaling := deployComponent.GetHorizontalScaling().NormalizeConfig()
	if horizontalScaling == nil {
		log.Ctx(ctx).Debug().Msgf("Skip creating ScaledObject %s in namespace %s: no HorizontalScaling config exists", componentName, namespace)
		return nil
	}

	if isComponentStopped(deployComponent) {
		return nil
	}

	auths := deploy.getTriggerAuths(componentName, horizontalScaling)
	for _, desiredAuth := range auths {
		auth := &kedav1.TriggerAuthentication{
			Name:      desiredAuth.Name,
			Namespace: namespace,
		}
		op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, auth, func() error {
			auth.Labels = labels.Merge(auth.Labels, desiredAuth.Labels)
			auth.Spec = desiredAuth.Spec
			auth.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
			return controllerutil.SetControllerReference(deploy.radixDeployment, auth, deploy.dynamicClient.Scheme())
		})
		if err != nil {
			return err
		}
		if op != controllerutil.OperationResultNone {
			log.Ctx(ctx).Info().Str("namespace", auth.Namespace).Str("triggerauthentication", auth.Name).Str("op", string(op)).Msg("reconcile TriggerAuthentication")
		}
	}

	scaler := &kedav1.ScaledObject{
		Name:      componentName,
		Namespace: namespace,
	}
	op, err := controllerutil.CreateOrUpdate(ctx, deploy.dynamicClient, scaler, func() error {
		scaler.Labels = labels.Merge(scaler.Labels, map[string]string{
			kube.RadixAppLabel:       deploy.radixDeployment.Spec.AppName, //nolint:staticcheck
			kube.RadixComponentLabel: componentName,
		})
		scaler.Spec = kedav1.ScaledObjectSpec{
			MinReplicaCount: horizontalScaling.MinReplicas,
			MaxReplicaCount: new(horizontalScaling.MaxReplicas),
			PollingInterval: horizontalScaling.PollingInterval,
			CooldownPeriod:  horizontalScaling.CooldownPeriod,
			Advanced:        &kedav1.AdvancedConfig{RestoreToOriginalReplicaCount: false},
			ScaleTargetRef: &kedav1.ScaleTarget{
				Kind:       "Deployment",
				Name:       componentName,
				APIVersion: appsv1.SchemeGroupVersion.Identifier(),
			},
			Triggers: getScalingTriggers(componentName, horizontalScaling),
		}
		scaler.ObjectMeta.OwnerReferences = []metav1.OwnerReference{}
		return controllerutil.SetControllerReference(deploy.radixDeployment, scaler, deploy.dynamicClient.Scheme())
	})
	if err != nil {
		return err
	}
	if op != controllerutil.OperationResultNone {
		log.Ctx(ctx).Info().Str("namespace", scaler.Namespace).Str("scaledobject", scaler.Name).Str("op", string(op)).Msg("reconcile ScaledObject")
	}
	return nil
}

func (deploy *Deployment) garbageCollectDeprecatedHPAs(ctx context.Context) error {
	namespace := deploy.radixDeployment.GetNamespace()
	hpas := &autoscalingv2.HorizontalPodAutoscalerList{}
	if err := deploy.dynamicClient.List(ctx, hpas,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForApplicationName(deploy.registration.Name)),
	); err != nil {
		return err
	}

	for _, hpa := range hpas.Items {
		// If owner reference is *not* RadixDeployment, skip deleting it
		if len(hpa.OwnerReferences) == 0 {
			continue
		}
		if owner := hpa.OwnerReferences[0]; owner.Kind != radixv1.KindRadixDeployment {
			continue
		}

		if err := deploy.dynamicClient.Delete(ctx, &hpa); client.IgnoreNotFound(err) != nil {
			return err
		}
	}

	return nil
}

func (deploy *Deployment) garbageCollectScalersNoLongerInSpec(ctx context.Context) error {
	namespace := deploy.radixDeployment.GetNamespace()
	scalers := &kedav1.ScaledObjectList{}
	if err := deploy.dynamicClient.List(ctx, scalers, client.InNamespace(namespace)); err != nil {
		return err
	}

	for _, scaler := range scalers.Items {
		componentName, ok := RadixComponentNameFromComponentLabel(&scaler)
		if !ok {
			continue
		}

		if !componentName.ExistInDeploymentSpecComponentList(deploy.radixDeployment) {
			if err := deploy.dynamicClient.Delete(ctx, &scaler); client.IgnoreNotFound(err) != nil {
				return err
			}
		}
	}

	return nil
}

func (deploy *Deployment) garbageCollectTriggerAuthsNoLongerInSpec(ctx context.Context) error {
	namespace := deploy.radixDeployment.GetNamespace()

	for _, component := range deploy.radixDeployment.Spec.Components {
		horizontalScaling := component.HorizontalScaling.NormalizeConfig()
		targetAuths := deploy.getTriggerAuths(component.Name, horizontalScaling)
		currentAuths := &kedav1.TriggerAuthenticationList{}
		if err := deploy.dynamicClient.List(ctx, currentAuths,
			client.InNamespace(namespace),
			client.MatchingLabels(labels.ForComponentName(component.Name)),
		); err != nil {
			return err
		}

		for _, currentAuth := range currentAuths.Items {
			_, ok := RadixComponentNameFromComponentLabel(&currentAuth)
			if !ok {
				continue
			}

			found := slices.ContainsFunc(targetAuths, func(item kedav1.TriggerAuthentication) bool {
				return item.Name == currentAuth.Name
			})

			if !found {
				if err := deploy.dynamicClient.Delete(ctx, &currentAuth); client.IgnoreNotFound(err) != nil {
					return err
				}
			}
		}
	}

	return nil
}

func getScalingTriggers(componentName string, config *radixv1.RadixHorizontalScaling) []kedav1.ScaleTriggers {
	var triggers []kedav1.ScaleTriggers

	if config == nil {
		return triggers
	}

	for _, trigger := range config.Triggers {
		switch {
		case trigger.Cpu != nil:
			triggers = append(triggers, getCpuTrigger(trigger))
		case trigger.Memory != nil:
			triggers = append(triggers, getMemoryTrigger(trigger))
		case trigger.Cron != nil:
			triggers = append(triggers, getCronTrigger(trigger))
		case trigger.AzureServiceBus != nil:
			triggers = append(triggers, getAzureServiceBus(componentName, trigger))
		case trigger.AzureEventHub != nil:
			triggers = append(triggers, getAzureEventHub(componentName, trigger))
		}
	}
	return triggers
}

func getCpuTrigger(trigger radixv1.RadixHorizontalScalingTrigger) kedav1.ScaleTriggers {
	return kedav1.ScaleTriggers{
		Name:       trigger.Name,
		Type:       trigger.Type(),
		MetricType: autoscalingv2.UtilizationMetricType,
		Metadata: map[string]string{
			"value": strconv.Itoa(trigger.Cpu.Value),
		},
	}
}

func getMemoryTrigger(trigger radixv1.RadixHorizontalScalingTrigger) kedav1.ScaleTriggers {
	return kedav1.ScaleTriggers{
		Name:       trigger.Name,
		Type:       trigger.Type(),
		MetricType: autoscalingv2.UtilizationMetricType,
		Metadata: map[string]string{
			"value": strconv.Itoa(trigger.Memory.Value),
		},
	}
}

func getCronTrigger(trigger radixv1.RadixHorizontalScalingTrigger) kedav1.ScaleTriggers {
	return kedav1.ScaleTriggers{
		Name: trigger.Name,
		Type: trigger.Type(),
		Metadata: map[string]string{
			"start":           trigger.Cron.Start,
			"end":             trigger.Cron.End,
			"timezone":        trigger.Cron.Timezone,
			"desiredReplicas": strconv.Itoa(trigger.Cron.DesiredReplicas),
		},
	}
}

func getAzureServiceBus(componentName string, trigger radixv1.RadixHorizontalScalingTrigger) kedav1.ScaleTriggers {
	metadata := map[string]string{}

	scaleTriggers := kedav1.ScaleTriggers{
		Name: trigger.Name,
		Type: trigger.Type(),
	}

	if auth := trigger.AzureServiceBus.Authentication.Identity.Azure; auth.ClientId != "" {
		scaleTriggers.AuthenticationRef = &kedav1.AuthenticationRef{
			Name: utils.GetTriggerAuthenticationName(componentName, trigger.Name),
			Kind: "TriggerAuthentication",
		}
	} else {
		if trigger.AzureServiceBus.ConnectionFromEnv != "" {
			metadata["connectionFromEnv"] = trigger.AzureServiceBus.ConnectionFromEnv
		}
	}

	if trigger.AzureServiceBus.Namespace != "" {
		metadata["namespace"] = trigger.AzureServiceBus.Namespace
	}
	if trigger.AzureServiceBus.QueueName != "" {
		metadata["queueName"] = trigger.AzureServiceBus.QueueName
	}
	if trigger.AzureServiceBus.TopicName != "" {
		metadata["topicName"] = trigger.AzureServiceBus.TopicName
	}
	if trigger.AzureServiceBus.SubscriptionName != "" {
		metadata["subscriptionName"] = trigger.AzureServiceBus.SubscriptionName
	}
	if trigger.AzureServiceBus.MessageCount != nil {
		metadata["messageCount"] = strconv.Itoa(*trigger.AzureServiceBus.MessageCount)
	}
	if trigger.AzureServiceBus.ActivationMessageCount != nil {
		metadata["activationMessageCount"] = strconv.Itoa(*trigger.AzureServiceBus.ActivationMessageCount)
	}
	scaleTriggers.Metadata = metadata
	return scaleTriggers
}

func getAzureEventHub(componentName string, trigger radixv1.RadixHorizontalScalingTrigger) kedav1.ScaleTriggers {
	metadata := map[string]string{}

	scaleTriggers := kedav1.ScaleTriggers{
		Name: trigger.Name,
		Type: trigger.Type(),
	}

	if auth := trigger.AzureEventHub.Authentication; auth != nil && (*auth).Identity.Azure.ClientId != "" {
		scaleTriggers.AuthenticationRef = &kedav1.AuthenticationRef{
			Name: utils.GetTriggerAuthenticationName(componentName, trigger.Name),
			Kind: "TriggerAuthentication",
		}
		if trigger.AzureEventHub.EventHubNamespace != "" {
			metadata["eventHubNamespace"] = trigger.AzureEventHub.EventHubNamespace
		} else if trigger.AzureEventHub.EventHubNamespaceFromEnv != "" {
			metadata["eventHubNamespaceFromEnv"] = trigger.AzureEventHub.EventHubNamespaceFromEnv
		}
		if trigger.AzureEventHub.StorageAccount != "" {
			metadata["storageAccountName"] = trigger.AzureEventHub.StorageAccount
		}
	} else {
		if trigger.AzureEventHub.EventHubConnectionFromEnv != "" {
			metadata["connectionFromEnv"] = trigger.AzureEventHub.EventHubConnectionFromEnv
		}
		if trigger.AzureEventHub.StorageConnectionFromEnv != "" {
			metadata["storageConnectionFromEnv"] = trigger.AzureEventHub.StorageConnectionFromEnv
		}
	}

	// Required when used Workload Identity or when EventHub Connection string has no suffix EntityPath=eventhub-name
	if trigger.AzureEventHub.EventHubName != "" {
		metadata["eventHubName"] = trigger.AzureEventHub.EventHubName
	} else if trigger.AzureEventHub.EventHubNameFromEnv != "" {
		metadata["eventHubNameFromEnv"] = trigger.AzureEventHub.EventHubNameFromEnv
	}

	if trigger.AzureEventHub.ConsumerGroup != "" {
		metadata["consumerGroup"] = trigger.AzureEventHub.ConsumerGroup
	}

	if messageCount := trigger.AzureEventHub.UnprocessedEventThreshold; messageCount != nil {
		metadata["unprocessedEventThreshold"] = strconv.Itoa(*messageCount)
	}
	if trigger.AzureEventHub.ActivationUnprocessedEventThreshold != nil {
		metadata["activationUnprocessedEventThreshold"] = strconv.Itoa(*trigger.AzureEventHub.ActivationUnprocessedEventThreshold)
	}

	checkpointStrategy := getAzureEventHubCheckpointStrategy(trigger)
	metadata["checkpointStrategy"] = string(checkpointStrategy)

	metadata["blobContainer"] = trigger.AzureEventHub.Container
	// With Azure Functions checkpointStrategy the Container is automatically set or overridden as azure-webjobs-eventhub.
	if checkpointStrategy == radixv1.AzureEventHubTriggerCheckpointStrategyAzureFunction {
		metadata["blobContainer"] = "azure-webjobs-eventhub"
	}

	scaleTriggers.Metadata = metadata
	return scaleTriggers
}

func getAzureEventHubCheckpointStrategy(trigger radixv1.RadixHorizontalScalingTrigger) radixv1.AzureEventHubTriggerCheckpointStrategy {
	if trigger.AzureEventHub.CheckpointStrategy == "" {
		return radixv1.AzureEventHubTriggerCheckpointStrategyBlobMetadata
	}
	return trigger.AzureEventHub.CheckpointStrategy
}

func (deploy *Deployment) getTriggerAuths(componentName string, config *radixv1.RadixHorizontalScaling) []kedav1.TriggerAuthentication {
	var auths []kedav1.TriggerAuthentication

	if config == nil {
		return auths
	}

	for _, trigger := range config.Triggers {
		switch {
		case trigger.AzureServiceBus != nil:
			if auth := trigger.AzureServiceBus.Authentication; auth.Identity.Azure.ClientId != "" {
				auths = append(auths, deploy.getTriggerAuthentication(componentName, trigger.Name, trigger.AzureServiceBus.Authentication))
			}
		case trigger.AzureEventHub != nil:
			if auth := trigger.AzureEventHub.Authentication; auth != nil {
				auths = append(auths, deploy.getTriggerAuthentication(componentName, trigger.Name, *auth))
			}
		}
	}

	return auths
}

func (deploy *Deployment) getTriggerAuthentication(componentName, triggerName string, authentication radixv1.RadixHorizontalScalingAuthentication) kedav1.TriggerAuthentication {
	return kedav1.TriggerAuthentication{
		Name: utils.GetTriggerAuthenticationName(componentName, triggerName),
		Labels: map[string]string{
			kube.RadixAppLabel:       deploy.radixDeployment.Spec.AppName, //nolint:staticcheck
			kube.RadixComponentLabel: componentName,
			kube.RadixTriggerLabel:   triggerName,
		},
		OwnerReferences: []metav1.OwnerReference{
			getOwnerReferenceOfDeployment(deploy.radixDeployment),
		},
		Spec: kedav1.TriggerAuthenticationSpec{
			PodIdentity: &kedav1.AuthPodIdentity{
				Provider:   "azure-workload",
				IdentityID: &authentication.Identity.Azure.ClientId,
			},
		},
	}
}

func (deploy *Deployment) deleteScaledObjectIfExists(ctx context.Context, componentName string) error {
	namespace := deploy.radixDeployment.GetNamespace()

	scalers := &kedav1.ScaledObjectList{}
	if err := deploy.dynamicClient.List(ctx, scalers,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForComponentName(componentName)),
	); err != nil {
		return fmt.Errorf("failed to list ScaledObject: %w", err)
	}

	for _, scaler := range scalers.Items {
		if err := deploy.dynamicClient.Delete(ctx, &scaler); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("failed to delete existing ScaledObject: %w", err)
		}
	}
	return nil
}

func (deploy *Deployment) deleteTargetAuthenticationIfExists(ctx context.Context, componentName string) error {
	namespace := deploy.radixDeployment.GetNamespace()

	auths := &kedav1.TriggerAuthenticationList{}
	if err := deploy.dynamicClient.List(ctx, auths,
		client.InNamespace(namespace),
		client.MatchingLabels(labels.ForComponentName(componentName)),
	); err != nil {
		return fmt.Errorf("failed to list TargetAuthentication: %w", err)
	}

	for _, auth := range auths.Items {
		if err := deploy.dynamicClient.Delete(ctx, &auth); client.IgnoreNotFound(err) != nil {
			return fmt.Errorf("failed to delete existing TargetAuthentication: %w", err)
		}
	}

	return nil
}
