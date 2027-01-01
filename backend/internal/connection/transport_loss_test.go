package connection

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/ben-wangz/roaminal/backend/internal/ports"
)

type lossRecordingRuntime struct {
	ports.TerminalRuntime
	records []string
}

func (r *lossRecordingRuntime) RecordTransportLost(id, ownerID string) bool {
	r.records = append(r.records, id+"\x00"+ownerID)
	return true
}

func lossTestItem(alias string) ports.TerminalInstanceSummary {
	return ports.TerminalInstanceSummary{ID: "owner", ConnectionInstanceID: "owner", Type: "ssh", Purpose: "interactive", Lifecycle: "live", SourceState: "current", SourceHostAlias: &alias}
}

func deadSSHPath(t *testing.T) string {
	t.Helper()
	deadSSH := filepath.Join(t.TempDir(), "ssh-dead")
	if err := os.WriteFile(deadSSH, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return deadSSH
}

func TestDeadControlSocketReportsTransportLossOnce(t *testing.T) {
	alias := "alpha"
	manager, transport, closeFixture := newReadyTransportManager(t, lossTestItem(alias))
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)

	// Healthy socket: no report, and the transport becomes ready.
	if !manager.probeTransport(transport) {
		t.Fatal("healthy transport probe reported not ready")
	}
	if !transport.ReadyAtStartup {
		t.Fatal("healthy probe did not mark the transport ready")
	}
	if len(runtime.records) != 0 {
		t.Fatalf("healthy probe reported a loss: %+v", runtime.records)
	}

	manager.sshPath = deadSSHPath(t)
	for range 3 {
		if manager.probeTransport(transport) {
			t.Fatal("dead transport probe reported ready")
		}
	}
	if len(runtime.records) != 1 || !strings.HasPrefix(runtime.records[0], "owner\x00") {
		t.Fatalf("transport loss reports = %+v, want one for owner", runtime.records)
	}
}

// A transport that has never answered a healthy probe is in the startup
// phase even if the socket listener already exists in a fixture: probes that
// fail must neither report a loss nor latch, so the session keeps its default
// (unclassified) outcome and a later clean exit stays expected.
func TestStartupPhaseDoesNotLatchOrReportForNonTmuxInstance(t *testing.T) {
	alias := "qa-ssh"
	item := ports.TerminalInstanceSummary{ID: "plain-owner", ConnectionInstanceID: "plain-owner", Type: "ssh", Purpose: "interactive", Lifecycle: "live", SourceState: "current", SourceHostAlias: &alias}
	manager, transport, closeFixture := newReadyTransportManager(t, item)
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)
	transport.OwnerID = "plain-owner"
	manager.transportPool.transports = map[string]*Transport{"plain-owner": transport}
	transport.ReadyAtStartup = false
	manager.sshPath = deadSSHPath(t)

	for range 5 {
		if manager.probeTransport(transport) {
			t.Fatal("probe without a ready master reported healthy")
		}
	}
	if len(runtime.records) != 0 {
		t.Fatalf("startup-phase probes reported transport loss: %+v", runtime.records)
	}
	if transport.LossReported {
		t.Fatal("startup-phase probe latched LossReported")
	}
}

// A transport created for a fresh control master starts in the startup phase
// (not ready), so probes before the socket appears never report a loss.
func TestMasterTransportStartsInStartupPhase(t *testing.T) {
	transport := newMasterTransport("alpha", "/tmp/ctl", "rev", "owner")
	if transport.ReadyAtStartup {
		t.Fatal("fresh master transport must start in the startup phase")
	}
	if transport.Channels != 1 || transport.OwnerID != "owner" || transport.SourceState != "current" || transport.Alias != "alpha" {
		t.Fatalf("unexpected master transport: %+v", transport)
	}
}

func TestUnlinkedControlSocketStillReportsTransportLossWhileAttached(t *testing.T) {
	alias := "alpha"
	manager, transport, closeFixture := newReadyTransportManager(t, lossTestItem(alias))
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)

	// A live transport has answered a healthy probe (the master is ready).
	manager.sshPath = healthySSHPath(t)
	if !manager.probeTransport(transport) {
		t.Fatal("healthy transport probe reported not ready")
	}
	// OpenSSH ControlPersist unlinks the socket when the master exits, so a
	// network drop, remote reboot, or sshd restart leaves no socket file.
	// The transport is still attached to a live instance, so this is a loss.
	if err := os.Remove(transport.ControlPath); err != nil {
		t.Fatal(err)
	}
	manager.sshPath = deadSSHPath(t)
	if manager.probeTransport(transport) {
		t.Fatal("unlinked control socket reported ready")
	}
	if len(runtime.records) != 1 || !strings.HasPrefix(runtime.records[0], "owner\x00") {
		t.Fatalf("loss reports = %+v, want one for owner", runtime.records)
	}
}

