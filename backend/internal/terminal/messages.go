package terminal

import (
	"fmt"
	"log"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

// LifecycleMessageSink is the append-only message port the terminal lifecycle
// needs. The messages.Service implements it and forwards newly persisted
// records to the existing web-push notifier.
type LifecycleMessageSink interface {
	AppendMessage(domain.MessageDraft) (domain.MessageRecord, bool, error)
}

// SetMessageSink wires the message service that receives lifecycle messages.
// Passing nil disables message production (used by minimal setups and tests).
func (m *Manager) SetMessageSink(sink LifecycleMessageSink) { m.messageSink = sink }

// recordRetirement appends the durable message for a retired connection
// instance. Persistence is best effort: a message-store failure never blocks
// or fails retirement, which has already committed its archive and cleanup.
func (m *Manager) recordRetirement(meta domain.ConnectionInstanceMeta) {
	_, _ = m.appendLifecycleMessage(meta, domain.MessageKindTerminalRetirement, retirementKey(meta))
}

// retirementKey deduplicates retried retirement attempts for one instance.
// Lifecycle "interrupted" marks an explicit stop; "exited" is a process that
// ended on its own.
func retirementKey(meta domain.ConnectionInstanceMeta) string {
	outcome := "exited"
	if meta.Lifecycle == "interrupted" {
		outcome = "terminated"
	}
	return fmt.Sprintf("instance-retired\x00%s\x00%s", meta.ID, outcome)
}

// RecordTransportLost records that the SSH transport backing a live connection
// instance is gone. It reports whether this call appended a new message;
// repeated loss notices for the same instance and transport share one
// idempotency key, so only the first call persists.
func (m *Manager) RecordTransportLost(id, ownerID string) bool {
	m.mu.RLock()
	session := m.sessions[id]
	m.mu.RUnlock()
	if session == nil {
		return false
	}
	session.mu.Lock()
	if session.retired.Load() || session.closed {
		session.mu.Unlock()
		return false
	}
	meta := session.meta
	session.mu.Unlock()
	if ownerID == "" {
		ownerID = id
	}
	key := fmt.Sprintf("transport-lost\x00%s\x00%s", meta.ID, ownerID)
	appended, ok := m.appendLifecycleMessage(meta, domain.MessageKindTerminalTransportLost, key)
	return appended && ok
}

func (m *Manager) appendLifecycleMessage(meta domain.ConnectionInstanceMeta, kind, key string) (bool, bool) {
	if m.messageSink == nil {
		return false, false
	}
	occurred := m.now().UTC()
	draft := domain.MessageDraft{
		IdempotencyKey:        key,
		Kind:                  kind,
		Severity:              "info",
		OccurredAt:            occurred,
		ReceivedAt:            occurred,
		FallbackLabel:         lifecycleFallbackLabel(meta),
		TmuxSessionName:       meta.TmuxSessionName,
		ConnectionInstanceIDs: []string{meta.ID},
	}
	if meta.ConnectionDefinitionID != "" {
		draft.ConnectionDefinitionIDs = []string{meta.ConnectionDefinitionID}
	}
	if label := connectionLabelForMessages(meta); label != "" {
		draft.ConnectionLabel = label
	}
	_, duplicate, err := m.messageSink.AppendMessage(draft)
	if err != nil {
		log.Printf("level=INFO event=lifecycle_message_failed kind=%q instance_id=%q error_type=%T", kind, meta.ID, err)
		return false, false
	}
	return !duplicate, true
}

// lifecycleFallbackLabel mirrors the presentation fallback the message center
// uses before a live connection instance can be resolved.
func lifecycleFallbackLabel(meta domain.ConnectionInstanceMeta) string {
	if meta.TmuxSessionName != "" {
		return "tmux:" + meta.TmuxSessionName
	}
	if meta.AutomaticTitle != "" {
		return meta.AutomaticTitle
	}
	return "Connection instance"
}

// connectionLabelForMessages returns a user-facing, presentation-safe label.
// It never returns endpoint, port, socket, or credential data.
func connectionLabelForMessages(meta domain.ConnectionInstanceMeta) string {
	if alias := meta.SourceHostAlias; alias != nil && domain.IsSafeConnectionLabel(*alias) {
		return *alias
	}
	return ""
}
