package connection

import (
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

func TestDeadControlSocketReportsTransportLossOnce(t *testing.T) {
	alias := "alpha"
	item := ports.TerminalInstanceSummary{ID: "owner", ConnectionInstanceID: "owner", Type: "ssh", Purpose: "interactive", Lifecycle: "live", SourceState: "current", SourceHostAlias: &alias}
	manager, _, closeFixture := newReadyTransportManager(t, item)
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)

	// Healthy socket: no report.
	if !manager.probeTransport(manager.transportPool.instances["owner"]) {
		t.Fatal("healthy transport probe reported not ready")
	}
	if len(runtime.records) != 0 {
		t.Fatalf("healthy probe reported a loss: %+v", runtime.records)
	}

	deadSSH := filepath.Join(t.TempDir(), "ssh-dead")
	if err := os.WriteFile(deadSSH, []byte("#!/bin/sh\nexit 1\n"), 0o700); err != nil {
		t.Fatal(err)
	}
	manager.sshPath = deadSSH
	transport := manager.transportPool.instances["owner"]
	for range 3 {
		if manager.probeTransport(transport) {
			t.Fatal("dead transport probe reported ready")
		}
	}
	if len(runtime.records) != 1 || !strings.HasPrefix(runtime.records[0], "owner\x00") {
		t.Fatalf("transport loss reports = %+v, want one for owner", runtime.records)
	}
}

func TestProbeWithoutValidSocketDoesNotReportLoss(t *testing.T) {
	alias := "alpha"
	item := ports.TerminalInstanceSummary{ID: "owner", ConnectionInstanceID: "owner", Type: "ssh", Purpose: "interactive", Lifecycle: "live", SourceState: "current", SourceHostAlias: &alias}
	manager, transport, closeFixture := newReadyTransportManager(t, item)
	defer closeFixture()
	runtime := &lossRecordingRuntime{}
	manager.instances = NewInstanceService(runtime)

	// Removing the control directory before probing models intentional
	// cleanup (shutdown or owner exit), not an unexpected transport loss.
	if err := os.RemoveAll(filepath.Dir(transport.ControlPath)); err != nil {
		t.Fatal(err)
	}
	if manager.probeTransport(transport) {
		t.Fatal("missing control socket reported ready")
	}
	if len(runtime.records) != 0 {
		t.Fatalf("missing control socket reported loss: %+v", runtime.records)
	}
}
