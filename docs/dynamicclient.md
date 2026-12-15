# Migration from Static Kubernetes Clients to `dynamicClient`

This document tracks all packages in `radix-operator` that still depend on static Kubernetes clients (`kubernetes.Interface`, `radixclient.Interface`, `kedav2.Interface`, `secretProviderClient.Interface`, `certclient.Interface`, `prometheus`, `tekton`, `*kube.Kube` / `kubeUtil`, and `client-go` informers/listers), along with refactoring effort estimates, recommended migration order, and known caveats.

> Target client: controller-runtime's [`sigs.k8s.io/controller-runtime/pkg/client`](https://pkg.go.dev/sigs.k8s.io/controller-runtime/pkg/client) (`client.Client`), referred to throughout this repository as `dynamicClient`.

## Sizing Rubric

| Size | Typical Scope | Characteristics |
| --- | --- | --- |
| **XS** | 1–2 files, < 300 prod LOC | Mechanical swap; few or no `PrependReactor` tests; low blast radius |
| **S** | 2–5 files, 300–600 prod LOC | Straightforward CRUD + status updates; moderate unit test rewrites |
| **M** | 5–12 files, 600–1,200 prod LOC | Multiple resource types, RBAC/impersonation/watchers, or substantial test migration |
| **L** | 10–20 files, 1,200–2,500 prod LOC | Cross-cutting shared helpers, many callers, heavy `PrependReactor` or multi-client test suites |
| **XL** | 20+ files or architectural shift | Requires replacing informer/controller framework, per-user auth/impersonation clients, or retiring shared client packages |

---

## Already Migrated (Reference Baseline)

These packages use `dynamicClient` exclusively (production code and unit tests):

- [`pkg/apis/alert`](../pkg/apis/alert) (handler in `operator/alert` still needs a trivial `XS` cleanup)
- [`pkg/apis/batch`](../pkg/apis/batch) and [`operator/batch/handler.go`](../operator/batch/handler.go)
- [`pkg/apis/deployment`](../pkg/apis/deployment) and [`operator/deployment/handler.go`](../operator/deployment/handler.go)
- [`pkg/apis/volumemount`](../pkg/apis/volumemount)
- [`easyauth`](../easyauth) (entire binary)
- [`webhook`](../webhook) (all production code; only 1 test file still references `kubefake`)

Note: [`pkg/apis/scheme`](../pkg/apis/scheme) imports `k8s.io/client-go/kubernetes/scheme` solely to register built-in Kubernetes types into the controller-runtime scheme; it does not use a static client.

---

## Remaining Packages by Component

