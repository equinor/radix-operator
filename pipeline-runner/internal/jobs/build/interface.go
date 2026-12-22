package build

import (
	"github.com/equinor/radix-operator/pkg/apis/pipeline"
	batchv1 "k8s.io/api/batch/v1"
)

// JobsBuilder defines interface for creating pipeline build jobs
type JobsBuilder interface {
	// BuildJob returns a slice of Kubernetes jobs to be used for building container images for Radix components and jobs
	BuildJob(componentImage pipeline.BuildComponentImage, buildSecrets []string, gitCommitHash, gitTags string, useBuildCache, refreshBuildCache bool) (batchv1.Job, error)
}
