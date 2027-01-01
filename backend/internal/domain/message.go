package domain

import (
	"time"
	"unicode"
	"unicode/utf8"
)

const maxConnectionLabelBytes = 128

// IsSafeConnectionLabel accepts the user-facing alias used by messages and
// notifications. Endpoint, port, and tmux identifiers must never be
// represented by this field.
func IsSafeConnectionLabel(value string) bool {
	if value == "" || len([]byte(value)) > maxConnectionLabelBytes || !utf8.ValidString(value) {
		return false
	}
	for _, character := range value {
		if unicode.IsControl(character) {
			return false
		}
	}
	return true
}

const (
	MessageKindConnectionNotice      = "connection_notice"
	MessageKindTerminalRetirement    = "terminal_retirement"
	MessageKindTerminalTransportLost = "terminal_transport_lost"
)

// MessageDraft is the internal write contract for a durable message.
// Endpoint and event identifiers never cross the HTTP presentation boundary.
// Records persisted by earlier releases may carry additional agent fields;
// decoding keeps unknown fields so existing history remains valid.
type MessageDraft struct {
	MessageID      string `json:"messageId"`
	IdempotencyKey string `json:"idempotencyKey"`
	Kind           string `json:"kind"`
	Severity       string `json:"severity"`
	// Detail is an optional, presentation-safe reason shown after the
	// kind's default text (for example a startup failure's exit status).
	Detail                  string    `json:"detail,omitempty"`
	OccurredAt              time.Time `json:"occurredAt"`
	ReceivedAt              time.Time `json:"receivedAt"`
	FallbackLabel           string    `json:"fallbackLabel"`
	ConnectionLabel         string    `json:"connectionLabel,omitempty"`
	TmuxSessionName         string    `json:"tmuxSessionName"`
	ConnectionInstanceIDs   []string  `json:"connectionInstanceIds,omitempty"`
	ConnectionDefinitionIDs []string  `json:"connectionDefinitionIds,omitempty"`
}

// Clone returns a draft whose slices do not alias the receiver.
func (d MessageDraft) Clone() MessageDraft {
	d.ConnectionInstanceIDs = append([]string(nil), d.ConnectionInstanceIDs...)
	d.ConnectionDefinitionIDs = append([]string(nil), d.ConnectionDefinitionIDs...)
	return d
}

// MessageRecord is the persisted form of a message with its monotonic
// sequence. The presentation text is deliberately represented by a key.
type MessageRecord struct {
	MessageDraft
	Sequence uint64 `json:"sequence"`
}

// Text is the presentation text shown for a message. Agent progress
// messages recorded by earlier releases stay readable in message history.
func (r MessageRecord) Text() string {
	text := r.baseText()
	if r.Detail != "" {
		return text + ": " + r.Detail
	}
	return text
}

func (r MessageRecord) baseText() string {
	switch r.Kind {
	case "agent_reporting_ready":
		return "Codex reporting connected"
	case "codex_turn_completed":
		return "Codex turn finished"
	case "codex_turn_failed":
		return "Codex turn failed"
	case "agent_state_transition":
		return "Agent state changed"
	case MessageKindTerminalRetirement:
		return "Connection instance terminated unexpectedly"
	case MessageKindTerminalTransportLost:
		return "SSH transport lost"
	default:
		return "Message"
	}
}

type MessagePage struct {
	Messages            []MessageRecord
	NextBefore          uint64
	HasMore             bool
	Revision            uint64
	LatestSequence      uint64
	ReadThroughSequence uint64
	UnreadCount         int
}

type MessageState struct {
	Revision            uint64
	LatestSequence      uint64
	ReadThroughSequence uint64
	UnreadCount         int
}
