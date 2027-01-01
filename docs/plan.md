# Milestone M2: dependency-free filesystem MIME detection

## Goal

Text-file detection in the filesystem browser shells out to the `file` command
on the target machine (`backend/internal/filesystem/protocol.go` `statScript`).
Targets without `file` (busybox containers, minimal images) fall back to
`application/octet-stream`, so extension-less text files cannot open in the
text viewer. Replace target-side detection with backend-side content sniffing
using only the Go standard library.

Approved by ben.wangz 2027-01-01 ("那就开始实施吧").

## Scope

- Remove the `file`-based MIME probe from `statScript`; the V1 record format
  is unchanged and the mime field is emitted as `-`.
- In the filesystem service `Stat` path, when extension-based lookup cannot
  classify a regular file, read the first 8 KiB through the existing content
  open path and fill the entry MIME type with `net/http.DetectContentType`
  (stdlib only; no new module dependency).
- `mimeTypeForEntry` priority stays: extension > detected (now
  backend-sniffed) > `application/octet-stream`. No frontend or API contract
  changes.

## Increments

1. [backend] `statScript` drops the `file` probe; backend content sniffing
   fills MIME for extension-unclassifiable regular files via the existing
   content path; unit tests: sniff table (plain text, NUL-containing binary,
   empty file, pdf magic), priority order, and a stat fixture whose target has
   no `file` binary; update existing tests that relied on target-detected
   MIME.

## Acceptance checklist (each increment)

- `scripts/local-ci.sh` green
- Remote lint workflow green on the exact pushed SHA
- No release tags, no ForgeKit-managed version edits, no GHCR pushes
- Plan status line updated in the same commit as the increment

## Sign-off

Scripted acceptance + reviewer report with no open findings; remove this file
per AGENTS.md; save a milestone memory note.

## Status

- Increment 1: complete (backend content sniffing, tests, local CI green; reviewer P2 doc fix applied in docs/api.md)
