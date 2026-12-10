package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestFixturePrimerSignalsAndLookupCounts holds the fixture store's Primer
// horizon, placement and Lookup counts (ADR 0178 §3).
func TestFixturePrimerSignalsAndLookupCounts(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SeedPrimerScenario(OwnerID))

	signals, err := store.StudyPrimerSignals(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.Equal(t, BookID, signals.BookID)
	require.Len(t, signals.Words, len(primerScenarioWords))
	tisch := primerScenarioWords[0]
	assert.Equal(t, domain.StudyPrimerSignal{Count: len(primerScenarioWords) + 1, First: 0}, signals.Words[tisch])

	t.Run("a returned horizon is a copy", func(t *testing.T) {
		signals.Words[tisch] = domain.StudyPrimerSignal{Count: 99}
		again, err := store.StudyPrimerSignals(ctx, OwnerID, "de")
		require.NoError(t, err)
		assert.NotEqual(t, 99, again.Words[tisch].Count, "a caller cannot change the seeded horizon")
	})

	t.Run("a seeded word is placed in the Current reading", func(t *testing.T) {
		placement, err := store.StudyPlacement(ctx, OwnerID, tisch)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyTierUpcomingCurrent, placement.Tier)
		assert.Equal(t, len(primerScenarioWords)+1, placement.UpcomingCount)
		assert.Equal(t, BookID, placement.BookID)
	})

	t.Run("a word outside the horizon is placed by the empty signals", func(t *testing.T) {
		placement, err := store.StudyPlacement(ctx, OwnerID, domain.WordItem("de", "unbekannt", "NOUN", ""))
		require.NoError(t, err)
		assert.Equal(t, domain.StudyTierFrequency, placement.Tier)
	})

	t.Run("resolved Lookups count by identity, and another language's do not", func(t *testing.T) {
		other := domain.WordItem("de", "anderes", "NOUN", "")
		italian := domain.WordItem("it", "casa", "NOUN", "")
		store.lookups = append(store.lookups,
			fixtureLookup{owner: OwnerID, resolution: domain.LookupResolution{Resolved: true, Identity: &domain.LookupIdentity{
				Language: "de", CanonicalLemma: "tisch", UPOS: "NOUN",
			}}},
			fixtureLookup{owner: OwnerID, resolution: domain.LookupResolution{Resolved: true, Identity: &domain.LookupIdentity{
				Language: "it", CanonicalLemma: "casa", UPOS: "NOUN",
			}}},
			fixtureLookup{owner: OwnerID, resolution: domain.LookupResolution{Resolved: true, Words: []domain.LookupWord{
				{Surface: "anderes", Identity: &domain.LookupIdentity{Language: "de", CanonicalLemma: "anderes", UPOS: "NOUN"}},
				{Surface: "x", Identity: nil},
			}}},
			fixtureLookup{owner: OwnerID, resolution: domain.LookupResolution{}},
		)
		counts, err := store.IdentityLookupCounts(ctx, OwnerID, "de", []domain.StudyItem{tisch, other, italian})
		require.NoError(t, err)
		assert.Equal(t, map[domain.StudyItem]int64{tisch: 1, other: 1}, counts,
			"a resolved identity and a Multiword word count; an unresolved, another language's and another owner's do not")
	})
}

// TestFixturePrimerBatchReordersARepeatedAgain holds the fixture store's batch,
// card and repeated-Again order (ADR 0178 §5, §7).
func TestFixturePrimerBatchReordersARepeatedAgain(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SeedPrimerScenario(OwnerID))
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	const day = "2026-11-25"
	haus, hund := primerScenarioWords[0], primerScenarioWords[1]
	material := map[domain.StudyItem]string{}
	materials, err := store.ListCurrentStudyMaterial(ctx, OwnerID, "de")
	require.NoError(t, err)
	for _, item := range materials {
		material[item.StudyItem] = item.ID
	}

	batch, err := store.RecordStudyPrimerBatchOffer(ctx, OwnerID, "de", day, now)
	require.NoError(t, err)
	_, err = store.TakeStudyPrimerBatch(ctx, OwnerID, "de", day, now, 2, batch.ID, nil)
	require.ErrorIs(t, err, errNotFound, "a batch with no words is not taken")
	_, err = store.TakeStudyPrimerBatch(ctx, OwnerID, "de", day, now, 2, "other-batch", []domain.StudyBatchItem{{StudyItem: haus, MaterialID: material[haus]}})
	require.ErrorIs(t, err, errNotFound, "a batch that is not on offer is not taken")
	_, err = store.TakeStudyPrimerBatch(ctx, OwnerID, "de", day, now, 2, batch.ID, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: material[haus]}, {StudyItem: hund, MaterialID: material[hund]}})
	require.NoError(t, err)

	cards, err := store.ListStudyPrimerCards(ctx, OwnerID, "de", day)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	hausCard, hundCard := cards[0].ID, cards[1].ID

	require.Error(t, store.AnswerStudyPrimerCard(ctx, OwnerID, "de", hausCard, "bogus", true, now), "an unknown grade is refused")
	require.ErrorIs(t, store.AnswerStudyPrimerCard(ctx, OwnerID, "it", hausCard, domain.StudyGradeAgain, true, now), errNotFound)
	require.ErrorIs(t, store.AnswerStudyPrimerCard(ctx, "other", "de", hausCard, domain.StudyGradeAgain, true, now), errNotFound)
	require.NoError(t, store.AnswerStudyPrimerCard(ctx, OwnerID, "de", hausCard, domain.StudyGradeAgain, true, now))
	require.NoError(t, store.AnswerStudyPrimerCard(ctx, OwnerID, "de", hundCard, domain.StudyGradeAgain, true, now))

	// A later Again moves the card to the batch's end, so the other repeat is
	// shown first.
	require.NoError(t, store.AnswerStudyPrimerCard(ctx, OwnerID, "de", hausCard, domain.StudyGradeAgain, false, now.Add(time.Minute)))
	cards, err = store.ListStudyPrimerCards(ctx, OwnerID, "de", day)
	require.NoError(t, err)
	assert.Equal(t, hundCard, cards[0].ID, "the repeated Again moved Haus behind Hund")
	next, ok := domain.NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, hundCard, next.ID)

	require.ErrorIs(t, store.DeclineStudyPrimerBatch(ctx, OwnerID, "de", 2, "other-batch", now), errNotFound)
}
