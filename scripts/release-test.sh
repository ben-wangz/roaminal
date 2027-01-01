#!/usr/bin/env bash
# Release-test entrypoint: build a dual-arch test image in the roaminal-k3s
# Lima VM, push the manifest list to the local OCI registry, deploy it with
# helm to a separate test namespace, and smoke-test /healthz. No GitHub
# Container Registry (GHCR) and no release tag are involved.
#
#   scripts/release-test.sh                  # build, push, deploy, smoke
#   scripts/release-test.sh cleanup [tag]    # remove deployment + registry tag
#
# Tag: test-YYYYMMDD-<shortsha> (override with RT_TAG).
# Test namespace: roaminal-test (release name `roaminal`); the existing
# `default` namespace release is never touched. Chart managed version fields
# are not edited: the image ref is an explicit helm value override.
#
# Environment: RT_VM (roaminal-k3s), RT_TAG, RT_NAMESPACE (roaminal-test),
# RT_IMAGE_REPO (127.0.0.1:30500/roaminal). Cleanup prunes the whole BuildKit
# cache and unused containerd images; nothing is kept by size.

set -euo pipefail

vm="${RT_VM:-roaminal-k3s}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
vm_dir="/opt/roaminal-release-test/work"
image_repo="${RT_IMAGE_REPO:-127.0.0.1:30500/roaminal}"
registry_host="${image_repo%%/*}"
repo_name="${image_repo##*/}"
namespace="${RT_NAMESPACE:-roaminal-test}"
release="roaminal"

log() { printf 'release-test: %s\n' "$*"; }
fail() { log "$*"; exit 1; }

have_vm() {
    limactl list --json 2>/dev/null | grep -q "\"name\":\"${vm}\""
}

sync_tree() {
    have_vm || fail "Lima VM '${vm}' not found; create it or set RT_VM"
    local tmp
    tmp="$(mktemp -d)"
    tar -C "$repo_root" \
        --exclude='./.git' --exclude='./frontend/node_modules' \
        --exclude='./terminal-worker/node_modules' --exclude='./frontend/dist' \
        --exclude='./build' --exclude='./.local-ci' \
        -czf "$tmp/tree.tgz" .
    log "syncing working tree to ${vm}:${vm_dir}" >&2
    limactl shell "$vm" -- sudo sh -c "
        mkdir -p '${vm_dir}' && find '${vm_dir}' -mindepth 1 -maxdepth 1 -exec rm -rf {} +
        tar --warning=no-unknown-keyword -C '${vm_dir}' -xzf -
    " < "$tmp/tree.tgz"
    rm -rf "$tmp"
}

vm_script() {
    local script="$1"
    shift
    local cmd="bash '${vm_dir}/scripts/release-test/${script}' '${vm_dir}' $*"
    limactl shell "$vm" -- sudo sh -c "$cmd"
}

