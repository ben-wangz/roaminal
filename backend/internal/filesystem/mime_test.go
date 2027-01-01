package filesystem

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/ben-wangz/roaminal/backend/internal/ports"
)

func sniffFixtureRoot() []byte {
	return rootOutput("/workspace")
}

func TestDetectContentMIME(t *testing.T) {
	tests := []struct {
		name   string
		entry  string
		sample []byte
		want   string
	}{
		{name: "plain text", entry: "plain text", sample: []byte("hello world\n"), want: "text/plain"},
		{name: "nul containing binary", entry: "binary", sample: []byte("text\x00\x01\x02\xff\xfe binary payload"), want: "application/octet-stream"},
		{name: "empty file", entry: "empty", sample: nil, want: "text/plain"},
		{name: "pdf magic", entry: "pdf", sample: []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n"), want: "application/pdf"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := detectContentMIME(test.sample); got != test.want {
				t.Fatalf("detectContentMIME(%q) = %q, want %q", test.sample, got, test.want)
			}
		})
	}
}

func TestStatSniffsExtensionlessTextWithoutTargetFileBinary(t *testing.T) {
	alias := "fixture"
	// The fake target has no file(1) binary at all: statScript no longer
	// probes MIME, so the backend must sniff the content itself.
	fake := &fakeExecutor{
		summary: ports.ConnectionInstanceView{ID: "instance", Type: "ssh", Lifecycle: "live", SourceHostAlias: &alias},
		content: []byte("hello from a machine without file(1)\n"),
	}
	fake.run = func(command ports.RemoteCommand) ([]byte, error) {
		if command.Script == configuredRootScript {
			return sniffFixtureRoot(), nil
		}
		return detectedDirectoryOutput(rawEntry{Name: "README", Type: "file", Size: int64Pointer(int64(len(fake.content)))}), nil
	}
	entry, _, err := New(fake, nil).Stat(context.Background(), "instance", "README", "")
	if err != nil {
		t.Fatal(err)
	}
	if entry.MIMEType != "text/plain" {
		t.Fatalf("extensionless text MIME = %q, want text/plain", entry.MIMEType)
	}
	if len(fake.contentCalls) != 1 || fake.contentCalls[0].length != int64(len(fake.content)) {
		t.Fatalf("unexpected content open calls: %+v", fake.contentCalls)
	}
}

func TestStatDoesNotReadExtensionClassifiedFile(t *testing.T) {
	alias := "fixture"
	fake := &fakeExecutor{
		summary: ports.ConnectionInstanceView{ID: "instance", Type: "ssh", Lifecycle: "live", SourceHostAlias: &alias},
		content: []byte("{\"a\":1}\n"),
	}
	fake.run = func(command ports.RemoteCommand) ([]byte, error) {
		if command.Script == configuredRootScript {
			return sniffFixtureRoot(), nil
		}
		return detectedDirectoryOutput(rawEntry{Name: "notes.json", Type: "file", Size: int64Pointer(int64(len(fake.content)))}), nil
	}
	entry, _, err := New(fake, nil).Stat(context.Background(), "instance", "notes.json", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.contentCalls) != 0 {
		t.Fatalf("extension-classified file must not be read for sniffing: %+v", fake.contentCalls)
	}
	if entry.MIMEType != "" {
		t.Fatalf("extension-classified stat should keep the target MIME empty, got %q", entry.MIMEType)
	}
}

