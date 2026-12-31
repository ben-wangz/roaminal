#!/usr/bin/env bash
# Multi-arch release helpers for release-container.
#
# ForgeKit 0.6.1 has no --platform support. The workflow therefore keeps
# ForgeKit as the source of truth for the semver tag set, OCI labels, and
# ROAMINAL_VERSION build arg, and adds the platform dimension around it:
#
#   1. plan    - ForgeKit dry-run prints the tag set (semver + multi-tag).
#   2. build   - one matrix leg per platform: ForgeKit builds the image for
#                that platform into a per-arch staged tag `<tag>-<arch>` and
#                pushes it (ForgeKit pushes `<tag>-<arch>` through a podman
#                shim that rewrites registry targets), then the leg records
#                the resulting manifest digest.
#   3. publish - the join job creates a manifest list per ForgeKit tag with
#                both per-arch manifest digests and pushes it.
#
# Commands:
#   tags-from-plan <forgekit-plan-log>
#       Print tag set from a `forgekit publish container build --dry-run` log.
#   pushed-refs <shim-log>
#       Print the `<repo>:<tag>-<arch>` refs ForgeKit pushed on this arch leg.
#   image-digest <image-ref>
#       Print the manifest digest of a pushed single-arch image.
#   publish-manifests <remote-repo> <tags-file> <arch-digest-file>...
#       Create and push one manifest list per tag, referencing every digest.

set -euo pipefail

fail() {
    echo "release-container error: $*" >&2
    exit 1
}

# ForgeKit --dry-run prints:
#   Primary tag: 1.2.3
#   Push tags: latest, 1, 1.2, 1.2.3          (1.x)
#   Remote: ghcr.io/owner/roaminal:<tag>      (one per push tag)
# Pre-1.0 and prerelease versions downgrade --multi-tag to the single full tag.
tags_from_plan() {
    local log="$1" push_tags
    [[ -f "$log" ]] || fail "ForgeKit plan log not found: $log"
    push_tags="$(sed -n 's/^Push tags: //p' "$log" | head -n 1 | tr -d '\r')"
    [[ -n "$push_tags" ]] || fail "ForgeKit plan log has no 'Push tags:' line"
    printf '%s\n' "$push_tags" | tr ',' '\n' | sed 's/^[[:space:]]*//; s/[[:space:]]*$//' | sed '/^$/d'
}

# The podman shim logs every `push <ref>` it runs, with the ref already
# rewritten to `<tag>-<arch>`. Print those pushes (one per line).
pushed_refs_from_shim_log() {
    local log="$1"
    [[ -f "$log" ]] || fail "shim log not found: $log"
    sed -n 's/^call: push //p' "$log"
}

image_digest() {
    local ref="$1" digest
    digest="$(podman image inspect --format '{{.Digest}}' "$ref" 2>/dev/null || true)"
    if [[ -z "$digest" || "$digest" == "<none>" ]]; then
        digest="$(podman manifest inspect "$ref" 2>/dev/null | python3 -c 'import json,sys; d=json.load(sys.stdin); print(d.get("digest") or d.get("Descriptor",{}).get("digest",""))' || true)"
    fi
    [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "unable to resolve manifest digest for $ref (got: ${digest:-empty})"
    printf '%s\n' "$digest"
}

publish_manifests() {
    local repo="$1" tags_file="$2"
    shift 2
    local list_name="roaminal-release-$$" tag digest_arch arch digest
    podman manifest rm "$list_name" >/dev/null 2>&1 || true
    podman manifest create --all "$list_name" >/dev/null
    trap 'podman manifest rm "$list_name" >/dev/null 2>&1 || true' RETURN
    for digest_arch in "$@"; do
        arch="${digest_arch%%=*}"
        digest="${digest_arch#*=}"
        [[ "$digest" =~ ^sha256:[0-9a-f]{64}$ ]] || fail "invalid digest for ${arch}: ${digest}"
        # Reference the already-pushed per-arch manifest by digest, so the
        # join job needs no local image store.
        podman manifest add --all "$list_name" "docker://${repo}@${digest}" >/dev/null
    done
    local entries
    entries="$(podman manifest inspect "$list_name" | python3 -c 'import json,sys; d=json.load(sys.stdin); print(len(d.get("manifests", [])))')"
    [[ "$entries" == "$#" ]] || fail "manifest list has $entries entries, expected $#"
    while IFS= read -r tag; do
        [[ -n "$tag" ]] || continue
        local target="${repo}:${tag}"
        podman manifest push --all "$list_name" "docker://${target}" >/dev/null
        echo "published manifest list: ${target} (${entries} platforms)"
    done < "$tags_file"
}

cmd="${1:-}"
shift || { sed -n '2,26p' "$0" >&2; exit 2; }

case "$cmd" in
pushed-refs)
    (($# == 1)) || fail "pushed-refs takes one argument"
    pushed_refs_from_shim_log "$1"
    ;;
tags-from-plan)
    (($# == 1)) || fail "tags-from-plan takes one argument"
    tags_from_plan "$1"
    ;;
image-digest)
    (($# == 1)) || fail "image-digest takes one argument"
    image_digest "$1"
    ;;
publish-manifests)
    (($# >= 3)) || fail "publish-manifests needs <repo> <tags> <arch=digest...>"
    publish_manifests "$@"
    ;;
*)
    fail "unknown command: $cmd"
    ;;
esac