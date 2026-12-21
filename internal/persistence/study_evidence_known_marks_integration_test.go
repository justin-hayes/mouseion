//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyEvidenceListsTheMarksAndUnmarksUndoLeft holds ADR 0206 §11: the
// word's Study evidence lists its remaining mark and unmark events, oldest
// first, and an undone mark leaves no event because Undo deletes its batch's
// events.
func TestStudyEvidenceListsTheMarksAndUnmarksUndoLeft(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-known-marks")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "study-evidence-known-marks-other")
	require.NoError(t, err)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	words := []domain.StudyItem{haus}
	marked := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	unmarked := marked.Add(time.Hour)
	remarked := unmarked.Add(time.Hour)

	_, err = store.MarkStudyWordsKnown(ctx, owner.ID, "de", words, domain.StudyKnownMarkPage, marked)
	require.NoError(t, err)
	_, err = store.UnmarkStudyWords(ctx, owner.ID, "de", words, unmarked)
	require.NoError(t, err)
	last, err := store.MarkStudyWordsKnown(ctx, owner.ID, "de", words, domain.StudyKnownMarkPage, remarked)
	require.NoError(t, err)
	require.Equal(t, 1, last.Count)
	require.NoError(t, store.UndoStudyKnownMarkBatch(ctx, owner.ID, last.ID, remarked.Add(time.Minute)))
	_, err = store.MarkStudyWordsKnown(ctx, other.ID, "de", words, domain.StudyKnownMarkPage, marked)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	got := facts.Histories[haus].KnownMarks
	require.Len(t, got, 2, "the undone mark leaves no event, and another learner's mark is not listed")
	assert.Equal(t, domain.StudyKnownMarkActionMark, got[0].Action)
	assert.True(t, marked.Equal(got[0].At), "the mark at %v, want %v", got[0].At, marked)
	assert.False(t, got[0].ReplacedDiscard)
	assert.Equal(t, domain.StudyKnownMarkActionUnmark, got[1].Action)
	assert.True(t, unmarked.Equal(got[1].At), "the unmark at %v, want %v", got[1].At, unmarked)

	none, err := store.StudyEvidence(ctx, owner.ID, "it")
	require.NoError(t, err)
	assert.Empty(t, none.Histories, "events belong to their study language")
}

// TestStudyEvidenceRecordsThatAMarkReplacedADiscard holds the "(was
// Discarded)" fact: a single Discarded word marked known records that its mark
// replaced the Discard (ADR 0206 §6, §11).
func TestStudyEvidenceRecordsThatAMarkReplacedADiscard(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-known-mark-discard")
	require.NoError(t, err)

	haus := domain.WordItem("de", "haus", "NOUN", "")
	discardedAt := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, discarded_at)
VALUES ($1, 'word', 'de', 'haus', 'NOUN', '', $2)`, owner.ID, discardedAt)
	require.NoError(t, err)
	_, err = store.MarkStudyWordsKnown(ctx, owner.ID, "de", []domain.StudyItem{haus}, domain.StudyKnownMarkRow, discardedAt.Add(time.Hour))
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	got := facts.Histories[haus].KnownMarks
	require.Len(t, got, 1)
	assert.Equal(t, domain.StudyKnownMarkActionMark, got[0].Action)
	assert.True(t, got[0].ReplacedDiscard, "the mark replaced the Discard")
}
