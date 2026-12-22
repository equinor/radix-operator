#!/usr/bin/env bash
#
# Install the radix-operator Helm chart and images from the working directory into the
# current kubectl context, to test the operator, its aux components and the chart.
#
#   1. Build and push the pipeline-runner, operator, webhook, api-server and job-scheduler images with
#      `make deploy-pipeline deploy-operator deploy-webhook deploy-api-server deploy-job-scheduler`,
#      using a unique tag
#   2. Read the values from the radix-operator HelmRelease, and override the images
#   3. Package the chart in this repo with the deployed chart and app version, so labels are unchanged
#   4. Show the diff between the rendered chart and the cluster
#   5. Suspend the HelmRelease, so Flux does not revert our changes
#   6. `helm upgrade` the release with the packaged chart
#
# The HelmRelease values are read from the cluster, so Flux must already be synced
# to the companion radix-flux branch (1912-node-types-and-archs).
#
# To reuse images pushed by a previous run, skip the build with:
#   IMAGE_TAG=<tag> hack/install-working-dir.sh
#
# To restore the cluster afterwards:
#   flux resume hr radix-operator -n default
#   flux reconcile hr radix-operator -n default --force   # if the release is unchanged, resume alone does not re-run helm upgrade
#
set -euo pipefail

NAMESPACE=default
HELMRELEASE=radix-operator
FIELD_MANAGER=radix-operator-debug
CONTAINER_REPO=radixdev
REGISTRY="$CONTAINER_REPO.azurecr.io"
MAKE_TARGETS=(deploy-pipeline deploy-operator deploy-webhook deploy-api-server deploy-job-scheduler)

REPO_ROOT="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
CHART_DIR="$REPO_ROOT/charts/radix-operator"

WORK_DIR="$(mktemp -d "${TMPDIR:-/tmp}/radix-operator-install.XXXXXX")"
trap 'rm -rf "$WORK_DIR"' EXIT

step() { printf '\n\033[1;34m==> %s\033[0m\n' "$*"; }
fail() { printf '\033[1;31mERROR: %s\033[0m\n' "$*" >&2; exit 1; }

confirm() {
  local answer
  read -r -p "$1 [y/N] " answer
  [[ "$answer" =~ ^[yY]$ ]]
}

# Unique per run, so pods are always rolled out with the freshly pushed images.
# The Makefile also pushes the same images tagged <branch>-<tag>.
new_image_tag() {
  printf '%s-%s' "$(git -C "$REPO_ROOT" rev-parse --short=12 HEAD)" "$(date +%Y%m%d%H%M%S)"
}

# kubectl diff exits 1 when there are differences, >1 on error
show_diff() {
  local color=never
  [[ -t 1 ]] && color=always
  KUBECTL_EXTERNAL_DIFF="diff -u -N --color=$color" \
    kubectl diff --server-side --force-conflicts --field-manager="$FIELD_MANAGER" -f "$1" || [[ $? -eq 1 ]]
}

#------------------------------------------------------------------------------

for tool in kubectl flux helm jq git make docker az; do
  command -v "$tool" >/dev/null || fail "$tool is required"
done

BUILD_IMAGES=false
if [[ -z "${IMAGE_TAG:-}" ]]; then
  BUILD_IMAGES=true
  IMAGE_TAG="$(new_image_tag)"
fi

step "Checking cluster"
CONTEXT="$(kubectl config current-context)"
echo "Current kubectl context: $CONTEXT"
if [[ "$BUILD_IMAGES" == true ]]; then
  echo "Image tag: $IMAGE_TAG (will be built and pushed)"
else
  echo "Image tag: $IMAGE_TAG (existing images, no build)"
fi
confirm "Install radix-operator from '$REPO_ROOT' into '$CONTEXT'?" || fail "Aborted"

KUBE_VERSION="$(kubectl version -o json | jq -r '.serverVersion.gitVersion')"
echo "Kubernetes version: $KUBE_VERSION"

step "Reading HelmRelease $NAMESPACE/$HELMRELEASE"
kubectl get helmrelease "$HELMRELEASE" --namespace "$NAMESPACE" -o json > "$WORK_DIR/helmrelease.json"
RELEASE="$(jq -r '.status.history[0].name // .spec.releaseName // .metadata.name' "$WORK_DIR/helmrelease.json")"
helm status "$RELEASE" --namespace "$NAMESPACE" >/dev/null || fail "Helm release $NAMESPACE/$RELEASE not found"
echo "Helm release: $NAMESPACE/$RELEASE"

