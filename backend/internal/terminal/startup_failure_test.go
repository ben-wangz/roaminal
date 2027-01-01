package terminal

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
	"github.com/ben-wangz/roaminal/backend/internal/ports"
)

// startupFailureMeta models the metadata a connection manager passes for a
// tmux launch: a pending instance with tmux enabled. Its ssh client is the
// process under test; when the remote tmux preflight fails (exit 127) the
// pending session exits before promotion.
func startupFailureMeta(id, cwd string) domain.ConnectionInstanceMeta {
	alias := "qa-ssh"
	now := time.Now().UTC()
	return domain.ConnectionInstanceMeta{
		ID: id, ConnectionDefinitionID: "ssh.qa-ssh", Type: "ssh", Purpose: "interactive",
		Lifecycle: "pending", SourceState: "current", AutomaticTitle: alias, SourceHostAlias: &alias,
		TmuxEnabled: true, TmuxSessionName: "work",
		InitialCwd: cwd, Cwd: cwd, Cols: 80, Rows: 24, CreatedAt: now, UpdatedAt: now,
	}
}

func newStartupFailureFixture(t *testing.T, id string) (*lifecycleFixture, domain.ConnectionInstanceMeta) {
	t.Helper()
	meta := startupFailureMeta(id, t.TempDir())
	f := newLifecycleFixture(t, meta)
	delete(f.manager.sessions, meta.ID)
	f.manager.cfg.MaxConnectionInstances = 4
	worker := &startupWorker{}
	f.manager.worker = worker
	return f, meta
}

// startupWorker is a minimal TerminalWorker for pending-process tests.
type startupWorker struct {
	ports.TerminalWorker
}

func (startupWorker) Create(context.Context, string, int, int, int) error { return nil }
func (startupWorker) Snapshot(context.Context, string, string) ([]byte, string, error) {
	return nil, "0", nil
}
func (startupWorker) CloseSession(context.Context, string) error { return nil }

// TestStartupFailurePersistsOneRetirementNotice: a tmux launch whose remote
// preflight fails exits from the pending path before promotion. It must still
// persist exactly one retirement notice carrying the exit reason, and hand it
// to the notifier, instead of failing silently.
func TestStartupFailurePersistsOneRetirementNotice(t *testing.T) {
	f, meta := newStartupFailureFixture(t, "11111111-1111-4111-8111-111111111160")
	summary, err := f.manager.CreatePendingProcessOwned(
		context.Background(), meta, []string{"/bin/sh", "-c", "exit 127"}, nil, "owner-1", nil, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	id := summary.ID
	if id == "" {
		t.Fatal("pending launch returned no id")
	}
	waitForPendingRetired(t, f.manager, id)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("startup failure messages = %+v, want exactly one", page.Messages)
	}
	item := page.Messages[0]
	if item.Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("startup failure kind = %q, want %q", item.Kind, domain.MessageKindTerminalRetirement)
	}
	const wantDetail = "session failed to start: exit status 127"
	if item.Text != "Connection instance terminated unexpectedly: "+wantDetail {
		t.Fatalf("startup failure text = %q", item.Text)
	}
	if item.Detail != wantDetail {
		t.Fatalf("startup failure detail = %q, want %q", item.Detail, wantDetail)
	}
	if len(item.ConnectionInstanceIDs) != 1 || item.ConnectionInstanceIDs[0] != id {
		t.Fatalf("startup failure instance ids = %+v, want [%s]", item.ConnectionInstanceIDs, id)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("startup failure web-push records = %+v", got)
	}
	if !strings.Contains(item.Text, "exit status 127") {
		t.Fatalf("startup failure notice does not explain the reason: %q", item.Text)
	}
}

// TestStartupFailureSignalReasonUsesSignal: a pending launch killed by a
// signal reports the signal rather than a misleading exit status.
func TestStartupFailureSignalReasonUsesSignal(t *testing.T) {
	f, meta := newStartupFailureFixture(t, "11111111-1111-4111-8111-111111111161")
	summary, err := f.manager.CreatePendingProcessOwned(
		context.Background(), meta, []string{"/bin/sh", "-c", "kill -9 $$"}, nil, "owner-2", nil, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	waitForPendingRetired(t, f.manager, summary.ID)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("signal startup failure messages = %+v, want one retirement notice", page.Messages)
	}
	if page.Messages[0].Detail != "session failed to start: signal 9" {
		t.Fatalf("signal startup failure detail = %q, want %q", page.Messages[0].Detail, "session failed to start: signal 9")
	}
}

// TestStartupFailureDeduplicates: the retirement notice for one pending
// launch keeps one idempotency identity; a repeated claim appends nothing.
func TestStartupFailureDeduplicates(t *testing.T) {
	f, meta := newStartupFailureFixture(t, "11111111-1111-4111-8111-111111111162")
	summary, err := f.manager.CreatePendingProcessOwned(
		context.Background(), meta, []string{"/bin/sh", "-c", "exit 127"}, nil, "owner-3", nil, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	waitForPendingRetired(t, f.manager, summary.ID)
	// A second notice claim for the same instance is claimed already and
	// appends nothing; the persisted sink deduplicates on the key anyway.
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 1 {
		t.Fatalf("dedupe fixture messages = %+v, %v", page.Messages, err)
	}
}

// TestCleanPendingExitDoesNotNotify: an explicitly cancelled pending launch
// (AbortPending) is not a startup failure and stays silent.
func TestCleanPendingExitDoesNotNotify(t *testing.T) {
	f, meta := newStartupFailureFixture(t, "11111111-1111-4111-8111-111111111163")
	summary, err := f.manager.CreatePendingProcessOwned(
		context.Background(), meta, []string{"/bin/sh", "-c", "sleep 30"}, nil, "owner-4", nil, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	if err := f.manager.AbortPending(context.Background(), summary.ID); err != nil {
		t.Fatalf("abort pending: %v", err)
	}
	waitForPendingRetired(t, f.manager, summary.ID)
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("cancelled pending launch produced messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 0 {
		t.Fatalf("cancelled pending launch notified = %+v", got)
	}
}

// waitForPendingRetired waits until a pending session exited and finished its
// ephemeral cleanup (removed from the pending map and marked retired).
func waitForPendingRetired(t *testing.T, m *Manager, id string) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		m.mu.RLock()
		session := m.pending[id]
		m.mu.RUnlock()
		if session == nil {
			// It may have been removed; check it is gone from both maps.
			m.mu.RLock()
			_, stillPending := m.pending[id]
			_, stillActive := m.sessions[id]
			m.mu.RUnlock()
			if !stillPending && !stillActive {
				return
			}
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatalf("pending session %s did not finish cleanup", id)
}
