package notifications

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

func TestTerminalLifecycleMessagesReachWebPushWithEnabledPreference(t *testing.T) {
	repo := &fakeRepository{}
	sender := &fakeSender{outcomes: []SendOutcome{{StatusCode: 201}}}
	service, err := New(repo, &fakeIDs{}, Options{
		PublicKey: "test-public", PrivateKey: "test-private", Subject: "mailto:test@example.com", SessionActive: alwaysActive,
		Sender: sender, PreferenceRepository: repo, UserKey: "test-user", RetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if _, err := service.Register(context.Background(), "session-1", validSubscriptionInput(t)); err != nil {
		t.Fatal(err)
	}
	if _, err := service.SetPreference(context.Background(), PreferenceInput{ConnectionDefinitionID: "definition-1", TmuxSessionName: "team", Enabled: true}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	record := domain.MessageRecord{MessageDraft: domain.MessageDraft{
		MessageID: "message-1", Kind: domain.MessageKindTerminalTransportLost, Severity: "info",
		OccurredAt: now, ReceivedAt: now, TmuxSessionName: "team", ConnectionLabel: "codespace",
		FallbackLabel: "tmux:team", ConnectionDefinitionIDs: []string{"definition-1"},
	}, Sequence: 1}
	service.Notify(record)
	if err := service.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls() != 1 {
		t.Fatalf("delivery calls = %d, want 1", sender.calls())
	}
	var payload map[string]any
	if err := json.Unmarshal(sender.lastCall().payload, &payload); err != nil {
		t.Fatal(err)
	}
	if payload["messageId"] != "message-1" || payload["body"] != "codespace: SSH transport lost" || payload["severity"] != "info" {
		t.Fatalf("unexpected transport-loss payload: %s", sender.lastCall().payload)
	}
}

func TestTerminalLifecycleMessagesAreSuppressedWithoutPreference(t *testing.T) {
	repo := &fakeRepository{}
	sender := &fakeSender{outcomes: []SendOutcome{{StatusCode: 201}}}
	service, err := New(repo, &fakeIDs{}, Options{
		PublicKey: "test-public", PrivateKey: "test-private", Subject: "mailto:test@example.com", SessionActive: alwaysActive,
		Sender: sender, PreferenceRepository: repo, UserKey: "test-user", RetryDelay: time.Millisecond,
	})
	if err != nil {
		t.Fatal(err)
	}
	defer service.Close()
	if _, err := service.Register(context.Background(), "session-1", validSubscriptionInput(t)); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	for _, kind := range []string{domain.MessageKindTerminalRetirement, domain.MessageKindTerminalTransportLost} {
		record := domain.MessageRecord{MessageDraft: domain.MessageDraft{
			MessageID: "message-1", Kind: kind, Severity: "info",
			OccurredAt: now, ReceivedAt: now, TmuxSessionName: "team", FallbackLabel: "tmux:team",
			ConnectionDefinitionIDs: []string{"definition-1"},
		}, Sequence: 1}
		service.Notify(record)
	}
	if err := service.Wait(context.Background()); err != nil {
		t.Fatal(err)
	}
	if sender.calls() != 0 {
		t.Fatalf("delivery calls = %d without an enabled preference, want 0", sender.calls())
	}
}
