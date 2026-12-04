package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/config"
	"github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/equinor/radix-operator/pkg/apis/kube"
	radixv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	monitoringv1 "github.com/prometheus-operator/prometheus-operator/pkg/apis/monitoring/v1"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
	"k8s.io/apimachinery/pkg/util/intstr"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func TestGetDesiredJobSchedulerDeployment_MergesJobSchedulerTemplate(t *testing.T) {
	_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)

	rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
	rd := &radixv1.RadixDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-rd", Namespace: "my-app-dev"},
		Spec:       radixv1.RadixDeploymentSpec{Environment: "dev"},
	}

	cfg := config.Config{
		Common:   config.CommonConfig{ExternalRegistryAuthSecret: "reg-secret"},
		Operator: config.OperatorConfig{JobPerEnvironmentHistoryLimit: 15},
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
							Env:             []corev1.EnvVar{{Name: "READY_PORT", Value: "8081"}},
							Ports:           []corev1.ContainerPort{{Name: "readyz", ContainerPort: 18081}},
							ReadinessProbe: &corev1.Probe{
								ProbeHandler: corev1.ProbeHandler{
									HTTPGet: &corev1.HTTPGetAction{
										Path: "/readyz",
										Port: intstr.FromString("readyz"),
									},
								},
							},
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

		got, err := deploy.getDesiredJobSchedulerDeployment(&jobComp)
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
		assert.Contains(t, c.Env, corev1.EnvVar{Name: "READY_PORT", Value: "8081"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixAppEnvironmentVariable, Value: "my-app"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixComponentEnvironmentVariable, Value: "my-job"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixDeploymentEnvironmentVariable, Value: "my-rd"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.EnvironmentnameEnvironmentVariable, Value: "dev"})
		assert.Contains(t, c.Env, corev1.EnvVar{Name: defaults.RadixJobSchedulersPerEnvironmentHistoryLimitEnvironmentVariable, Value: "15"})
		assert.ElementsMatch(t, []corev1.ContainerPort{
			{Name: "readyz", ContainerPort: 18081},
			{Name: defaults.RadixJobSchedulerPortName, ContainerPort: 8080},
		}, c.Ports)
		require.NotNil(t, c.ReadinessProbe)
		require.NotNil(t, c.ReadinessProbe.HTTPGet)
		assert.Equal(t, "/readyz", c.ReadinessProbe.HTTPGet.Path)
		assert.Equal(t, intstr.FromString("readyz"), c.ReadinessProbe.HTTPGet.Port)
	})

	t.Run("forwards only restart env var from job component and uses operator history limit", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{
			Name: "my-job",
			EnvironmentVariables: radixv1.EnvVarsMap{
				defaults.RadixRestartEnvironmentVariable:                                 "2026-12-03T12:00:00Z",
				defaults.RadixJobSchedulersPerEnvironmentHistoryLimitEnvironmentVariable: "100",
				"JOB_ONLY_VAR": "secret-or-job-value",
			},
		}

		got, err := deploy.getDesiredJobSchedulerDeployment(&jobComp)
		require.NoError(t, err)
		require.Len(t, got.Spec.Template.Spec.Containers, 1)
		env := got.Spec.Template.Spec.Containers[0].Env
		assert.Contains(t, env, corev1.EnvVar{Name: defaults.RadixRestartEnvironmentVariable, Value: "2026-12-03T12:00:00Z"})
		assert.Contains(t, env, corev1.EnvVar{Name: defaults.RadixJobSchedulersPerEnvironmentHistoryLimitEnvironmentVariable, Value: "15"})
		assert.NotContains(t, env, corev1.EnvVar{Name: defaults.RadixJobSchedulersPerEnvironmentHistoryLimitEnvironmentVariable, Value: "100"})
		for _, e := range env {
			assert.NotEqual(t, "JOB_ONLY_VAR", e.Name)
		}
	})

	t.Run("does not add Azure workload identity label when job has Azure identity", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{
			Name:     "my-job",
			Identity: &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "client-id"}},
		}

		got, err := deploy.getDesiredJobSchedulerDeployment(&jobComp)
		require.NoError(t, err)
		assert.NotContains(t, got.Spec.Template.Labels, "azure.workload.identity/use")
		assert.Equal(t, defaults.RadixJobSchedulerServiceName, got.Spec.Template.Spec.ServiceAccountName)
	})

	t.Run("handles nil and zero SchedulerPort without panicking and keeps readyz probe", func(t *testing.T) {
		for _, port := range []*int32{nil, new(int32(0))} {
			jobComp := radixv1.RadixDeployJobComponent{Name: "my-job", SchedulerPort: port}
			got, err := deploy.getDesiredJobSchedulerDeployment(&jobComp)
			require.NoError(t, err)
			require.Len(t, got.Spec.Template.Spec.Containers, 1)
			assert.Equal(t, []corev1.ContainerPort{{Name: "readyz", ContainerPort: 18081}}, got.Spec.Template.Spec.Containers[0].Ports)
			require.NotNil(t, got.Spec.Template.Spec.Containers[0].ReadinessProbe)
			require.NotNil(t, got.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet)
			assert.Equal(t, "/readyz", got.Spec.Template.Spec.Containers[0].ReadinessProbe.HTTPGet.Path)
		}
	})

	t.Run("creates service with scheduler-port name", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{
			Name:          "my-job",
			SchedulerPort: new(int32(8080)),
		}
		require.NoError(t, deploy.createOrUpdateServiceForJobScheduler(context.Background(), &jobComp))

		svc, err := kubeclient.CoreV1().Services(rd.Namespace).Get(context.Background(), "my-job", metav1.GetOptions{})
		require.NoError(t, err)
		require.Len(t, svc.Spec.Ports, 1)
		assert.Equal(t, defaults.RadixJobSchedulerPortName, svc.Spec.Ports[0].Name)
		assert.Equal(t, int32(8080), svc.Spec.Ports[0].Port)
	})

	t.Run("does not create service when SchedulerPort is nil or zero", func(t *testing.T) {
		for _, port := range []*int32{nil, new(int32(0))} {
			jobComp := radixv1.RadixDeployJobComponent{Name: "cron-only-job", SchedulerPort: port}
			require.NoError(t, deploy.createOrUpdateServiceForJobScheduler(context.Background(), &jobComp))
			_, err := kubeclient.CoreV1().Services(rd.Namespace).Get(context.Background(), "cron-only-job", metav1.GetOptions{})
			assert.Error(t, err)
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

	t.Run("merges base, overlay and runtime fields", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{Name: "my-job"}
		volumes := []corev1.Volume{{Name: "vol-1", VolumeSource: corev1.VolumeSource{EmptyDir: &corev1.EmptyDirVolumeSource{}}}}
		mounts := []corev1.VolumeMount{{Name: "vol-1", MountPath: "/data"}}

		current, desired, err := deploy.getCurrentAndDesiredJobAuxDeployment(context.Background(), &jobComp, volumes, mounts)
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
		assert.Equal(t, volumes, desired.Spec.Template.Spec.Volumes)

		require.Len(t, desired.Spec.Template.Spec.Containers, 1)
		c := desired.Spec.Template.Spec.Containers[0]
		assert.Equal(t, auxContainerName, c.Name)
		assert.Equal(t, "aux:overlay", c.Image)
		assert.Equal(t, corev1.PullIfNotPresent, c.ImagePullPolicy)
		assert.Equal(t, mounts, c.VolumeMounts)
	})

	t.Run("uses component service account when Azure identity is configured", func(t *testing.T) {
		jobComp := radixv1.RadixDeployJobComponent{
			Name:     "my-job",
			Identity: &radixv1.Identity{Azure: &radixv1.AzureIdentity{ClientId: "client-id"}},
		}

		_, desired, err := deploy.getCurrentAndDesiredJobAuxDeployment(context.Background(), &jobComp, nil, nil)
		require.NoError(t, err)
		assert.Equal(t, utils.GetComponentServiceAccountName("my-job"), desired.Spec.Template.Spec.ServiceAccountName)
		assert.Equal(t, new(false), desired.Spec.Template.Spec.AutomountServiceAccountToken)
		assert.Equal(t, "true", desired.Spec.Template.Labels["azure.workload.identity/use"])
	})
}

func TestSyncJob_ServiceMonitor(t *testing.T) {
	_, kubeclient, kubeUtil, radixclient, _, prometheusclient, _, certClient := SetupTest(t)

	rr := utils.NewRegistrationBuilder().WithName("my-app").BuildRR()
	rd := &radixv1.RadixDeployment{
		ObjectMeta: metav1.ObjectMeta{Name: "my-rd", Namespace: "my-app-dev"},
		Spec:       radixv1.RadixDeploymentSpec{Environment: "dev"},
	}
	cfg := config.Config{
		Runtime: config.RuntimeConfig{
			JobSchedulerTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: schedulerContainerName, Image: "scheduler:base"}},
					},
				},
			},
			JobAuxTemplate: config.RuntimeBaseOverlayPodConfig{
				Base: corev1.PodTemplateSpec{
					Spec: corev1.PodSpec{
						Containers: []corev1.Container{{Name: auxContainerName, Image: "aux:base"}},
					},
				},
			},
		},
	}

	deploy := NewDeploymentSyncer(kubeclient, kubeUtil, radixclient, prometheusclient, certClient, rr, rd, nil, cfg).(*Deployment)
	ctx := t.Context()

	jobComp := radixv1.RadixDeployJobComponent{
		Name:       "my-job",
		Monitoring: true,
		Ports:      []radixv1.ComponentPort{{Name: "metrics", Port: 9090}},
		MonitoringConfig: radixv1.MonitoringConfig{
			PortName: "metrics",
			Path:     "/metrics",
		},
	}

	require.NoError(t, deploy.syncJob(ctx, &jobComp))

	serviceMonitors := &monitoringv1.ServiceMonitorList{}
	require.NoError(t, prometheusclient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	require.Len(t, serviceMonitors.Items, 1)
	sm := serviceMonitors.Items[0]
	assert.Equal(t, "my-job", sm.Name)
	assert.Equal(t, "my-job", sm.Spec.Selector.MatchLabels[kube.RadixComponentLabel])
	require.Len(t, sm.Spec.Endpoints, 1)
	assert.Equal(t, "metrics", sm.Spec.Endpoints[0].Port)
	assert.Equal(t, "/metrics", sm.Spec.Endpoints[0].Path)

	// Update monitoring config and verify existing ServiceMonitor is updated
	jobComp.MonitoringConfig.Path = "/custom-metrics"
	require.NoError(t, deploy.syncJob(ctx, &jobComp))

	serviceMonitors = &monitoringv1.ServiceMonitorList{}
	require.NoError(t, prometheusclient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	require.Len(t, serviceMonitors.Items, 1)
	assert.Equal(t, "/custom-metrics", serviceMonitors.Items[0].Spec.Endpoints[0].Path)

	// Disable monitoring and verify ServiceMonitor is deleted
	jobComp.Monitoring = false
	require.NoError(t, deploy.syncJob(ctx, &jobComp))

	serviceMonitors = &monitoringv1.ServiceMonitorList{}
	require.NoError(t, prometheusclient.List(ctx, serviceMonitors, client.InNamespace(rd.Namespace)))
	assert.Empty(t, serviceMonitors.Items)
}
