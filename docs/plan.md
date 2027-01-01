# Milestone M1 — Terminal-native message producers

Status line: APPROVED 2027-01-01 by ben.wangz; increments 1-3 done (instance retirement / SSH transport loss message producer; message center rendering, unread badge state, and per-connection notification preference row; startup warning for tolerated-and-ignored removed config keys); increment 4 done (message-center empty state explains the retirement and SSH transport-loss notices and the footer lifecycle-alert switches). Owned by the
department heartbeat automation (roaminal-architect). Remove this file when the
milestone is signed off (AGENTS.md: completed planning files are not retained).

## Goal

After 2c50e5e the message center and the web-push pipeline have zero producers:
`AppendMessage` has no runtime callers and every message kind exists only for
legacy agent records. M1 reintroduces terminal-event producers so the surface
works for real events.

Approved notification scope (ben.wangz, 2027-01-01): instance retirement and
SSH transport loss only.

## Increments (one implement+verify run each, one commit on main)

1. [backend] New message kind for instance retirement / SSH transport loss;
   producer on the retirement path calls `AppendMessage`; message persists and
   flows through the existing web-push delivery wiring. Unit/contract tests.
2. [frontend] Message center renders the new kind: unread badge state and a
   per-connection notification preference row for the new event.
3. [backend] Startup warning (log line) when tolerated-and-ignored removed
   config keys are present (`browserEnabled`, `browserWorkerPath`,
   `browserChromiumPath`, `agentHooksDir`). Test for the warning.
4. [frontend] Message-center empty state on fresh installs reads as an
   explained empty state rather than a broken surface.

## Acceptance checklist — every increment

- [ ] `scripts/local-ci.sh` green.
- [ ] Remote `lint` workflow green on the exact pushed SHA.
- [ ] No release tags, no ForgeKit-managed version edits, no GHCR pushes.
- [ ] This file's status line updated in the same commit.

## Milestone sign-off gate

- [ ] Scripted acceptance checks pass for all increments.
- [ ] roaminal-reviewer's independent report has no open findings.
- [ ] Sign-off commit + memory note; then remove this file and consider the
      next milestone.

## Recorded candidates for later milestones (not approved scope)

- In-terminal retirement/restart recovery UX (reviewer R3; needs a UI audit
  checklist first).
- "Notify when a long command finishes" producer.
- Rename of the web-client auth scope label `browser` (reviewer R5; needs an
  API-compat evaluation first).
