# Sub-pipeline step status

This document describes how the API server resolves the `Status` and `StatusReason` of sub-pipeline steps from the status of the Tekton `TaskRun`s that run them. The logic is implemented in `subPipelineStepStatusFor` in [job_handler.go](./job_handler.go).

## Background

The steps in a Tekton `TaskRun` run sequentially. A step starts only when the previous step has terminated with reason `Completed`.

Tekton reports progress in two places:

- The `Succeeded` condition in `status.conditions`, with a `status` (`Unknown`, `True` or `False`), a `reason` and a `message`.
- The per-step states in `status.steps`, each with a `waiting`, `running` or `terminated` property.

The per-step states are not reliable on their own. For example, Tekton starts all step containers at the same time, so a step can report `running` while it is in fact waiting for an earlier step to finish. The step status is therefore resolved from the condition first, and then from the step state.

No steps are returned for a `TaskRun` that does not yet have a `Succeeded` condition.

## Resolution rules

### Condition status `Unknown`

The `TaskRun` is preparing to run or is running.

| Condition reason | Step status | Status reason |
|---|---|---|
| `Running` | Resolved from the step state (see [Step state resolution](#step-state-resolution)) if the step is the first step or the previous step terminated with reason `Completed`. Otherwise `Waiting`. | From the step state, or empty when `Waiting` |
| Any other reason, e.g. `Pending` or `PullImageFailed` | `Waiting` | `waiting.reason` of the step if set, otherwise the condition's `reason` |

### Condition status `True`

All steps have run and terminated with reason `Completed`. A step can still have an exit code greater than 0 if `onError: continue` is set in the step spec. Each step is resolved from its step state (see [Step state resolution](#step-state-resolution)).

### Condition status `False`

The `TaskRun` failed. The step statuses depend on the condition's `reason`.

| Condition reason | Step status | Status reason |
|---|---|---|
| `StepFailed` | The first step, and steps whose previous step terminated with reason `Completed`, are resolved from the step state. All other steps are `Stopped`. | From the step state |
| `CreateContainerConfigError` | `Failed` | `waiting.message` of the step if set, otherwise the condition's `message` |
| `TaskRunCancelled` | Steps that terminated with a reason other than `TaskRunCancelled` are resolved from the step state. All other steps are `Stopped`. | From the step state, or the condition's `message` when `Stopped` |
| Any other reason, e.g. `TaskRunImagePullFailed`, `PodCreationFailed`, `TaskRunTimeout` | `Failed` | The condition's `message` |

### Step state resolution

When a rule above says a step is resolved from its step state, the following applies:

| Step state | Step status | Status reason | Started / Ended |
|---|---|---|---|
| `terminated` with exit code 0 | `Succeeded` | Empty | From `terminated` |
| `terminated` with exit code greater than 0 | `Failed` | `Failed with exit code {code}` | From `terminated` |
| `running` | `Running` | Empty | Started from `running` |
| `waiting` or no state | `Waiting` | Empty | Not set |

## Examples

The examples below are real `TaskRun` statuses, captured by watching the `TaskRun` with `kubectl -w` while a sub-pipeline task ran. Each example shows the `TaskRun` status as it changed during its lifecycle: no condition, then `Pending`, then `Running` (where applicable), and finally `True` or `False`. Only the `name`, `conditions` and `steps` fields are included.

All examples use a task with three steps: `clone`, `sayhello` and `saygoodbye`.

### Successful TaskRun where all steps exit with code 0

| Condition status | Condition reason |
|---|---|
| `True` | `Succeeded` |

All steps have status `Succeeded`.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Succeeded` |  |
| `sayhello` | `Succeeded` |  |
| `saygoodbye` | `Succeeded` |  |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:39Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:39Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:40Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:40Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:41Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:43Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:30:42Z"
      }
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:30:43Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:30:43Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:30:43Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://817ccd055c6e893cbc49a13b2e1fcea44f01cd511bfbc9a59ce8a284727b26ed",
        "exitCode": 0,
        "finishedAt": "2026-12-01T09:30:58Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T09:30:42Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:30:43Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:30:43Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerf52b21a7bcb9c53955d9c98a598712f6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:31:10Z",
      "message": "All Steps have completed executing",
      "reason": "Succeeded",
      "status": "True",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://817ccd055c6e893cbc49a13b2e1fcea44f01cd511bfbc9a59ce8a284727b26ed",
        "exitCode": 0,
        "finishedAt": "2026-12-01T09:30:58Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T09:30:42Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://2ea54b72f854e6ffce5d17023971cc401fd1bcd6df5369ddbb0f826712286090",
        "exitCode": 0,
        "finishedAt": "2026-12-01T09:31:09Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T09:30:59Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://8609c5067cab1aba1de9c549a67f0f8e57bd686f46951199c30a5fd2f2b627ef",
        "exitCode": 0,
        "finishedAt": "2026-12-01T09:31:09Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T09:31:09Z"
      },
      "terminationReason": "Completed"
    }
  ]
}
```

</details>

### Successful TaskRun where a step exits with a non-zero code and reason `Completed`

| Condition status | Condition reason |
|---|---|
| `True` | `Succeeded` |

The `sayhello` step has `onError: continue` and exits with code 1. Steps with an exit code greater than 0 have status `Failed`. The other steps have status `Succeeded`.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Succeeded` |  |
| `sayhello` | `Failed` | Failed with exit code 1 |
| `saygoodbye` | `Succeeded` |  |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:06Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:06Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:07Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:08Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:09Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:10Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:09Z"
      }
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:10Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:10Z"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:10Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://956397584bdf3148c0016a38ba1d1ae7a20635f64040c4f6f256a26a3027a728",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:34:26Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:09Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:10Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:10Z"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:10Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://956397584bdf3148c0016a38ba1d1ae7a20635f64040c4f6f256a26a3027a728",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:34:26Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:09Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://b52b6d3622bf2fddc1b96a83107b16bbf3ffe616f70a0879039cb18e80117546",
        "exitCode": 1,
        "finishedAt": "2026-12-01T10:34:36Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:26Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:34:10Z"
      }
    }
  ]
}
{
  "name": "radix-pipelineracd5ba0e1b12614b107908f976954aa8-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:34:47Z",
      "message": "All Steps have completed executing",
      "reason": "Succeeded",
      "status": "True",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://956397584bdf3148c0016a38ba1d1ae7a20635f64040c4f6f256a26a3027a728",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:34:26Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:09Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://b52b6d3622bf2fddc1b96a83107b16bbf3ffe616f70a0879039cb18e80117546",
        "exitCode": 1,
        "finishedAt": "2026-12-01T10:34:36Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:26Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://a0ceef0f292bcb8760ec022ef6bbae9245d356a6d6ddc88a730c271207dcdf89",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:34:46Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:34:36Z"
      },
      "terminationReason": "Completed"
    }
  ]
}
```

</details>

### Failed TaskRun with reason `StepFailed`

| Condition status | Condition reason |
|---|---|
| `False` | `StepFailed` |

The `sayhello` step exits with code 1 and reason `Error`. The failed step has status `Failed` with status reason `Failed with exit code {code}`. All steps after the failed step have status `Stopped`.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Succeeded` |  |
| `sayhello` | `Failed` | Failed with exit code 1 |
| `saygoodbye` | `Stopped` |  |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:31Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:31Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:32Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:33Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:34Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:37:34Z"
      }
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:37:35Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:37:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:37:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://ab9dc220b1863dd2bc64145e1d52ff1118325317556fba102d7431ffbad9b43c",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:37:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:37:34Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:37:35Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T10:37:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipeliner3f22e621ef9ba8a66bc7d594ff711fec-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T10:38:02Z",
      "message": "\"step-sayhello\" exited with code 1: Error",
      "reason": "StepFailed",
      "status": "False",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://ab9dc220b1863dd2bc64145e1d52ff1118325317556fba102d7431ffbad9b43c",
        "exitCode": 0,
        "finishedAt": "2026-12-01T10:37:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-01T10:37:34Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://e161706b467ad72eaf722a31048501367c0f51ac907f67136ea34fe8b9085194",
        "exitCode": 1,
        "finishedAt": "2026-12-01T10:38:01Z",
        "reason": "Error",
        "startedAt": "2026-12-01T10:37:51Z"
      },
      "terminationReason": "Error"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://40544e14da62752fc52f9871e9a5f63731071c6724ec90cd411c0022924ea550",
        "exitCode": 1,
        "finishedAt": "2026-12-01T10:38:01Z",
        "reason": "Error",
        "startedAt": "2026-12-01T10:38:01Z"
      },
      "terminationReason": "Skipped"
    }
  ]
}
```

</details>

### Failed TaskRun with reason `CreateContainerConfigError`

| Condition status | Condition reason |
|---|---|
| `False` | `CreateContainerConfigError` |

All steps have status `Failed`. The status reason is the step's `waiting.message` if set, otherwise the condition's `message`.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Failed` | Condition message |
| `sayhello` | `Failed` | `waiting.message` of the step |
| `saygoodbye` | `Failed` | Condition message |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:04Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:04Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:05Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:09Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:12Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerd9ba5889018f8cdf6b129f7bb5edd9ac-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:50:20Z",
      "message": "Failed to create pod due to config error",
      "reason": "CreateContainerConfigError",
      "status": "False",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:50:15Z"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "message": "container has runAsNonRoot and image will run as root (pod: \"radix-pipelinerd9ba5889018fc13da8d05cdbb86aa59d52ef10e46896-pod_oauth-demo-app(e9059a6a-6643-4a42-bb74-8a5405b138a1)\", container: step-sayhello)",
        "reason": "CreateContainerConfigError"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:50:20Z"
      }
    }
  ]
}
```

</details>

### Failed TaskRun with reason `TaskRunImagePullFailed`

| Condition status | Condition reason |
|---|---|
| `False` | `TaskRunImagePullFailed` |

All steps have status `Failed` with the condition's `message` as status reason.

While the condition status is `Unknown` with reason `PullImageFailed`, all steps have status `Waiting`. The status reason is the step's `waiting.reason` (`ErrImagePull` or `ImagePullBackOff` for `sayhello`) if set, otherwise the condition's `reason`.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Failed` | Condition message |
| `sayhello` | `Failed` | Condition message |
| `saygoodbye` | `Failed` | Condition message |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:17Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:17Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:17Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:18Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:19Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:21Z",
      "message": "build step \"step-sayhello\" is pending with reason \"failed to pull and unpack image \\\"docker.io/library/alpinelatest:latest\\\": failed to resolve image: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed\"",
      "reason": "PullImageFailed",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:33:20Z"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "message": "failed to pull and unpack image \"docker.io/library/alpinelatest:latest\": failed to resolve image: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed",
        "reason": "ErrImagePull"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:33:21Z"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:22Z",
      "message": "build step \"step-sayhello\" is pending with reason \"Back-off pulling image \\\"alpinelatest\\\": ErrImagePull: failed to pull and unpack image \\\"docker.io/library/alpinelatest:latest\\\": failed to resolve image: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed\"",
      "reason": "PullImageFailed",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:33:20Z"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "message": "Back-off pulling image \"alpinelatest\": ErrImagePull: failed to pull and unpack image \"docker.io/library/alpinelatest:latest\": failed to resolve image: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed",
        "reason": "ImagePullBackOff"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-01T09:33:21Z"
      }
    }
  ]
}
{
  "name": "radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:33:22Z",
      "message": "the step \"sayhello\" in TaskRun \"radix-pipeliner414925f503bc782ebd171c5b4f19e1a6-some-build-task\" failed to pull the image \"\". The pod errored with the message: \"Back-off pulling image \"alpinelatest\": ErrImagePull: failed to pull and unpack image \"docker.io/library/alpinelatest:latest\": failed to resolve image: pull access denied, repository does not exist or may require authorization: server message: insufficient_scope: authorization failed.\"",
      "reason": "TaskRunImagePullFailed",
      "status": "False",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "exitCode": 1,
        "finishedAt": "2026-12-01T09:33:22Z",
        "message": "Step clone terminated as pod radix-pipeliner414925f503bce9776ab22ec603674fd7e070f2a62a4c-pod is terminated",
        "reason": "TaskRunImagePullFailed",
        "startedAt": "2026-12-01T09:33:20Z"
      },
      "terminationReason": "TaskRunImagePullFailed"
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "exitCode": 1,
        "finishedAt": "2026-12-01T09:33:22Z",
        "message": "Step sayhello terminated as pod radix-pipeliner414925f503bce9776ab22ec603674fd7e070f2a62a4c-pod is terminated",
        "reason": "TaskRunImagePullFailed",
        "startedAt": "2026-12-01T09:33:16Z"
      },
      "terminationReason": "TaskRunImagePullFailed"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "terminated": {
        "exitCode": 1,
        "finishedAt": "2026-12-01T09:33:22Z",
        "message": "Step saygoodbye terminated as pod radix-pipeliner414925f503bce9776ab22ec603674fd7e070f2a62a4c-pod is terminated",
        "reason": "TaskRunImagePullFailed",
        "startedAt": "2026-12-01T09:33:21Z"
      },
      "terminationReason": "TaskRunImagePullFailed"
    }
  ]
}
```

</details>

### Failed TaskRun with reason `PodCreationFailed`

| Condition status | Condition reason |
|---|---|
| `False` | `PodCreationFailed` |

The pod is never created, so the steps have no state. All steps have status `Failed` with the condition's `message` as status reason.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Failed` | Condition message |
| `sayhello` | `Failed` | Condition message |
| `saygoodbye` | `Failed` | Condition message |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipeliner4072a72d0fe1271b46d0c00cc7864b32-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner4072a72d0fe1271b46d0c00cc7864b32-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipeliner4072a72d0fe1271b46d0c00cc7864b32-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-01T09:56:42Z",
      "message": "failed to create task run pod \"radix-pipeliner4072a72d0fe1271b46d0c00cc7864b32-some-build-task\": Pod \"radix-pipeliner4072a72d0fe1b2c56a4e79791aa4f8049e4b3019a0cf-pod\" is invalid: spec.containers[1].volumeMounts[2].name: Not found: \"source-volume2\". Maybe missing or invalid Task oauth-demo-app/radix-task-dev-kzlmc-chat-7k0zs-20261201095640-tveix",
      "reason": "PodCreationFailed",
      "status": "False",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
```

</details>

### Failed TaskRun with reason `TaskRunCancelled`

| Condition status | Condition reason |
|---|---|
| `False` | `TaskRunCancelled` |

The `TaskRun` is cancelled while `saygoodbye` is running. The `clone` step has `onError: continue` and exits with code 1, and `sayhello` completes before the cancellation. Steps that terminated with a reason other than `TaskRunCancelled` are resolved from the step state. Steps that terminated with reason `TaskRunCancelled` have status `Stopped` with the condition's `message` as status reason.

Final step statuses:

| Step | Status | Status reason |
|---|---|---|
| `clone` | `Failed` | Failed with exit code 1 |
| `sayhello` | `Succeeded` |  |
| `saygoodbye` | `Stopped` | Condition message |

<details>
<summary>TaskRun status progression</summary>

```json
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": null,
  "steps": null
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:30Z",
      "message": "Pending",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "name": "clone",
      "provenance": {}
    },
    {
      "name": "sayhello",
      "provenance": {}
    },
    {
      "name": "saygoodbye",
      "provenance": {}
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:30Z",
      "message": "pod status \"PodReadyToStartContainers\":\"False\"; message: \"\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:31Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [prepare place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:32Z",
      "message": "pod status \"Initialized\":\"False\"; message: \"containers with incomplete status: [place-scripts]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:33Z",
      "message": "pod status \"Ready\":\"False\"; message: \"containers with unready status: [step-clone step-sayhello step-saygoodbye]\"",
      "reason": "Pending",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "name": "clone",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-sayhello",
      "name": "sayhello",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    },
    {
      "container": "step-saygoodbye",
      "name": "saygoodbye",
      "provenance": {},
      "waiting": {
        "reason": "PodInitializing"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:34Z"
      }
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:34Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://cffeb19ebc0eba0d9eeddfc247fa4bf3d6d69bb02b527392ee111bc1ad1b48f7",
        "exitCode": 1,
        "finishedAt": "2026-12-03T10:38:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:34Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:34Z"
      }
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://cffeb19ebc0eba0d9eeddfc247fa4bf3d6d69bb02b527392ee111bc1ad1b48f7",
        "exitCode": 1,
        "finishedAt": "2026-12-03T10:38:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:34Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://c736dfc929cc46380dfdde2418c930243acc0187996ac472a59aa3e6baa1e050",
        "exitCode": 0,
        "finishedAt": "2026-12-03T10:39:00Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:50Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:38:35Z",
      "message": "Not all Steps in the Task have finished executing",
      "reason": "Running",
      "status": "Unknown",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://cffeb19ebc0eba0d9eeddfc247fa4bf3d6d69bb02b527392ee111bc1ad1b48f7",
        "exitCode": 1,
        "finishedAt": "2026-12-03T10:38:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:34Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://c736dfc929cc46380dfdde2418c930243acc0187996ac472a59aa3e6baa1e050",
        "exitCode": 0,
        "finishedAt": "2026-12-03T10:39:00Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:50Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "running": {
        "startedAt": "2026-12-03T10:38:35Z"
      }
    }
  ]
}
{
  "name": "radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task",
  "conditions": [
    {
      "lastTransitionTime": "2026-12-03T10:39:21Z",
      "message": "TaskRun \"radix-pipelinerfb9d2a1ae84dd554e9d5f4d0914f23d2-some-build-task\" was cancelled. ",
      "reason": "TaskRunCancelled",
      "status": "False",
      "type": "Succeeded"
    }
  ],
  "steps": [
    {
      "container": "step-clone",
      "imageID": "docker.io/alpine/git@sha256:27279f417b0d0f6267fe22468fb12ecc2dd84783e6b44a6642d1c31f61e174b7",
      "name": "clone",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://cffeb19ebc0eba0d9eeddfc247fa4bf3d6d69bb02b527392ee111bc1ad1b48f7",
        "exitCode": 1,
        "finishedAt": "2026-12-03T10:38:50Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:34Z"
      },
      "terminationReason": "Continued"
    },
    {
      "container": "step-sayhello",
      "imageID": "docker.io/library/alpine@sha256:f59abe656b692d901e184be3445e084786602108599d2a51d229c0f5a48c71bf",
      "name": "sayhello",
      "provenance": {},
      "terminated": {
        "containerID": "containerd://c736dfc929cc46380dfdde2418c930243acc0187996ac472a59aa3e6baa1e050",
        "exitCode": 0,
        "finishedAt": "2026-12-03T10:39:00Z",
        "reason": "Completed",
        "startedAt": "2026-12-03T10:38:50Z"
      },
      "terminationReason": "Completed"
    },
    {
      "container": "step-saygoodbye",
      "imageID": "docker.io/library/alpine@sha256:469c9ea410b9215eaee7976ba6c0639039b444be8e5d638f7abbada189971eb2",
      "name": "saygoodbye",
      "provenance": {},
      "terminated": {
        "exitCode": 1,
        "finishedAt": "2026-12-03T10:39:21Z",
        "message": "Step saygoodbye terminated as pod radix-pipelinerfb9d2a1ae84d7aa84a13ffc758dd5f28abbd362c01f7-pod is terminated",
        "reason": "TaskRunCancelled",
        "startedAt": "2026-12-03T10:38:35Z"
      },
      "terminationReason": "TaskRunCancelled"
    }
  ]
}
```

</details>

### Failed TaskRun with any other reason

| Condition status | Condition reason |
|---|---|
| `False` | Any reason not listed above |

All steps have status `Failed` with the condition's `message` as status reason. No example is included.
