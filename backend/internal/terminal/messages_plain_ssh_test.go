package terminal

import (
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
	"github.com/ben-wangz/roaminal/backend/internal/identity"
	"github.com/ben-wangz/roaminal/backend/internal/messages"
	"github.com/ben-wangz/roaminal/backend/internal/persistence"
	"github.com/ben-wangz/roaminal/backend/internal/random"
)

// plainSSHMeta is an interactive SSH instance without tmux: a plain SSH
// connection never sets TmuxSessionName.
func plainSSHMeta(id string) domain.ConnectionInstanceMeta {
	alias := "qa-ssh"
	now := time.Now().UTC()
	return domain.ConnectionInstanceMeta{
		ID: id, ConnectionDefinitionID: "ssh.qa-ssh", Type: "ssh", Purpose: "interactive",
		Lifecycle: "live", SourceState: "current", AutomaticTitle: alias, SourceHostAlias: &alias,
		InitialCwd: "/home/tester", Cwd: "/home/tester", Cols: 80, Rows: 24, CreatedAt: now, UpdatedAt: now,
	}
}

// TestPlainSSHTransportLossPersistsOneNotice: a non-tmux instance that loses
// its transport produces exactly one persisted transport-loss notice, and the
// later retirement of the same instance adds nothing.
func TestPlainSSHTransportLossPersistsOneNotice(t *testing.T) {
	meta := plainSSHMeta("11111111-1111-4111-8111-111111111150")
	if meta.TmuxSessionName != "" {
		t.Fatalf("plain ssh fixture unexpectedly has tmux session %q", meta.TmuxSessionName)
	}
	f := newLifecycleFixture(t, meta)
	session := f.manager.sessions[meta.ID]
	if !f.manager.RecordTransportLost(meta.ID, "transport-owner") {
		t.Fatal("plain ssh transport loss did not append a message")
	}
	if f.manager.RecordTransportLost(meta.ID, "transport-owner") || f.manager.RecordTransportLost(meta.ID, "other-owner") {
		t.Fatal("repeated transport loss claim appended another message")
	}
	// The runtime's own exit after the drop is unexpected and would emit a
	// retirement notice, but the transport-loss claim already covers it.
	session.setOutcome(exitOutcomeUnexpected)
	f.manager.recordRetirement(session, meta)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("plain ssh lifecycle messages = %+v, want exactly one", page.Messages)
	}
	item := page.Messages[0]
	if item.Kind != domain.MessageKindTerminalTransportLost || item.Text != "SSH transport lost" {
		t.Fatalf("plain ssh transport loss message = %+v", item)
	}
	if item.TmuxSessionName != "" || item.FallbackLabel != "qa-ssh" || item.ConnectionLabel != "qa-ssh" {
		t.Fatalf("plain ssh transport loss labels = %+v", item)
	}
	if len(item.ConnectionInstanceIDs) != 1 || item.ConnectionInstanceIDs[0] != meta.ID {
		t.Fatalf("plain ssh transport loss instance ids = %+v", item.ConnectionInstanceIDs)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalTransportLost {
		t.Fatalf("plain ssh web-push hand-off records = %+v", got)
	}
	// The persisted record round-trips through the file store unchanged.
	reopenedStore, err := persistence.New(f.managerRoot)
	if err != nil {
		t.Fatal(err)
	}
	persisted := messages.New(persistence.NewRepositories(reopenedStore).Messages, identity.UUIDGenerator{Random: random.CryptoSource{}})
	reopened, err := persisted.List(10, "")
	if err != nil || len(reopened.Messages) != 1 || reopened.Messages[0].Kind != domain.MessageKindTerminalTransportLost || reopened.Messages[0].TmuxSessionName != "" {
		t.Fatalf("reopened plain ssh messages = %+v, %v", reopened.Messages, err)
	}
}

// TestPlainSSHRetirementPersistsNotice: a plain SSH instance that ends
// abnormally (non-zero exit or signal) persists its retirement notice.
func TestPlainSSHRetirementPersistsNotice(t *testing.T) {
	meta := plainSSHMeta("11111111-1111-4111-8111-111111111151")
	f := newLifecycleFixture(t, meta)
	session := f.manager.sessions[meta.ID]
	session.setOutcome(exitOutcomeUnexpected)
	f.manager.recordRetirement(session, meta)
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalRetirement || page.Messages[0].TmuxSessionName != "" || page.Messages[0].FallbackLabel != "qa-ssh" {
		t.Fatalf("plain ssh retirement messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("plain ssh retirement web-push records = %+v", got)
	}
}

// TestPlainSSHKilledClientYieldsOneTransportLossNotice exercises the real
// process path for a non-tmux SSH instance: the child is the instance's ssh
// client, a lost transport is reported once by the connection layer, and the
// client then dies by signal as ssh does after a drop (exit 255 or a signal).
// Exactly one transport-loss notice is persisted and handed to the notifier;
// the automatic retirement that follows adds nothing.
func TestPlainSSHKilledClientYieldsOneTransportLossNotice(t *testing.T) {
	meta := plainSSHMeta("11111111-1111-4111-8111-111111111152")
	f := newLifecycleFixture(t, meta)
	delete(f.manager.sessions, meta.ID)
	session, err := f.manager.startCommand(meta, t.TempDir(), []string{"/bin/sh", "-c", "sleep 30"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.manager.worker = snapshotWorker{}
	f.manager.sessions[meta.ID] = session
	f.manager.startLoops(session)

	// The transport probe detects the control master is gone and reports the
	// loss for the attached instance; the ssh client then exits non-zero.
	if !f.manager.RecordTransportLost(meta.ID, meta.ID) {
		t.Fatal("transport loss did not append a notice")
	}
	if err := session.cmd.Process.Kill(); err != nil {
		t.Fatal(err)
	}
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if session.retired.Load() && !session.retiring.Load() {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !session.retired.Load() {
		t.Fatal("plain ssh instance did not retire after the client was killed")
	}
	page, err := f.service.List(10, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(page.Messages) != 1 {
		t.Fatalf("plain ssh killed client messages = %+v, want one", page.Messages)
	}
	item := page.Messages[0]
	if item.Kind != domain.MessageKindTerminalTransportLost || item.Text != "SSH transport lost" || item.TmuxSessionName != "" {
		t.Fatalf("plain ssh transport loss item = %+v", item)
	}
	if got := f.notifier.snapshot(); len(got) != 1 || got[0].Kind != domain.MessageKindTerminalTransportLost {
		t.Fatalf("plain ssh web-push records = %+v", got)
	}
}
