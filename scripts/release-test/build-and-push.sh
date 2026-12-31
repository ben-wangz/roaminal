#!/usr/bin/env bash
# Build one release-test image for linux/amd64 and linux/arm64 and push a
# dual-arch manifest list to the local registry. Runs as root inside the
# roaminal-k3s Lima VM (scripts/release-test.sh calls it through limactl):
#
#   limactl shell roaminal-k3s -- sudo bash <repo>/scripts/release-test/build-and-push.sh <repo> <tag> [image-repo]
#
# Each platform leg is built and pushed as its own staging tag
#   <image-repo>:<tag>-amd64, <image-repo>:<tag>-arm64
# so a repeat run reuses the per-platform build cache. The two pushed manifests
# are then joined into an OCI image index (manifest list) and pushed under the
# final tag: <image-repo>:<tag>.
#
#   arm64 leg: native on the Lima VM (aarch64)
#   amd64 leg: qemu-user binfmt emulation; the Containerfile builds the
#              frontend on $BUILDPLATFORM so the JS toolchain runs natively.
#
# Uses nerdctl through the k3s wrapper `nk` (k3s containerd image store) and
# buildkitd. No GitHub Container Registry is involved.

set -euo pipefail

repo="${1:?usage: build-and-push.sh <repo> <tag> [image-repo]}"
tag="${2:?usage: build-and-push.sh <repo> <tag> [image-repo]}"
image_repo="${3:-127.0.0.1:30500/roaminal}"
repo="$(cd "$repo" && pwd)"
repo_name="${image_repo##*/}"
registry_host="${image_repo%%/*}"
export REGISTRY_URL="http://$registry_host"
api="python3 $repo/scripts/release-test/registry-api.py"

log() { printf 'release-test-build: %s\n' "$*"; }

if [[ "$(curl -s -o /dev/null -w '%{http_code}' "$REGISTRY_URL/v2/")" != 200 ]]; then
    log "local registry not reachable at $REGISTRY_URL (run scripts/release-test.sh first)"
    exit 1
fi

for arch in amd64 arm64; do
    leg="$image_repo:$tag-$arch"
    log "building linux/$arch -> $leg"
    nk build \
        --platform "linux/$arch" \
        --build-arg "ROAMINAL_VERSION=$tag" \
        --progress=plain \
        -f "$repo/container/Containerfile" \
        -t "$leg" \
        "$repo"
    log "pushing $leg"
    nk push "$leg" >/dev/null
    log "pushed $leg ($($api digest "$repo_name" "$tag-$arch"))"
done

log "creating manifest list $image_repo:$tag"
nk manifest rm "$image_repo:$tag" >/dev/null 2>&1 || true
nk manifest create --insecure "$image_repo:$tag" --amend "$image_repo:$tag-amd64" "$image_repo:$tag-arm64" >/dev/null
nk manifest push --insecure "$image_repo:$tag"

platforms="$($api platforms "$repo_name" "$tag")"
for want in linux/amd64 linux/arm64; do
    if [[ " $platforms " != *" $want "* ]]; then
        log "manifest list $image_repo:$tag is missing $want (has: $platforms)"
        exit 1
    fi
done
digest="$($api digest "$repo_name" "$tag")"
log "pushed manifest list $image_repo:$tag digest=$digest platforms=[$platforms]"