# Package the chart with the chart and app version from the labels on the live operator
# Deployment, so the helm.sh/chart and app.kubernetes.io/version labels are unchanged.
# The chart version in the Helm release and HelmRelease status can have a +<digest> suffix
# added by Flux that is not in the live labels.
CHART_NAME="$(helm show chart "$CHART_DIR" | sed -n 's/^name: //p')"
kubectl get deployment "$RELEASE" --namespace "$NAMESPACE" -o json > "$WORK_DIR/deployment.json"
CHART_LABEL="$(jq -r '.metadata.labels["helm.sh/chart"] // empty' "$WORK_DIR/deployment.json")"
[[ "$CHART_LABEL" == "$CHART_NAME-"* ]] || fail "Unexpected helm.sh/chart label '$CHART_LABEL' on deployment $NAMESPACE/$RELEASE"
# The chart template replaces + with _ in the label
DEPLOYED_CHART_VERSION="$(printf '%s' "${CHART_LABEL#"$CHART_NAME-"}" | tr '_' '+')"
DEPLOYED_APP_VERSION="$(jq -r '.metadata.labels["app.kubernetes.io/version"] // empty' "$WORK_DIR/deployment.json")"
echo "Deployed chart version: $DEPLOYED_CHART_VERSION, app version: ${DEPLOYED_APP_VERSION:-<none>}"

jq '.spec.values' "$WORK_DIR/helmrelease.json" > "$WORK_DIR/values.json"
jq -e '.config.runtime.architectures | length > 0' "$WORK_DIR/values.json" >/dev/null \
  || fail "HelmRelease has no config.runtime.architectures. Is Flux synced to the companion radix-flux branch?"

if [[ "$BUILD_IMAGES" == true ]]; then
  step "Building and pushing images with tag $IMAGE_TAG"
  make -C "$REPO_ROOT" "${MAKE_TARGETS[@]}" CONTAINER_REPO="$CONTAINER_REPO" TAG="$IMAGE_TAG" VERSION="$IMAGE_TAG"
else
  step "Skipping image build, using existing tag $IMAGE_TAG"
fi

step "Overriding values"
# The chart no longer defaults the deprecated pipelineRunner.builder.image.repository, but the
# HelmRelease still sets builder.image.tag. A partially set image fails config validation.
BUILDER_IMAGE_REPOSITORY=ghcr.io/equinor/radix/buildkit-builder

# The pipeline-runner and job-scheduler images are hardcoded in files/*-base.yaml. Overlays are
# strategic-merged by container name, so update or append the container in the overlay.
jq \
  --arg registry "$REGISTRY" \
  --arg tag "$IMAGE_TAG" \
  --arg builderRepository "$BUILDER_IMAGE_REPOSITORY" '
  def set_container_image($name; $image):
    (. // []) as $containers
    | if any($containers[]; .name == $name)
      then $containers | map(if .name == $name then .image = $image else . end)
      else $containers + [{name: $name, image: $image}] end;

  if .config.pipelineRunner.builder.image.tag and (.config.pipelineRunner.builder.image.repository | not)
  then .config.pipelineRunner.builder.image.repository = $builderRepository
  else . end
  # Workaround: remove when the pipeline-runner uses runtime.pipelineBuilderTemplate.
  # It still reads the deprecated builder config, where an unset CPU limit becomes 0 and fails job validation.
  | .config.pipelineRunner.builder.resources.limits.cpu //= "2"
  | .config.pipelineRunner.builder.seccompProfileLocalhostProfile //= "allow-buildah.json"
  | .image.repository = "\($registry)/radix-operator"
  | .image.tag = $tag
  | .radixWebhook.image.repository = "\($registry)/radix-webhook"
  | .radixWebhook.image.tag = $tag
  | .radixApiServer.image.repository = "\($registry)/radix-api-server"
  | .radixApiServer.image.tag = $tag
  | .config.runtime.pipelineRunnerTemplate.overlay.spec.containers |=
      set_container_image("radix-pipeline"; "\($registry)/radix-pipeline:\($tag)")
  | .config.runtime.jobSchedulerTemplate.overlay.spec.containers |=
      set_container_image("scheduler"; "\($registry)/radix-job-scheduler:\($tag)")
  ' "$WORK_DIR/values.json" > "$WORK_DIR/values.patched.json"
mv "$WORK_DIR/values.patched.json" "$WORK_DIR/values.json"

cat <<EOF
pipeline-runner     : $REGISTRY/radix-pipeline:$IMAGE_TAG
radix-operator      : $REGISTRY/radix-operator:$IMAGE_TAG
radix-webhook       : $REGISTRY/radix-webhook:$IMAGE_TAG
radix-api-server    : $REGISTRY/radix-api-server:$IMAGE_TAG
radix-job-scheduler : $REGISTRY/radix-job-scheduler:$IMAGE_TAG
EOF

step "Packaging chart from $CHART_DIR as version $DEPLOYED_CHART_VERSION"
package_args=(--version "$DEPLOYED_CHART_VERSION" --destination "$WORK_DIR/chart")
[[ -n "$DEPLOYED_APP_VERSION" ]] && package_args+=(--app-version "$DEPLOYED_APP_VERSION")
helm package "$CHART_DIR" "${package_args[@]}"
CHART="$(compgen -G "$WORK_DIR/chart/*.tgz")"

step "Rendering chart"
helm template "$RELEASE" "$CHART" \
  --namespace "$NAMESPACE" \
  --kube-version "$KUBE_VERSION" \
  --values "$WORK_DIR/values.json" > "$WORK_DIR/manifests.yaml"

step "Changes to the cluster"
show_diff "$WORK_DIR/manifests.yaml"

confirm "Suspend HelmRelease $NAMESPACE/$HELMRELEASE and upgrade release $RELEASE?" || fail "Aborted. Nothing was changed in the cluster"

step "Suspending HelmRelease $NAMESPACE/$HELMRELEASE"
flux suspend hr "$HELMRELEASE" --namespace "$NAMESPACE"

step "Upgrading Helm release $NAMESPACE/$RELEASE"
# Flux installs the release with server-side apply as field manager helm-controller,
# so take over ownership of the fields it manages.
helm upgrade "$RELEASE" "$CHART" \
  --namespace "$NAMESPACE" \
  --values "$WORK_DIR/values.json" \
  --force-conflicts \
  --wait \
  --timeout 10m

step "Done"
cat <<EOF
radix-operator is installed from the working directory with image tag $IMAGE_TAG.

To reinstall with the same images:
  IMAGE_TAG=$IMAGE_TAG $0

To restore the cluster:
  flux resume hr $HELMRELEASE -n $NAMESPACE
  flux reconcile hr $HELMRELEASE -n $NAMESPACE --force   # if the release is unchanged, resume alone does not re-run helm upgrade
EOF