func TestIntentionalCleanupDoesNotReportTransportLoss(t *testing.T) {
	alias := "alpha"
	manager, transport, closeFixture := newReadyTransportManager(t, lossTestItem(alias))
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)
	manager.sshPath = deadSSHPath(t)

	// finishInstance detaches the instance from the pool and removes the mux
	// directory on purpose after an expected exit or user delete.
	manager.finishInstance(context.Background(), "owner", true)
	if _, attached := manager.transportPool.instances["owner"]; attached {
		t.Fatal("finishInstance left the instance attached")
	}
	if manager.probeTransport(transport) {
		t.Fatal("cleaned-up transport probe reported ready")
	}
	if len(runtime.records) != 0 {
		t.Fatalf("intentional cleanup reported a transport loss: %+v", runtime.records)
	}
}

// A fresh control master authenticates interactively before it publishes its
// control socket. A probe during that window fails, but it is startup-phase
// observation: it must not report a transport loss, and it must not latch
// LossReported. Once the master is ready (a healthy probe), a subsequent dead
// socket is still reported exactly once.
func TestStartupPhaseProbeDoesNotReportTransportLoss(t *testing.T) {
	alias := "alpha"
	manager, transport, closeFixture := newReadyTransportManager(t, lossTestItem(alias))
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)
	// A newly created master starts in the startup phase; the listener in the
	// fixture models the socket appearing once authentication completes.
	transport.ReadyAtStartup = false
	manager.sshPath = deadSSHPath(t)

	for range 3 {
		if manager.probeTransport(transport) {
			t.Fatal("probe without a control socket reported ready")
		}
	}
	if len(runtime.records) != 0 {
		t.Fatalf("startup-phase probe reported a transport loss: %+v", runtime.records)
	}
	if transport.LossReported {
		t.Fatal("startup-phase probe latched LossReported")
	}

	// The master finishes authenticating: a healthy probe flips the transport
	// to ready.
	manager.sshPath = healthySSHPath(t)
	if !manager.probeTransport(transport) {
		t.Fatal("healthy transport probe after startup reported not ready")
	}
	if !transport.ReadyAtStartup {
		t.Fatal("healthy probe did not mark the transport ready")
	}

	// A genuine loss after startup is still detected once.
	manager.sshPath = deadSSHPath(t)
	for range 2 {
		if manager.probeTransport(transport) {
			t.Fatal("dead post-startup transport reported ready")
		}
	}
	if len(runtime.records) != 1 || !strings.HasPrefix(runtime.records[0], "owner\x00") {
		t.Fatalf("post-startup loss reports = %+v, want one for owner", runtime.records)
	}
}

// An instance still authenticating is never classified as lost: its later
// clean close (ssh exit 0) is an expected close and produces no message.
func TestStartupPhaseCleanCloseStaysExpected(t *testing.T) {
	alias := "alpha"
	item := lossTestItem(alias)
	manager, transport, closeFixture := newReadyTransportManager(t, item)
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)
	transport.ReadyAtStartup = false
	manager.sshPath = deadSSHPath(t)

	if manager.probeTransport(transport) {
		t.Fatal("probe without a control socket reported ready")
	}
	if len(runtime.records) != 0 || transport.LossReported {
		t.Fatalf("authenticating instance was classified as lost: records=%+v latched=%t", runtime.records, transport.LossReported)
	}
	// The instance later closes cleanly (ssh exits 0 after the user types
	// exit): intentional cleanup detaches it first, so the probe that follows
	// is silent too.
	manager.finishInstance(context.Background(), "owner", true)
	manager.probeTransport(transport)
	if len(runtime.records) != 0 {
		t.Fatalf("clean close after startup reported a loss: %+v", runtime.records)
	}
}

// healthySSHPath returns a script that models a healthy `ssh -O check`.
func healthySSHPath(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssh-healthy")
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	return path
}
