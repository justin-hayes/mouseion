package fixtures

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
)

func (h *contractHarness) StudyKnownMarks() storecontract.StudyKnownMarkStore { return h }

func (h *contractHarness) MarkStudyWordsKnown(owner, language string, words []domain.StudyItem, scope domain.StudyKnownMarkScope, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyWordsKnown(context.Background(), owner, language, words, scope, now)
}

func (h *contractHarness) MarkStudyCardKnown(owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyCardKnown(context.Background(), owner, record)
}

func (h *contractHarness) UnmarkStudyWords(owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.UnmarkStudyWords(context.Background(), owner, language, words, now)
}

func (h *contractHarness) StudyKnownMarkBatchUndoable(owner, batchID string) (domain.StudyKnownMarkBatch, bool, error) {
	return h.store.StudyKnownMarkBatchUndoable(context.Background(), owner, batchID)
}

func (h *contractHarness) UndoStudyKnownMarkBatch(owner, batchID string, now time.Time) error {
	return h.store.UndoStudyKnownMarkBatch(context.Background(), owner, batchID, now)
}

func (h *contractHarness) StudyKnownMarkEvents(owner, language string) ([]storecontract.StudyKnownMarkEvent, error) {
	h.store.mu.Lock()
	defer h.store.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	events := []storecontract.StudyKnownMarkEvent{}
	for _, event := range h.store.studyKnownMarkEvents {
		if event.OwnerID != owner || event.Language != language {
			continue
		}
		var shift *time.Duration
		if event.DueShift != nil {
			value := *event.DueShift
			shift = &value
		}
		events = append(events, storecontract.StudyKnownMarkEvent{
			BatchID: event.BatchID, Language: event.Language, StudyItem: event.StudyItem,
			Action: event.Action, ReplacedDiscard: event.ReplacedDiscard,
			HeldSince: event.HeldSince, DueShift: shift, OccurredAt: event.OccurredAt,
		})
	}
	return events, nil
}
