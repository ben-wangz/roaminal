package connection

import (
	"os/exec"

	"github.com/ben-wangz/roaminal/backend/internal/processenv"
)

// reportTransportLoss notifies the terminal runtime that the SSH control
// socket backing a live transport is gone. The first dead probe per transport
// wins; later probes are no-ops, and an instance that already retired or
// closed is ignored by the runtime. Reporting is best effort and never blocks
// the probe path.
func (m *Manager) reportTransportLoss(transport *Transport, hadValidPath bool) {
	if m == nil || m.instances == nil || transport == nil || !hadValidPath {
		return
	}
	m.transportPool.mu.Lock()
	if m.transportPool.transports[transport.OwnerID] != transport || transport.LossReported {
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

// probeTransport reports whether the transport's control socket is usable and
// records a transport-loss message the first time a previously valid socket
// stops answering. hadValidPath guards against reporting during shutdown
// cleanup, when the mux directory is removed on purpose.
func (m *Manager) probeTransport(transport *Transport) bool {
	hadValidPath := m.validControlPath(transport.ControlPath)
	if hadValidPath && m.sshPath != "" {
		cmd := exec.Command(m.sshPath, "-F", "none", "-S", transport.ControlPath, "-O", "check", "--", transport.Alias)
		cmd.Env = processenv.Environment()
		if cmd.Run() == nil {
			return true
		}
	}
	m.reportTransportLoss(transport, hadValidPath)
	return false
}
