//go:build integration

package persistence_test

import (
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgtype"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/stretchr/testify/require"
)

func (h *postgresHarness) StudyKnownMarks() storecontract.StudyKnownMarkStore { return h }

func (h *postgresHarness) MarkStudyWordsKnown(owner, language string, words []domain.StudyItem, scope domain.StudyKnownMarkScope, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyWordsKnown(h.ctx, owner, language, words, scope, now)
}

func (h *postgresHarness) MarkStudyCardKnown(owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	return h.store.MarkStudyCardKnown(h.ctx, owner, record)
}

func (h *postgresHarness) UnmarkStudyWords(owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	return h.store.UnmarkStudyWords(h.ctx, owner, language, words, now)
}

func (h *postgresHarness) StudyKnownMarkBatchUndoable(owner, batchID string) (domain.StudyKnownMarkBatch, bool, error) {
	return h.store.StudyKnownMarkBatchUndoable(h.ctx, owner, batchID)
}

func (h *postgresHarness) UndoStudyKnownMarkBatch(owner, batchID string, now time.Time) error {
	return h.store.UndoStudyKnownMarkBatch(h.ctx, owner, batchID, now)
}

func (h *postgresHarness) SeedStudyKnownMarkRemovedPlanItemID(t *testing.T, owner, batchID string, identity domain.StudyItem, itemID string) {
	t.Helper()
	language := canonicalization.NormalizeLanguage(identity.Language)
	tag, err := h.store.Pool().Exec(h.ctx, `
UPDATE study_known_mark_event
   SET removed_plan_item_ids = array_append(removed_plan_item_ids, $6::uuid)
 WHERE owner_id = $1::uuid AND batch_id = $2::uuid AND action = 'mark'
   AND language = $3 AND canonical_lemma = $4 AND upos = $5
   AND lexical_discriminator = $7`, owner, batchID, language, identity.CanonicalLemma, string(identity.UPOS), itemID, identity.LexicalDiscriminator)
	require.NoError(t, err)
	require.EqualValues(t, 1, tag.RowsAffected(), "the mark event was found for the older receipt")
}

func (h *postgresHarness) StudyKnownMarkEvents(owner, language string) ([]storecontract.StudyKnownMarkEvent, error) {
	rows, err := h.store.Pool().Query(h.ctx, `
SELECT batch_id::text, language, canonical_lemma, upos, lexical_discriminator, action, replaced_discard, held_since, due_shift, occurred_at
  FROM study_known_mark_event
 WHERE owner_id = $1 AND language = $2
 ORDER BY occurred_at, id`, owner, canonicalization.NormalizeLanguage(language))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	events := []storecontract.StudyKnownMarkEvent{}
	for rows.Next() {
		var event storecontract.StudyKnownMarkEvent
		var lemma, upos, discriminator string
		var shift pgtype.Interval
		if err := rows.Scan(&event.BatchID, &event.Language, &lemma, &upos, &discriminator,
			&event.Action, &event.ReplacedDiscard, &event.HeldSince, &shift, &event.OccurredAt); err != nil {
			return nil, err
		}
		event.StudyItem = domain.WordItem(event.Language, lemma, domain.UPOS(upos), discriminator)
		if shift.Valid {
			dueShift := time.Duration(shift.Microseconds)*time.Microsecond + time.Duration(shift.Days)*24*time.Hour
			event.DueShift = &dueShift
		}
		events = append(events, event)
	}
	return events, rows.Err()
}
