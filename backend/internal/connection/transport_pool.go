package connection

import "sync"

// TransportPool owns SSH control-channel reuse and the association between a
// user-visible connection instance and its transport owner. Connection
// lifecycle code may ask the pool for handles, but it cannot own or expose the
// maps directly outside this package.
type TransportPool struct {
	mu         sync.Mutex
	transports map[string]*Transport
	instances  map[string]*Transport
}

type Transport struct {
	Alias              string
	ControlPath        string
	SourceRevision     string
	SourceState        string
	TmuxLaunchRevision string
	OwnerID            string
	Channels           int
	AuxiliaryChannels  int
	OwnerClosed        bool
	Draining           bool
	// LossReported is set once a dead control socket for this transport has
	// been reported to the terminal runtime, so repeated probes never emit
	// duplicate transport-loss messages. It is guarded by the pool mutex.
	LossReported bool
}

func newTransportPool() *TransportPool {
	return &TransportPool{transports: make(map[string]*Transport), instances: make(map[string]*Transport)}
}

func transportAcceptsReuse(transport *Transport) bool {
	return transport != nil && transport.Channels > 0 && !transport.Draining
}

// Auxiliary channels are deliberately allowed to use a source-stale
// transport. Existing terminal instances must keep their FileSystem and
// monitor channels until the owner and all derived instances have exited.
func transportAcceptsAuxiliary(transport *Transport) bool {
	return transport != nil && transport.Channels > 0
}
