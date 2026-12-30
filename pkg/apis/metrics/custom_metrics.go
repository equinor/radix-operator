package metrics

import (
	"context"
	"time"

	v1 "github.com/equinor/radix-operator/pkg/apis/radix/v1"
	"github.com/equinor/radix-operator/pkg/apis/utils"
	"github.com/prometheus/client_golang/prometheus"
	"github.com/prometheus/client_golang/prometheus/promauto"
	"github.com/rs/zerolog/log"
)

var (
	nrCrQueued = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "radix_operator_cr_queued",
		Help: "The total number of radix custom resources added, updated or deleted in queue",
	}, []string{"cr_type", "operation", "skipped", "requeued"})
	nrCrDeleted = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "radix_operator_cr_deleted",
		Help: "The total number of radix custom resources deleted",
	}, []string{"cr_type"})
	nrErrors = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "radix_operator_errors",
		Help: "The total number of radix operator errors",
	}, []string{"cr_type", "err_type", "method"})
	nrCrDeQueued = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "radix_operator_cr_de_queued",
		Help: "The total number of radix custom resources removed from queue",
	}, []string{"cr_type"})
	recTimeBucket = prometheus.NewHistogramVec(
		prometheus.HistogramOpts{
			Name:    "radix_operator_reconciliation_duration_seconds_hist",
			Help:    "Request duration seconds bucket",
			Buckets: DefaultBuckets(),
		},
		[]string{"cr_type"},
	)

	radixJobProcessed = promauto.NewCounterVec(prometheus.CounterOpts{
		Name: "radix_operator_radix_job_processed",
		Help: "The number of radix jobs processed with status",
	}, []string{"application", "pipeline_type", "status"})
	radixDeploymentActivated = promauto.NewGaugeVec(prometheus.GaugeOpts{
		Name: "radix_operator_radix_deployment_activation_timestamp",
		Help: "The radix deployment activation timestamp",
	}, []string{"label_radix_app", "label_radix_env", "label_radix_deployment", "namespace"})
)

func init() {
	prometheus.MustRegister(recTimeBucket)
}

// InitiateRadixJobStatusChanged initiate metric with value 0 to count the number of radix jobs processed.
func InitiateRadixJobStatusChanged(rj *v1.RadixJob) {
	if rj == nil {
		return
	}

	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobWaiting)}).Add(0)
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobQueued)}).Add(0)
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobRunning)}).Add(0)
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobFailed)}).Add(0)
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobStopped)}).Add(0)
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(v1.JobSucceeded)}).Add(0)
}

// RadixJobStatusChanged increments metric to count the number of radix jobs processed
func RadixJobStatusChanged(rj *v1.RadixJob) {
	if rj == nil {
		return
	}
	radixJobProcessed.With(prometheus.Labels{"application": rj.Spec.AppName, "pipeline_type": string(rj.Spec.PipeLineType),
		"status": string(rj.Status.Condition)}).Inc()
}

// RadixDeploymentActivated sets timestamp to metric when Radix Deployment is activated
func RadixDeploymentActivated(ctx context.Context, rd *v1.RadixDeployment) {
	if rd == nil {
		return
	}
	labels := prometheus.Labels{
		"label_radix_app":        rd.Spec.AppName, //nolint:staticcheck
		"label_radix_env":        rd.Spec.Environment,
		"label_radix_deployment": rd.Name,
		"namespace":              utils.GetEnvironmentNamespace(rd.Spec.AppName, rd.Spec.Environment)} //nolint:staticcheck
	log.Ctx(ctx).Info().Msgf("Send RadixDeploymentActivated %s", labels)
	radixDeploymentActivated.With(labels).Set(float64(time.Now().Unix()))
}

// DefaultBuckets Holds the buckets used as default
func DefaultBuckets() []float64 {
	return []float64{0.03, 0.1, 0.3, 1, 2, 3, 5, 8, 15, 23}
}

// CustomResourceAdded Increments metric to count the number of cr added
func CustomResourceAdded(kind string) {
	nrCrQueued.With(prometheus.Labels{"cr_type": kind, "operation": "add", "skipped": "false", "requeued": "false"}).Inc()
}

// CustomResourceUpdated Increments metric to count the number of cr updated
func CustomResourceUpdated(kind string) {
	nrCrQueued.With(prometheus.Labels{"cr_type": kind, "operation": "update", "skipped": "false", "requeued": "false"}).Inc()
}

// CustomResourceUpdatedAndRequeued Increments metric to count the number of cr updated due to update to child
func CustomResourceUpdatedAndRequeued(kind string) {
	nrCrQueued.With(prometheus.Labels{"cr_type": kind, "operation": "update", "skipped": "false", "requeued": "true"}).Inc()
}

// CustomResourceAddedButSkipped Increments metric to count the number of cr added and ignored
func CustomResourceAddedButSkipped(kind string) {
	nrCrQueued.With(prometheus.Labels{"cr_type": kind, "operation": "add", "skipped": "true", "requeued": "false"}).Inc()
}

// CustomResourceUpdatedButSkipped Increments metric to count the number of cr updated and ignored
func CustomResourceUpdatedButSkipped(kind string) {
	nrCrQueued.With(prometheus.Labels{"cr_type": kind, "operation": "update", "skipped": "true", "requeued": "false"}).Inc()
}

// CustomResourceDeleted Increments metric to count the number of cr deleted
func CustomResourceDeleted(kind string) {
	nrCrDeleted.With(prometheus.Labels{"cr_type": kind}).Inc()
}

// CustomResourceRemovedFromQueue Decrements metric to count the number of cr in queue
func CustomResourceRemovedFromQueue(kind string) {
	nrCrDeQueued.With(prometheus.Labels{"cr_type": kind}).Inc()
}

// OperatorError Add error
func OperatorError(kind, method, errorType string) {
	nrErrors.With(prometheus.Labels{
		"cr_type":  kind,
		"method":   method,
		"err_type": errorType,
	}).Inc()
}

// AddDurationOfReconciliation Add duration it takes to reconcile
func AddDurationOfReconciliation(kind string, duration time.Duration) {
	recTimeBucket.WithLabelValues(kind).Observe(duration.Seconds())
}