### 1. Core Operator Domain Packages (`pkg/apis/*`)

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`pkg/apis/dnsalias`](../pkg/apis/dnsalias) | 5 (275) | 1 (587) | `radixClient` (tests: `kubeClient`, `kubeUtil`, `promClient`, `radixClient`) | Yes | **XS** | HTTPRoute sync already uses `dynamicClient`; only `kube.GetActiveDeployment` and `UpdateStatus` use `radixClient`. Convert `PrependReactor` in test to `interceptor.NewClient`. |
| [`pkg/apis/networkpolicy`](../pkg/apis/networkpolicy) | 1 (231) | 1 (670) | `kubeClient`, `kubeUtil` | No | **XS** | Single resource type (`NetworkPolicy`); straightforward `CreateOrUpdate` + test migration. |
| [`pkg/apis/environment`](../pkg/apis/environment) | 2 (304) | 1 (376) | `kubeClient`, `kubeUtil`, `radixClient` | No | **S** | Manages `Namespace`, `LimitRange`, `RadixEnvironment` status, and env cleanup; has `PrependReactor` tests. |
| [`pkg/apis/application`](../pkg/apis/application) | 8 (757) | 2 (562) | `kubeClient`, `kubeUtil`, `radixClient` | No | **M** | Manages app namespace, RBAC (`Role`/`RoleBinding`), and `RadixRegistration` status; coupled to `operator/registration` and `api-server/api/test`. |
| [`pkg/apis/applicationconfig`](../pkg/apis/applicationconfig) | 11 (1,141) | 2 (1,792) | `kubeClient`, `kubeUtil`, `radixClient` | No | **L** | Reconciles build secrets, image hub secrets, service accounts, roles/rolebindings, `RadixEnvironment`, `RadixDNSAlias`, and `RadixApplication` status; large test suite with `PrependReactor`. |
| [`pkg/apis/job`](../pkg/apis/job) | 5 (1,308) | 5 (2,836) | `kubeClient`, `kubeUtil`, `radixClient` | Partial | **L** | Pipeline job syncer, history GC, owner refs, Kubernetes Jobs & Secrets; heavy unit tests (`PrependReactor`, builders). |
| [`pkg/apis/event`](../pkg/apis/event) | 1 (21) | 0 (0) | `kubeClient` (`CoreV1().Events`) | No | **XS** *(keep or swap)* | Thin wrapper around `client-go` `EventRecorder` (`EventBroadcaster`). Keep until controllers move to `controller-runtime` `Manager.GetEventRecorderFor(...)`. |
| [`pkg/apis/kube`](../pkg/apis/kube) | 22 (2,928) | 3 (720) | `kubeClient`, `radixClient`, `kedaClient`, `secretProviderClient`, `kubeInformers`/`Listers`, `radixInformers`/`Listers` | Partial | **XL** *(retire gradually)* | Legacy `kube.Kube` facade (`kubeUtil`). Do **not** migrate in place — delete methods as callers migrate, keeping only pure constants/helpers (label keys, ConfigMap builders, pod/job status helpers). |
| [`pkg/apis/test`](../pkg/apis/test) | 1 (416) | 0 (0) | `kubeClient`, `kubeUtil`, `radixClient`, `kedaClient`, `secretProviderClient` | Partial | **M** *(retire gradually)* | `test.Utils` builder/apply helper used by legacy tests (`application`, `applicationconfig`, `job`, `api-server`). Shrink and remove once callers move to `test.CreateClient` + YAML fixtures. |
| [`pkg/apis/utils`](../pkg/apis/utils) | 2 (210) | 0 (0) | All 7 static clients (`init.go`, `secrets.go`) | No | **S** *(retire last)* | `GetKubernetesClient(...)` constructs all static clientsets for `operator`, `api-server`, `pipeline-runner`, and `job-scheduler`. Remove individual clientsets as consumers finish migrating. |

### 2. Operator Handlers, Controllers & Schedulers (`operator/*`)

> **Important distinction:** `operator/*/handler.go` can be migrated immediately alongside its corresponding `pkg/apis/*` syncer (`XS` each), whereas `operator/*/controller.go` and `operator/common/controller.go` use `client-go` `SharedInformerFactory` + a custom workqueue and are best migrated together in one architectural step.

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`operator/alert`](../operator/alert) | 2 (220) | 1 (91) | Handler: `kubeClient`, `kubeUtil`; Controller: `kube/radix` informers | Yes | **XS** *(handler)* | `pkg/apis/alert` is already migrated; handler only calls `kubeutil.GetRadixAlert` once. Immediate quick win. |
| [`operator/dnsalias`](../operator/dnsalias) + [`internal`](../operator/dnsalias/internal) | 3 (265) | 0 (0) | Handler: `radixClient`; Controller: `kube/radix` informers | Yes | **XS** *(handler)* | Pair directly with `pkg/apis/dnsalias` migration + regenerate `syncerfactory_mock.go`. |
| [`operator/scheduler/tasks`](../operator/scheduler/tasks) | 1 (59) | 1 (138) | `kubeUtil` | No | **XS** | Single scheduled task (`radix_environments_cleanup.go`). |
| [`operator/environment`](../operator/environment) | 2 (327) | 0 (0) | Handler: `kubeClient`, `kubeUtil`, `radixClient`; Controller: informers | No | **XS** *(handler)* | Pair with `pkg/apis/environment`. |
| [`operator/registration`](../operator/registration) | 2 (235) | 0 (0) | Handler: `kubeClient`, `kubeUtil`, `radixClient`; Controller: informers | No | **XS** *(handler)* | Pair with `pkg/apis/application`. |
| [`operator/application`](../operator/application) | 2 (210) | 0 (0) | Handler: `kubeClient`, `kubeUtil`, `radixClient`; Controller: informers | No | **XS** *(handler)* | Pair with `pkg/apis/applicationconfig`. |
| [`operator/job`](../operator/job) | 2 (275) | 0 (0) | Handler: `kubeClient`, `kubeUtil`, `radixClient`; Controller: informers | Partial | **XS** *(handler)* | Pair with `pkg/apis/job`. |
| [`operator/batch`](../operator/batch) (controller only) | 1 (110) | 0 (0) | `kubeClient`, `radixClient`, `kube/radix` informers | Yes | **S** *(controller)* | Handler is already 100% `dynamicClient`; only `controller.go` still uses static informers. |
| [`operator/deployment`](../operator/deployment) (controller only) | 1 (177) | 0 (0) | `kubeClient`, `radixClient`, `kube/radix` informers | Yes | **S** *(controller)* | Handler is already 100% `dynamicClient`; only `controller.go` still uses static informers. |
| [`operator/common`](../operator/common) + all `operator/*/controller.go` + [`operator/main.go`](../operator/main.go) | 12 (~1,700) | 2 (~250) | `kubeInformers`, `radixInformers`, `kubeClient`, `radixClient`, `kubeUtil`, `kedaClient`, `secretProviderClient` | Partial | **XL** | Replacing `common.Controller` + `SharedInformerFactory` across all 8 controllers with controller-runtime `ctrl.Manager` (preserving namespace-partitioned locking, metrics, and secondary-resource owner watches). |

