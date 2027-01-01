#!/usr/bin/env bash
# Local CI entrypoint: run the `lint` workflow's equivalent jobs in the
# roaminal-k3s Lima VM, without GitHub Actions emulation.
#
#   1. sync the current working tree into a VM working copy (the repo is not
#      mounted in the VM); uncommitted changes are included, git metadata is
#      not needed and heavy build artifacts are excluded.
#   2. run scripts/local-ci-run.sh inside the VM (provisions missing tools,
#      then runs postgres contract tests + ForgeKit lint).
#
# Exit code is the VM job's exit code. The host working tree is never written.
#
#   scripts/local-ci.sh            # run on working tree (default)
#   scripts/local-ci.sh --pull     # also refresh already-built host caches
#
# Environment: CI_VM (default roaminal-k3s), CI_TOOL_ROOT (/opt/roaminal-ci)

set -euo pipefail

vm="${CI_VM:-roaminal-k3s}"
repo_root="$(cd "$(dirname "${BASH_SOURCE[0]}")/.." && pwd)"
vm_dir="/opt/roaminal-ci/work"

if ! limactl list --json 2>/dev/null | grep -q "\"name\":\"${vm}\""; then
    echo "local-ci: Lima VM '${vm}' not found; create it or set CI_VM" >&2
    exit 1
fi

# Sync: tar only what the jobs need. Everything is excluded via .gitignore-like
# patterns; git metadata travels so version-dependent tools still see the tree.
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
# macOS AppleDouble sidecar files (._*) are not project sources; drop them.
COPYFILE_DISABLE=1 tar -C "$repo_root" \
    --exclude='./.git' \
    --exclude='._*' \
    --exclude='./frontend/node_modules' \
    --exclude='./terminal-worker/node_modules' \
    --exclude='./frontend/dist' \
    --exclude='./build' \
    --exclude='./.local-ci' \
    -czf "$tmp/tree.tgz" .

echo "local-ci: syncing working tree to ${vm}:${vm_dir}"
limactl shell "$vm" -- sh -c '
    mkdir -p '"$vm_dir"' 2>/dev/null || { sudo mkdir -p '"$vm_dir"' && sudo chown "$(id -u):$(id -g)" '"$vm_dir"'; }
    find '"$vm_dir"' -mindepth 1 -maxdepth 1 -exec rm -rf {} + 2>/dev/null || true
    tar -C '"$vm_dir"' -xzf -
' < "$tmp/tree.tgz"

set +e
limactl shell "$vm" -- sh -c "CI_TOOL_ROOT='/opt/roaminal-ci' bash '${vm_dir}/scripts/local-ci-run.sh' '${vm_dir}'"
rc=$?
set -e
if ((rc != 0)); then
    echo "local-ci: FAILED (exit $rc)" >&2
else
    echo "local-ci: PASSED"
fi
exit "$rc"