deploy() {
    command -v helm >/dev/null || fail "helm is required on the host"
    command -v kubectl >/dev/null || fail "kubectl is required on the host"
    local tag="${RT_TAG:-test-$(date +%Y%m%d)-$(git -C "$repo_root" rev-parse --short HEAD)}"
    [[ "$tag" == test-* ]] || fail "release-test tags must start with 'test-' (got: $tag)"
    log "tag: $tag"

    sync_tree
    log "preparing VM (k3s registry config, registry deployment)"
    limactl shell "$vm" -- sudo sh -c "bash '${vm_dir}/scripts/release-test/setup-vm.sh' '${vm_dir}'"

    log "building and pushing ${image_repo}:${tag} (multi-arch manifest list)"
    limactl shell "$vm" -- sudo sh -c "bash '${vm_dir}/scripts/release-test/build-and-push.sh' '${vm_dir}' '${tag}' '${image_repo}'"

    kubectl get ns "$namespace" >/dev/null 2>&1 || kubectl create ns "$namespace" >/dev/null
    if ! kubectl -n "$namespace" get secret "$release" >/dev/null 2>&1; then
        kubectl -n "$namespace" create secret generic "$release" \
            --from-literal=password="$(openssl rand -hex 16)" >/dev/null
    fi

    log "helm upgrade --install $release in namespace $namespace with image ${image_repo}:${tag}"
    helm upgrade --install "$release" "$repo_root/chart" \
        --namespace "$namespace" --create-namespace \
        --set app.acceptTerms=true \
        --set image.registry="$registry_host" \
        --set image.repository="$repo_name" \
        --set image.tag="$tag" \
        --set image.pullPolicy=IfNotPresent \
        --wait --timeout 10m >/dev/null
    kubectl -n "$namespace" rollout status "deployment/$release" --timeout=300s >/dev/null

    local pod arch
    pod="$(kubectl -n "$namespace" get pods -l "app.kubernetes.io/instance=$release" -o jsonpath='{.items[0].metadata.name}')"
    arch="$(kubectl -n "$namespace" exec "$pod" -- uname -m 2>/dev/null || true)"
    log "pod $pod running image $(kubectl -n "$namespace" get pod "$pod" -o jsonpath='{.spec.containers[?(@.name=="roaminal")].image}') (uname -m: ${arch:-unknown})"

    local pf_log port=19846 pf_pid code=""
    pf_log="$(mktemp)"
    kubectl -n "$namespace" port-forward "svc/$release" "$port:9846" >"$pf_log" 2>&1 &
    pf_pid=$!
    trap 'kill $pf_pid >/dev/null 2>&1 || true; rm -f "$pf_log"' RETURN
    for _ in $(seq 1 30); do
        code="$(curl -s -o /dev/null -w '%{http_code}' "http://127.0.0.1:$port/healthz" || true)"
        [[ "$code" == 200 ]] && break
        sleep 1
    done
    kill "$pf_pid" >/dev/null 2>&1 || true
    wait "$pf_pid" 2>/dev/null || true
    [[ "$code" == 200 ]] || { cat "$pf_log" >&2; fail "smoke: /healthz returned ${code:-no response}"; }

    log "smoke: GET /healthz -> 200 OK"
    log "deployed ${image_repo}:${tag} in namespace $namespace"
    log "cleanup: scripts/release-test.sh cleanup $tag"
    log "PASSED"
}

cleanup() {
    command -v kubectl >/dev/null || fail "kubectl is required on the host"
    local tag="${1:-}"
    if [[ -z "$tag" ]] && kubectl -n "$namespace" get deployment "$release" >/dev/null 2>&1; then
        local image
        image="$(kubectl -n "$namespace" get deployment "$release" -o jsonpath='{.spec.template.spec.containers[?(@.name=="roaminal")].image}')"
        [[ "$image" == *:* ]] && tag="${image##*:}"
    fi
    sync_tree
    if [[ -z "$tag" ]]; then
        local tags
        tags="$(limactl shell "$vm" -- sudo python3 "${vm_dir}/scripts/release-test/registry-api.py" tags "$repo_name" | grep -E '^test-[0-9]+-[0-9a-f]+$' || true)"
        [[ -n "$tags" && "$(printf '%s\n' "$tags" | wc -l | tr -d ' ')" == 1 ]] \
            || fail "cannot infer a single test tag (found: ${tags:-none}); pass one: scripts/release-test.sh cleanup <tag>"
        tag="$tags"
    fi
    [[ "$tag" == test-* ]] || fail "refusing to clean a non-test tag: $tag"

    log "removing helm release $release from namespace $namespace"
    if kubectl get ns "$namespace" >/dev/null 2>&1; then
        helm -n "$namespace" uninstall "$release" >/dev/null 2>&1 || true
        # The chart keeps its PVC on uninstall (helm.sh/resource-policy: keep)
        # and never owns the password Secret; delete both explicitly.
        kubectl -n "$namespace" delete pvc "$release-data" --ignore-not-found >/dev/null
        kubectl -n "$namespace" delete secret "$release" --ignore-not-found >/dev/null
        kubectl delete ns "$namespace" --wait=true >/dev/null
    fi

    log "removing ${image_repo}:${tag} from local registry and containerd"
    vm_script cleanup-vm.sh "$tag" "$image_repo"

    if limactl shell "$vm" -- sudo python3 "${vm_dir}/scripts/release-test/registry-api.py" tags "$repo_name" | grep -q "^${tag}"; then
        fail "registry still lists $tag after cleanup"
    fi
    kubectl get ns "$namespace" >/dev/null 2>&1 && fail "namespace $namespace still exists"
    log "cleanup complete: deployment, PVC, Secret, namespace and registry tag $tag removed"
    log "PASSED"
}

cmd="${1:-release}"
case "$cmd" in
release) deploy ;;
cleanup) shift; cleanup "${1:-}" ;;
*) fail "usage: scripts/release-test.sh [release | cleanup [tag]]" ;;
esac