### 3. Pipeline Runner (`pipeline-runner/*`)

The pipeline runner already has `dynamicClient` wired into `model.PipelineInfo` and several steps (`build`, `preparepipeline`, `runpipeline`), making incremental migration practical.

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`pipeline-runner/steps/internal/radixconfig`](../pipeline-runner/steps/internal/radixconfig) | 1 (60) | 1 (184) | `radixClient` | No | **XS** | Single `apply.go` + test with reactor. |
| [`pipeline-runner/steps/internal/wait`](../pipeline-runner/steps/internal/wait) | 1 (121) | 1 (77) | `tektonClient` | No | **XS** | Polling/waiting on Tekton `PipelineRun`. |
| [`pipeline-runner/steps/internal/test`](../pipeline-runner/steps/internal/test) | 1 (45) | 0 (0) | `kubeClient` | No | **XS** | Small test helper. |
| [`pipeline-runner/internal/wait`](../pipeline-runner/internal/wait) | 1 (148) | 0 (0) | `kubeClient`, `kubeInformers` | No | **S** | Uses informer/wait on Kubernetes `Job`; needs `client.WithWatch` or polling with `dynamicClient`. |
| [`pipeline-runner/internal/watcher`](../pipeline-runner/internal/watcher) | 3 (180) | 2 (157) | `kubeClient`, `radixClient` | No | **S** | Watches `Namespace`, `ServiceAccount`, `RadixDeployment`; check watch vs poll semantics. |
| [`pipeline-runner/steps/deployconfig/internal`](../pipeline-runner/steps/deployconfig/internal) + [`deployconfig`](../pipeline-runner/steps/deployconfig) | 1 (169) | 1 (759) | `kubeClient`, `radixClient` (tests: `kedaClient`) | Partial | **S** | Only internal handler + test file. |
| [`pipeline-runner/steps/internal`](../pipeline-runner/steps/internal) | 1 (214) | 0 (0) | `kubeClient`, `radixClient` | No | **S** | Shared `deployment.go` helper used by deploy/promote steps. |
| [`pipeline-runner/steps/build`](../pipeline-runner/steps/build) | 1 (184) | 1 (228) | `kubeClient`, `radixClient`, `tektonClient` | Yes | **S** | Already partially on `dynamicClient`. |
| [`pipeline-runner/steps/applyconfig`](../pipeline-runner/steps/applyconfig) | 0 (0) | 1 (2,042) | Tests only: `kubeClient`, `radixClient`, `kedaClient` | Partial | **M** | Large test file (2,042 LOC) with reactors; prod step delegates to `steps/internal`. |
| [`pipeline-runner/steps/deploy`](../pipeline-runner/steps/deploy) | 0 (0) | 1 (682) | Tests only: `kubeClient`, `radixClient`, `kedaClient` | Partial | **S** | Test migration once `steps/internal` is converted. |
| [`pipeline-runner/steps/promote`](../pipeline-runner/steps/promote) | 0 (0) | 1 (969) | Tests only: `kubeClient`, `radixClient`, `kedaClient`, `secretProviderClient` | No | **M** | Test migration once `steps/internal` is converted. |
| [`pipeline-runner/steps/runpipeline`](../pipeline-runner/steps/runpipeline) | 1 (292) | 1 (838) | `kubeClient`, `radixClient`, `tektonClient` | Yes | **M** | Tekton `PipelineRun` + `RadixJob` status handling. |
| [`pipeline-runner/steps/preparepipeline`](../pipeline-runner/steps/preparepipeline) + [`internal`](../pipeline-runner/steps/preparepipeline/internal) | 1 (817) | 2 (2,662) | `kubeClient`, `radixClient`, `tektonClient` (tests: `kedaClient`, `kubeUtil`, `promClient`) | Yes | **L** | Largest step (817 prod LOC, 2,662 test LOC) with Tekton + reactors. |
| [`pipeline-runner/internal/runner`](../pipeline-runner/internal/runner) + [`pipeline-runner/model`](../pipeline-runner/model) (+ `mock`) | 3 (531) | 1 (150) | `kubeClient`, `radixClient`, `tektonClient` | Yes | **S** | Final wiring cleanup after all steps are converted (remove static clients from `PipelineInfo` and `runner/app.go`). |

