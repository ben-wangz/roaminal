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

type capturingNotifier struct {
	records   []domain.MessageRecord
	calledFor int
}

func (n *capturingNotifier) Notify(record domain.MessageRecord) {
	n.calledFor++
	n.records = append(n.records, record)
}

type lifecycleFixture struct {
	manager  *Manager
	service  *messages.Service
	notifier *capturingNotifier
}

func newLifecycleFixture(t *testing.T, meta domain.ConnectionInstanceMeta) *lifecycleFixture {
	t.Helper()
	store, err := persistence.New(t.TempDir())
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
	return &lifecycleFixture{manager: manager, service: service, notifier: notifier}
}

func TestRetirementAppendsPersistentLifecycleMessage(t *testing.T) {
	alias := "codespace"
	meta := domain.ConnectionInstanceMeta{
		ID: "iii-retire-1", ConnectionDefinitionID: "ssh.codespace", Type: "ssh", Purpose: "interactive",
		Lifecycle: "interrupted", SourceState: "current", TmuxEnabled: true, TmuxSessionName: "team", SourceHostAlias: &alias,
	}
	f := newLifecycleFixture(t, meta)
	f.manager.recordRetirement(meta)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("messages after retirement = %+v, want 1", page.Messages)
	}
	item := page.Messages[0]
	if item.Kind != domain.MessageKindTerminalRetirement || item.Severity != "info" || item.Text != "Connection instance retired" {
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
	if len(f.notifier.records) != 1 || f.notifier.records[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("web-push hand-off records = %+v", f.notifier.records)
	}

	// A retried retirement for the same instance is deduplicated by key.
	f.manager.recordRetirement(meta)
	page, err = f.service.List(10, "")
	if err != nil || len(page.Messages) != 1 || len(f.notifier.records) != 1 {
		t.Fatalf("retirement retry duplicated the message: %+v, %v notifier=%+v", page.Messages, err, f.notifier.records)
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
	if len(f.notifier.records) != 1 || f.notifier.records[0].Kind != domain.MessageKindTerminalTransportLost {
		t.Fatalf("web-push hand-off records = %+v", f.notifier.records)
	}
	if f.manager.RecordTransportLost("missing", "owner-1") {
		t.Fatal("unknown instance recorded a transport loss")
	}
}

func TestLifecycleMessageToleratesMessageStoreFailure(t *testing.T) {
	manager := NewManagerWithRepositories(config.Config{}, Repositories{}, nil, nil, nil, "test-runtime")
	failing := &failingSink{}
	manager.SetMessageSink(failing)
	manager.recordRetirement(domain.ConnectionInstanceMeta{ID: "iii-fail-1", Lifecycle: "exited"})
	if failing.calls != 1 {
		t.Fatalf("sink calls = %d, want 1", failing.calls)
	}
	// No sink wired: production is disabled without panicking.
	manager.SetMessageSink(nil)
	manager.recordRetirement(domain.ConnectionInstanceMeta{ID: "iii-fail-1", Lifecycle: "exited"})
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

func TestRetireSessionProducesRetirementMessage(t *testing.T) {
	alias := "codespace"
	now := time.Now().UTC()
	meta := domain.ConnectionInstanceMeta{
		ID: "11111111-1111-4111-8111-111111111112", ConnectionDefinitionID: "ssh.codespace", Type: "ssh", Purpose: "interactive",
		Lifecycle: "interrupted", SourceState: "current", TmuxEnabled: true, TmuxSessionName: "team", SourceHostAlias: &alias,
		InitialCwd: "/workspace", Cwd: "/workspace", Cols: 80, Rows: 24, CreatedAt: now, UpdatedAt: now,
	}
	f := newLifecycleFixture(t, meta)
	session, err := f.manager.startCommand(meta, t.TempDir(), []string{"/bin/sh", "-c", "sleep 30"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.manager.worker = snapshotWorker{}
	f.manager.sessions[meta.ID] = session
	session.readDone = make(chan struct{})
	close(session.readDone)
	if err := f.manager.terminateSession(t.Context(), session, "exited"); err != nil {
		t.Fatal(err)
	}
	page, err := f.service.List(10, "")
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("retireSession messages = %+v, %v", page.Messages, err)
	}
	if len(f.notifier.records) != 1 {
		t.Fatalf("notifier records = %+v", f.notifier.records)
	}
}
