# Sub-pipeline validation

Users can define their own Tekton pipeline (a *sub-pipeline*) in `tekton/pipeline.yaml` next to the Radix config file. Task files go in the same folder. Radix runs the sub-pipeline in the app namespace during `build-deploy`, `deploy` and `promote` (not in `build`).

The app namespace contains secrets the user must not read. Some are shared across all applications, such as `radix-sp-buildah-azure` and `radix-app-registry`. The kubelet mounts any secret a pod references, whatever RBAC the pod's service account has. So the Pipeline and Task specs must be validated before they are created in the cluster.

This document describes what is validated today. Use it to check that the code does what it should. When a security review finds a new gap, add a rule here, implement it, and add a test that refers to the rule ID.

## Processing flow

The order matters, because some rules depend on earlier steps.

1. **Read and substitute.** [subpipeline_reader.go](../../preparepipeline/internal/subpipeline_reader.go) reads `tekton/pipeline.yaml` and every other `*.yaml` file in the same folder. If `tekton/pipeline.yaml` does not exist, no sub-pipeline runs for the environment, and this is not an error. Before parsing, it replaces these placeholders as plain text in each file:
   - `$(radix.build-secrets)` becomes `build-secrets`.
   - `$(radix.git-deploy-key)` becomes `radix-git-deploy-key`.
2. **Load tasks.** A file is treated as a task only if `apiVersion` starts with `tekton.dev/`, `kind` is `Task`, and the name is longer than 1 character. Other files are ignored. Every task gets the volume `radix-git-deploy-key` (secret `git-ssh-keys`, mode `0444`).
3. **Hoist inline tasks.** An inline `taskSpec` in `tasks` or `finally` becomes a separate Task named after the pipeline task, and is replaced with a `taskRef`. The Task gets the `taskSpec.metadata` labels and annotations and the git deploy key volume. The hoisting rejects:
   - Custom tasks (both `taskSpec.apiVersion` and `taskSpec.kind` set).
   - A pipeline task that sets both `taskRef` and `taskSpec`.
   - An inline task whose name matches a task file or another inline task.
