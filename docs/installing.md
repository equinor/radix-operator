# Installing Radix Operator

This guide explains how to install the `radix-operator` Helm chart, from a minimal bare-bones setup to a recommended production configuration, and documents important limitations around runtime pod templates and overlays.

## Prerequisites

- Kubernetes `>= 1.35.0` (the chart's `kubeVersion`). The operator is built against the Kubernetes 1.37 client libraries (`k8s.io/* v0.37`). The bundled base templates include the API server defaults that apply to all supported versions, see [Base templates include API server defaults](#6-base-templates-include-api-server-defaults)
- Helm v3 (with OCI support)
- Container registries for pipeline images and build cache (`config.pipelineRunner`)

### Required third-party CRDs

Install these CRDs before installing the `radix-operator` Helm chart:

- **Gateway API** (`Gateway`, `HTTPRoute`, etc.) and a `Gateway` resource (e.g. Istio Gateway) referenced by `config.operator.gateway`
- **Prometheus Operator CRDs** (`ServiceMonitor`, `PrometheusRule`, etc.)
- **KEDA CRDs** (`ScaledObject`, `TriggerAuthentication`) for horizontal scaling
- **cert-manager** (CRDs and controllers) if using `config.common.certificateAutomation` or `radix-easyauth`

### Required bootstrap Secrets (`default` namespace)

The registration and job controllers expect the following `Opaque` Secrets in the `default` namespace and copy them into each application namespace:

- **`radix-known-hosts-git`** — key `known_hosts` containing SSH host keys for cloning application Git repositories in pipelines
- **`radix-sp-buildah-azure`** — keys `username` and `password` containing container registry credentials for image builds
- **`radix-app-registry`** — keys `username` and `password` containing credentials for the application/cache container registry

### Optional cluster components

- **Azure Blob CSI driver (`blob.csi.azure.com`)** — required if applications use BlobFuse2 volume mounts
- **`radix-easyauth`** — separate Helm chart (`charts/radix-easyauth`) if using EasyAuth (requires `cert-manager` and Dex/Postgres)

---

## Bare-bones installation

The chart enforces a small set of required values (see [radix-common-config.yaml](../charts/radix-operator/templates/radix-common-config.yaml)). All runtime pod templates (`jobTemplate`, `componentTemplate`, `pipelineRunnerTemplate`, etc.) automatically fall back to the bundled `*-base.yaml` files in [charts/radix-operator/files/](../charts/radix-operator/files/).

Save the following as `values-barebones.yaml`:

```yaml
config:
  common:
    dnsZone: radix.example.com
    clusterName: my-cluster
    clusterType: development
    appAliasBaseURL: app.radix.example.com

  pipelineRunner:
    containerRegistry: registry.example.com
    cacheContainerRegistry: registry.example.com

  operator:
    azureKeyVaultTenantID: "00000000-0000-0000-0000-000000000000"
    gateway:
      name: gateway
      namespace: istio-system

  apiServer:
    prometheusUrl: http://prometheus.monitoring.svc.cluster.local:9090
    authenticators:
      oidc:
        issuer: https://issuer.example.com/
        audience: radix-api

rbac:
  createApp:
    groups:
      - "<platform-users-group-id>"

# Disable optional integrations if not present in your cluster
radixApiServer:
  serviceMonitor:
    enabled: false
  routes:
    main:
      enabled: false
```

Install the chart with Helm:

```bash
helm upgrade --install radix-operator \
  oci://ghcr.io/equinor/radix/charts/radix-operator \
  --namespace default \
  -f values-barebones.yaml
```

> **Note:** If you enable `oauth2` on Radix applications, set `config.common.oauth2Proxy.proxyDefaults.oidc.issuerUrl` to a discoverable OIDC issuer URL (otherwise `oauth2-proxy` exits on startup).

---

## Recommended installation

For production clusters, configure:

- **Controller concurrency and Kubernetes client rate limits** (`config.operator`)
- **Certificate automation and OAuth2 proxy defaults** (`config.common`)
- **Webhook guardrails and reserved DNS aliases** (`config.webhook`)
- **API server authenticators, autoscaling, NetworkPolicy, and Gateway HTTPRoutes** (`config.apiServer`, `radixApiServer`)
- **Runtime pod template overlays** (`config.runtime`), pinning third-party image tags and setting default workload resources
- **Operator pod hardening** (`resources`, `securityContext`, `seccompProfile`, `rbac`)

Save the following as `values-recommended.yaml` and replace the `<...>` placeholders with your cluster values:

```yaml
config:
  common:
    dnsZone: radix.example.com
    clusterName: prod-1
    clusterType: production
    appAliasBaseURL: app.radix.example.com
    externalRegistryAuthSecret: radix-external-registry-default-auth
    oauth2Proxy:
      proxyDefaults:
        oidc:
          issuerUrl: "https://login.microsoftonline.com/<tenant-id>/v2.0"
          skipDiscovery: false
    certificateAutomation:
      defaultIssuer: letsencrypt
      issuers:
        letsencrypt:
          clusterIssuerName: letsencrypt-http01
          renewBefore: 720h
          duration: 2160h

  pipelineRunner:
    containerRegistry: <platform-registry.example.com>
    cacheContainerRegistry: <app-cache-registry.example.com>

  operator:
    logLevel: info
    logPrettyPrint: false
    registrationControllerThreads: 21
    applicationControllerThreads: 21
    environmentControllerThreads: 21
    deploymentControllerThreads: 21
    jobControllerThreads: 21
    alertControllerThreads: 21
    kubeClientRateLimitBurst: 500
    kubeClientRateLimitQPS: 500
    batchSafeToRestartJobThreshold: 259200 # 3 days in seconds
    azureKeyVaultTenantID: "<tenant-id>"
    defaultAppAdminGroups: []

    appNsLimitRange:
      defaultMemory: 500M

    podSecurityStandard:
      appNamespace:
        enforce:
          level: "privileged"
          version: "latest"
      envNamespace:
        enforce:
          level: "baseline"
          version: "latest"

    gateway:
      name: gateway
      namespace: istio-system
      sectionName: https

  webhook:
    requireGroups: true
    requireConfigurationItem: true
    reservedAppDNSAliases:
      console: radix-web-console
    reservedDNSAliases:
      - grafana
      - prometheus
      - app
      - api
      - webhook

  apiServer:
    prometheusUrl: http://prometheus.monitoring.svc.cluster.local:9090
    useProfiler: false
    clusterOidcIssuers:
      - https://oidc.example.com/cluster-1
    clusterEgressIps:
      - 203.0.113.10
    authenticators:
      azure:
        issuer: https://sts.windows.net/<tenant-id>/
        audience: <api-client-id>
      kubernetes:
        issuer: <kubernetes-oidc-issuer-url>
        audience: <kubernetes-oidc-issuer-url>

  runtime:
    # Pin third-party images and set default resources in overlays.
    jobAuxTemplate:
      overlay:
        spec:
          containers:
            - name: aux
              image: docker.io/bash:<bash-tag>
              imagePullPolicy: IfNotPresent

    pipelineRunnerTemplate:
      overlay:
        spec:
          initContainers:
            - name: clone-config
              image: docker.io/alpine/git:<git-tag>
              imagePullPolicy: IfNotPresent

    pipelineBuilderTemplate:
      overlay:
        spec:
          initContainers:
            - name: clone
              image: docker.io/alpine/git:<git-tag>
              imagePullPolicy: IfNotPresent
              resources:
                limits:
                  cpu: "1"
                  memory: 2G
                requests:
                  cpu: 100m
                  memory: 250M
          containers:
            - name: build
              image: ghcr.io/equinor/radix/buildkit-builder:<builder-tag>
              imagePullPolicy: IfNotPresent
              resources:
                limits:
                  cpu: "2"
                  memory: 10G
                requests:
                  cpu: 800m
                  memory: 1G

    # Tekton pod.Template, so fields are set without "spec".
    tektonPodTemplate:
      overlay:
        nodeSelector:
          kubernetes.io/arch: amd64
          kubernetes.io/os: linux

    oauth2ProxyTemplate:
      overlay:
        spec:
          containers:
            - name: proxy
              image: quay.io/oauth2-proxy/oauth2-proxy:<oauth2-proxy-tag>

    oauth2SessionStoreTemplate:
      overlay:
        spec:
          containers:
            - name: session-store
              image: docker.io/redis:<redis-tag>

    jobTemplate:
      overlay:
        spec:
          containers:
            - name: workload
              resources:
                limits:
                  memory: 500M
                requests:
                  cpu: 100m
                  memory: 500M

resources:
  limits:
    cpu: "2"
    memory: 2Gi
  requests:
    cpu: 100m
    memory: 1Gi

securityContext:
  readOnlyRootFilesystem: true

seccompProfile:
  image:
    repository: docker.io/alpine
    tag: "<alpine-tag>"
    pullSecrets:
      - radix-external-registry-default-auth
  installer:
    resources:
      limits:
        cpu: 10m
        memory: 20Mi
      requests:
        cpu: 10m
        memory: 10Mi

rbac:
  createApp:
    groups:
      - "<platform-users-group-id>"

radixApiServer:
  autoscaling:
    minReplicas: 2
  routes:
    main:
      enabled: true
      hostnames:
        - api.radix.example.com
        - api.prod-1.radix.example.com
  networkPolicy:
    enabled: true
    ingress:
      from:
        - namespaceSelector:
            matchLabels:
              purpose: radix-base-ns
          podSelector:
            matchLabels:
              app.kubernetes.io/name: prometheus
        - namespaceSelector:
            matchLabels:
              purpose: radix-base-ns
          podSelector:
            matchLabels:
              gateway.networking.k8s.io/gateway-name: gateway
```

> **Node scheduling (`nodeSelector` vs `affinity`):** If you configure node scheduling under `config.runtime` (`*.overlay`, `architectures`, `nodeTypes`), use **either only `nodeSelector` or only `affinity`** across your templates — avoid mixing them. Because templates are merged with Strategic Merge Patch (`kubemerge`), `nodeSelector` merges by map key while `affinity` is a separate field whose `nodeSelectorTerms` is an atomic list, and empty values cannot clear a field set in an earlier layer. Mixing `nodeSelector` in one layer and `affinity` in another leaves both constraints active on the resulting pod, which can make pods unschedulable.

Install or upgrade with Helm:

```bash
helm upgrade --install radix-operator \
  oci://ghcr.io/equinor/radix/charts/radix-operator \
  --namespace default \
  -f values-recommended.yaml
```

---

## Runtime template overlays and limitations

Runtime pod templates under `config.runtime` are merged using Kubernetes Strategic Merge Patch ([pkg/apis/utils/kubemerge](../pkg/apis/utils/kubemerge/README.md)). For batch jobs, templates are resolved in this order:

1. `jobTemplate.base` (defaults to [charts/radix-operator/files/job-base.yaml](../charts/radix-operator/files/job-base.yaml))
2. `jobTemplate.overlay`
3. Target template: `nodeTypes.<name>.workloadTemplate` if `runtime.nodeType` is set, otherwise `architectures.<arch>.jobTemplate`
4. Container named `workload` is renamed to the Radix job component name
5. Radix-generated `PodTemplateSpec` (user image, env, ports, volumes, `resources`, `securityContext`, `command`, `args`, etc.)
6. Resource sanitization (`SanitizePodResources`)

Keep the following limitations in mind when writing overlays:

### 1. Templates only configure `PodTemplateSpec` (not `JobSpec`)

`jobTemplate.base` and `jobTemplate.overlay` are typed as `corev1.PodTemplateSpec`. Kubernetes `batchv1.JobSpec` fields cannot be set in `jobTemplate`, including:

- `ttlSecondsAfterFinished` (hardcoded to `86400` seconds)
- Default `backoffLimit` (`0` when neither the job component nor batch job specifies one)

### 2. Strategic Merge Patch semantics (`kubemerge`)

- **Keyed lists are merged by key:** `containers`, `env`, `volumes`, and `imagePullSecrets` merge by `name`; `ports` by `containerPort`; `volumeMounts` by `mountPath`.
- **Maps merge by key; scalars in later layers win.**
- **Atomic lists are replaced, not appended:** `tolerations`, `command`, `args`, and `affinity.nodeAffinity.requiredDuringSchedulingIgnoredDuringExecution.nodeSelectorTerms` are completely replaced by any later layer that sets them.
- **Empty values cannot clear a base/overlay field:** Omitting a field or setting it to empty/null in a later layer does not remove a value set in `base` or `overlay`.
- **Probe handlers cannot change type:** Probe handlers (`exec`, `httpGet`, `tcpSocket`, `grpc`) merge field-by-field; an overlay must use the same handler type as `base`.
- **Env `value` does not clear `valueFrom`:** Setting `env[].value` in an overlay does not remove `env[].valueFrom` from `base` (both end up set).

### 3. Do not mix `nodeSelector` and `affinity`, and avoid pool-specific scheduling in `jobTemplate.overlay`

Pick **either `nodeSelector` or `affinity`** consistently across all template layers (`base`, `overlay`, `architectures`, and `nodeTypes`) and avoid mixing them:

- `nodeSelector` and `affinity` are independent fields on `PodSpec`, and empty values in a later layer cannot clear a field set in an earlier layer. Mixing `nodeSelector` in one layer and `affinity` in another keeps **both** constraints active on the merged pod, which can produce conflicting requirements and unschedulable pods.
- Because `nodeTypes.<name>.workloadTemplate` merges on top of `jobTemplate.overlay`, if `jobTemplate.overlay` sets pool-specific `affinity` or `nodeSelector` (for example requiring `nodepooltasks`) and a `nodeType` does not override the same mechanism, pods using that `nodeType` will inherit the pool constraint from `jobTemplate.overlay` and become unschedulable unless those nodes also match it.
- Conversely, if `architectures.<arch>.jobTemplate` defines its own `nodeSelectorTerms` or `tolerations`, it replaces (rather than appends to) the ones from `jobTemplate.overlay`.

Place pool-specific scheduling rules (`affinity`/`nodeSelector` and `tolerations`) in `architectures.<arch>.jobTemplate` (and `nodeTypes.<name>.workloadTemplate`), and keep `jobTemplate.overlay` for defaults that apply to all jobs (such as `resources`).

### 4. Default `resources` in `jobTemplate.overlay` act as a floor for limits-only specs

After merging, `SanitizePodResources` ensures no container has a `limit` lower than its `request` by raising `limits.<resource>` to match `requests.<resource>`:

- **User sets `requests.memory: 1Gi` (no limit):** merges with overlay `limits.memory: 500M`, then `SanitizePodResources` lifts `limits.memory` to `1Gi`.
- **User sets only a *lower* limit (no request):** e.g., `limits.memory: 256M` (or `limits.cpu: 50m`) merges with overlay `requests.memory: 500M` (or `requests.cpu: 100m`), and `SanitizePodResources` raises the limit back up to the overlay's request (`500M` / `100m`) rather than lowering the request (unlike a Kubernetes `LimitRange`).

### 5. Operator-computed annotations overwrite template values

The `cluster-autoscaler.kubernetes.io/safe-to-evict` annotation on job pods is always computed dynamically from `safeToRestart`, `timeLimitSeconds`, and `config.operator.batchSafeToRestartJobThreshold`, so any value set for it in `jobTemplate` will be overwritten.

### 6. Base templates include API server defaults

The operator rebuilds the whole pod template on every sync and compares it with the stored Deployment. The API server fills in defaults for fields the operator leaves empty. If those defaults are missing from the template, the comparison never matches, and the operator sends an Update for every Deployment on every sync. The Updates don't change the stored object, but each one costs an API call and logs `op=updated`.

To avoid this, the bundled `*-base.yaml` files in [charts/radix-operator/files/](../charts/radix-operator/files/) set these defaults explicitly:

- **Pod:** `restartPolicy: Always` (Deployment templates; Job templates use `Never`), `dnsPolicy: ClusterFirst`, `terminationGracePeriodSeconds: 30`, `schedulerName: default-scheduler`
- **Containers and init containers:** `terminationMessagePath: /dev/termination-log`, `terminationMessagePolicy: File`, and an explicit `imagePullPolicy`
- **Ports and probes:** `protocol: TCP` on ports, `scheme: HTTP` on `httpGet` probes

These values are the Kubernetes defaults in every version the chart supports (`>= 1.35.0`).

- **Replacing a `base`:** if you replace a `base` in `config.runtime`, include these fields. You don't need them in an `overlay`, because overlays merge onto `base`.
- **Fields in an overlay:** a field you add there that has a Kubernetes default (for example `ports`, probes, or volume sources with a `defaultMode`) must also set that default explicitly.

The e2e test `TestComponentTemplateIncludesServerDefaults` ([e2e/runtime_template_defaults_test.go](../e2e/runtime_template_defaults_test.go)) is a sanity check: it dry-runs a Deployment built from the component template and fails if the API server adds anything. The e2e tests run on a Kind cluster whose Kubernetes version is set by `E2E_KIND_NODE_VERSION` (`v1.36.4` in `make test-e2e`, see [e2e/README.md](../e2e/README.md#kubernetes-version)). Run this test when upgrading Kubernetes, and add any newly reported defaults to the base templates.

### 7. `tektonPodTemplate` is a Tekton `pod.Template`

`tektonPodTemplate` configures the pods of sub-pipelines. It defaults to [charts/radix-operator/files/tekton-pod-base.yaml](../charts/radix-operator/files/tekton-pod-base.yaml), and differs from the other templates:

- **No `spec`, `metadata` or `containers`:** `base` and `overlay` are typed as a [Tekton pod template](https://tekton.dev/docs/pipelines/podtemplates/), so fields such as `nodeSelector` and `tolerations` are set directly under `base`/`overlay`. Unknown fields, such as `spec`, are ignored.
- **No default node scheduling:** `architectures` and `nodeTypes` are not applied. Set `nodeSelector` or `affinity` in `tektonPodTemplate.overlay` if the cluster has nodes that cannot run sub-pipeline images, for example a mix of `amd64` and `arm64` nodes.
- **`imagePullSecrets` is atomic:** `overlay` replaces the list from `base`. Secrets for private image hubs and `config.common.externalRegistryAuthSecret` are always added to the result.
