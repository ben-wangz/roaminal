#!/usr/bin/env python3
"""Minimal Docker Registry v2 HTTP API client for the local release-test registry.

Runs inside the Lima VM (or anywhere that can reach the registry) on plain HTTP.
Stdlib only, so it works without extra provisioning.

Commands:
  tags <repo>
      Print the tags of <repo>, one per line (nothing when the repo is empty).
  digest <repo> <tag-or-digest>
      Print the manifest digest (Docker-Content-Digest) of a tag or digest.
      Exit 1 when the manifest does not exist.
  platforms <repo> <tag-or-digest>
      Print the `os/architecture` list of an image index (manifest list) or
      single manifest, space-separated. Exit 1 when it cannot be resolved.
  delete-tag <repo> <tag>
      Delete <tag>'s manifest through the registry delete API:
      DELETE /v2/<repo>/manifests/<digest>. For an image index, its child
      manifests are deleted first. Blobs are removed by the registry's
      garbage-collect step afterwards (see cleanup-vm.sh).
      Prints `deleted <tag> <digest>` or `absent <tag>` (exit 0 either way).
  delete-digest <repo> <digest>
      Delete a manifest by digest.

Base URL: REGISTRY_URL (default http://127.0.0.1:30500).
"""

import json
import os
import sys
import urllib.error
import urllib.request

REGISTRY_URL = os.environ.get("REGISTRY_URL", "http://127.0.0.1:30500").rstrip("/")
ACCEPT_INDEX = "application/vnd.oci.image.index.v1+json, application/vnd.docker.distribution.manifest.list.v2+json"
ACCEPT_MANIFEST = "application/vnd.oci.image.manifest.v1+json, application/vnd.docker.distribution.manifest.v2+json"
ACCEPT_ALL = ACCEPT_INDEX + ", " + ACCEPT_MANIFEST


def request(path, method="GET", accept=ACCEPT_ALL):
    req = urllib.request.Request(REGISTRY_URL + path, method=method)
    if accept:
        req.add_header("Accept", accept)
    try:
        with urllib.request.urlopen(req, timeout=30) as resp:
            return resp.status, dict(resp.headers.items()), resp.read()
    except urllib.error.HTTPError as err:
        return err.code, dict(err.headers.items()), err.read()
    except urllib.error.URLError as err:
        sys.exit(f"registry-api: cannot reach {REGISTRY_URL}: {err.reason}")


def header(headers, name):
    for key, value in headers.items():
        if key.lower() == name.lower():
            return value
    return ""


def get_manifest(repo, ref):
    status, headers, body = request(f"/v2/{repo}/manifests/{ref}", accept=ACCEPT_ALL)
    if status != 200:
        return None, None
    digest = header(headers, "Docker-Content-Digest")
    return digest, json.loads(body.decode("utf-8"))


def head_digest(repo, ref):
    """Resolve the manifest digest of a tag or digest via HEAD."""
    status, headers, _ = request(f"/v2/{repo}/manifests/{ref}", method="HEAD", accept=ACCEPT_ALL)
    if status != 200:
        return None
    return header(headers, "Docker-Content-Digest") or None


def delete_manifest(repo, ref):
    status, _, _ = request(f"/v2/{repo}/manifests/{ref}", method="DELETE", accept=None)
    return status


def cmd_tags(args):
    if len(args) != 1:
        sys.exit("usage: registry-api.py tags <repo>")
    status, _, body = request(f"/v2/{args[0]}/tags/list", accept=None)
    if status == 404:
        return 0
    if status != 200:
        sys.exit(f"registry-api: tags/list returned HTTP {status}")
    for tag in json.loads(body.decode("utf-8")).get("tags") or []:
        print(tag)
    return 0


def cmd_digest(args):
    if len(args) != 2:
        sys.exit("usage: registry-api.py digest <repo> <tag-or-digest>")
    digest = head_digest(*args)
    if not digest:
        return 1
    print(digest)
    return 0


def platforms_of(manifest):
    if isinstance(manifest.get("manifests"), list):
        return sorted(
            f"{m.get('platform', {}).get('os', 'unknown')}/{m.get('platform', {}).get('architecture', 'unknown')}"
            for m in manifest["manifests"]
            if m.get("platform")
        )
    return [f"{manifest.get('os', 'unknown')}/{manifest.get('architecture', 'unknown')}"]


def cmd_platforms(args):
    if len(args) != 2:
        sys.exit("usage: registry-api.py platforms <repo> <tag-or-digest>")
    digest, manifest = get_manifest(*args)
    if not manifest:
        return 1
    print(" ".join(platforms_of(manifest)))
    return 0


def delete_tree(repo, digest, manifest):
    if isinstance(manifest.get("manifests"), list):
        for child in manifest["manifests"]:
            delete_manifest(repo, child["digest"])
    delete_manifest(repo, digest)


def cmd_delete_tag(args):
    if len(args) != 2:
        sys.exit("usage: registry-api.py delete-tag <repo> <tag>")
    repo, tag = args
    # Resolve via HEAD: the tag link can outlive a missing payload blob, and
    # DELETE only accepts a digest, never a tag name.
    digest = head_digest(repo, tag)
    if not digest:
        print(f"absent {tag}")
        return 0
    _, manifest = get_manifest(repo, tag)
    delete_tree(repo, digest, manifest or {})
    print(f"deleted {tag} {digest}")
    return 0


def cmd_delete_digest(args):
    if len(args) != 2:
        sys.exit("usage: registry-api.py delete-digest <repo> <digest>")
    repo, digest = args
    _, manifest = get_manifest(repo, digest)
    delete_tree(repo, digest, manifest or {})
    print(f"deleted {digest}")
    return 0


COMMANDS = {
    "tags": cmd_tags,
    "digest": cmd_digest,
    "platforms": cmd_platforms,
    "delete-tag": cmd_delete_tag,
    "delete-digest": cmd_delete_digest,
}


def main():
    if len(sys.argv) < 2 or sys.argv[1] not in COMMANDS:
        sys.exit(__doc__.strip().splitlines()[0])
    return COMMANDS[sys.argv[1]](sys.argv[2:])


if __name__ == "__main__":
    sys.exit(main())