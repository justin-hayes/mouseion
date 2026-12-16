package fixtures

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSeedChecklistScenarioSeedsMostCommon holds the Checklist browser
// scenario's seed: Most common's words met in Read text with the stated
// frequency table, and no Primer span or material seeded.
func TestSeedChecklistScenarioSeedsMostCommon(t *testing.T) {
	ctx := context.Background()
	store := NewStore()
	require.NoError(t, store.SeedChecklistScenario(OwnerID))

	candidates, err := store.ListStudyScreeningCandidates(ctx, OwnerID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	signals, err := store.StudyPrimerSignals(ctx, OwnerID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	assert.Empty(t, signals.Words, "no Coming-up seed remains")
	table := store.StudyFrequencyTable("de")
	assert.InDelta(t, 4.5, table["tisch"], 1e-9, "the Most-common order stays stated")

	material, err := store.ListCurrentStudyMaterial(ctx, OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, material, "no Primer material is seeded")
}

func TestListStudyPrimerCardRecordsReadsHistoricalPreScreens(t *testing.T) {
	at := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	store := NewStore()
	store.SeedStudyPrimerCard(OwnerID, "de", haus, domain.StudyPrimerAnswerAlreadyKnown, at)
	store.SeedStudyPrimerCard("other", "de", haus, domain.StudyPrimerAnswerAlreadyKnown, at)
	store.SeedStudyPrimerCard(OwnerID, "it", domain.WordItem("it", "casa", "NOUN", ""), domain.StudyPrimerAnswerAlreadyKnown, at)

	records, err := store.ListStudyPrimerCardRecords(context.Background(), OwnerID, "de")
	require.NoError(t, err)
	require.Equal(t, []domain.StudyPrimerCardRecord{{
		StudyItem: haus, StudyDay: "2026-11-25", FirstAnswer: domain.StudyPrimerAnswerAlreadyKnown,
	}}, records, "only the learner's German card is read")
}
