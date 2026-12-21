//go:build integration

package persistence_test

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
)

func (h *postgresHarness) StudyKnownMarks() storecontract.StudyKnownMarkStore { return h }

func (h *postgresHarness) MarkStudyWordsKnown(owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyWordsKnown(h.ctx, owner, language, words, now)
}
