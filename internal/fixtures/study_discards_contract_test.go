package fixtures

import (
	"time"

	"context"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
)

func (h *contractHarness) StudyDiscards() storecontract.StudyDiscardStore { return h }

func (h *contractHarness) DiscardStudyItem(owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	return h.store.DiscardStudyItem(context.Background(), owner, record)
}

func (h *contractHarness) ListStudyDiscards(owner, language string) ([]domain.StudyDiscard, error) {
	return h.store.ListStudyDiscards(context.Background(), owner, language)
}

func (h *contractHarness) RestoreStudyDiscard(owner, id string, now time.Time) error {
	return h.store.RestoreStudyDiscard(context.Background(), owner, id, now)
}
