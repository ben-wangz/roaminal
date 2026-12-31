# Local release-test

`scripts/release-test.sh` builds a multi-arch (`linux/amd64`, `linux/arm64`)
runtime image from the current working tree, pushes the manifest list to a
local OCI registry inside the `roaminal-k3s` Lima VM, deploys it with Helm to a
separate `roaminal-test` namespace, and smoke-tests `GET /healthz`. It never
uses GHCR, never creates a release tag, and never edits ForgeKit-managed
versions: the image reference is an explicit Helm value override.

```sh
scripts/release-test.sh                    # build, push, deploy, smoke
scripts/release-test.sh cleanup [tag]      # remove deployment + registry tag
```

Test images are tagged `test-YYYYMMDD-<shortsha>` (`RT_TAG` overrides) under
`127.0.0.1:30500/roaminal`. The default-namespace release is not touched.

## Components

- **Local registry**: `scripts/release-test/registry.yaml` runs `registry:2`
  in namespace `roaminal-registry` with hostPath storage
  (`/var/lib/roaminal-registry`, 20Gi), `REGISTRY_STORAGE_DELETE_ENABLED=true`,
  and NodePort `30500`. NodePort traffic is bound to the VM interface and the
  VM forwards no registry port to the host, so the registry is reachable only
  inside the VM.
- **VM setup** (`setup-vm.sh`, idempotent): writes
  `/etc/rancher/k3s/registries.yaml` with the Docker Hub DaoCloud mirror
  (`docker.m.daocloud.io`) plus an insecure plain-HTTP entry for
  `127.0.0.1:30500`, and a matching `/etc/buildkit/buildkitd.toml`. k3s
  regenerates containerd's `certs.d` from `registries.yaml` on every restart,
  so both the mirror and the `configs` entry must stay in that file; k3s and
  buildkitd restart only when their config actually changes.
- **Build and push** (`build-and-push.sh`): `nk build` per platform into
  staging tags `<tag>-amd64` / `<tag>-arm64`, `nk push` each, then
  `nk manifest create --insecure --amend` + `manifest push` to publish one OCI
  index under `<tag>`. The frontend bundle stage uses
  `--platform=$BUILDPLATFORM` (see `container/Containerfile`) because the
  bundled JS toolchain crashes under amd64 qemu-user emulation on the arm64
  VM. A cold amd64 build takes over an hour under qemu; cached rebuilds take
  seconds.
- **Cleanup** (`cleanup-vm.sh`): Helm uninstall, delete PVC, Secret, and
  namespace; delete the staged tags and the manifest list through the
  registry v2 delete API (`DELETE /v2/<name>/manifests/<digest>`, digest
  resolved from `HEAD`), run `registry garbage-collect --delete-untagged`,
  restart the registry Deployment (its in-memory blob cache goes stale after
  GC, which would break re-pushing identical digests), remove containerd's
  local and digest-pinned image records, and prune BuildKit cache down to
  `RT_BUILDKIT_KEEP_MB` (default 8000). Repeated runs leave no registry
  storage growth.