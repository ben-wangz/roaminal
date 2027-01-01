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

	// Healthy socket: no report.
	if !manager.probeTransport(transport) {
		t.Fatal("healthy transport probe reported not ready")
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

func TestUnlinkedControlSocketStillReportsTransportLossWhileAttached(t *testing.T) {
	alias := "alpha"
	manager, transport, closeFixture := newReadyTransportManager(t, lossTestItem(alias))
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)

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
