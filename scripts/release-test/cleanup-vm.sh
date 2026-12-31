#!/usr/bin/env bash
# Remove one release-test image from the local registry and from the k3s
# containerd image store. Runs as root inside the roaminal-k3s Lima VM
# (scripts/release-test.sh calls it through limactl):
#
#   limactl shell roaminal-k3s -- sudo bash <repo>/scripts/release-test/cleanup-vm.sh <repo> <tag> [image-repo]
#
# Steps:
#   1. Delete the manifest list and its per-platform staging tags through the
#      registry delete API (DELETE /v2/<repo>/manifests/<digest>).
#   2. Run the registry's garbage collector inside the registry pod so
#      unreferenced blobs are actually reclaimed, then report the storage
#      directory size before/after.
#   3. Remove the test images from the k3s containerd image store so the VM
#      disk does not accumulate one copy per release.
#   4. Prune the buildkit build cache to a bounded size (RT_BUILDKIT_KEEP_MB,
#      default 8000 MB) so repeated builds do not grow the VM disk without
#      bound.

set -euo pipefail

repo="${1:?usage: cleanup-vm.sh <repo> <tag> [image-repo]}"
tag="${2:?usage: cleanup-vm.sh <repo> <tag> [image-repo]}"
image_repo="${3:-127.0.0.1:30500/roaminal}"
repo="$(cd "$repo" && pwd)"
repo_name="${image_repo##*/}"
registry_host="${image_repo%%/*}"
export REGISTRY_URL="http://$registry_host"
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
api="python3 $repo/scripts/release-test/registry-api.py"
registry_dir=/var/lib/roaminal-registry
keep_mb="${RT_BUILDKIT_KEEP_MB:-8000}"

log() { printf 'release-test-cleanup: %s\n' "$*"; }
size_kb() { du -sk "$registry_dir" 2>/dev/null | awk '{print $1}'; }

before_kb="$(size_kb)"
log "registry storage before: $((before_kb / 1024)) MiB"
index_digest=""
if [[ "$(curl -s -o /dev/null -w '%{http_code}' "$REGISTRY_URL/v2/")" == 200 ]]; then
    # Resolve the index digest first: k3s containerd also keeps a
    # digest-pinned record of the pulled index that must be removed locally.
    index_digest="$($api digest "$repo_name" "$tag" || true)"
    # Delete the index first (also removes its child manifests and the
    # per-platform staging tags); absent tags are reported and ignored.
    for ref in "$tag" "$tag-amd64" "$tag-arm64"; do
        out="$($api delete-tag "$repo_name" "$ref")"
        log "$out"
    done
    # Garbage-collect unreferenced blobs inside the registry pod. The registry
    # caches blob descriptors in memory; restart it afterwards so the cache is
    # rebuilt from disk (a stale cache makes re-pushes of identical blobs skip
    # the upload and leave a manifest without its payload blob).
    kubectl -n roaminal-registry exec deploy/roaminal-registry -- \
        registry garbage-collect --delete-untagged /etc/docker/registry/config.yml >/dev/null 2>&1 || true
    kubectl -n roaminal-registry rollout restart deployment/roaminal-registry >/dev/null
    kubectl -n roaminal-registry rollout status deployment/roaminal-registry --timeout=180s >/dev/null
    for _ in $(seq 1 60); do
        [[ "$(curl -s -o /dev/null -w '%{http_code}' "$REGISTRY_URL/v2/")" == 200 ]] && break
        sleep 1
    done
    after_kb="$(size_kb)"
    log "registry storage after: $((after_kb / 1024)) MiB"
else
    log "local registry not reachable at $REGISTRY_URL; skipping registry cleanup"
fi

remaining="$($api tags "$repo_name" 2>/dev/null | grep -E "^${tag}(-(amd64|arm64))?$" || true)"
if [[ -n "$remaining" ]]; then
    log "registry still lists test tags: $remaining"
    exit 1
fi

for ref in "$image_repo:$tag" "$image_repo:$tag-amd64" "$image_repo:$tag-arm64"; do
    nk rmi "$ref" >/dev/null 2>&1 || true
done
if [[ -n "$index_digest" ]]; then
    nk rmi "$image_repo@$index_digest" >/dev/null 2>&1 || true
fi
if ctr --address /run/k3s/containerd/containerd.sock -n k8s.io images ls 2>/dev/null \
    | grep -qE "$image_repo(:$tag(-(amd64|arm64))?|@)"; then
    log "k3s containerd still lists a $image_repo record for $tag"
    exit 1
fi

if systemctl is-active --quiet buildkitd; then
    reclaimed="$(buildctl --addr unix:///run/buildkit/buildkitd.sock prune --keep-storage "$keep_mb" 2>/dev/null | awk '/^Total:/ {print $2}')"
    log "buildkit cache pruned (keep ${keep_mb} MB, reclaimed ${reclaimed:-0})"
fi

log "disk free: $(df -h / | awk 'NR==2 {print $4}')"
log "cleanup complete for $image_repo:$tag"