4. **Validate the pipeline.** The Pipeline (after hoisting) is passed to [`ValidatePipeline`](pipeline_validations.go). This runs before the task lookup, so a `taskRef` that uses a resolver is reported as such and not as a missing task.
5. **Validate tasks.** For each pipeline task in `tasks` and `finally` with a `taskRef.name`, the Task with that name is looked up and passed to [`ValidateTask`](task_validations.go). A missing Task is an error. Task files that no pipeline task references are not validated and not created. The errors from steps 4 and 5 are returned together.
6. **Build and harden.** [step.go](../../preparepipeline/step.go) renames the tasks, adds labels and params, and runs the checks and mutations in [Post-validation checks and hardening](#post-validation-checks-and-hardening).
7. **Run.** [runpipeline/step.go](../../runpipeline/step.go) creates the PipelineRun. The user cannot change its settings, see [PipelineRun settings](#pipelinerun-settings-controlled-by-radix).

Most errors are collected with `errors.Join`, so the user sees several problems in one run:

- The errors from steps 4 and 5 are returned together.
- In step 6, H1, H2 and the reserved task `params` check (H3) are collected for every task.
- Errors from each target environment are returned together.

Processing for an environment stops at the first error in these cases, and errors collected earlier in the same step are not reported:

- **Step 1 and 2:** A `*.yaml` file in the folder that cannot be read or parsed. Every other file is parsed as a Task before step 2 checks whether it is one, so this also applies to files that are not tasks. `tekton/pipeline.yaml` is parsed as a Pipeline.
- **Step 3:** Hoisting errors (all of them are reported together). Steps 4 and 5 do not run.
- **Step 3:** No tasks were found, neither in task files nor as inline `taskSpec`.
- **Step 6:** A reserved param in pipeline `params` (H3). The H1, H2 and task `params` errors from the same run are not reported.
- **Step 6:** A reserved param in a pipeline task's `params` (H3). Only the first one is reported, and the other step 6 errors are not.

## Task rules (`ValidateTask`)

Source: [task_validations.go](task_validations.go). Errors: [errors.go](errors.go). Tests: [task_validations_test.go](task_validations_test.go).

Allowed secret names:

- `build-secrets` (the target of `$(radix.build-secrets)`): allowed in env, envFrom and secret volumes.
- `git-ssh-keys`: allowed only as a secret volume.

Names are compared case-insensitively.

T8 and T10 are allow-lists. They check every field of the Kubernetes struct by reflection, so a field added in a future Kubernetes version is rejected until it is explicitly allowed.

| ID | Rule | Where it applies | Error |
|----|------|------------------|-------|
| T1 | The task has at least one step. | `spec.steps` | `ErrEmptyStepList` |
| T2 | `env[*].valueFrom.secretKeyRef.name` must be `build-secrets`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecretReferenceNotAllowed` |
| T3 | `envFrom[*].secretRef.name` must be `build-secrets`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecretReferenceNotAllowed` |
| T4 | A `secret` volume must use `build-secrets` or `git-ssh-keys`. | `spec.volumes[*].secret.secretName` | `ErrSecretReferenceNotAllowed` |
| T5 | A volume name that starts with `radix` must be a `secret` volume for `build-secrets` or `git-ssh-keys`. This stops users from overriding volumes that Radix adds. | `spec.volumes[*].name` | `ErrRadixVolumeNameNotAllowed` |
| T6 | Only allow-listed labels: `azure.workload.identity/use`. | `metadata.labels` (including inline `taskSpec.metadata.labels`) | `ErrIllegalTaskLabel` |
| T7 | Only allow-listed annotations: `azure.workload.identity/skip-containers`. | `metadata.annotations` (including inline `taskSpec.metadata.annotations`) | `ErrIllegalTaskAnnotation` |
| T8 | Volume sources are an allow-list: only `emptyDir` and `secret` (see T4), and a volume with no source. Everything else is rejected, including `hostPath`, `projected`, `csi`, `ephemeral`, `configMap`, `persistentVolumeClaim`, `image` and `nfs`. | `spec.volumes[*]` | `ErrVolumeSourceNotAllowed` |
| T9 | A step must not reference a StepAction. Tekton copies the StepAction's `env` and `securityContext` into the step at run time, which would bypass T2, T3, T10, T11 and H4. | `spec.steps[*].ref` | `ErrStepActionNotAllowed` |
| T10 | Env sources are an allow-list. In `env[*].valueFrom` only `secretKeyRef` (see T2), `fieldRef` and `resourceFieldRef` are allowed. In `envFrom[*]` only `secretRef` (see T3) and `prefix` are allowed. `configMapKeyRef`, `fileKeyRef` and `configMapRef` are rejected. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrEnvSourceNotAllowed` |
| T11 | `securityContext.appArmorProfile.type` must not be `Unconfined`, and `securityContext.procMount` must not be `Unmasked`. | `spec.steps[*]`, `spec.sidecars[*]`, `spec.stepTemplate` | `ErrSecurityContextNotAllowed` |

Errors are wrapped as `task <name> is invalid: ...`. Secret reference errors name the step, sidecar, stepTemplate or volume, and the secret.

## Pipeline rules (`ValidatePipeline`)

Source: [pipeline_validations.go](pipeline_validations.go). Tests: [pipeline_validations_test.go](pipeline_validations_test.go).

These rules run after hoisting, so an inline `taskSpec` that was hoisted counts as a `taskRef`.

| ID | Rule | Where it applies |
|----|------|------------------|
| P1 | The pipeline has at least one task. | `spec.tasks` |
| P2 | Each pipeline task has a name and a `taskRef`. | `spec.tasks[*]`, `spec.finally[*]` |
| P3 | A pipeline task has no `taskSpec`. Inline `taskSpec`s must be hoisted to a `taskRef` before validation. | `spec.tasks[*]`, `spec.finally[*]` |
| P4 | A `taskRef` has only a `name` (and optionally `kind: Task`). It must not set `resolver` or `apiVersion`, and the name must not be empty. This stops tasks from being fetched from outside the repository. `params` are ignored, because they only take effect with a resolver, and H6 removes them. | `spec.tasks[*].taskRef`, `spec.finally[*].taskRef` |
| P5 | A pipeline task must not use `pipelineRef` or `pipelineSpec`. | `spec.tasks[*]`, `spec.finally[*]` |

P1 returns `ErrMissingPipelineTasks`, P2 and P3 return `ErrInvalidPipelineTask`, P4 returns `ErrTaskRefNotAllowed` and P5 returns `ErrPipelineInPipelineNotAllowed`.

## Post-validation checks and hardening

Source: `buildSubPipelineTasks`, `sanitizeAzureSkipContainersAnnotation`, `ensureCorrectSecureContext` and `createSubPipelineAndTasks` in [step.go](../../preparepipeline/step.go). Tests: [step_test.go](../../preparepipeline/step_test.go).

| ID | Check or mutation | Error |
|----|-------------------|-------|
| H1 | If set, the `azure.workload.identity/use` label must be exactly `true`. | `ErrInvalidTaskLabelValue` |
| H2 | Only if the task has the `azure.workload.identity/use` label: each step in `azure.workload.identity/skip-containers` must exist in the task, and the annotation is rewritten to `place-scripts;prepare;step-<name>...`. Without the label, the annotation is kept as written. | `ErrSkipStepNotFound` |
| H3 | Users cannot define the reserved sub-pipeline params in task `params`, pipeline `params` or pipeline task `params`. | plain error |
| H4 | `ensureCorrectSecureContext` runs on every step, sidecar and the stepTemplate. It sets `runAsNonRoot: true`, clears `runAsUser`/`runAsGroup` if they are `0`, clears `windowsOptions` and `seLinuxOptions`, and sets `privileged: false`, `allowPrivilegeEscalation: false`, `capabilities.drop: [ALL]`, `capabilities.add: nil` and `seccompProfile: {type: RuntimeDefault}`. | none (mutation) |
| H5 | Radix renames every Task and the Pipeline, adds Radix labels, and replaces the Pipeline's labels and annotations. | none (mutation) |
| H6 | Each pipeline task's `taskRef` is replaced with `{name: <generated task name>}`. P4 already rejects `resolver`, `apiVersion` and any `kind` other than `Task`, so this is defense in depth. It also removes any `params`, which P4 ignores. | none (mutation) |

## PipelineRun settings controlled by Radix

Source: `buildPipelineRun` and `buildPipelineRunPodTemplate` in [runpipeline/step.go](../../runpipeline/step.go). The user cannot set any of these:

- `serviceAccountName`: `subpipeline-<env>-sa`.
- Pod template, merged from `config.runtime.tektonPodTemplate.base` and `overlay` in the radix-operator Helm values. A cluster administrator who replaces `base` must keep the security settings below. The default [tekton-pod-base.yaml](../../../../charts/radix-operator/files/tekton-pod-base.yaml) sets:
  - `automountServiceAccountToken: false`
  - pod `securityContext.runAsNonRoot: true` and `seccompProfile: {type: RuntimeDefault}`. The seccomp profile also applies to Tekton's own init containers (`prepare`, `place-scripts`).
- Node scheduling is not set by default. Configure `nodeSelector` or `affinity` in `config.runtime.tektonPodTemplate.overlay`.
- `imagePullSecrets` for the private image hubs and the external registry, if configured, are added to the pod template. The kubelet uses these to pull images; containers cannot read them.
- No workspace bindings. A pipeline that declares a required workspace cannot run.
- `taskRunSpecs` contains only defaults.

## Adding a new rule

1. Add a sentinel error to [errors.go](errors.go). Tests use `errors.Is` to check it.
2. Implement the check in [task_validations.go](task_validations.go) or [pipeline_validations.go](pipeline_validations.go). Collect every violation instead of returning on the first one, and name the offending step, sidecar or volume in the message.
3. Prefer allow-lists to deny-lists. New Kubernetes or Tekton fields should be rejected by default.
4. Add tests in a table that refers to the rule ID. Cover the rejected case and the allowed exceptions.
5. Add the rule to the tables in this README.