### 4. Job Scheduler (`job-scheduler/*`)

`job-scheduler` currently has **no** `dynamicClient` wiring at all; all handlers and background packages use `kubeUtil` / `radixClient` / `radixInformers`.

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`job-scheduler/internal`](../job-scheduler/internal) | 2 (138) | 0 (0) | `kubeUtil`, `radixClient` | No | **XS** | Batch & payload helpers. |
| [`job-scheduler/internal/cronserver`](../job-scheduler/internal/cronserver) | 1 (172) | 1 (187) | `kubeUtil`, `radixClient` | No | **S** | Cron job triggering against `RadixBatch`. |
| [`job-scheduler/api/v1/handlers/batches`](../job-scheduler/api/v1/handlers/batches) | 1 (124) | 0 (0) | `kubeUtil` | No | **XS** | Thin handler over `handlers/internal`. |
| [`job-scheduler/api/v1/handlers/jobs`](../job-scheduler/api/v1/handlers/jobs) | 1 (192) | 0 (0) | `kubeUtil` | No | **S** | Thin handler over `handlers/internal`. |
| [`job-scheduler/api/v1/handlers/internal`](../job-scheduler/api/v1/handlers/internal) | 1 (500) | 0 (0) | `kubeUtil` | No | **M** | Core CRUD for `RadixBatch`, payload `Secret`s, and `RadixDeployment` lookups. |
| [`job-scheduler/pkg/batch`](../job-scheduler/pkg/batch) | 2 (548) | 0 (0) | `kubeUtil`, `radixClient` | No | **M** | Batch creation, status queries, and history cleanup. |
| [`job-scheduler/pkg/watcher`](../job-scheduler/pkg/watcher) | 1 (184) | 1 (410) | `radixClient`, `radixInformers` | No | **M** | Uses `radixInformers` + `Watch` + `PrependWatchReactor`; requires `cache.Cache` or `client.WithWatch`. |
| [`job-scheduler`](../job-scheduler) (`main.go`) + [`internal/test`](../job-scheduler/internal/test) | 3 (523) | 0 (0) | `kubeClient`, `kubeUtil`, `radixClient` | No | **S** | Bootstrap `dynamicClient` (and cache/watch) in `main.go` and update shared test setup. |

### 5. API Server (`api-server/*`)

`api-server` is the largest remaining area because it constructs **per-request user clients** (`accounts.Account` with bearer-token authentication for Kubernetes RBAC enforcement) alongside `ServiceAccount` clients, and centralizes reads through `api-server/api/kubequery`.

