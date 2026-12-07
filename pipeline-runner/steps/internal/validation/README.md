# Sub-pipeline validation

Users can define their own Tekton pipeline (a *sub-pipeline*) in `tekton/pipeline.yaml` next to the Radix config file. Task files go in the same folder. Radix runs the sub-pipeline in the app namespace during `build-deploy`, `deploy` and `promote` (not in `build`).

The app namespace contains secrets the user must not read. Some are shared across all applications, such as `radix-sp-buildah-azure` and `radix-app-registry`. The kubelet mounts any secret a pod references, whatever RBAC the pod's service account has. So the Pipeline and Task specs must be validated before they are created in the cluster.

This document describes what is validated today. Use it to check that the code does what it should. When a security review finds a new gap, add a rule here, implement it, and add a test that refers to the rule ID.

## Processing flow

The order matters, because some rules depend on earlier steps.

1. **Read and substitute.** [subpipeline_reader.go](../../preparepipeline/internal/subpipeline_reader.go) reads `tekton/pipeline.yaml` and every other `*.yaml` file in the same folder. Before parsing, it replaces these placeholders as plain text in each file:
   - `$(radix.build-secrets)` becomes `build-secrets`.
   - `$(radix.git-deploy-key)` becomes `radix-git-deploy-key`.
2. **Load tasks.** A file is treated as a task only if `apiVersion` starts with `tekton.dev/`, `kind` is `Task`, and the name is longer than 1 character. Other files are ignored. Every task gets the volume `radix-git-deploy-key` (secret `git-ssh-keys`, mode `0444`).
3. **Hoist inline tasks.** An inline `taskSpec` in `tasks` or `finally` becomes a separate Task named after the pipeline task, and is replaced with a `taskRef`. The Task gets the `taskSpec.metadata` labels and annotations and the git deploy key volume. The hoisting rejects:
   - Custom tasks (both `taskSpec.apiVersion` and `taskSpec.kind` set).
   - An inline task whose name matches a task file or another inline task.
