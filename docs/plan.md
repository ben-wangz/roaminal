# Milestone M3 plan — live full-feature QA pass

Status: increment 1 of ~3 (0 done) — next: dispatch reviewer live test. No outstanding dispatch.
Approved by ben.wangz 2027-01-01 ("让reviewer 真实测试全功能，发现问题就修复问题" + "记得使用定时任务推进").

## Goal

roaminal-reviewer exercises every product feature against the live local deployment on real
connections, files real findings; engineering fixes them in severity order; reviewer re-tests.
Sign-off = clean reviewer report + all gates green.

Product scope after the browser/codex removal (2027-01-01): terminal connections only.

## Live test environment (verify before dispatching; rebuild if gone)

- Deployment: helm release `roaminal`, namespace `default`, kubectl context `roaminal-k3s`,
  image `127.0.0.1:30500/roaminal:test-20270101-d4eef05` = commit d4eef05 (all M1+M2 work).
- UI URL (host-reachable): `http://127.0.0.1:30446` (Service NodePort 30446).
- Login password (local test credential): `914c45119a83dee7d7bbb9f5`.
- SSH target pod: service `qa-ssh.default.svc.cluster.local:22`, user `tester`,
  password `R8xF2mQ7` (local test credential), home `/home/tester` with a `data/` directory.
- Health: `curl -s http://127.0.0.1:30446/healthz` → 200.
- Storage rules (ben: storage is very limited): single-arch arm64 test builds only; tiny test
  files; after each rollout delete the superseded image and prune buildkit cache; report PVC and
  VM disk usage with test results.

## Increments

### Increment 1 — reviewer: live full-feature test (no code changes)

Test and report P1–P4 findings with reproduction steps, covering at minimum:

1. Auth: login (correct + wrong password), logout, session behavior across reconnects.
2. UI: first-load rendering, onboarding/empty states for connections and messages.
3. Terminal: create a connection definition + instance against the qa-ssh target; open terminal;
   interactive shell, command output, resize, disconnect/reconnect, unexpected transport-loss
   notice (M1: one notice per incident, expected exits silent).
4. Filesystem: browse `/home/tester`, upload, download, stat behavior; M2 MIME detection on an
   extension-less text file (expect sniffed `text/plain`) and on a normal extension file; image
   preview and its cache behavior.
5. Message center (M1): notices render, unread badge counts, per-connection preference row and
   write-through, empty state.
6. Settings/preferences: per-connection persistence across reloads.
7. Storage observations: PVC usage after the test session, image-preview cache size.

Deliverable: prioritized findings report posted to the coordination thread. Acceptance: report
exists; no product changes by the reviewer.

### Increment 2..n — backend / frontend fix batches (severity order)

One writer per area per increment. Fixes must include regression tests where feasible.
Acceptance: local CI green, remote lint green on the exact SHA, no release tags, no ForgeKit
version mutations, plan status line updated in the same commit.

### Final increment — reviewer re-test + sign-off

Re-test only the fixed findings (plus a spot check). Sign-off requires: no open P1/P2, remote
lint green on final SHA, then remove this plan file (AGENTS.md), save a milestone memory note,
pause the heartbeat automation, tear down the qa environment (qa-ssh deployment + service, test
image tag, registry tag as storage allows), and report final storage usage to ben.wangz.

## Out of scope

- No new features; no browser/codex resurrection; no release tags; no version mutations.
- Do not touch namespace `open-storage-dev` (another project's workload).
