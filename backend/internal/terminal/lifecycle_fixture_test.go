package terminal

import (
	"sync"

	"github.com/ben-wangz/roaminal/backend/internal/domain"
)

type capturingNotifier struct {
	mu        sync.Mutex
	records   []domain.MessageRecord
	calledFor int
}

func (n *capturingNotifier) Notify(record domain.MessageRecord) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.calledFor++
	n.records = append(n.records, record)
}

func (n *capturingNotifier) snapshot() []domain.MessageRecord {
	n.mu.Lock()
	defer n.mu.Unlock()
	return append([]domain.MessageRecord(nil), n.records...)
}
