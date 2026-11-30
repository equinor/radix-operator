package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestGetDesiredJobSchedulerDeployment_MergesJobSchedulerTemplate(t *testing.T) {
	_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)

	rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
	rd := &radixv1.RadixDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-rd", Namespace: "my-app-dev"},
		Spec:       radixv1.RadixDeploymentSpec{Environment: "dev"},
	}

	cfg := config.Config{
		Common: config.CommonConfig{ExternalRegistryAuthSecret: "reg-secret"},
		Runtime: config.RuntimeConfig{
			PipelineRunnerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"wrong-template": "pipeline-runner"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "radix-pipeline", Image: "pipeline:wrong"}},
					},
				},
			},
			JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"wrong-template": "job-aux"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: auxContainerName, Image: "aux:wrong"}},
					},
				},
			},
			JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"from-base": "yes"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:            schedulerContainerName,
							Image:           "scheduler:base",
							ImagePullPolicy: corev1.PullAlways,
						}},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"from-overlay": "yes"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:  schedulerContainerName,
							Image: "scheduler:overlay",
						}},
					},
				},
			},
		},
	}

	deploy := NewDeploymentSyncer(kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, nil, cfg).(*Deployment)

	t.Run("merges base, overlay and runtime fields", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{
			Name:          "my-job",
			SchedulerPort: new(int32(8080)),
		}

		got, err := deploy.getDesiredJobSchedulerDeployment(jobComp)
		require.NoError(t, err)

		assert.Equal(t, "my-job", got.Name)
		assert.Equal(t, "my-job", got.Labels[kube.RadixComponentLabel])
		assert.Equal(t, map[string]string{kube.RadixComponentLabel: "my-job"}, got.Spec.Selector.MatchLabels)

		podLabels := got.Spec.Template.Labels
		assert.Equal(t, "yes", podLabels["from-base"])
		assert.Equal(t, "yes", podLabels["from-overlay"])
		assert.NotContains(t, podLabels, "wrong-template")
		assert.Equal(t, "my-app", podLabels[kube.RadixAppLabel])
		assert.Equal(t, "my-job", podLabels[kube.RadixComponentLabel])
		assert.Equal(t, "true", podLabels[kube.RadixPodIsJobSchedulerLabel])

		assert.Equal(t, defaults.RadixJobSchedulerServiceName, got.Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, new(true), got.Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, []corev1.LocalObjectReference{{Name: "reg-secret"}}, got.Spec.Template.Spec.ImagePullSecrets)

		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		c := got.Spec.Template.Spec.Containers[0]
		assert.Equal(t, schedulerContainerName, c.Name)
		assert.Equal(t, "scheduler:overlay", c.Image)
		assert.Equal(t, corev1.PullAlways, c.ImagePullPolicy)
		assert.Equal(t, []corev1.ContainerPort{{Name: defaults.RadixJobSchedulerPortName, ContainerPort: 8080}}, c.Ports)
	})

	t.Run("handles nil and zero SchedulerPort without panicking", func(t *testing.T) {
		for _, port := range []*int32{nil, new(int32(0))} {
			jobComp := radixv1.RadixDeployJobComponent{Name: "my-job", SchedulerPort: port}
			got, err := deploy.getDesiredJobSchedulerDeployment(jobComp)
			require.NoError(t, err)
			require.Len(t, got.Spec.Template.Spec.Containers, 1)
			assert.Empty(t, got.Spec.Template.Spec.Containers[0].Ports)
		}
	})
}

func TestGetCurrentAndDesiredJobAuxDeployment_MergesJobAuxTemplate(t *testing.T) {
	_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)

	rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
	rd := &radixv1.RadixDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-rd", Namespace: "my-app-dev"},
		Spec:       radixv1.RadixDeploymentSpec{Environment: "dev"},
	}

	cfg := config.Config{
		Common: config.CommonConfig{ExternalRegistryAuthSecret: "reg-secret"},
		Runtime: config.RuntimeConfig{
			PipelineRunnerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"wrong-template": "pipeline-runner"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: "radix-pipeline", Image: "pipeline:wrong"}},
					},
				},
			},
			JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"wrong-template": "job-scheduler"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: schedulerContainerName, Image: "scheduler:wrong"}},
					},
				},
			},
			JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"from-base": "yes"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:            auxContainerName,
							Image:           "aux:base",
							ImagePullPolicy: corev1.PullIfNotPresent,
						}},
					},
				},
				Overlay: corev1.PodTemplateSpec{
					ObjectMeta: metav1.ObjectMeta{Labels: map[string]string{"from-overlay": "yes"}},
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{
							Name:  auxContainerName,
							Image: "aux:overlay",
						}},
					},
				},
			},
		},
	}

	deploy := NewDeploymentSyncer(kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, nil, cfg).(*Deployment)
	jobComp := radixv1.RadixDeployJobComponent{Name: "my-job"}

	current, desired, err := deploy.getCurrentAndDesiredJobAuxDeployment(context.Background(), jobComp, nil, nil)
	require.NoError(t, err)
	assert.Nil(t, current)
	require.NotNil(t, desired)

	podLabels := desired.Spec.Template.Labels
	assert.Equal(t, "yes", podLabels["from-base"])
	assert.Equal(t, "yes", podLabels["from-overlay"])
	assert.NotContains(t, podLabels, "wrong-template")
	assert.Equal(t, "true", podLabels[kube.RadixPodIsJobAuxObjectLabel])

	assert.Equal(t, defaultServiceAccountName, desired.Spec.Template.Spec.ServiceAccountName)
	assert.Equal(t, new(false), desired.Spec.Template.Spec.AutomountServiceAccountToken)

	require.Len(t, desired.Spec.Template.Spec.Containers, 1)
	c := desired.Spec.Template.Spec.Containers[0]
	assert.Equal(t, auxContainerName, c.Name)
	assert.Equal(t, "aux:overlay", c.Image)
	assert.Equal(t, corev1.PullIfNotPresent, c.ImagePullPolicy)
}
