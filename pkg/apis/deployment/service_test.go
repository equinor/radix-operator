package deployment

import (
	"context"
	"testing"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	rv1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/test"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	corev1 "k8s.io/api/core/v1"
	"sigs.k8s.io/controller-runtime/pkg/client"
)

func Test_garbageCollectServicesNoLongerInSpec(t *testing.T) {
	tests := map[string]struct {
		rd                   *rv1.RadixDeployment
		services             []*corev1.Service
		expectedServiceNames []string
	}{
		"skip batch services": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithJobComponents().
				WithComponents().
				BuildRD(),
			services: []*corev1.Service{{
				Name: "batch-service",
				Labels: map[string]string{
					kube.RadixComponentLabel:    "job",
					kube.RadixJobTypeLabel:      kube.RadixJobTypeJobSchedule,
					kube.RadixBatchNameLabel:    "batch-1",
					kube.RadixBatchJobNameLabel: "job-1",
				},
			}},
			expectedServiceNames: []string{"batch-service"},
		},
		"collect non-batch job-scheduler service when job is missing": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithJobComponents().
				WithComponents().
				BuildRD(),
			services: []*corev1.Service{{
				Name: "job-scheduler-service",
				Labels: map[string]string{
					kube.RadixComponentLabel: "job",
					kube.RadixJobTypeLabel:   kube.RadixJobTypeJobSchedule,
				},
			}},
			expectedServiceNames: []string{},
		},
		"keep non-batch job-scheduler service when schedulerPort is set": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithJobComponents(
					utils.NewDeployJobComponentBuilder().
						WithName("job").
						WithSchedulerPort(new(int32(9090))),
				).
				WithComponents().
				BuildRD(),
			services: []*corev1.Service{{
				Name: "job",
				Labels: map[string]string{
					kube.RadixComponentLabel: "job",
					kube.RadixJobTypeLabel:   kube.RadixJobTypeJobSchedule,
				},
			}},
			expectedServiceNames: []string{"job"},
		},
		"collect non-batch job-scheduler service when schedulerPort is not set": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithJobComponents(
					utils.NewDeployJobComponentBuilder().
						WithName("job"),
				).
				WithComponents().
				BuildRD(),
			services: []*corev1.Service{{
				Name: "job",
				Labels: map[string]string{
					kube.RadixComponentLabel: "job",
					kube.RadixJobTypeLabel:   kube.RadixJobTypeJobSchedule,
				},
			}},
			expectedServiceNames: []string{},
		},
		"collect non-batch job-scheduler service with component ports but no schedulerPort": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithJobComponents(
					utils.NewDeployJobComponentBuilder().
						WithName("job").
						WithPorts([]rv1.ComponentPort{{Name: "http", Port: 8080}}),
				).
				WithComponents().
				BuildRD(),
			services: []*corev1.Service{{
				Name: "job",
				Labels: map[string]string{
					kube.RadixComponentLabel: "job",
					kube.RadixJobTypeLabel:   kube.RadixJobTypeJobSchedule,
				},
			}},
			expectedServiceNames: []string{},
		},
		"collect component service without ports": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithComponents(utils.NewDeployComponentBuilder().WithName("component")).
				BuildRD(),
			services: []*corev1.Service{{
				Name: "component",
				Labels: map[string]string{
					kube.RadixComponentLabel: "component",
				},
			}},
			expectedServiceNames: []string{},
		},
		"keep component service with ports": {
			rd: utils.ARadixDeployment().
				WithAppName("app").
				WithEnvironment("dev").
				WithComponents(utils.NewDeployComponentBuilder().
					WithName("component").
					WithPorts([]rv1.ComponentPort{{Name: "http", Port: 8080}})).
				BuildRD(),
			services: []*corev1.Service{{
				Name: "component",
				Labels: map[string]string{
					kube.RadixComponentLabel: "component",
				},
			}},
			expectedServiceNames: []string{"component"},
		},
	}

	for name, tt := range tests {
		t.Run(name, func(t *testing.T) {
			namespace := tt.rd.GetNamespace()
			initObjs := make([]any, 0, len(tt.services))
			for _, svc := range tt.services {
				svcCopy := svc.DeepCopy()
				svcCopy.SetNamespace(namespace)
				initObjs = append(initObjs, svcCopy)
			}
			dynamicClient := test.CreateClient(initObjs...)

			deploy := &Deployment{radixDeployment: tt.rd, dynamicClient: dynamicClient}

			err := deploy.garbageCollectServicesNoLongerInSpec(context.Background())
			require.NoError(t, err)

			remainingServices := &corev1.ServiceList{}
			require.NoError(t, dynamicClient.List(context.Background(), remainingServices, client.InNamespace(namespace)))

			remainingServiceNames := make([]string, 0, len(remainingServices.Items))
			for _, svc := range remainingServices.Items {
				remainingServiceNames = append(remainingServiceNames, svc.Name)
			}

			assert.ElementsMatch(t, tt.expectedServiceNames, remainingServiceNames)
		})
	}
}
