package terminal

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/config"
	"github.com/ben-wangz/roaminal/backend/internal/domain"
	"github.com/ben-wangz/roaminal/backend/internal/identity"
	"github.com/ben-wangz/roaminal/backend/internal/messages"
	"github.com/ben-wangz/roaminal/backend/internal/persistence"
	"github.com/ben-wangz/roaminal/backend/internal/ports"
	"github.com/ben-wangz/roaminal/backend/internal/random"
)

type lifecycleFixture struct {
	manager     *Manager
	service     *messages.Service
	notifier    *capturingNotifier
	managerRoot string
}

func newLifecycleFixture(t *testing.T, meta domain.ConnectionInstanceMeta) *lifecycleFixture {
	t.Helper()
	root := t.TempDir()
	store, err := persistence.New(root)
	if err != nil {
		t.Fatal(err)
	}
	notifier := &capturingNotifier{}
	service := messages.NewWithNotifier(persistence.NewRepositories(store).Messages, identity.UUIDGenerator{Random: random.CryptoSource{}}, notifier)
	fileRepositories := persistence.NewRepositories(store)
	repositories := Repositories{Instances: fileRepositories.Connection, Audit: fileRepositories.Audit, Snapshots: fileRepositories.TerminalSnapshots, PersistenceDegraded: store.PersistenceDegraded}
	manager := NewManagerWithRepositories(config.Config{}, repositories, nil, nil, identity.UUIDGenerator{Random: random.CryptoSource{}}, "test-runtime")
	manager.SetMessageSink(service)
	if meta.ID != "" {
		manager.sessions[meta.ID] = &Session{manager: manager, meta: meta, clients: make(map[*Client]struct{})}
	}
	return &lifecycleFixture{manager: manager, service: service, notifier: notifier, managerRoot: root}
}

func TestRetirementAppendsPersistentLifecycleMessage(t *testing.T) {
	alias := "codespace"
	meta := domain.ConnectionInstanceMeta{
		ID: "iii-retire-1", ConnectionDefinitionID: "ssh.codespace", Type: "ssh", Purpose: "interactive",
		Lifecycle: "exited", SourceState: "current", TmuxEnabled: true, TmuxSessionName: "team", SourceHostAlias: &alias,
	}
	f := newLifecycleFixture(t, meta)
	session := f.manager.sessions[meta.ID]
	session.setOutcome(exitOutcomeUnexpected)
	f.manager.recordRetirement(session, meta)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("messages after retirement = %+v, want 1", page.Messages)
	}
	item := page.Messages[0]
	if item.Kind != domain.MessageKindTerminalRetirement || item.Severity != "info" || item.Text != "Connection instance terminated unexpectedly" {
		t.Fatalf("retirement message = %+v", item)
	}
	if item.ConnectionLabel != "codespace" || item.FallbackLabel != "tmux:team" || item.TmuxSessionName != "team" {
		t.Fatalf("retirement message labels = %+v", item)
	}
	if len(item.ConnectionInstanceIDs) != 1 || item.ConnectionInstanceIDs[0] != "iii-retire-1" {
		t.Fatalf("retirement message instance ids = %+v", item.ConnectionInstanceIDs)
	}
	if len(item.ConnectionDefinitionIDs) != 1 || item.ConnectionDefinitionIDs[0] != "ssh.codespace" {
		t.Fatalf("retirement message definition ids = %+v", item.ConnectionDefinitionIDs)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("web-push hand-off records = %+v", got)
	}

	// A retried retirement for the same instance is deduplicated.
	f.manager.recordRetirement(session, meta)
	if page, err = f.service.List(10, ""); err != nil || len(page.Messages) != 1 || len(f.notifier.snapshot()) != 1 {
		t.Fatalf("retirement retry duplicated the message: %+v, %v notifier=%+v", page.Messages, err, f.notifier.snapshot())
	}
}

