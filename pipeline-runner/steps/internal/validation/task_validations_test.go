package validation_test

import (
	"testing"

	pipelineDefaults "github.com/equinor/radix-operator/pipeline-runner/model/defaults"
	"github.com/equinor/radix-operator/pipeline-runner/steps/internal/validation"
	operatorDefaults "github.com/equinor/radix-operator/pkg/apis/defaults"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	pipelinev1 "github.com/tektoncd/pipeline/pkg/apis/pipeline/v1"
	corev1 "k8s.io/api/core/v1"
	v1 "k8s.io/apimachinery/pkg/apis/meta/v1"
)

func TestValidateTask(t *testing.T) {
	configMapKeyRef := &corev1.EnvVarSource{ConfigMapKeyRef: &corev1.ConfigMapKeySelector{Name: "cm", Key: "k"}}
	fileKeyRef := &corev1.EnvVarSource{FileKeyRef: &corev1.FileKeySelector{VolumeName: "v", Path: "p", Key: "k"}}
	buildSecretsRef := corev1.LocalObjectReference{Name: pipelineDefaults.SubstitutionRadixBuildSecretsTarget}

	specs := map[string]struct {
		task pipelinev1.Task
		// expectedErrors lists the errors that must be reported. No expected errors means the task is valid.
		expectedErrors []error
		// expectedText lists text that must be in the error message.
		expectedText []string
		// unexpectedText lists text that must not be in the error message.
		unexpectedText []string
	}{
		"T1: task without steps is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{},
			},
			expectedErrors: []error{validation.ErrEmptyStepList},
		},
		"T1: minimal task with one step is accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1"}}},
			},
		},
		"T4: secret volume with a non-Radix secret is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "testing-secret-mount", Secret: &corev1.SecretVolumeSource{SecretName: "test-illegal-secret"}}},
				},
			},
			expectedErrors: []error{validation.ErrSecretReferenceNotAllowed},
		},
		"T4, T5: secret volume with the git deploy key secret is accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps: []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{
						Name:   pipelineDefaults.SubstitutionRadixGitDeployKeyTarget,
						Secret: &corev1.SecretVolumeSource{SecretName: operatorDefaults.GitPrivateKeySecretName},
					}},
				},
			},
		},
		"T5: volume with a name starting with radix is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "radix-hello-world"}},
				},
			},
			expectedErrors: []error{validation.ErrRadixVolumeNameNotAllowed},
		},
		"T5: secret volume with a name starting with radix and the build secrets is accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "radix-build-secrets", Secret: &corev1.SecretVolumeSource{SecretName: pipelineDefaults.SubstitutionRadixBuildSecretsTarget}}},
				},
			},
		},
		"T5: non-secret volume with a name starting with radix is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "radix-work", EmptyDir: &corev1.EmptyDirVolumeSource{}}},
				},
			},
			expectedErrors: []error{validation.ErrRadixVolumeNameNotAllowed},
		},
		"T8: hostPath volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "test-host-path", HostPath: &corev1.HostPathVolumeSource{Path: "/tmp"}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
			expectedText:   []string{"hostPath"},
		},
		"T6, T7: allow-listed label and annotation are accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{
					Name:        "Test Task",
					Labels:      map[string]string{"azure.workload.identity/use": "true"},
					Annotations: map[string]string{"azure.workload.identity/skip-containers": "skip-id"},
				},
				Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1"}}},
			},
		},
		"T6, T7: label and annotation that are not allow-listed are rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{
					Name:        "Test Task",
					Labels:      map[string]string{"ILLEGAL_LABEL": "true"},
					Annotations: map[string]string{"ILLEGAL_ANNOTATION": "true"},
				},
				Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1"}}},
			},
			expectedErrors: []error{validation.ErrIllegalTaskLabel, validation.ErrIllegalTaskAnnotation},
			expectedText:   []string{"ILLEGAL_LABEL", "ILLEGAL_ANNOTATION"},
		},
		"T1, T4, T5, T6, T7, T8: multiple violations are reported together": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{
					Name:        "Test Task",
					Labels:      map[string]string{"ILLEGAL_LABEL": "true"},
					Annotations: map[string]string{"ILLEGAL_ANNOTATION": "true"},
				},
				Spec: pipelinev1.TaskSpec{
					Volumes: []corev1.Volume{
						{Name: "test-host-path", HostPath: &corev1.HostPathVolumeSource{Path: "/tmp"}},
						{Name: "radix-hello-world"},
						{Name: "testing-secret-mount", Secret: &corev1.SecretVolumeSource{SecretName: "test-illegal-secret"}},
					},
				},
			},
			expectedErrors: []error{
				validation.ErrEmptyStepList,
				validation.ErrRadixVolumeNameNotAllowed,
				validation.ErrSecretReferenceNotAllowed,
				validation.ErrIllegalTaskAnnotation,
				validation.ErrIllegalTaskLabel,
				validation.ErrVolumeSourceNotAllowed,
			},
		},
		"T2, T3: every non-Radix secret in env and envFrom is rejected and build secrets are not reported": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps: []pipelinev1.Step{{
						Name: "show-secrets",
						Env: []corev1.EnvVar{
							{Name: "FIRST", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Name: "first-illegal-secret"}}},
							{Name: "SECOND", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{Name: "second-illegal-secret"}}},
							{Name: "ALLOWED", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: buildSecretsRef}}},
						},
						EnvFrom: []corev1.EnvFromSource{{SecretRef: &corev1.SecretEnvSource{Name: "third-illegal-secret"}}},
					}},
				},
			},
			expectedErrors: []error{validation.ErrSecretReferenceNotAllowed},
			expectedText:   []string{"first-illegal-secret", "second-illegal-secret", "third-illegal-secret", "show-secrets"},
			unexpectedText: []string{pipelineDefaults.SubstitutionRadixBuildSecretsTarget},
		},
		"T2, T3, T4, T5, T8, T10, T11: allow-listed volumes, env sources and securityContext are accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Volumes: []corev1.Volume{
						{Name: "work", EmptyDir: &corev1.EmptyDirVolumeSource{}},
						{Name: "no-source"},
						{Name: "build-secrets", Secret: &corev1.SecretVolumeSource{SecretName: pipelineDefaults.SubstitutionRadixBuildSecretsTarget}},
						{Name: pipelineDefaults.SubstitutionRadixGitDeployKeyTarget, Secret: &corev1.SecretVolumeSource{SecretName: operatorDefaults.GitPrivateKeySecretName}},
					},
					Steps: []pipelinev1.Step{{
						Name: "step1",
						Env: []corev1.EnvVar{
							{Name: "POD", ValueFrom: &corev1.EnvVarSource{FieldRef: &corev1.ObjectFieldSelector{FieldPath: "metadata.name"}}},
							{Name: "CPU", ValueFrom: &corev1.EnvVarSource{ResourceFieldRef: &corev1.ResourceFieldSelector{Resource: "limits.cpu"}}},
							{Name: "SECRET", ValueFrom: &corev1.EnvVarSource{SecretKeyRef: &corev1.SecretKeySelector{LocalObjectReference: buildSecretsRef}}},
						},
						EnvFrom: []corev1.EnvFromSource{{Prefix: "P_", SecretRef: &corev1.SecretEnvSource{LocalObjectReference: buildSecretsRef}}},
						SecurityContext: &corev1.SecurityContext{
							AppArmorProfile: &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeRuntimeDefault},
							ProcMount:       new(corev1.DefaultProcMount),
						},
					}},
				},
			},
		},
		"T8: projected volume with a secret is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps: []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", Projected: &corev1.ProjectedVolumeSource{
						Sources: []corev1.VolumeProjection{{Secret: &corev1.SecretProjection{Name: "radix-sp-buildah-azure"}}},
					}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
			expectedText:   []string{"projected"},
		},
		"T8: projected volume with a service account token is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps: []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", Projected: &corev1.ProjectedVolumeSource{
						Sources: []corev1.VolumeProjection{{ServiceAccountToken: &corev1.ServiceAccountTokenProjection{Path: "token"}}},
					}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
		},
		"T8: csi volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", CSI: &corev1.CSIVolumeSource{Driver: "secrets-store.csi.k8s.io"}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
			expectedText:   []string{"csi"},
		},
		"T8: ephemeral volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", Ephemeral: &corev1.EphemeralVolumeSource{}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
		},
		"T8: configMap volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", ConfigMap: &corev1.ConfigMapVolumeSource{}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
		},
		"T8: persistentVolumeClaim volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", PersistentVolumeClaim: &corev1.PersistentVolumeClaimVolumeSource{ClaimName: "c"}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
		},
		"T8: image volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", Image: &corev1.ImageVolumeSource{Reference: "alpine"}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
		},
		"T8: nfs volume is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "v", NFS: &corev1.NFSVolumeSource{Server: "nfs.example.com", Path: "/"}}},
				},
			},
			expectedErrors: []error{validation.ErrVolumeSourceNotAllowed},
			expectedText:   []string{"nfs"},
		},
		"T8: volume without a source is accepted": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:   []pipelinev1.Step{{Name: "step1"}},
					Volumes: []corev1.Volume{{Name: "no-source"}},
				},
			},
		},
		"T9: step referencing a StepAction by name is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1", Ref: &pipelinev1.Ref{Name: "my-step-action"}}}},
			},
			expectedErrors: []error{validation.ErrStepActionNotAllowed},
		},
		"T9: step referencing a StepAction through a resolver is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1", Ref: &pipelinev1.Ref{Resolver: "http"}}}},
			},
			expectedErrors: []error{validation.ErrStepActionNotAllowed},
		},
		"T10: step env with a configMapKeyRef is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1", Env: []corev1.EnvVar{{Name: "A", ValueFrom: configMapKeyRef}}}}},
			},
			expectedErrors: []error{validation.ErrEnvSourceNotAllowed},
			expectedText:   []string{"configMapKeyRef"},
		},
		"T10: step env with a fileKeyRef is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec:       pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{Name: "step1", Env: []corev1.EnvVar{{Name: "A", ValueFrom: fileKeyRef}}}}},
			},
			expectedErrors: []error{validation.ErrEnvSourceNotAllowed},
			expectedText:   []string{"fileKeyRef"},
		},
		"T10: step envFrom with a configMapRef is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{
					Name:    "step1",
					EnvFrom: []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{Name: "cm"}}},
				}}},
			},
			expectedErrors: []error{validation.ErrEnvSourceNotAllowed},
			expectedText:   []string{"configMapRef"},
		},
		"T10: sidecar env with a configMapKeyRef is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:    []pipelinev1.Step{{Name: "step1"}},
					Sidecars: []pipelinev1.Sidecar{{Name: "sc", Env: []corev1.EnvVar{{Name: "A", ValueFrom: configMapKeyRef}}}},
				},
			},
			expectedErrors: []error{validation.ErrEnvSourceNotAllowed},
			expectedText:   []string{"sidecar sc"},
		},
		"T10: stepTemplate envFrom with a configMapRef is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:        []pipelinev1.Step{{Name: "step1"}},
					StepTemplate: &pipelinev1.StepTemplate{EnvFrom: []corev1.EnvFromSource{{ConfigMapRef: &corev1.ConfigMapEnvSource{}}}},
				},
			},
			expectedErrors: []error{validation.ErrEnvSourceNotAllowed},
			expectedText:   []string{"stepTemplate"},
		},
		"T11: step with an Unconfined appArmorProfile is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{Steps: []pipelinev1.Step{{
					Name:            "step1",
					SecurityContext: &corev1.SecurityContext{AppArmorProfile: &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeUnconfined}},
				}}},
			},
			expectedErrors: []error{validation.ErrSecurityContextNotAllowed},
			expectedText:   []string{"appArmorProfile"},
		},
		"T11: sidecar with an Unmasked procMount is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:    []pipelinev1.Step{{Name: "step1"}},
					Sidecars: []pipelinev1.Sidecar{{Name: "sc", SecurityContext: &corev1.SecurityContext{ProcMount: new(corev1.UnmaskedProcMount)}}},
				},
			},
			expectedErrors: []error{validation.ErrSecurityContextNotAllowed},
			expectedText:   []string{"procMount"},
		},
		"T11: stepTemplate with an Unconfined appArmorProfile is rejected": {
			task: pipelinev1.Task{
				ObjectMeta: v1.ObjectMeta{Name: "Test Task"},
				Spec: pipelinev1.TaskSpec{
					Steps:        []pipelinev1.Step{{Name: "step1"}},
					StepTemplate: &pipelinev1.StepTemplate{SecurityContext: &corev1.SecurityContext{AppArmorProfile: &corev1.AppArmorProfile{Type: corev1.AppArmorProfileTypeUnconfined}}},
				},
			},
			expectedErrors: []error{validation.ErrSecurityContextNotAllowed},
		},
	}

	for name, spec := range specs {
		t.Run(name, func(t *testing.T) {
			t.Parallel()

			err := validation.ValidateTask(&spec.task)

			if len(spec.expectedErrors) == 0 {
				assert.NoError(t, err)
				return
			}
			require.Error(t, err)
			for _, expected := range spec.expectedErrors {
				assert.ErrorIs(t, err, expected)
			}
			for _, text := range spec.expectedText {
				assert.Contains(t, err.Error(), text)
			}
			for _, text := range spec.unexpectedText {
				assert.NotContains(t, err.Error(), text)
			}
		})
	}
}
