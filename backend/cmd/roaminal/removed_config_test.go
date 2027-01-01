package main

import (
	"bytes"
	"log"
	"strings"
	"testing"

	"github.com/ben-wangz/roaminal/backend/internal/config"
)

func captureLog(t *testing.T, fn func()) string {
	t.Helper()
	var buf bytes.Buffer
	previous := log.Writer()
	log.SetOutput(&buf)
	defer log.SetOutput(previous)
	fn()
	return buf.String()
}

func TestLogRemovedConfigKeysEmitsOneWarningNamingPresentKeys(t *testing.T) {
	out := captureLog(t, func() {
		logRemovedConfigKeys(config.Config{RemovedConfigKeys: []string{"browserEnabled", "browserWorkerPath", "browserChromiumPath", "agentHooksDir"}})
	})
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 1 {
		t.Fatalf("expected one warning line, got %d: %q", len(lines), out)
	}
	for _, want := range []string{"level=WARN", "event=removed_config_keys_ignored", `"browserEnabled"`, `"browserWorkerPath"`, `"browserChromiumPath"`, `"agentHooksDir"`, "no longer used"} {
		if !strings.Contains(lines[0], want) {
			t.Fatalf("warning line %q missing %q", lines[0], want)
		}
	}
}

func TestLogRemovedConfigKeysSilentWhenNonePresent(t *testing.T) {
	if out := captureLog(t, func() { logRemovedConfigKeys(config.Config{}) }); out != "" {
		t.Fatalf("expected no log output, got %q", out)
	}
}