func TestTransportLossAppendsMessageAndDeduplicates(t *testing.T) {
	alias := "codespace"
	meta := domain.ConnectionInstanceMeta{
		ID: "iii-loss-1", ConnectionDefinitionID: "ssh.codespace", Type: "ssh", Purpose: "interactive",
		Lifecycle: "live", SourceState: "current", TmuxEnabled: true, TmuxSessionName: "team", SourceHostAlias: &alias,
	}
	f := newLifecycleFixture(t, meta)
	if !f.manager.RecordTransportLost(meta.ID, "owner-1") {
		t.Fatal("first transport loss claim did not append a message")
	}
	if f.manager.RecordTransportLost(meta.ID, "owner-1") {
		t.Fatal("repeated transport loss claim appended another message")
	}
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalTransportLost || page.Messages[0].Text != "SSH transport lost" {
		t.Fatalf("transport loss messages = %+v", page.Messages)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalTransportLost {
		t.Fatalf("web-push hand-off records = %+v", got)
	}
	if f.manager.RecordTransportLost("missing", "owner-1") {
		t.Fatal("unknown instance recorded a transport loss")
	}
}

func TestLifecycleMessageToleratesMessageStoreFailure(t *testing.T) {
	manager := NewManagerWithRepositories(config.Config{}, Repositories{}, nil, nil, nil, "test-runtime")
	failing := &failingSink{}
	manager.SetMessageSink(failing)
	meta := domain.ConnectionInstanceMeta{ID: "iii-fail-1", Lifecycle: "exited"}
	session := &Session{manager: manager, meta: meta}
	session.setOutcome(exitOutcomeUnexpected)
	manager.recordRetirement(session, meta)
	if failing.calls != 1 {
		t.Fatalf("sink calls = %d, want 1", failing.calls)
	}
	// No sink wired: production is disabled without panicking.
	manager.SetMessageSink(nil)
	manager.recordRetirement(session, meta)
}

type snapshotWorker struct{ ports.TerminalWorker }

func (snapshotWorker) Snapshot(_ context.Context, _ string, sequence string) ([]byte, string, error) {
	return []byte("snapshot " + sequence), sequence, nil
}

func (snapshotWorker) CloseSession(context.Context, string) error { return nil }

type failingSink struct{ calls int }

func (s *failingSink) AppendMessage(domain.MessageDraft) (domain.MessageRecord, bool, error) {
	s.calls++
	return domain.MessageRecord{}, false, errors.New("message store unavailable")
}

func lifecycleMeta(id string) domain.ConnectionInstanceMeta {
	alias := "codespace"
	now := time.Now().UTC()
	return domain.ConnectionInstanceMeta{
		ID: id, ConnectionDefinitionID: "ssh.codespace", Type: "ssh", Purpose: "interactive",
		Lifecycle: "live", SourceState: "current", TmuxEnabled: true, TmuxSessionName: "team", SourceHostAlias: &alias,
		InitialCwd: "/workspace", Cwd: "/workspace", Cols: 80, Rows: 24, CreatedAt: now, UpdatedAt: now,
	}
}

// TestExplicitTerminationIsSilent covers the routing close paths (user delete
// and backend shutdown): both fold into terminateSession, which classifies an
// explicit stop as an expected close before the process is signalled. No
// message and no web-push hand-off.
func TestExplicitTerminationIsSilent(t *testing.T) {
	for _, lifecycle := range []string{"exited", "interrupted"} {
		t.Run(lifecycle, func(t *testing.T) {
			meta := lifecycleMeta("11111111-1111-4111-8111-111111111112")
			f := newLifecycleFixture(t, meta)
			delete(f.manager.sessions, meta.ID)
			session, err := f.manager.startCommand(meta, t.TempDir(), []string{"/bin/sh", "-c", "sleep 30"}, nil)
			if err != nil {
				t.Fatal(err)
			}
			f.manager.worker = snapshotWorker{}
			f.manager.sessions[meta.ID] = session
			session.readDone = make(chan struct{})
			close(session.readDone)
			if err := f.manager.terminateSession(t.Context(), session, lifecycle); err != nil {
				t.Fatal(err)
			}
			page, err := f.service.List(10, "")
			if err != nil || len(page.Messages) != 0 {
				t.Fatalf("explicit %s produced messages = %+v, %v", lifecycle, page.Messages, err)
			}
			if got := f.notifier.snapshot(); len(got) != 0 {
				t.Fatalf("explicit %s notified = %+v", lifecycle, got)
			}
		})
	}
}

// TestAbnormalExitNotifiesAndExpectedExitIsSilent is covered by the real
// process tests in exit_outcome_test.go (clean exit, non-zero exit, signal).

// TestTransportLossAndRetirementRaceYieldsOneNotice models one incident: the
// SSH transport is lost and the instance's ssh client then exits non-zero, in
// either order. A transport-loss notice and the retirement notice share one
// claim per instance, so the incident yields exactly one message and one
// web-push hand-off.
func TestTransportLossAndRetirementRaceYieldsOneNotice(t *testing.T) {
	for _, order := range []string{"loss-first", "retire-first"} {
		t.Run(order, func(t *testing.T) {
			meta := lifecycleMeta("11111111-1111-4111-8111-111111111140")
			f := newLifecycleFixture(t, meta)
			session := f.manager.sessions[meta.ID]
			if order == "loss-first" {
				if !f.manager.RecordTransportLost(meta.ID, "owner-1") {
					t.Fatal("transport loss did not append")
				}
				// The ssh client then exits 255 as it notices the drop.
				session.setOutcome(exitOutcomeUnexpected)
				meta.Lifecycle = "exited"
				f.manager.recordRetirement(session, meta)
			} else {
				session.setOutcome(exitOutcomeUnexpected)
				meta.Lifecycle = "exited"
				f.manager.recordRetirement(session, meta)
				if f.manager.RecordTransportLost(meta.ID, "owner-1") {
					t.Fatal("transport loss appended after retirement notice")
				}
			}
			page, err := f.service.List(10, "")
			if err != nil || len(page.Messages) != 1 {
				t.Fatalf("%s: messages = %+v, %v", order, page.Messages, err)
			}
			wantKind := domain.MessageKindTerminalTransportLost
			if order == "retire-first" {
				wantKind = domain.MessageKindTerminalRetirement
			}
			if page.Messages[0].Kind != wantKind {
				t.Fatalf("%s: first notice kind = %q, want %q", order, page.Messages[0].Kind, wantKind)
			}
			if got := f.notifier.snapshot(); len(got) != 1 {
				t.Fatalf("%s: notify records = %+v", order, got)
			}
		})
	}
}

// TestTransportLossAfterExpectedExitDoesNotNotify guards the reverse race: a
// clean exit (expected close) that happens just before a transport-loss report
// for the same instance must not turn into a notice.
func TestTransportLossAfterExpectedExitDoesNotNotify(t *testing.T) {
	meta := lifecycleMeta("11111111-1111-4111-8111-111111111141")
	f := newLifecycleFixture(t, meta)
	session := f.manager.sessions[meta.ID]
	session.setOutcome(exitOutcomeExpected)
	if f.manager.RecordTransportLost(meta.ID, "owner-1") {
		t.Fatal("transport loss notified for an expected exit")
	}
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("messages = %+v, %v", page.Messages, err)
	}
}
