package models

import (
	"fmt"

	radixhttp "github.com/equinor/radix-operator/api-server/internal/http"
)

// ScheduledJobPayloadNotFoundError Payload for the scheduled job not found
func ScheduledJobPayloadNotFoundError(appName, jobName string) error {
	return radixhttp.TypeMissingError(fmt.Sprintf("payload not found for job %s in app %s", jobName, appName), nil)
}