func TestStatSniffReadsAtMostEightKiB(t *testing.T) {
	alias := "fixture"
	payload := bytes.Repeat([]byte("a"), 20<<10)
	fake := &fakeExecutor{
		summary: ports.ConnectionInstanceView{ID: "instance", Type: "ssh", Lifecycle: "live", SourceHostAlias: &alias},
		content: payload,
	}
	fake.run = func(command ports.RemoteCommand) ([]byte, error) {
		if command.Script == configuredRootScript {
			return sniffFixtureRoot(), nil
		}
		return detectedDirectoryOutput(rawEntry{Name: "big", Type: "file", Size: int64Pointer(int64(len(payload)))}), nil
	}
	entry, _, err := New(fake, nil).Stat(context.Background(), "instance", "big", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(fake.contentCalls) != 1 || fake.contentCalls[0].length != sniffContentLength {
		t.Fatalf("sniff read = %+v, want one range of %d bytes", fake.contentCalls, sniffContentLength)
	}
	if entry.MIMEType != "text/plain" {
		t.Fatalf("large text MIME = %q, want text/plain", entry.MIMEType)
	}
}

func TestStatSniffEmptyAndBinary(t *testing.T) {
	for _, test := range []struct {
		name    string
		content []byte
		want    string
	}{
		{name: "empty file", content: nil, want: "text/plain"},
		{name: "nul binary", content: []byte("text\x00\x01\x02\xff\xfe binary payload"), want: "application/octet-stream"},
		{name: "pdf magic", content: []byte("%PDF-1.4\n%\xe2\xe3\xcf\xd3\n"), want: "application/pdf"},
	} {
		t.Run(test.name, func(t *testing.T) {
			alias := "fixture"
			fake := &fakeExecutor{
				summary: ports.ConnectionInstanceView{ID: "instance", Type: "ssh", Lifecycle: "live", SourceHostAlias: &alias},
				content: test.content,
			}
			fake.run = func(command ports.RemoteCommand) ([]byte, error) {
				if command.Script == configuredRootScript {
					return sniffFixtureRoot(), nil
				}
				return detectedDirectoryOutput(rawEntry{Name: "blob", Type: "file", Size: int64Pointer(int64(len(test.content)))}), nil
			}
			entry, _, err := New(fake, nil).Stat(context.Background(), "instance", "blob", "")
			if err != nil {
				t.Fatal(err)
			}
			if entry.MIMEType != test.want {
				t.Fatalf("sniffed MIME = %q, want %q", entry.MIMEType, test.want)
			}
		})
	}
}

func TestStatKeepsExistingDetectedMIMEWhenOpenFails(t *testing.T) {
	alias := "fixture"
	fake := &fakeExecutor{
		summary: ports.ConnectionInstanceView{ID: "instance", Type: "ssh", Lifecycle: "live", SourceHostAlias: &alias},
		content: []byte("hello\n"),
		openErr: errors.New("content open failed"),
	}
	fake.run = func(command ports.RemoteCommand) ([]byte, error) {
		if command.Script == configuredRootScript {
			return sniffFixtureRoot(), nil
		}
		return detectedDirectoryOutput(rawEntry{Name: "README", Type: "file", Size: int64Pointer(6)}), nil
	}
	entry, _, err := New(fake, nil).Stat(context.Background(), "instance", "README", "")
	if err != nil {
		t.Fatalf("sniff open failure must not fail stat: %v", err)
	}
	if entry.MIMEType != "" {
		t.Fatalf("entry MIME after failed sniff = %q, want empty", entry.MIMEType)
	}
}

func TestNeedsMIMESniffPriority(t *testing.T) {
	tests := []struct {
		name      string
		entryName string
		entryType string
		detected  string
		want      bool
	}{
		{name: "unknown extension needs sniff", entryName: "README", entryType: "file", want: true},
		{name: "generic binary extension needs sniff", entryName: "archive.bin", entryType: "file", want: true},
		{name: "specific extension skips sniff", entryName: "notes.json", entryType: "file", want: false},
		{name: "known target detection skips sniff", entryName: "README", entryType: "file", detected: "text/plain", want: false},
		{name: "generic target detection still sniffs", entryName: "README", entryType: "file", detected: "application/octet-stream", want: true},
		{name: "dash target detection still sniffs", entryName: "README", entryType: "file", detected: "-", want: true},
		{name: "directory never sniffs", entryName: "src", entryType: "directory", want: false},
		{name: "symlink never sniffs", entryName: "link", entryType: "symlink", detected: "", want: false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := needsMIMESniff(test.entryName, test.entryType, test.detected); got != test.want {
				t.Fatalf("needsMIMESniff(%q, %q, %q) = %t, want %t", test.entryName, test.entryType, test.detected, got, test.want)
			}
		})
	}
	if normalizeDetectedMIME("TEXT/PLAIN; charset=utf-8") != "text/plain" {
		t.Fatal("detected MIME must be normalized to its media type")
	}
	if normalizeDetectedMIME("text/plain\r\nX-Injected: true") != "" {
		t.Fatal("invalid detected MIME must be rejected")
	}
}

func TestStatScriptHasNoTargetFileProbe(t *testing.T) {
	if strings.Contains(statScript, "command -v file") || strings.Contains(statScript, "--mime-type") {
		t.Fatalf("statScript must not probe MIME with file(1): %s", statScript)
	}
}
