package validation

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"

	pipelineDefaults "github.com/equinor/radix-operator/pipeline-runner/model/defaults"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/labels"
	"github.com/equinor/radix-operator/pipeline-runner/utils/annotations"
	operatorDefaults "github.com/equinor/radix-operator/pkg/apis/defaults"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	corev1 "k8s.io/api/core/v1"
)

var (
	allowedUserAnnotations = []string{annotations.AzureWorkloadIdentitySkipContainers}
	allowedUserLabels      = []string{labels.AzureWorkloadIdentityUse}
)

// ValidateTask Validate task
func ValidateTask(task *pipelinev1.Task) error {
	var errs []error
	errs = append(errs, validateTaskSteps(task)...)
	errs = append(errs, validateStepActions(task)...)
	errs = append(errs, validateVolumes(task)...)
	errs = append(errs, validateEnv(task)...)
	errs = append(errs, validateEnvFrom(task)...)
	errs = append(errs, validateSecurityContexts(task)...)
	errs = append(errs, validateTaskLabels(task)...)
	errs = append(errs, validateTaskAnnotations(task)...)
	err := errors.Join(errs...)

	if err != nil {
		return fmt.Errorf("task %s is invalid: %w", task.GetName(), err)
	}

	return nil
}

// container holds the parts of a step, sidecar or stepTemplate that are validated in the same way.
type container struct {
	source          string
	env             []corev1.EnvVar
	envFrom         []corev1.EnvFromSource
	securityContext *corev1.SecurityContext
}

func taskContainers(task *pipelinev1.Task) []container {
	var containers []container
	for _, step := range task.Spec.Steps {
		containers = append(containers, container{fmt.Sprintf("step %s", step.Name), step.Env, step.EnvFrom, step.SecurityContext})
	}
	for _, sidecar := range task.Spec.Sidecars {
		containers = append(containers, container{fmt.Sprintf("sidecar %s", sidecar.Name), sidecar.Env, sidecar.EnvFrom, sidecar.SecurityContext})
	}
	if stepTemplate := task.Spec.StepTemplate; stepTemplate != nil {
		containers = append(containers, container{"stepTemplate", stepTemplate.Env, stepTemplate.EnvFrom, stepTemplate.SecurityContext})
	}
	return containers
}

func validateTaskSteps(task *pipelinev1.Task) []error {
	if len(task.Spec.Steps) == 0 {
		return []error{ErrEmptyStepList}
	}
	return nil
}

func validateStepActions(task *pipelinev1.Task) []error {
	var errs []error
	for _, step := range task.Spec.Steps {
		if step.Ref != nil {
			errs = append(errs, fmt.Errorf("step %s references the StepAction %q: %w", step.Name, step.Ref.Name, ErrStepActionNotAllowed))
		}
	}
	return errs
}

func validateVolumes(task *pipelinev1.Task) []error {
	var errs []error
	for _, volume := range task.Spec.Volumes {
		errs = append(errs, validateVolumeName(volume)...)
		errs = append(errs, validateVolumeSecret(volume)...)
		errs = append(errs, validateVolumeSource(volume)...)
	}
	return errs
}

// validateVolumeName stops users from overriding the volumes that Radix adds, which have names starting with radix.
func validateVolumeName(volume corev1.Volume) []error {
	if !strings.HasPrefix(volume.Name, "radix") {
		return nil
	}
	if volume.Secret != nil && isAllowedVolumeSecret(volume.Secret.SecretName) {
		return nil
	}
	return []error{fmt.Errorf("volume %s has invalid name: %w", volume.Name, ErrRadixVolumeNameNotAllowed)}
}

func validateVolumeSecret(volume corev1.Volume) []error {
	if volume.Secret == nil || isAllowedVolumeSecret(volume.Secret.SecretName) {
		return nil
	}
	return []error{fmt.Errorf("volume %s references the secret %s: %w", volume.Name, volume.Secret.SecretName, ErrSecretReferenceNotAllowed)}
}

// validateVolumeSource allows only emptyDir and secret volumes. A secret volume is validated by validateVolumeSecret.
func validateVolumeSource(volume corev1.Volume) []error {
	if volume.HostPath != nil {
		return []error{fmt.Errorf("volume %s: %w", volume.Name, ErrHostPathNotAllowed)}
	}
	var errs []error
	for _, field := range unsupportedFields(volume.VolumeSource, "emptyDir", "secret", "hostPath") {
		errs = append(errs, fmt.Errorf("volume %s uses the volume source %s: %w", volume.Name, field, ErrVolumeSourceNotAllowed))
	}
	return errs
}

