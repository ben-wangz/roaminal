# Milestone M3 plan — live full-feature QA pass

Status: increments 2-4 done and deployed (image test-20270102-5a2d835 = commit 5a2d835; the live
legacy PVC migrated v2→v3 in place at serving startup). Re-test round 2 (2027-01-02): all six
fixed findings PASS; one new P2 open (F1 pending tmux auth timeout) → sign-off pending.
Increment 5 (F1 fix) implemented on main (backend terminal pending inactivity policy: the 15s
reconnect grace is suspended until a client attaches; the 5-minute idle timeout bounds the
auth prompt; completion after grace promotes; cancel/close stays silent; grace applies again
after a detach), awaiting rebuild + round-3 targeted re-test, then sign-off.
Next: increment 5 rebuild/rollout and reviewer round-3 targeted re-test, then sign-off.
Approved by ben.wangz 2027-01-01 ("让reviewer 真实测试全功能，发现问题就修复问题" + "记得使用定时任务推进").

Increment 1 result (reviewer live test, 2027-01-02): PASSED features — auth incl. TOTP, UI/empty
states, terminal lifecycle (PTY, resize, clean disconnect silent, reconnect, health dashboard),
filesystem browsing/upload/download + M2 MIME sniffing (extension-less → text/plain, extension
priority, >8KiB previews), message-center rendering + empty state, storage (PVC 208KiB used,
disk 28%). Findings to fix: P1-1 lifecycle messages dropped for non-tmux connections
(ValidateMessageDraft requires TmuxSessionName, backend/internal/persistence/messages.go:127);
P1-2 per-connection notification preference PUT 503 on legacy DBs (pre-codex-removal schema has
NOT NULL running_to_relax/running_to_error columns the struct no longer maps — needs nullable/
default migration); P2-3 false transport-loss during interactive SSH auth (control-socket probe
fires before the socket exists and latches LossReported — must fix with P1-1); P2-4 tmux startup
failure is nearly silent (ephemeral exit path skips retirement record and notice); P3-5
connection editor Save button unreachable at 720px viewport; P3-6 native window.prompt/confirm
dialogs for duplicate/delete. P4 items (deferred backlog, recorded here so nothing is lost):
terminal footer shows container cwd instead of remote cwd for non-tmux; connection card
accessible name polluted by injected xterm CSS text; transient heartbeat 401 during token
refresh; remote-monitor probe on placeholder instance id during startup; CPU "N/A" on first
cgroup-v2 mount; deleting a definition with a live instance neither warns nor disconnects.

Re-test round 2 result (reviewer, 2027-01-02, image test-20270102-5a2d835 on the live PVC
migrated v2→v3 at rollout): P1-1, P1-2 (preference write persists across reload on the migrated
PVC), P2-3, P2-4a, P2-4b (full tmux flow), P3-5, P3-6 all PASS; spot-checks pass. New findings:
F1 P2 — a pending tmux startup self-terminates ~20s into an unanswered SSH auth prompt
(pendingReconnectGrace = 15s, backend/internal/terminal/pending.go:13): ssh is killed, the UI
shows "tmux connection could not be started." and a retirement notice "…exit status 255"; any
slow typist hits this. F2 P3 — after the last channel closes the transport is deliberately
stopped and the next start re-authenticates (the tmux session itself persists): ruled by
design; "reuse without re-auth" means concurrent channels only; deferred backlog gains a
quick-re-open credential-reuse enhancement. Deferred backlog additions: F3 P3 host-key
rotation is unrecoverable in-app and reported as a generic "terminated unexpectedly"; F4 P4
definition footer count off-by-one; F5 P4 non-tmux definitions have no notification preference
row; F6 P4 lifecycle-alerts list stays stale until Settings is visited; F7 P4 auth-window
probe log noise (remote_transport_unavailable + 503 every ~5s; the notification gating itself
is correct); F9 P4 pending tmux instances missing from the Connections drawer and no Detach
card action (keyboard-only Ctrl-b d); F10 P4 orphan notification_preferences rows after a
definition delete. Increment 5 (F1 fix) acceptance: an unanswered auth prompt held >60s keeps
the pending startup alive with no retirement/transport-loss notice; completing auth after >20s
connects normally; cancel/close during auth stays silent; regression tests cover pending
survival beyond the grace window while authentication is active. Round 3 re-test scope: F1 on
both paths (abandon + complete auth) plus P1-1/P2-3/P2-4 notice regression spot-check.
Teardown note: the live instance still has TOTP 2FA enabled (registered during round 1);
disable it during sign-off teardown.

## Goal

roaminal-reviewer exercises every product feature against the live local deployment on real
connections, files real findings; engineering fixes them in severity order; reviewer re-tests.
Sign-off = clean reviewer report + all gates green.

Product scope after the browser/codex removal (2027-01-01): terminal connections only.

## Live test environment (verify before dispatching; rebuild if gone)

- Deployment: helm release `roaminal`, namespace `default`, kubectl context `roaminal-k3s`,
  image `127.0.0.1:30500/roaminal:test-20270102-5a2d835` = commit 5a2d835 (all M1+M2+M3-fix work).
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
