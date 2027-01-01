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
#   4. Prune the whole buildkit cache (buildctl prune --all, keep-duration 0s)
#      so layer caches do not accumulate; /opt/roaminal-ci toolchain and Go
#      module caches are not touched.
#   5. Prune unused k3s containerd images (k3s crictl rmi --prune) so images
#      pulled only for a test release (and stale digests) do not accumulate;
#      images used by running pods (default release, system, other workloads)
#      are kept.
# Both prunes print before/after byte counts.

set -euo pipefail

repo="${1:?usage: cleanup-vm.sh <repo> <tag> [image-repo]}"
tag="${2:?usage: cleanup-vm.sh <repo> <tag> [image-repo]}"
image_repo="${3:-127.0.0.1:30500/roaminal}"
repo="$(cd "$repo" && pwd)"
repo_name="${image_repo##*/}"
registry_host="${image_repo%%/*}"
export REGISTRY_URL="http://$registry_host"
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml
ctr_addr=/run/k3s/containerd/containerd.sock
api="python3 $repo/scripts/release-test/registry-api.py"
registry_dir=/var/lib/roaminal-registry

log() { printf 'release-test-cleanup: %s\n' "$*"; }
size_kb() { du -sk "$registry_dir" 2>/dev/null | awk '{print $1}'; }
# Byte count of data under a path; missing path reports 0.
bytes_of() { du -sb "$1" 2>/dev/null | awk '{print $1}' || true; }
# Sum of ctr image sizes for all images in the k3s namespace; ctr prints the
# size as two columns, number then unit (e.g. "9.0 MiB", "268 kB").
containerd_image_bytes() {
    ctr --address "$ctr_addr" -n k8s.io images ls 2>/dev/null \
        | awk 'NR>1 && $4 != "" {print $4, $5}' \
        | python3 -c '
import sys
units = {"B": 1, "kB": 10**3, "MB": 10**6, "GB": 10**9, "TB": 10**12,
         "KiB": 2**10, "MiB": 2**20, "GiB": 2**30, "TiB": 2**40}
total = 0.0
for line in sys.stdin:
    parts = line.split()
    if len(parts) != 2:
        continue
    value, unit = parts
    if unit in units:
        total += float(value) * units[unit]
print(int(total))
'
}
hu() { python3 -c 'import sys; n=int(sys.argv[1]); print(f"{n/2**30:.2f} GiB" if n>=2**30 else f"{n/2**20:.1f} MiB" if n>=2**20 else f"{n/2**10:.1f} KiB")' "$1"; }

before_kb="$(size_kb)"
log "registry storage before: $((before_kb / 1024)) MiB ($((before_kb * 1024)) bytes)"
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
    log "registry storage after: $((after_kb / 1024)) MiB ($((after_kb * 1024)) bytes), reclaimed $((before_kb * 1024 - after_kb * 1024)) bytes"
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
    bk_dir=/var/lib/buildkit
    bk_before="$(bytes_of "$bk_dir")"
    reclaimed="$(buildctl --addr unix:///run/buildkit/buildkitd.sock prune --all --keep-duration 0s 2>/dev/null \
        | awk '/^Total:/ {print $2}')"
    bk_after="$(bytes_of "$bk_dir")"
    log "buildkit cache: ${bk_before} bytes -> ${bk_after} bytes ($(hu "$bk_before") -> $(hu "$bk_after"), reclaimed ${reclaimed:-0})"
fi

# Unused images only: images referenced by running containers (the default
# release, kube-system, other namespaces) and the registry image itself are
# kept by crictl. Registry test images were already removed above, so any
# remaining unused image is a stale pull.
ct_before="$(containerd_image_bytes)"
ct_count_before="$(k3s crictl images -q 2>/dev/null | wc -l | tr -d ' ')"
k3s crictl rmi --prune >/dev/null 2>&1 || true
ct_after="$(containerd_image_bytes)"
ct_count_after="$(k3s crictl images -q 2>/dev/null | wc -l | tr -d ' ')"
log "containerd images: ${ct_before} bytes -> ${ct_after} bytes ($(hu "$ct_before") -> $(hu "$ct_after"), ${ct_count_before} -> ${ct_count_after} records, freed $((ct_before - ct_after)) bytes)"

used="$(df --output=used -B1 / | tail -1 | tr -d ' ')"
log "disk: $(df -h / | awk 'NR==2 {print $3 " used, " $4 " free, " $5 " full"}') (${used} bytes used)"
log "cleanup complete for $image_repo:$tag"