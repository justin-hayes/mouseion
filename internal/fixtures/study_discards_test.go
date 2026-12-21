package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestFixtureMarkDiscardedVocabularyRowsShowsMarkedKnown(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	store.studyDiscards = append(store.studyDiscards,
		domain.StudyDiscard{ID: "fixture-discard", OwnerID: OwnerID, StudyItem: domain.WordItem("de", "haus", "NOUN", ""), Disposition: domain.StudyDiscardDiscarded},
		domain.StudyDiscard{ID: "fixture-mark", OwnerID: OwnerID, StudyItem: domain.WordItem("de", "lesen", "VERB", ""), Disposition: domain.StudyDiscardMarkedKnown},
	)
	page, err := store.ListVocabularyBrowsePage(ctx, OwnerID, "de", domain.VocabularyBrowseQuery{CurrentBookID: BookID, ReadingBookID: BookID, Page: 1})
	require.NoError(t, err)
	require.Len(t, page.Rows, 3)
	assert.Equal(t, domain.VocabularyStudyDiscarded, page.Rows[1].StudyState)
	assert.Equal(t, "fixture-discard", page.Rows[1].DiscardID)
	assert.Equal(t, domain.VocabularyStudyMarkedKnown, page.Rows[2].StudyState)
	assert.Empty(t, page.Rows[2].DiscardID, "a Marked known row carries no Restore id")
}

func TestFixtureDiscardStudyItemCarriesItsDisposition(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	word := domain.WordItem("de", "baum", "NOUN", "")
	progressID := store.SeedMatureStudyWord(OwnerID, word, domain.StudyMaterialReadyContent{
		BookID: BookID, Sentence: "Hier steht der Baum.", TargetWord: "Baum",
		Gloss: "tree", SentenceTranslation: "Here stands the tree.",
	}, now)
	progress, err := store.ListStudyProgress(ctx, OwnerID, "de")
	require.NoError(t, err)
	var mature domain.StudyProgress
	for _, item := range progress {
		if item.ID == progressID {
			mature = item
		}
	}
	require.NotEmpty(t, mature.ID)
	discard, err := store.DiscardStudyItem(ctx, OwnerID, domain.StudyDiscardRecord{
		ProgressID: mature.ID, MaterialID: mature.MaterialID, ExpectedReps: mature.Memory.Reps, DiscardedAt: now,
	})
	require.NoError(t, err)
	assert.Equal(t, domain.StudyDiscardDiscarded, discard.Disposition)
	assert.True(t, now.Equal(discard.DispositionAt))
	_, undoable, err := store.StudyDiscardUndoable(ctx, OwnerID, discard.ID)
	require.NoError(t, err)
	assert.True(t, undoable)
	require.NoError(t, store.RestoreStudyDiscard(ctx, OwnerID, discard.ID, now))
}

func TestFixtureDiscardOperationsSkipMarkedKnownRows(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	marked := domain.StudyDiscard{
		ID: "fixture-mark", OwnerID: OwnerID, StudyItem: domain.WordItem("de", "haus", "NOUN", ""),
		DiscardedAt: now, Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: now,
	}
	store.studyDiscards = append(store.studyDiscards, marked)
	require.ErrorIs(t, store.RestoreStudyDiscard(ctx, OwnerID, marked.ID, now), errNotFound)
	require.ErrorIs(t, store.UndoStudyDiscard(ctx, OwnerID, marked.ID, now), errNotFound)
	_, undoable, err := store.StudyDiscardUndoable(ctx, OwnerID, marked.ID)
	require.NoError(t, err)
	assert.False(t, undoable)
	discards, err := store.ListStudyDiscards(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1, "ListStudyDiscards returns every held row")
}

// A later Discard that replaced a mark and removed no active entry must not
// restore an earlier Discard's tombstones when the earlier Discard and the
// replacement mark share an action timestamp (ADR 0207 §3).
func TestFixtureLaterDiscardReplacingMarkRestoresNoCollidingEarlierTombstone(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	word := domain.WordItem("de", "baum", "NOUN", "")
	store.SeedDueRecognitionCard(OwnerID, word, domain.StudyMaterialReadyContent{
		BookID: BookID, Sentence: "Hier steht der Baum.", TargetWord: "Baum",
		Gloss: "tree", SentenceTranslation: "Here stands the tree.",
	}, now)
	progress, err := store.ListStudyProgress(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	plan, err := store.EnsureStudyDayPlan(ctx, OwnerID, "de", now)
	require.NoError(t, err)
	require.NotEmpty(t, plan.Items)

	sharedAt := now.Add(time.Hour)
	first, err := store.DiscardStudyItem(ctx, OwnerID, domain.StudyDiscardRecord{
		ProgressID: progress[0].ID, MaterialID: progress[0].MaterialID, ExpectedReps: progress[0].Memory.Reps, DiscardedAt: sharedAt,
	})
	require.NoError(t, err)
	require.Equal(t, domain.StudyDiscardDiscarded, first.Disposition)

	marked, err := store.MarkStudyWordsKnown(ctx, OwnerID, "de", []domain.StudyItem{word}, domain.StudyKnownMarkRow, sharedAt)
	require.NoError(t, err)
	require.Equal(t, 1, marked.Count)

	secondAt := sharedAt.Add(time.Hour)
	second, err := store.DiscardStudyItem(ctx, OwnerID, domain.StudyDiscardRecord{
		ProgressID: progress[0].ID, MaterialID: progress[0].MaterialID, ExpectedReps: progress[0].Memory.Reps, DiscardedAt: secondAt,
	})
	require.NoError(t, err)
	require.Equal(t, first.ID, second.ID)

	require.NoError(t, store.UndoStudyDiscard(ctx, OwnerID, second.ID, secondAt.Add(10*time.Minute)))
	stored, err := store.ListStudyDiscards(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, stored, 1)
	assert.Equal(t, domain.StudyDiscardMarkedKnown, stored[0].Disposition)
	updated, err := store.GetStudyDayPlan(ctx, OwnerID, "de", "2026-11-25")
	require.NoError(t, err)
	require.Len(t, updated.Items, len(plan.Items))
	for _, kept := range updated.Items {
		assert.Equal(t, domain.StudyDayPlanRemovedDiscarded, kept.RemovedReason, "the earlier Discard's tombstone stays removed")
		assert.True(t, sharedAt.Equal(kept.RemovedAt))
	}
}
