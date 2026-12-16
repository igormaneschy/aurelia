package telegram

import (
	"sync"
	"time"
)

const (
	pendingDeliveryTTL      = 15 * time.Minute
	maxPendingDeliveryBytes = 256 * 1024
)

// deliveryScope isolates a pending response to one user, chat and topic.
type deliveryScope struct {
	ChatID   int64
	ThreadID int
	UserID   int64
}

// pendingDelivery holds the still-unconfirmed rendered parts of one response.
type pendingDelivery struct {
	RunID      string
	Parts      []string
	NextPart   int
	TotalParts int
	Uncertain  bool
	Reason     string
	SizeBytes  int
	CreatedAt  time.Time
	ExpiresAt  time.Time
}

func (p *pendingDelivery) clone() *pendingDelivery {
	if p == nil {
		return nil
	}
	copyItem := *p
	copyItem.Parts = append([]string(nil), p.Parts...)
	return &copyItem
}

// pendingDeliveryStore keeps at most one pending response per scope for 15
// minutes and refuses payloads above the memory budget.
type pendingDeliveryStore struct {
	mu    sync.Mutex
	items map[deliveryScope]*pendingDelivery
	now   func() time.Time
}

func newPendingDeliveryStore() *pendingDeliveryStore {
	return &pendingDeliveryStore{
		items: make(map[deliveryScope]*pendingDelivery),
		now:   time.Now,
	}
}

func (s *pendingDeliveryStore) put(scope deliveryScope, item *pendingDelivery) {
	if s == nil || item == nil {
		return
	}
	size := 0
	for _, part := range item.Parts {
		size += len(part)
	}
	item.SizeBytes = size
	now := s.now()
	item.CreatedAt = now
	item.ExpiresAt = now.Add(pendingDeliveryTTL)

	s.mu.Lock()
	defer s.mu.Unlock()
	if size > maxPendingDeliveryBytes {
		delete(s.items, scope)
		return
	}
	s.items[scope] = item.clone()
}

// get returns a copy of the active pending delivery. Expired entries are
// removed and reported separately so callers can explain the unavailability.
func (s *pendingDeliveryStore) get(scope deliveryScope) (*pendingDelivery, bool) {
	if s == nil {
		return nil, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	item, ok := s.items[scope]
	if !ok {
		return nil, false
	}
	if !s.now().Before(item.ExpiresAt) {
		delete(s.items, scope)
		return nil, true
	}
	return item.clone(), false
}

func (s *pendingDeliveryStore) discard(scope deliveryScope) {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	delete(s.items, scope)
}

func (s *pendingDeliveryStore) discardAll() {
	if s == nil {
		return
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.items = make(map[deliveryScope]*pendingDelivery)
}

func (bc *BotController) deliveryStore() *pendingDeliveryStore {
	if bc == nil {
		return nil
	}
	bc.deliveryMu.Lock()
	defer bc.deliveryMu.Unlock()
	if bc.pendingDeliveries == nil {
		bc.pendingDeliveries = newPendingDeliveryStore()
	}
	return bc.pendingDeliveries
}
