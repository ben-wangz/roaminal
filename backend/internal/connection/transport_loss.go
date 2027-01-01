package connection

import (
	"os/exec"

	"github.com/ben-wangz/roaminal/backend/internal/processenv"
)

// reportTransportLoss notifies the terminal runtime about live instances
// attached to a transport whose SSH control socket is gone. The first dead
// probe per transport wins; later probes are no-ops, and an instance that
// already retired, closed, or was deliberately detached is ignored by the
// runtime. Reporting is best effort and never blocks the probe path.
//
// Loss is detected from the probe result and the pool's live attachment
// state, never from the socket file's presence: OpenSSH ControlPersist
// unlinks the control socket when the master exits (network drop, remote
// reboot, sshd restart), so the common loss modes leave no socket behind.
// Intentional cleanup (finishInstance, stopTransport, Shutdown) detaches the
// instances from the pool or removes the transport before it removes the mux
// directory, so a probe after cleanup never finds a live attachment and
// never reaches the runtime.
func (m *Manager) reportTransportLoss(transport *Transport) {
	if m == nil || m.instances == nil || transport == nil {
		return
	}
	m.transportPool.mu.Lock()
	if m.transportPool.transports[transport.OwnerID] != transport || transport.LossReported {
		m.transportPool.mu.Unlock()
		return
	}
	// Startup phase: the control master has not yet answered a healthy probe,
	// so the instance may still be authenticating interactively and the
	// socket simply does not exist yet. A failing probe is not evidence of a
	// lost transport; do not report it and do not latch LossReported, so a
	// genuine loss after the master becomes ready is still detected.
	if !transport.ReadyAtStartup {
		m.transportPool.mu.Unlock()
		return
	}
	var instanceIDs []string
	for id, attached := range m.transportPool.instances {
		if attached == transport {
			instanceIDs = append(instanceIDs, id)
		}
	}
	if len(instanceIDs) == 0 {
		m.transportPool.mu.Unlock()
		return
	}
	transport.LossReported = true
	m.transportPool.mu.Unlock()
	for _, id := range instanceIDs {
		m.instances.RecordTransportLost(id, transport.OwnerID)
	}
}

// probeTransport reports whether the transport's control socket answers. A
// dead socket (including one OpenSSH unlinked when its master exited) is
// reported once per transport as a transport loss for every instance still
// attached to it. The pool attachment check inside reportTransportLoss is the
// guard that keeps intentional cleanup silent: cleanup detaches instances or
// drops the transport from the pool before removing the mux directory.
//
// A first successful probe marks the transport ready (its control master has
// finished authenticating and published the socket). Probes before that are
// startup-phase observations: they may fail while the master is still
// authenticating, so they report no loss and leave LossReported unlatched.
func (m *Manager) probeTransport(transport *Transport) bool {
	if transport == nil {
		return false
	}
	if m.sshPath == "" {
		// Without an ssh client the socket cannot be checked; that is a
		// configuration gap, not evidence that a live transport was lost.
		return false
	}
	cmd := exec.Command(m.sshPath, "-F", "none", "-S", transport.ControlPath, "-O", "check", "--", transport.Alias)
	cmd.Env = processenv.Environment()
	if cmd.Run() == nil {
		m.markTransportReady(transport)
		return true
	}
	m.reportTransportLoss(transport)
	return false
}

// markTransportReady records the first healthy probe of a transport. A pool
// mutex ensures the transition is observed consistently with reportTransportLoss.
func (m *Manager) markTransportReady(transport *Transport) {
	if m.transportPool == nil || transport == nil {
		return
	}
	m.transportPool.mu.Lock()
	transport.ReadyAtStartup = true
	m.transportPool.mu.Unlock()
}
