#!/usr/bin/env bash
# Provision the Linux/arm64 toolchain used by scripts/local-ci.sh inside the
# roaminal-k3s Lima VM. Idempotent: each tool is checked and only installed
# when its required version is missing. Downloads use official sources first
# and China mirrors (npmmirror, goproxy.cn, DaoCloud file proxy) as fallback.
#
# Usage: sudo CI_TOOL_ROOT=/opt/roaminal-ci bash scripts/local-ci-tools.sh
#
# Output: one summary line per tool on stdout (installed / present), so the
# local CI runner can report what it had to install.

set -euo pipefail

ROOT="${CI_TOOL_ROOT:-/opt/roaminal-ci}"
BIN="$ROOT/bin"
GO_VERSION="${CI_GO_VERSION:-1.26.5}"
NODE_VERSION="${CI_NODE_VERSION:-24.13.1}"
HELM_VERSION="${CI_HELM_VERSION:-4.3.3}"
FORGEKIT_VERSION="${CI_FORGEKIT_VERSION:-0.6.1}"
FORGEKIT_REPO="${CI_FORGEKIT_REPO:-ben-wangz/forgekit}"
ARCH="$(uname -m)"
case "$ARCH" in
aarch64|arm64) ARCH=arm64 ;;
x86_64|amd64) ARCH=amd64 ;;
*) echo "unsupported architecture: $ARCH" >&2; exit 1 ;;
esac

log() { printf 'tools: %s\n' "$*"; }

mkdir -p "$BIN" "$ROOT/tmp"
export TMPDIR="$ROOT/tmp"
# Writable caches for the unprivileged CI user (HOME stays the VM user's).
mkdir -p "$ROOT/gopath" "$ROOT/gocache" "$ROOT/npm-cache"
if [[ -n "${CI_TOOL_OWNER:-}" ]]; then
    chown -R "$CI_TOOL_OWNER" "$ROOT/gopath" "$ROOT/gocache" "$ROOT/npm-cache" "$ROOT/tmp"
    chmod 0777 "$ROOT/tmp"
fi

# fetch <dest> <url>...  - try each URL in order until one downloads.
fetch() {
    local dest="$1"
    shift
    local url
    for url in "$@"; do
        if curl -fsSL --retry 3 --connect-timeout 15 --max-time 600 -o "$dest" "$url"; then
            return 0
        fi
    done
    echo "failed to download $dest" >&2
    return 1
}

install_go() {
    local want="go${GO_VERSION}" have=""
    if [[ -x "$BIN/go/bin/go" ]]; then
        have="$("$BIN/go/bin/go" version 2>/dev/null | awk '{print $3}')"
    fi
    if [[ "$have" == "$want" ]]; then
        log "present go $want"
        return
    fi
    log "installing go $want"
    local tar="$ROOT/tmp/go.tar.gz"
    fetch "$tar" \
        "https://go.dev/dl/${want}.linux-${ARCH}.tar.gz" \
        "https://golang.google.cn/dl/${want}.linux-${ARCH}.tar.gz" \
        "https://mirrors.aliyun.com/golang/${want}.linux-${ARCH}.tar.gz"
    rm -rf "$ROOT/go.tmp"
    mkdir -p "$ROOT/go.tmp"
    tar -C "$ROOT/go.tmp" -xzf "$tar"
    rm -rf "$BIN/go"
    mv "$ROOT/go.tmp/go" "$BIN/go"
    rm -rf "$ROOT/go.tmp" "$tar"
    log "installed go $want"
}

install_node() {
    local want="v${NODE_VERSION}" have=""
    if [[ -x "$BIN/node/bin/node" ]]; then
        have="$("$BIN/node/bin/node" --version 2>/dev/null)"
    fi
    if [[ "$have" == "$want" ]]; then
        log "present node $want"
        return
    fi
    log "installing node $want"
    local tar="$ROOT/tmp/node.tar.xz"
    local file="node-${want}-linux-${ARCH}.tar.xz"
    fetch "$tar" \
        "https://nodejs.org/dist/${want}/${file}" \
        "https://npmmirror.com/mirrors/node/${want}/${file}"
    rm -rf "$BIN/node" "$ROOT/node.tmp"
    mkdir -p "$ROOT/node.tmp"
    tar -C "$ROOT/node.tmp" -xJf "$tar"
    mv "$ROOT/node.tmp/node-${want}-linux-${ARCH}" "$BIN/node"
    rm -rf "$ROOT/node.tmp" "$tar"
    log "installed node $want"
}

install_helm() {
    local want="v${HELM_VERSION}" have=""
    if [[ -x "$BIN/helm" ]]; then
        have="$("$BIN/helm" version --short 2>/dev/null | sed 's/+.*$//')"
    fi
    if [[ "$have" == "$want" ]]; then
        log "present helm $want"
        return
    fi
    log "installing helm $want"
    local tar="$ROOT/tmp/helm.tar.gz"
    local file="helm-${want}-linux-${ARCH}.tar.gz"
    fetch "$tar" \
        "https://get.helm.sh/${file}" \
        "https://files.m.daocloud.io/get.helm.sh/${file}"
    rm -rf "$ROOT/helm.tmp"
    mkdir -p "$ROOT/helm.tmp"
    tar -C "$ROOT/helm.tmp" -xzf "$tar"
    install -m 0755 "$ROOT/helm.tmp/linux-${ARCH}/helm" "$BIN/helm"
    rm -rf "$ROOT/helm.tmp" "$tar"
    log "installed helm $want"
}

install_forgekit() {
    local want="$FORGEKIT_VERSION" have=""
    if [[ -x "$BIN/forgekit" ]]; then
        have="$("$BIN/forgekit" --version 2>/dev/null | awk '{print $2}')"
    fi
    if [[ "$have" == "$want" ]]; then
        log "present forgekit $want"
        return
    fi
    log "installing forgekit $want"
    local file="forgekit_linux_${ARCH}"
    local base="https://github.com/${FORGEKIT_REPO}/releases/download/v${want}"
    fetch "$BIN/forgekit" \
        "${base}/${file}" \
        "https://files.m.daocloud.io/github.com/${FORGEKIT_REPO}/releases/download/v${want}/${file}"
    chmod 0755 "$BIN/forgekit"
    log "installed forgekit $want"
}

install_apt_deps() {
    local missing=()
    for pkg in build-essential pkg-config libvips-dev postgresql postgresql-client openssl ruby; do
        dpkg -s "$pkg" >/dev/null 2>&1 || missing+=("$pkg")
    done
    if ((${#missing[@]} == 0)); then
        log "present apt deps: build-essential pkg-config libvips-dev postgresql postgresql-client openssl ruby"
        return
    fi
    log "installing apt deps: ${missing[*]}"
    export DEBIAN_FRONTEND=noninteractive
    apt-get update -qq
    apt-get install -y --no-install-recommends "${missing[@]}" >/dev/null
    log "installed apt deps: ${missing[*]}"
}

require_root() {
    if [[ "$(id -u)" != 0 ]]; then
        echo "local-ci-tools.sh must run as root (apt installs)" >&2
        exit 1
    fi
}

main() {
    require_root
    install_apt_deps
    install_go
    install_node
    install_helm
    install_forgekit
    log "all tools ready under $BIN"
}

main "$@"