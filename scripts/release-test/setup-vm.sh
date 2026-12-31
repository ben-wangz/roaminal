#!/usr/bin/env bash
# Prepare the roaminal-k3s Lima VM for release-test runs. Idempotent; run as
# root inside the VM (scripts/release-test.sh calls it through limactl):
#
#   limactl shell roaminal-k3s -- sudo bash <repo>/scripts/release-test/setup-vm.sh <repo>
#
# Steps:
#   1. k3s registries.yaml: keep the docker.io DaoCloud mirror, and add a
#      plain-HTTP config for the local registry at 127.0.0.1:30500 so k3s
#      containerd can pull/push it. k3s regenerates containerd's certs.d from
#      registries.yaml on every start, so the file must stay in place for
#      restarts to keep working. k3s is restarted only when the file changes.
#   2. buildkitd.toml: docker.io DaoCloud mirror + insecure HTTP for the local
#      registry (buildkitd restarted only when the file changes).
#   3. Apply the registry manifests (namespace, hostPath PV/PVC, Deployment,
#      NodePort 30500 Service) and wait until GET /v2/ answers 200.

set -euo pipefail

repo="${1:?usage: setup-vm.sh <repo-dir>}"
repo="$(cd "$repo" && pwd)"
REGISTRY_HOST="127.0.0.1:30500"
export KUBECONFIG=/etc/rancher/k3s/k3s.yaml

log() { printf 'release-test-setup: %s\n' "$*"; }

registries_want="mirrors:
  docker.io:
    endpoint:
      - \"https://docker.m.daocloud.io\"
configs:
  \"$REGISTRY_HOST\":
    tls:
      insecure_skip_verify: true
"
buildkitd_want="[registry.\"docker.io\"]
  mirrors = [\"docker.m.daocloud.io\"]

[registry.\"$REGISTRY_HOST\"]
  http = true
  insecure = true
"

restart_unit() {
    local unit="$1" changed="$2"
    if [[ "$changed" == 1 ]]; then
        log "restarting $unit"
        systemctl restart "$unit"
        systemctl is-active --quiet "$unit" || { log "$unit failed to start"; exit 1; }
    else
        log "$unit config already current"
    fi
}

install_if_changed() {
    local path="$1" content="$2"
    if [[ -f "$path" ]] && printf '%s' "$content" | cmp -s - "$path"; then
        return 1
    fi
    mkdir -p "$(dirname "$path")"
    printf '%s' "$content" > "$path"
    return 0
}

log "checking k3s registries.yaml"
k3s_changed=0
if install_if_changed /etc/rancher/k3s/registries.yaml "$registries_want"; then
    k3s_changed=1
fi
# k3s writes containerd's certs.d from registries.yaml on start; drop stale
# generated config when we changed the file so the restart regenerates it.
if [[ "$k3s_changed" == 1 ]]; then
    rm -rf /var/lib/rancher/k3s/agent/etc/containerd/certs.d
fi
restart_unit k3s "$k3s_changed"
if [[ "$k3s_changed" == 1 ]]; then
    kubectl wait --for=condition=Ready node/lima-roaminal-k3s --timeout=180s >/dev/null
fi

log "checking buildkitd.toml"
bd_changed=0
if install_if_changed /etc/buildkit/buildkitd.toml "$buildkitd_want"; then
    bd_changed=1
fi
restart_unit buildkitd "$bd_changed"

# k3s containerd must resolve docker.io through the DaoCloud mirror; verify it
# was regenerated (the mirror config must keep working).
hosts_toml=/var/lib/rancher/k3s/agent/etc/containerd/certs.d/docker.io/hosts.toml
if [[ ! -f "$hosts_toml" ]] || ! grep -q 'docker.m.daocloud.io' "$hosts_toml"; then
    log "docker.io DaoCloud mirror missing from k3s containerd certs.d ($hosts_toml)"
    exit 1
fi

log "applying local registry manifests"
kubectl apply -f "$repo/scripts/release-test/registry.yaml" >/dev/null
kubectl -n roaminal-registry rollout status deployment/roaminal-registry --timeout=180s >/dev/null

for _ in $(seq 1 60); do
    if [[ "$(curl -s -o /dev/null -w '%{http_code}' "http://$REGISTRY_HOST/v2/")" == 200 ]]; then
        log "local registry ready at http://$REGISTRY_HOST (DELETE enabled)"
        exit 0
    fi
    sleep 2
done
log "local registry did not become ready at http://$REGISTRY_HOST/v2/"
exit 1