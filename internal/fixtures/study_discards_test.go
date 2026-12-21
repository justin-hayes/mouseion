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
