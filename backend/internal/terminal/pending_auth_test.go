package terminal

import (
	"context"
	"sync"
	"testing"
	"time"
)

// pendingClock is a controllable clock for pending timeout tests.
type pendingClock struct {
	mu  sync.Mutex
	now time.Time
}

func newPendingClock() *pendingClock {
	return &pendingClock{now: time.Date(2027, 1, 2, 4, 0, 0, 0, time.UTC)}
}

func (c *pendingClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *pendingClock) Since(start time.Time) time.Duration {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now.Sub(start)
}

func (c *pendingClock) advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	c.mu.Unlock()
}

type pendingFixture struct {
	*lifecycleFixture
	clock *pendingClock
}

// pendingWorker is a no-op TerminalWorker so pending launches run real PTY
// processes without a worker.
type pendingWorker struct{}

func (pendingWorker) Create(context.Context, string, int, int, int) error { return nil }
func (pendingWorker) Restore(context.Context, string, int, int, int, string, []byte) error {
	return nil
}
func (pendingWorker) Write(string, string, []byte) error    { return nil }
func (pendingWorker) Resize(string, string, int, int) error { return nil }
func (pendingWorker) Snapshot(context.Context, string, string) ([]byte, string, error) {
	return nil, "0", nil
}
func (pendingWorker) CloseSession(context.Context, string) error { return nil }
func (pendingWorker) Shutdown(context.Context) error             { return nil }
func (pendingWorker) Available() bool                            { return true }

// newPendingFixture builds a manager with a controllable clock so pending
// timeouts run deterministically without sleeping through the grace window.
func newPendingFixture(t *testing.T) *pendingFixture {
	t.Helper()
	f, _ := newStartupFailureFixture(t, "11111111-1111-4111-8111-1111111111ff")
	f.manager.cfg.MaxClientsPerConnectionInstance = 4
	f.manager.worker = pendingWorker{}
	clock := newPendingClock()
	f.manager.clock = clock
	return &pendingFixture{lifecycleFixture: f, clock: clock}
}

