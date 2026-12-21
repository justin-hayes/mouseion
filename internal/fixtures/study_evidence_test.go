package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedStudyEvidenceReplacesTheEarlierSeed(t *testing.T) {
	store := NewStore()
	now := time.Now().UTC()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	first := domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{{
			Identity: haus, Kind: domain.StudyEvidenceEncounter, At: now, Surface: "Haus",
		}},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{},
		Forms:     domain.StudyEvidenceForms{},
	}
	store.SeedStudyEvidence(OwnerID, "de", first)

	second := domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{
			{Identity: haus, Kind: domain.StudyEvidenceEncounter, At: now, Surface: "Haus"},
			{Identity: haus, Kind: domain.StudyEvidenceLookup, At: now, Surface: "Haus"},
		},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{},
		Forms:     domain.StudyEvidenceForms{},
	}
	store.SeedStudyEvidence(OwnerID, "de", second)

	got, err := store.StudyEvidence(t.Context(), OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, second.Events, got.Events, "a second seed replaces the first")
}

// TestStudyEvidenceListsTheMarksAndUnmarksTheStoreWrote holds ADR 0206 §11 for
// the fixture store: the evidence lists the mark and unmark events it wrote,
// oldest first, beside the seeded evidence, and an undone mark leaves none.
func TestStudyEvidenceListsTheMarksAndUnmarksTheStoreWrote(t *testing.T) {
	store := NewStore()
	ctx := t.Context()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	seededAt := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	store.SeedStudyEvidence(OwnerID, "de", domain.StudyEvidenceFacts{
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{
			buch: {AlreadyKnown: []domain.StudyEvidenceAlreadyKnown{{At: seededAt}}},
		},
		Forms: domain.StudyEvidenceForms{},
	})
	words := []domain.StudyItem{haus}
	marked := time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)
	unmarked := marked.Add(time.Hour)
	remarked := unmarked.Add(time.Hour)

	_, err := store.MarkStudyWordsKnown(ctx, OwnerID, "de", words, domain.StudyKnownMarkPage, marked)
	require.NoError(t, err)
	_, err = store.UnmarkStudyWords(ctx, OwnerID, "de", words, unmarked)
	require.NoError(t, err)
	last, err := store.MarkStudyWordsKnown(ctx, OwnerID, "de", words, domain.StudyKnownMarkPage, remarked)
	require.NoError(t, err)
	require.NoError(t, store.UndoStudyKnownMarkBatch(ctx, OwnerID, last.ID, remarked.Add(time.Minute)))
	_, err = store.MarkStudyWordsKnown(ctx, "another-owner", "de", words, domain.StudyKnownMarkPage, marked)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, OwnerID, "de")
	require.NoError(t, err)
	assert.Equal(t, []domain.StudyEvidenceKnownMark{
		{At: marked, Action: domain.StudyKnownMarkActionMark},
		{At: unmarked, Action: domain.StudyKnownMarkActionUnmark},
	}, facts.Histories[haus].KnownMarks, "the undone mark and another learner's mark are not listed")
	assert.Equal(t, []domain.StudyEvidenceAlreadyKnown{{At: seededAt}}, facts.Histories[buch].AlreadyKnown, "the seeded evidence stays")

	again, err := store.StudyEvidence(ctx, OwnerID, "de")
	require.NoError(t, err)
	assert.Len(t, again.Histories[haus].KnownMarks, 2, "a read does not change the seed")

	other, err := store.StudyEvidence(ctx, OwnerID, "it")
	require.NoError(t, err)
	assert.Empty(t, other.Histories, "events belong to their study language")
}

func TestStudyEvidenceWithoutASeedIsEmpty(t *testing.T) {
	store := NewStore()
	facts, err := store.StudyEvidence(t.Context(), "no-such-owner", "de")
	require.NoError(t, err)
	assert.False(t, facts.HasData())
}