// validateEnv allows only references to the Radix build secrets, and the env sources fieldRef and resourceFieldRef.
func validateEnv(task *pipelinev1.Task) []error {
	var errs []error
	for _, c := range taskContainers(task) {
		for _, envVar := range c.env {
			if envVar.ValueFrom == nil {
				continue
			}
			if secretKeyRef := envVar.ValueFrom.SecretKeyRef; secretKeyRef != nil && !isRadixBuildSecret(secretKeyRef.Name) {
				errs = append(errs, fmt.Errorf("%s references the secret %s: %w", c.source, secretKeyRef.Name, ErrSecretReferenceNotAllowed))
			}
			for _, field := range unsupportedFields(*envVar.ValueFrom, "secretKeyRef", "fieldRef", "resourceFieldRef") {
				errs = append(errs, fmt.Errorf("%s uses %s in env %s: %w", c.source, field, envVar.Name, ErrEnvSourceNotAllowed))
			}
		}
	}
	return errs
}

// validateEnvFrom allows only references to the Radix build secrets.
func validateEnvFrom(task *pipelinev1.Task) []error {
	var errs []error
	for _, c := range taskContainers(task) {
		for _, envFromSource := range c.envFrom {
			if secretRef := envFromSource.SecretRef; secretRef != nil && !isRadixBuildSecret(secretRef.Name) {
				errs = append(errs, fmt.Errorf("%s references the secret %s: %w", c.source, secretRef.Name, ErrSecretReferenceNotAllowed))
			}
			for _, field := range unsupportedFields(envFromSource, "secretRef", "prefix") {
				errs = append(errs, fmt.Errorf("%s uses %s in envFrom: %w", c.source, field, ErrEnvSourceNotAllowed))
			}
		}
	}
	return errs
}

func validateSecurityContexts(task *pipelinev1.Task) []error {
	var errs []error
	for _, c := range taskContainers(task) {
		errs = append(errs, validateSecurityContext(c.source, c.securityContext)...)
	}
	return errs
}

func validateTaskLabels(task *pipelinev1.Task) []error {
	var errs []error

	for key := range task.ObjectMeta.Labels {
		if !slices.Contains(allowedUserLabels, key) {
			errs = append(errs, fmt.Errorf("label %s is not allowed: %w", key, ErrIllegalTaskLabel))
		}
	}

	return errs
}

func validateTaskAnnotations(task *pipelinev1.Task) []error {
	var errs []error

	for key := range task.ObjectMeta.Annotations {
		if !slices.Contains(allowedUserAnnotations, key) {
			errs = append(errs, fmt.Errorf("annotation %s is not allowed: %w", key, ErrIllegalTaskAnnotation))
		}
	}

	return errs
}

func validateSecurityContext(source string, securityContext *corev1.SecurityContext) []error {
	if securityContext == nil {
		return nil
	}
	var errs []error
	if securityContext.AppArmorProfile != nil && securityContext.AppArmorProfile.Type == corev1.AppArmorProfileTypeUnconfined {
		errs = append(errs, fmt.Errorf("%s sets appArmorProfile type %s: %w", source, corev1.AppArmorProfileTypeUnconfined, ErrSecurityContextNotAllowed))
	}
	if securityContext.ProcMount != nil && *securityContext.ProcMount == corev1.UnmaskedProcMount {
		errs = append(errs, fmt.Errorf("%s sets procMount %s: %w", source, corev1.UnmaskedProcMount, ErrSecurityContextNotAllowed))
	}
	return errs
}

// unsupportedFields returns the JSON names of the fields set in the struct, except the allowed ones.
// Unknown fields added in future Kubernetes versions are reported, so the sources are an allow-list.
func unsupportedFields(structValue any, allowed ...string) []string {
	value := reflect.ValueOf(structValue)
	var fields []string
	for i := 0; i < value.NumField(); i++ {
		name, _, _ := strings.Cut(value.Type().Field(i).Tag.Get("json"), ",")
		if value.Field(i).IsZero() || slices.Contains(allowed, name) {
			continue
		}
		fields = append(fields, name)
	}
	return fields
}

func isAllowedVolumeSecret(secretName string) bool {
	return isRadixBuildSecret(secretName) || isRadixGitDeployKeySecret(secretName)
}

func isRadixBuildSecret(secretName string) bool {
	return strings.EqualFold(secretName, pipelineDefaults.SubstitutionRadixBuildSecretsTarget)
}
func isRadixGitDeployKeySecret(secretName string) bool {
	return strings.EqualFold(secretName, operatorDefaults.GitPrivateKeySecretName)
}