// startIdlePending models ssh waiting at the interactive auth prompt.
func startIdlePending(t *testing.T, f *pendingFixture, id string) string {
	t.Helper()
	meta := startupFailureMeta(id, t.TempDir())
	sum, err := f.manager.CreatePendingProcessOwned(
		context.Background(), meta,
		[]string{"/bin/sh", "-c", "sleep 300"}, nil, "owner-1", nil, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	return sum.ID
}

func pendingAlive(m *Manager, id string) bool {
	m.mu.RLock()
	defer m.mu.RUnlock()
	_, ok := m.pending[id]
	return ok
}

// waitForPendingGone waits briefly for watchPending to abort the launch.
func waitForPendingGone(t *testing.T, m *Manager, id string, within time.Duration) bool {
	t.Helper()
	deadline := time.Now().Add(within)
	for time.Now().Before(deadline) {
		if !pendingAlive(m, id) {
			return true
		}
		time.Sleep(20 * time.Millisecond)
	}
	return !pendingAlive(m, id)
}

// An unanswered auth prompt must survive past the 15s reconnect grace (the
// grace bounds a detached client reconnect, not the auth window): the launch
// stays alive with no lifecycle notice while the prompt is held past it.
func TestPendingAuthPromptSurvivesReconnectGrace(t *testing.T) {
	f := newPendingFixture(t)
	id := startIdlePending(t, f, "11111111-1111-4111-8111-111111111170")

	for _, step := range []time.Duration{10 * time.Second, 10 * time.Second, 30 * time.Second, 30 * time.Second} {
		f.clock.advance(step)
	}
	time.Sleep(1500 * time.Millisecond)
	if !pendingAlive(f.manager, id) {
		t.Fatal("pending launch at an unanswered auth prompt was aborted inside the idle timeout")
	}
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("auth prompt wait produced lifecycle messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 0 {
		t.Fatalf("auth prompt wait notified = %+v", got)
	}
}

// The idle timeout still bounds a launch that is never touched.
func TestPendingAuthPromptAbortsAtIdleTimeout(t *testing.T) {
	f := newPendingFixture(t)
	id := startIdlePending(t, f, "11111111-1111-4111-8111-111111111171")
	f.clock.advance(pendingIdleTimeout + time.Second)
	if !waitForPendingGone(t, f.manager, id, 5*time.Second) {
		t.Fatal("pending launch was not aborted after the idle timeout")
	}
	waitForPendingRetired(t, f.manager, id)
}

// After attach and detach, the grace bounds reconnect again.
func TestPendingReconnectGraceAppliesAfterDetach(t *testing.T) {
	f := newPendingFixture(t)
	id := startIdlePending(t, f, "11111111-1111-4111-8111-111111111172")
	client, err := f.manager.attachPending(context.Background(), id, false)
	if err != nil {
		t.Fatalf("attach pending: %v", err)
	}
	f.manager.DetachPending(id, client)
	f.clock.advance(pendingReconnectGrace + time.Second)
	if !waitForPendingGone(t, f.manager, id, 5*time.Second) {
		t.Fatal("detached pending launch was not aborted after the reconnect grace")
	}
	waitForPendingRetired(t, f.manager, id)
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("reconnect-grace abort produced messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 0 {
		t.Fatalf("reconnect-grace abort notified = %+v", got)
	}
}

// Auth completing after the grace still promotes with no lifecycle message.
func TestPendingAuthCompletionAfterGracePromotes(t *testing.T) {
	f := newPendingFixture(t)
	meta := startupFailureMeta("11111111-1111-4111-8111-111111111173", t.TempDir())
	meta.TmuxSessionName = "work"
	promoted := make(chan struct{}, 1)
	argv := []string{"/bin/sh", "-c", "sleep 0.3; printf '\\033]777;roaminal;tmux-ready:ready-marker\\007'; sleep 60"}
	onMarker := func(value string) {
		if value != "ready-marker" {
			return
		}
		meta.ID = "11111111-1111-4111-8111-111111111173"
		if _, err := f.manager.PromotePending(meta.ID, meta); err != nil {
			t.Errorf("promote pending after auth: %v", err)
			return
		}
		promoted <- struct{}{}
	}
	sum, err := f.manager.CreatePendingProcessOwned(context.Background(), meta, argv, nil, "owner-1", onMarker, nil)
	if err != nil {
		t.Fatalf("create pending process: %v", err)
	}
	id := sum.ID
	// Hold the clock past the grace before the marker prints.
	f.clock.advance(pendingReconnectGrace + 5*time.Second)

	select {
	case <-promoted:
	case <-time.After(5 * time.Second):
		t.Fatalf("pending launch did not promote after auth completed past the grace (pending=%t)", pendingAlive(f.manager, id))
	}
	if pendingAlive(f.manager, id) {
		t.Fatal("promoted launch is still in the pending map")
	}
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("successful auth completion produced messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 0 {
		t.Fatalf("successful auth completion notified = %+v", got)
	}
}

// User-initiated cancel past the grace stays silent (expected close).
func TestPendingAuthCancelStaysSilent(t *testing.T) {
	f := newPendingFixture(t)
	id := startIdlePending(t, f, "11111111-1111-4111-8111-111111111174")
	f.clock.advance(pendingReconnectGrace + 5*time.Second)
	time.Sleep(1200 * time.Millisecond)
	if !pendingAlive(f.manager, id) {
		t.Fatal("pending launch was aborted before the user cancelled")
	}
	if err := f.manager.AbortPending(context.Background(), id); err != nil {
		t.Fatalf("abort pending: %v", err)
	}
	waitForPendingRetired(t, f.manager, id)
	if page, err := f.service.List(10, ""); err != nil || len(page.Messages) != 0 {
		t.Fatalf("user-cancelled pending launch produced messages = %+v, %v", page.Messages, err)
	}
	if got := f.notifier.snapshot(); len(got) != 0 {
		t.Fatalf("user-cancelled pending launch notified = %+v", got)
	}
}

// The pure policy decision pins grace, idle and first-attach cases.
func TestPendingInactivityPolicy(t *testing.T) {
	now := time.Date(2027, 1, 2, 4, 0, 0, 0, time.UTC)
	start := now.Add(-20 * time.Second)
	tests := []struct {
		name                     string
		lastActivity             time.Time
		detachedAt               time.Time
		noClients, attachedOnce  bool
		abandon, byIdle, byGrace bool
	}{
		{"auth prompt past grace, never attached", start, time.Time{}, true, false, false, false, false},
		{"auth prompt past grace, client attached", start, time.Time{}, false, false, false, false, false},
		{"attached detach past grace", start, start.Add(2 * time.Second), true, true, true, false, true},
		{"attached detach inside grace", start, now.Add(-5 * time.Second), true, true, false, false, false},
		{"idle timeout always applies", now.Add(-pendingIdleTimeout), now.Add(-5 * time.Second), true, true, true, true, false},
		{"idle timeout before attach", now.Add(-pendingIdleTimeout), time.Time{}, true, false, true, true, false},
		{"inside idle, not detached", start, time.Time{}, false, true, false, false, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			abandon, byIdle, byGrace := pendingInactivityPolicy(now, tc.lastActivity, tc.detachedAt, tc.noClients, tc.attachedOnce, pendingIdleTimeout, pendingReconnectGrace)
			if abandon != tc.abandon || byIdle != tc.byIdle || byGrace != tc.byGrace {
				t.Fatalf("policy=(%v,%v,%v) want (%v,%v,%v)", abandon, byIdle, byGrace, tc.abandon, tc.byIdle, tc.byGrace)
			}
		})
	}
}
