//go:build integration

package persistence_test

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
)

func (h *postgresHarness) StudyDiscards() storecontract.StudyDiscardStore { return h }

func (h *postgresHarness) DiscardStudyItem(owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	return h.store.DiscardStudyItem(h.ctx, owner, record)
}

func (h *postgresHarness) DiscardStudyPrimerCard(owner, language, cardID string, now time.Time) (domain.StudyDiscard, error) {
	return h.store.DiscardStudyPrimerCard(h.ctx, owner, language, cardID, now)
}

func (h *postgresHarness) ListStudyDiscards(owner, language string) ([]domain.StudyDiscard, error) {
	return h.store.ListStudyDiscards(h.ctx, owner, language)
}

func (h *postgresHarness) RestoreStudyDiscard(owner, id string, now time.Time) error {
	return h.store.RestoreStudyDiscard(h.ctx, owner, id, now)
}

func (h *postgresHarness) UndoStudyDiscard(owner, id string, now time.Time) error {
	return h.store.UndoStudyDiscard(h.ctx, owner, id, now)
}

func (h *postgresHarness) StudyDiscardUndoable(owner, id string) (domain.StudyDiscard, bool, error) {
	return h.store.StudyDiscardUndoable(h.ctx, owner, id)
}
