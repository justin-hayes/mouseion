package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// kosyncKey names one owner's progress for a Document digest.
type kosyncKey struct{ owner, document string }

// RecordKosyncPush stores a push as the owner's last progress for its Document
// digest. Last write wins, as in the Postgres store.
func (s *Store) RecordKosyncPush(_ context.Context, owner, _ string, push domain.KosyncPush, at time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.kosyncProgress == nil {
		s.kosyncProgress = map[kosyncKey]domain.KosyncProgress{}
	}
	s.kosyncProgress[kosyncKey{owner, push.Document}] = domain.KosyncProgress{
		Document: push.Document, Progress: push.Progress, Percentage: push.Percentage,
		Device: push.Device, DeviceID: push.DeviceID, PushedAt: at,
	}
	return nil
}

// KosyncProgress returns the owner's last push for the Document digest, or
// domain.ErrNotFound when nothing was pushed.
func (s *Store) KosyncProgress(_ context.Context, owner, document string) (domain.KosyncProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	progress, ok := s.kosyncProgress[kosyncKey{owner, document}]
	if !ok {
		return domain.KosyncProgress{}, domain.ErrNotFound
	}
	return progress, nil
}
