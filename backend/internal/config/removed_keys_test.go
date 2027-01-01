package config

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func removedKeysConfigEnv(t *testing.T, content string) {
	t.Helper()
	home := t.TempDir()
	cwd := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("ROAMINAL_CWD", cwd)
	t.Setenv("ROAMINAL_ACCEPT_TERMS", "true")
	t.Setenv("ROAMINAL_PASSWORD", "secret")
	if err := os.MkdirAll(filepath.Join(home, ".roaminal"), 0o700); err != nil {
		t.Fatal(err)
	}
	if content != "" {
		if err := os.WriteFile(filepath.Join(home, ".roaminal", "config.json"), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

func TestRemovedConfigKeysAreCollectedFromFile(t *testing.T) {
	for _, key := range removedFileKeyOrder {
		removedKeysConfigEnv(t, `{"`+key+`":true}`)
		c, err := Load(nil)
		if err != nil {
			t.Fatalf("%s: %v", key, err)
		}
		if len(c.RemovedConfigKeys) != 1 || c.RemovedConfigKeys[0] != key {
			t.Fatalf("%s: removed keys = %v", key, c.RemovedConfigKeys)
		}
	}
}

func TestRemovedConfigKeysCollectAllPresentKeysInStableOrder(t *testing.T) {
	removedKeysConfigEnv(t, `{"agentHooksDir":"/tmp/hooks","browserChromiumPath":"/tmp/chromium","browserEnabled":true,"browserWorkerPath":"/tmp/worker","port":9847}`)
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"browserEnabled", "browserWorkerPath", "browserChromiumPath", "agentHooksDir"}
	if strings.Join(c.RemovedConfigKeys, ",") != strings.Join(want, ",") {
		t.Fatalf("removed keys = %v, want %v", c.RemovedConfigKeys, want)
	}
	if c.Port != 9847 {
		t.Fatalf("remaining config fields were not applied: %+v", c)
	}
}

func TestRemovedConfigKeysAbsentWhenNonePresent(t *testing.T) {
	removedKeysConfigEnv(t, `{"port":9847}`)
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(c.RemovedConfigKeys) != 0 {
		t.Fatalf("removed keys = %v, want none", c.RemovedConfigKeys)
	}
	if warning := RemovedConfigKeysWarning(c.RemovedConfigKeys); warning != "" {
		t.Fatalf("warning = %q, want empty", warning)
	}
}

func TestRemovedConfigKeysWarningNamesEveryPresentKey(t *testing.T) {
	removedKeysConfigEnv(t, `{"browserEnabled":true,"browserWorkerPath":"/tmp/worker.mjs","browserChromiumPath":"/tmp/chromium","agentHooksDir":"/tmp/hooks"}`)
	c, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	warning := RemovedConfigKeysWarning(c.RemovedConfigKeys)
	if warning == "" {
		t.Fatal("expected a warning")
	}
	if strings.Contains(warning, "\n") {
		t.Fatalf("warning must be one line: %q", warning)
	}
	for _, want := range []string{"level=WARN", "event=removed_config_keys_ignored", `"browserEnabled"`, `"browserWorkerPath"`, `"browserChromiumPath"`, `"agentHooksDir"`, "no longer used"} {
		if !strings.Contains(warning, want) {
			t.Fatalf("warning %q missing %q", warning, want)
		}
	}
	// A single present key still produces one warning line naming only it.
	removedKeysConfigEnv(t, `{"browserChromiumPath":"/tmp/chromium"}`)
	single, err := Load(nil)
	if err != nil {
		t.Fatal(err)
	}
	line := RemovedConfigKeysWarning(single.RemovedConfigKeys)
	if !strings.Contains(line, `"browserChromiumPath"`) || strings.Contains(line, `"browserEnabled"`) || strings.Contains(line, `"agentHooksDir"`) {
		t.Fatalf("single-key warning = %q", line)
	}
}