> **Key architectural prerequisite:** Before migrating individual `api-server` handlers, add a `DynamicClient client.Client` (uncached for `UserAccount` so every request authenticates with the caller's token!) to [`api-server/internal/accounts`](../api-server/internal/accounts) and [`api-server/api/utils/kubeutil.go`](../api-server/api/utils/kubeutil.go), and migrate [`api-server/api/kubequery`](../api-server/api/kubequery).

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`api-server/internal/accounts`](../api-server/internal/accounts) + [`api-server/api/utils`](../api-server/api/utils) + [`utils/access`](../api-server/api/utils/access) | 3 (250) | 0 (0) | All 6 static clients | No | **M** | Foundational: create uncached `client.Client` per user token (plus `SubjectAccessReview` in `utils/access`). |
| [`api-server/api/kubequery`](../api-server/api/kubequery) | 16 (614) | 16 (586) | `kubeClient`, `radixClient`, `kedaClient`, `certClient`, `secretProviderClient` | No | **L** | 16 thin query wrappers + 16 test files; mechanical per file, high leverage because almost every handler uses `kubequery`. |
| [`api-server/api/test`](../api-server/api/test) | 2 (489) | 0 (0) | All 7 static clients + `kubeUtil` | Yes | **M** | Shared test harness (`applysync.go`, `testutils.go`). Currently bridges `dynamicClient` back into legacy fake clients via `MirrorDynamicToStaticClients`; can be dramatically simplified once `api-server` handlers use `dynamicClient`. |
| [`api-server/api/metrics`](../api-server/api/metrics) | 1 (93) | 1 (94) | `radixClient` | No | **XS** | Small, self-contained. |
| [`api-server/api/privateimagehubs`](../api-server/api/privateimagehubs) + [`internal`](../api-server/api/privateimagehubs/internal) | 2 (149) | 1 (124) | `kubeUtil` | No | **S** | Secret CRUD via `kubeUtil`. |
| [`api-server/internal/pipelineservice`](../api-server/internal/pipelineservice) | 1 (267) | 1 (319) | `radixClient` | No | **S** | `RadixJob` creation/lookups. |
| [`api-server/api/environmentvariables`](../api-server/api/environmentvariables) | 1 (198) | 1 (246) | `kubeClient`, `kubeUtil` | Test only | **S** | Env-var & metadata `ConfigMap` updates. |
| [`api-server/api/alerting`](../api-server/api/alerting) | 1 (402) | 1 (413) | `kubeUtil` | No | **M** | `RadixAlert` + `Secret` CRUD with user impersonation. |
| [`api-server/api/githubwebhook`](../api-server/api/githubwebhook) | 1 (375) | 1 (766) | `radixClient` | No | **M** | `RadixRegistration` / `RadixApplication` lookups & `RadixJob` creation. |
| [`api-server/api/applications`](../api-server/api/applications) | 3 (911) | 1 (1,502) | `kubeClient`, `radixClient` | Test only | **L** | Core app registration/management handler + large controller test suite. |
| [`api-server/api/jobs`](../api-server/api/jobs) + [`internal`](../api-server/api/jobs/internal) | 2 (98) | 2 (1,218) | `tektonClient` (tests: all 7 clients) | No | **M** | Tekton `PipelineRun`/`TaskRun` queries + large controller tests. |
| [`api-server/api/deployments`](../api-server/api/deployments) | 0 (0) | 2 (1,893) | Tests only (prod uses `kubequery`) | Test only | **M** | Unblocked automatically once `kubequery` & `api-server/api/test` migrate; large test suite. |
| [`api-server/api/environments`](../api-server/api/environments) | 0 (0) | 6 (4,746) | Tests only (prod uses `kubequery`) | Test only | **L** | Largest test suite in `api-server` (6 files, 4,746 LOC, reactors); unblocked once `kubequery` & `api-server/api/test` migrate. |
| [`api-server/api/secrets`](../api-server/api/secrets) | 0 (0) | 2 (1,420) | Tests only (prod uses `kubequery`) | No | **M** | Unblocked once `kubequery` & `api-server/api/test` migrate. |
| [`api-server/api/events`](../api-server/api/events), [`buildsecrets`](../api-server/api/buildsecrets), [`buildstatus`](../api-server/api/buildstatus), [`configuration`](../api-server/api/configuration) | 0 (0) | 4 (894) | Tests only | No | **S** | Small test suites; trivial once `kubequery` & `api-server/api/test` migrate. |
| [`api-server/api/pods`](../api-server/api/pods) | 1 (134) | 0 (0) | `kubeClient` (`GetLogs`) | No | **N/A** *(keep)* | Streams pod logs via `CoreV1().Pods(ns).GetLogs(...)` — subresource streaming is not supported by controller-runtime `client.Client`. Keep `kubernetes.Interface` (or `CoreV1Client`) here. |

