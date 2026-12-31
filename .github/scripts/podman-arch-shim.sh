#!/usr/bin/env bash
# podman wrapper used by the release-container build matrix legs.
#
# ForgeKit 0.6.1 has no --platform support. This shim lets each leg run the
# unchanged ForgeKit `publish container build` command while adding the
# platform dimension:
#
#   - `podman build`: injects `--platform "$ROAMINAL_SHIM_PLATFORM"` and
#     rewrites the ForgeKit registry target `<repo>:<tag>` to `<repo>:<tag>-<arch>`.
#   - `podman push`: rewrites `<repo>:<tag>` to `<repo>:<tag>-<arch>`.
#
# Everything else passes through untouched. The join job then publishes the
# manifest list under the original ForgeKit tags (see release-container.sh).
#
# Environment:
#   ROAMINAL_SHIM_REMOTE    registry/repository ForgeKit targets
#   ROAMINAL_SHIM_ARCH      amd64 or arm64
#   ROAMINAL_SHIM_PLATFORM  linux/amd64 or linux/arm64
#   ROAMINAL_SHIM_LOG       file receiving the rewritten podman calls
#   ROAMINAL_SHIM_PODMAN    real podman binary (default: podman on PATH)

set -euo pipefail

real_podman="${ROAMINAL_SHIM_PODMAN:-podman}"
log="${ROAMINAL_SHIM_LOG:?ROAMINAL_SHIM_LOG is required}"
remote="${ROAMINAL_SHIM_REMOTE:?ROAMINAL_SHIM_REMOTE is required}"
arch="${ROAMINAL_SHIM_ARCH:?ROAMINAL_SHIM_ARCH is required}"
platform="${ROAMINAL_SHIM_PLATFORM:-linux/${arch}}"

cmd="${1:-}"
args=()
for arg in "${@:2}"; do
    if [[ "$arg" == "${remote}:"* ]]; then
        arg="${arg}-${arch}"
    fi
    args+=("$arg")
done
if [[ "$cmd" == "build" ]]; then
    args=("--platform" "$platform" "${args[@]}")
fi

printf 'call: %s %s\n' "$cmd" "${args[*]}" >> "$log"
exec "$real_podman" "$cmd" "${args[@]}"
