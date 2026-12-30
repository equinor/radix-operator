package internal

import (
	"context"
	"fmt"

	"github.com/equinor/radix-operator/pkg/apis/kube"
	crdUtils "github.com/equinor/radix-operator/pkg/apis/utils"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	tektonclient "github.com/tektoncd/pipeline/pkg/client/clientset/versioned"
	metav1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

// GetPipelineRun Get Tekton PipelineRun for the Radix pipeline job
func GetPipelineRun(ctx context.Context, tektonClient tektonclient.Interface, appName, jobName, pipelineRunName string) (*pipelinev1.PipelineRun, error) {
	namespace := crdUtils.GetAppNamespace(appName)
	pipelineRun, err := tektonClient.TektonV1().PipelineRuns(namespace).Get(ctx, pipelineRunName, metav1.GetOptions{})
	if err != nil {
		return nil, err
	}
	if pipelineRun.Labels[kube.RadixJobNameLabel] != jobName {
		return nil, fmt.Errorf("pipeline run %s belongs to different pipeline job than requested %s", pipelineRunName, jobName)
	}
	return pipelineRun, nil
}