### 6. Webhook & End-to-End Tests (`webhook/*`, `e2e/*`)

| Package | Prod Files (LOC) | Test Files (LOC) | Static Clients Used | Dynamic Client Already Present? | Estimate | Complexity Drivers / Notes |
| --- | ---: | ---: | --- | :---: | :---: | --- |
| [`webhook/validation/radixapplication`](../webhook/validation/radixapplication) | 0 (0) | 1 (3,507) | Tests only: `kubeClient` (`kubefake`) | Yes | **XS** | Production code is already 100% `dynamicClient`; only remove leftover `kubefake` usage in test file. |
| [`e2e`](../e2e) + [`e2e/internal`](../e2e/internal) | 1 (56) | 3 (1,318) | `kubeClient` (`GetLogs`, `portforward.New` + `RESTClient`) | Yes | **N/A** *(keep)* | All CRUD assertions already use `dynamicClient`. Static `kubeClient` is retained solely for pod log collection (`diagnostics_test.go`) and port-forwarding (`internal/port_forward.go`), which controller-runtime `client.Client` does not provide. |

---

## Rollup Summary

| Area | Remaining Packages (excl. N/A) | Overall Estimate |
| --- | ---: | :---: |
| `pkg/apis/*` (syncers + retiring `kube`/`test`/`utils`) | 9 | **XL** (incremental per syncer: `XS`–`L` each) |
| `operator/*` handlers (`alert`, `dnsalias`, `environment`, `registration`, `application`, `job`, `scheduler`) | 7 | **S** total (`XS` per handler) |
| `operator/*` controllers & `operator/common` + `main.go` | 10 | **XL** (single framework migration to `ctrl.Manager`) |
| `pipeline-runner/*` | 14 | **L** (incremental per step) |
| `job-scheduler/*` | 8 | **L** (self-contained binary) |
| `api-server/*` (excl. `api/pods`) | 22 | **XL** (driven by `accounts`, `kubequery`, and ~13k LOC of tests) |
| `webhook/*` (test cleanup only) | 1 | **XS** |

---

## Recommended Migration Order

1. **Phase 1 — Operator Quick Wins (`XS`–`S` each, high momentum)**
   1. `operator/alert` (finish wiring already-migrated `pkg/apis/alert`)
   2. `pkg/apis/dnsalias` + `operator/dnsalias`
   3. `pkg/apis/networkpolicy`
   4. `operator/scheduler/tasks`
   5. `webhook/validation/radixapplication` (test cleanup)
   6. `pkg/apis/environment` + `operator/environment`
2. **Phase 2 — Remaining Operator Syncers (`M`–`L` each)**
   1. `pkg/apis/application` + `operator/registration`
   2. `pkg/apis/applicationconfig` + `operator/application`
   3. `pkg/apis/job` + `operator/job`
3. **Phase 3 — Operator Controller Runtime (`XL`)**
   - Migrate `operator/common` and all 8 `operator/*/controller.go` files from `SharedInformerFactory` to `controller-runtime` `ctrl.Manager` + `reconcile.Reconciler`, eliminating `kubeInformers`, `radixInformers`, `kubeUtil`, `kedaClient`, and `secretProviderClient` from `operator/main.go`.
4. **Phase 4 — `pipeline-runner` & `job-scheduler` (`L` each, can run in parallel)**
   - `pipeline-runner`: start with `steps/internal/*`, then `internal/wait` & `internal/watcher`, then individual steps (`deployconfig`, `build`, `applyconfig`, `deploy`, `promote`, `runpipeline`, `preparepipeline`), finally `model` & `internal/runner`.
   - `job-scheduler`: wire `dynamicClient` in `main.go`, convert `internal`, `pkg/batch`, `api/v1/handlers/*`, `internal/cronserver`, and finally `pkg/watcher`.