4. **Validate the pipeline.** The Pipeline (after hoisting) is passed to [`ValidatePipeline`](pipeline_validations.go). This runs before the task lookup, so a `taskRef` that uses a resolver is reported as such and not as a missing task.
5. **Validate tasks.** For each pipeline task in `tasks` and `finally` with a `taskRef.name`, the Task with that name is looked up and passed to [`ValidateTask`](task_validations.go). A missing Task is an error. Task files that no pipeline task references are not validated and not created. The errors from steps 4 and 5 are returned together.
6. **Build and harden.** [step.go](../../preparepipeline/step.go) renames the tasks, adds labels and params, and runs the checks and mutations in [Post-validation checks and hardening](#post-validation-checks-and-hardening).
7. **Run.** [runpipeline/step.go](../../runpipeline/step.go) creates the PipelineRun. The user cannot change its settings, see [PipelineRun settings](#pipelinerun-settings-controlled-by-radix).

All errors from one stage are collected with `errors.Join`, so the user sees every problem in one run.

## Task rules (`ValidateTask`)

Source: [task_validations.go](task_validations.go). Errors: [errors.go](errors.go). Tests: [task_validations_test.go](task_validations_test.go).

Allowed secret names:

- `build-secrets` (the target of `$(radix.build-secrets)`): allowed in env, envFrom and secret volumes.
- `git-ssh-keys`: allowed only as a secret volume.

Names are compared case-insensitively.

T9 and T11 are allow-lists. They check every field of the Kubernetes struct by reflection, so a field added in a future Kubernetes version is rejected until it is explicitly allowed.

| ID | Rule | Where it applies | Error |
|----|------|------------------|-------|
| T1 | The task has at least one step. | `spec.steps` | `ErrEmptyStepList` |
| T2 | No `hostPath` volumes. | `spec.volumes[*].hostPath` | `ErrHostPathNotAllowed` |
| T3 | `env[*].valueFrom.secretKeyRef.name` must be `build-secrets`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecretReferenceNotAllowed` |
| T4 | `envFrom[*].secretRef.name` must be `build-secrets`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecretReferenceNotAllowed` |
| T5 | A `secret` volume must use `build-secrets` or `git-ssh-keys`. | `spec.volumes[*].secret.secretName` | `ErrSecretReferenceNotAllowed` |
| T6 | A volume name that starts with `radix` must be a `secret` volume for `build-secrets` or `git-ssh-keys`. This stops users from overriding volumes that Radix adds. | `spec.volumes[*].name` | `ErrRadixVolumeNameNotAllowed` |
| T7 | Only allow-listed labels: `azure.workload.identity/use`. | `metadata.labels` (including inline `taskSpec.metadata.labels`) | `ErrIllegalTaskLabel` |
| T8 | Only allow-listed annotations: `azure.workload.identity/skip-containers`. | `metadata.annotations` (including inline `taskSpec.metadata.annotations`) | `ErrIllegalTaskAnnotation` |
| T9 | Volume sources are an allow-list: only `emptyDir` and `secret` (see T5), and a volume with no source. Everything else is rejected, including `projected`, `csi`, `ephemeral`, `configMap`, `persistentVolumeClaim`, `image` and `nfs`. `hostPath` is reported by T2. | `spec.volumes[*]` | `ErrVolumeSourceNotAllowed` |
| T10 | A step must not reference a StepAction. Tekton copies the StepAction's `env` and `securityContext` into the step at run time, which would bypass T3, T4, T11, T12 and H4. | `spec.steps[*].ref` | `ErrStepActionNotAllowed` |
| T11 | Env sources are an allow-list. In `env[*].valueFrom` only `secretKeyRef` (see T3), `fieldRef` and `resourceFieldRef` are allowed. In `envFrom[*]` only `secretRef` (see T4) and `prefix` are allowed. `configMapKeyRef`, `fileKeyRef` and `configMapRef` are rejected. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrEnvSourceNotAllowed` |
| T12 | `securityContext.appArmorProfile.type` must not be `Unconfined`, and `securityContext.procMount` must not be `Unmasked`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecurityContextNotAllowed` |

Errors are wrapped as `task <name> is invalid: ...`. Secret reference errors name the step, sidecar, stepTemplate or volume, and the secret.

## Pipeline rules (`ValidatePipeline`)

Source: [pipeline_validations.go](pipeline_validations.go). Tests: [pipeline_validations_test.go](pipeline_validations_test.go).

These rules run after hoisting, so an inline `taskSpec` that was hoisted counts as a `taskRef`.

| ID | Rule | Where it applies |
|----|------|------------------|
| P1 | The pipeline has at least one task. | `spec.tasks` |
| P2 | Each task has a name and a `taskRef`. | `spec.tasks[*]` |
| P3 | A task does not have both `taskRef` and `taskSpec`. | `spec.tasks[*]` |
| P4 | Each finally task has a name and a `taskRef` or a `taskSpec`. | `spec.finally[*]` |
| P5 | A finally task does not have both `taskRef` and `taskSpec`. | `spec.finally[*]` |
| P6 | A `taskRef` has only a `name` (and optionally `kind: Task`). It must not set `resolver`, resolver `params` or `apiVersion`, and the name must not be empty. This stops tasks from being fetched from outside the repository. | `spec.tasks[*].taskRef`, `spec.finally[*].taskRef` |
| P7 | A pipeline task must not use `pipelineRef` or `pipelineSpec`. | `spec.tasks[*]`, `spec.finally[*]` |

P1 to P5 are plain `fmt.Errorf` values. P6 and P7 return `ErrTaskRefNotAllowed` and `ErrPipelineInPipelineNotAllowed`.

## Post-validation checks and hardening

Source: `buildSubPipelineTasks`, `sanitizeAzureSkipContainersAnnotation`, `ensureCorrectSecureContext` and `createSubPipelineAndTasks` in [step.go](../../preparepipeline/step.go). Tests: [step_test.go](../../preparepipeline/step_test.go).

| ID | Check or mutation | Error |
|----|-------------------|-------|
| H1 | If set, the `azure.workload.identity/use` label must be exactly `true`. | `ErrInvalidTaskLabelValue` |
| H2 | Each step in `azure.workload.identity/skip-containers` must exist in the task. The annotation is rewritten to `place-scripts;prepare;step-<name>...`. | `ErrSkipStepNotFound` |
| H3 | Users cannot define the reserved sub-pipeline params in task `params`, pipeline `params` or pipeline task `params`. | plain error |
| H4 | `ensureCorrectSecureContext` runs on every step, sidecar and the stepTemplate. It sets `runAsNonRoot: true`, clears `runAsUser`/`runAsGroup` if they are `0`, clears `windowsOptions` and `seLinuxOptions`, and sets `privileged: false`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `capabilities.add: nil` and `seccompProfile: {type: RuntimeDefault}`. | none (mutation) |
| H5 | Radix renames every Task and the Pipeline, adds Radix labels, and replaces the Pipeline's labels and annotations. | none (mutation) |
| H6 | Each pipeline task's `taskRef` is replaced with `{name: <generated task name>}`. P6 already rejects `resolver`, `params`, `kind` and `apiVersion`, so this is defense in depth. | none (mutation) |

## PipelineRun settings controlled by Radix

Source: `buildPipelineRun` and `buildPipelineRunPodTemplate` in [runpipeline/step.go](../../runpipeline/step.go). The user cannot set any of these:

- `serviceAccountName`: `subpipeline-<env>-sa`.
- Pod template:
  - `automountServiceAccountToken: false`
  - pod `securityContext.runAsNonRoot: true` and `seccompProfile: {type: RuntimeDefault}`. The seccomp profile also applies to Tekton's own init containers (`prepare`, `place-scripts`).
  - `nodeSelector` set to `amd64`/`linux`
  - `imagePullSecrets` for the private image hubs and the external registry, if configured. The kubelet uses these to pull images; containers cannot read them.
- No workspace bindings. A pipeline that declares a required workspace cannot run.
- `taskRunSpecs` contains only defaults.

## Known gaps

The findings in [securityreview.md](securityreview.md) are covered by T9 (finding 1) and T10 (finding 1b). The following is not covered by the validators and needs other fixes:

- The registry credentials `radix-sp-buildah-azure` and `radix-app-registry` are still copied into every app namespace. Use a per-application scoped token or workload identity for the build job, and rotate the credentials if untrusted contributors have had push access.
- The chart default Pod Security Standard for app namespaces is `privileged`, so admission does not stop a privileged pod.

## Adding a new rule

1. Add a sentinel error to [errors.go](errors.go). Tests use `errors.Is` to check it.
2. Implement the check in [task_validations.go](task_validations.go) or [pipeline_validations.go](pipeline_validations.go). Collect every violation instead of returning on the first one, and name the offending step, sidecar or volume in the message.
3. Prefer allow-lists to deny-lists. New Kubernetes or Tekton fields should be rejected by default.
4. Add tests in a table that refers to the rule ID. Cover the rejected case and the allowed exceptions.
5. Add the rule to the tables in this README, and remove it from [Known gaps](#known-gaps) if it was listed there.
