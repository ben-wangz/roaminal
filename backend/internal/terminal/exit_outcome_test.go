package terminal

import (
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

// runAutomaticExit starts a short-lived command, starts its event loops, and
// waits until the session has retired through the automatic exit path.
func runAutomaticExit(t *testing.T, meta domain.ConnectionInstanceMeta, argv []string) *lifecycleFixture {
	t.Helper()
	f := newLifecycleFixture(t, meta)
	session, err := f.manager.startCommand(meta, t.TempDir(), argv, nil)
	if err != nil {
		t.Fatal(err)
	}
	f.manager.worker = snapshotWorker{}
	f.manager.sessions[meta.ID] = session
	f.manager.startLoops(session)
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		if session.retired.Load() && !session.retiring.Load() {
			return f
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("session did not retire after automatic exit")
	return f
}

func TestCleanAutomaticExitIsSilent(t *testing.T) {
	meta := lifecycleMeta("11111111-1111-4111-8111-111111111124")
	f := runAutomaticExit(t, meta, []string{"/bin/sh", "-c", "exit 0"})
	page, err := f.service.List(10, "")
	if err != nil || len(page.Messages) != 0 || len(f.notifier.snapshot()) != 0 {
		t.Fatalf("clean exit produced messages=%+v notify=%+v err=%v", page.Messages, f.notifier.snapshot(), err)
	}
}

func TestNonZeroAutomaticExitNotifies(t *testing.T) {
	meta := lifecycleMeta("11111111-1111-4111-8111-111111111125")
	f := runAutomaticExit(t, meta, []string{"/bin/sh", "-c", "exit 7"})
	page, err := f.service.List(10, "")
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("non-zero exit messages = %+v, %v", page.Messages, err)
	}
	if len(f.notifier.snapshot()) != 1 {
		t.Fatalf("non-zero exit notify = %+v", f.notifier.snapshot())
	}
}

func TestKilledAutomaticExitNotifies(t *testing.T) {
	meta := lifecycleMeta("11111111-1111-4111-8111-111111111126")
	f := runAutomaticExit(t, meta, []string{"/bin/sh", "-c", "kill -9 $$"})
	page, err := f.service.List(10, "")
	if err != nil || len(page.Messages) != 1 || page.Messages[0].Kind != domain.MessageKindTerminalRetirement {
		t.Fatalf("killed exit messages = %+v, %v", page.Messages, err)
	}
	if len(f.notifier.snapshot()) != 1 {
		t.Fatalf("killed exit notify = %+v", f.notifier.snapshot())
	}
}