5. **Phase 5 — `api-server` (`XL`)**
   1. Add uncached per-request `dynamicClient` to `api-server/internal/accounts` and `api-server/api/utils`.
   2. Migrate `api-server/api/kubequery` (16 small files) and simplify `api-server/api/test` (remove `MirrorDynamicToStaticClients`).
   3. Migrate handlers (`metrics`, `privateimagehubs`, `pipelineservice`, `environmentvariables`, `alerting`, `githubwebhook`, `jobs`, `applications`) and remaining controller test suites (`deployments`, `environments`, `secrets`, `events`, `buildsecrets`, `buildstatus`, `configuration`).
6. **Phase 6 — Retire Legacy Client Packages**
   - Remove `kube.Kube` (`pkg/apis/kube/kube.go` and client methods), `pkg/apis/test/utils.go`, unused clientsets from `pkg/apis/utils/init.go`, and (once no external consumers remain) generated `pkg/client/clientset`, `pkg/client/informers`, and `pkg/client/listers`.

---

## Checklist & Caveats for Every Package Migration

### 1. RBAC `watch` Verbs (Cached `dynamicClient`)
Controller-runtime's cached client automatically starts a list+watch informer for every GVK that is read (`Get`/`List`). Verify the ClusterRole in [`charts/radix-operator/templates/radix-operator-rbac.yaml`](../charts/radix-operator/templates/radix-operator-rbac.yaml) grants `watch` (not just `get`/`list`).

Currently missing `watch` in `radix-operator-rbac.yaml`:
- `tekton.dev`: `pipelines`, `tasks` (currently `create, get, list, update`)
- `cert-manager.io`: `certificaterequests` (currently `get, list`)
- `secrets-store.csi.x-k8s.io`: `secretproviderclasspodstatuses` (currently `get, list`)

Also check the Helm RBAC templates for `api-server`, `job-scheduler`, and `pipeline-runner` before enabling cached clients in those binaries.

### 2. Status Subresources in [`pkg/apis/test/client.go`](../pkg/apis/test/client.go)
`fake.NewClientBuilder().WithStatusSubresource(...)` must include every CRD whose status is updated via `dynamicClient.Status().Update(...)`.

- **Already registered:** `RadixAlert`, `RadixBatch`, `RadixDeployment`, `RadixJob`
- **Still needed as packages migrate:** `RadixApplication`, `RadixDNSAlias`, `RadixEnvironment`, `RadixRegistration`

### 3. APIs That Must Stay on `client-go` (`kubernetes.Interface` / `rest.Config`)
Controller-runtime's `client.Client` intentionally does not cover non-CRUD subresource streaming/upgrade APIs:
- **Pod logs (`GetLogs`)**: [`api-server/api/pods`](../api-server/api/pods), [`e2e/diagnostics_test.go`](../e2e/diagnostics_test.go)
- **Port-forwarding (`portforward.New` + `RESTClient`)**: [`e2e/internal/port_forward.go`](../e2e/internal/port_forward.go)
- **User-impersonated requests in `api-server`**: Always construct an **uncached** `client.New(userCfg, client.Options{Scheme: ...})` per request; never share a cached informer client across different user tokens.

### 4. Testing & Behavior Differences to Watch For
- `Create` rejects non-empty `metadata.resourceVersion` and requires `metadata.namespace` on namespaced objects.
- `Update` / `Status().Update` enforces optimistic concurrency (`ResourceVersion` must match); always pass fresh objects from `dynamicClient` rather than reusing stale pre-`OnSync` structs.
- `controllerutil.SetControllerReference` sets `BlockOwnerDeletion: true` and rejects cross-namespace owner references.
- Replace `PrependReactor` in unit tests with `interceptor.NewClient(c.(client.WithWatch), interceptor.Funcs{...})`.
- Always use `client.IgnoreNotFound(err)` on deletes and log `controllerutil.CreateOrUpdate` operations whenever `op != controllerutil.OperationResultNone`.
