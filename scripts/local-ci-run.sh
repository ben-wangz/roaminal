#!/usr/bin/env bash
# Run the `lint` workflow's equivalent jobs inside the roaminal-k3s Lima VM.
#
# Invoked by scripts/local-ci.sh (host); can also be run directly inside the
# VM with a synced working copy:  bash scripts/local-ci-run.sh <repo-dir>
# (provisioning runs apt as root through sudo; the jobs run as the invoking,
# unprivileged user because initdb and npm refuse root).
#
# Jobs mirror .github/workflows/lint.yaml:
#   1. apt native deps  (build-essential, pkg-config, libvips-dev, postgresql, openssl)
#   2. postgres contract tests  (.github/scripts/test-postgres.sh)
#   3. forgekit lint  (lint.yaml: go, codex hooks, backend, npm, helm, YAML)
# Toolchain is provisioned idempotently by scripts/local-ci-tools.sh.

set -euo pipefail

repo="${1:?usage: local-ci-run.sh <repo-dir>}"
repo="$(cd "$repo" && pwd)"
script_dir="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tool_root="${CI_TOOL_ROOT:-/opt/roaminal-ci}"
export PATH="$tool_root/bin/go/bin:$tool_root/bin/node/bin:$tool_root/bin:$PATH"
export GOPATH="${GOPATH:-$tool_root/gopath}"
export GOMODCACHE="${GOMODCACHE:-$GOPATH/pkg/mod}"
export GOCACHE="${GOCACHE:-$tool_root/gocache}"
export npm_config_cache="${npm_config_cache:-$tool_root/npm-cache}"
if [[ -z "${npm_config_registry:-}" ]]; then
    npm_config_registry="https://registry.npmmirror.com"
fi
export GOPROXY="${GOPROXY:-https://goproxy.cn,direct}"
export GOFLAGS="${GOFLAGS:--buildvcs=false}"
# ForgeKit runs as the invoking user; make the tool tree readable.

step() { printf '\n=== %s ===\n' "$*"; }

step "provision tools"
if [[ "$(id -u)" == 0 ]]; then
    bash "$script_dir/local-ci-tools.sh"
else
    sudo -n env CI_TOOL_ROOT="$tool_root" CI_TOOL_OWNER="$(id -un)" bash "$script_dir/local-ci-tools.sh"
fi

cd "$repo"

step "postgres contract tests"
bash .github/scripts/test-postgres.sh

step "forgekit lint"
"$tool_root/bin/forgekit" --project-root "$repo" lint --config "$repo/lint.yaml"

step "local CI passed"