package fixtures

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
)

func (h *contractHarness) StudyKnownMarks() storecontract.StudyKnownMarkStore { return h }

func (h *contractHarness) MarkStudyWordsKnown(owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyWordsKnown(context.Background(), owner, language, words, now)
}
