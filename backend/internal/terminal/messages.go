package terminal

import (
	"context"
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

// Exit outcomes used to classify how a connection instance ended.
const (
	exitOutcomeExpected   = "expected"
	exitOutcomeUnexpected = "unexpected"
)

// recordRetirement appends the durable retirement notice for an instance that
// ended abnormally. Routine closes (explicit stop, delete, shutdown) and clean
// shell exits (exit code 0 with no signal) are expected closes and produce no
// message, so routine closes do not fill the message center. A non-zero exit,
// a signal, or a transport loss is unexpected and produces one notice. The
// notice is best effort: a message-store failure never blocks or fails
// retirement, which has already committed its archive and cleanup.
func (m *Manager) recordRetirement(session *Session, meta domain.ConnectionInstanceMeta) {
	outcome := session.outcome()
	if outcome != exitOutcomeUnexpected {
		// An unclassified retirement is not evidence of an abnormal end.
		// Retirement paths that know the cause classify the session first.
		return
	}
	if !session.claimLifecycleNotice() {
		// A transport-loss notice already covers this instance end.
		return
	}
	_, _ = m.appendLifecycleMessage(meta, domain.MessageKindTerminalRetirement, retirementKey(meta))
}

// recordStartupFailure appends the durable retirement notice for a pending
// launch (a tmux connection preflight) that exited before it was ever
// promoted. Such a launch has no persisted connection instance, so it never
// reaches retireSession/recordRetirement; without this the failure would be
// silent. The notice reuses the retirement kind and idempotency key so the
// message center renders it like any other abnormal end, and the exit reason
// is included so the cause is visible.
func (m *Manager) recordStartupFailure(_ context.Context, session *Session, reason string) {
	if !session.claimLifecycleNotice() {
		return
	}
	meta := session.metaSnapshot()
	_, _ = m.appendLifecycleMessageWithDetail(meta, domain.MessageKindTerminalRetirement, retirementKey(meta), reason)
}

// metaSnapshot returns the session metadata under the session lock.
func (s *Session) metaSnapshot() domain.ConnectionInstanceMeta {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.meta
}

// retirementKey deduplicates retried retirement attempts for one instance.
func retirementKey(meta domain.ConnectionInstanceMeta) string {
	return "instance-retired\x00" + meta.ID
}

// RecordTransportLost records that the SSH transport backing a live connection
// instance is gone. It reports whether this call appended a new message;
// repeated loss notices for the same instance and transport share one
// idempotency key, and one incident yields one notice: the later retirement of
// the same instance sees the claim and stays silent.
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
	// A transport loss is an unexpected end. It also fixes the outcome so the
	// client's own exit status after the drop (255, or 0 if the client was
	// already gone) cannot reclassify the incident.
	if session.exitOutcome == "" {
		session.exitOutcome = exitOutcomeUnexpected
	}
	if session.exitOutcome == exitOutcomeExpected || session.noticeClaimed {
		session.mu.Unlock()
		return false
	}
	session.noticeClaimed = true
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
	return m.appendLifecycleMessageWithDetail(meta, kind, key, "")
}

func (m *Manager) appendLifecycleMessageWithDetail(meta domain.ConnectionInstanceMeta, kind, key, detail string) (bool, bool) {
	if m.messageSink == nil {
		return false, false
	}
	occurred := m.now().UTC()
	draft := domain.MessageDraft{
		IdempotencyKey:        key,
		Kind:                  kind,
		Severity:              "info",
		Detail:                detail,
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

// outcome returns the session's terminal classification under the session
// lock. An unclassified session reports "".
func (s *Session) outcome() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.exitOutcome
}

// setOutcome records the terminal classification once; later terminal events
// for the same incident see the first one. A transport loss is recorded by
// RecordTransportLost, which also holds the notice claim.
func (s *Session) setOutcome(outcome string) {
	s.mu.Lock()
	if s.exitOutcome == "" {
		s.exitOutcome = outcome
	}
	s.mu.Unlock()
}

func (s *Session) claimLifecycleNotice() bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.noticeClaimed {
		return false
	}
	s.noticeClaimed = true
	return true
}
