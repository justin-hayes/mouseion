//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyCorrectionFrequentToRareWorkFactor bounds how much more database work
// the check of a word that occurs 55,200 times may cost than one that occurs a
// handful of times. Both measured the same, 3,231-3,249 blocks (a ratio of
// 1.0 on every run): the check stops at the introducing
// occurrence's token and never lists the word's occurrences.
const studyCorrectionFrequentToRareWorkFactor = 2

// studyCorrectionRelocationWorkBudget is the database work finding an
// occurrence an Analysis update re-published may cost. Measured 3,219-3,238
// blocks across runs; the budget is about three times the maximum.
const studyCorrectionRelocationWorkBudget int64 = 9800

// studyCorrectionSearchWorkBudget is the database work finding another valid
// occurrence may cost when the source no longer resolves. With statistics
// collected before each measurement, the unlocated-source search measured
// 185,645 blocks on three runs and the excluded-source search 188,828-188,830,
// so the budget is about three times the stable maximum. The search holds to
// the first page of occurrences, so listing every occurrence of "der" (#2705)
// would run this hundreds of times over.
const studyCorrectionSearchWorkBudget int64 = 570000

// TestStudyCorrectionWorkHoweverCommonTheWordIs seeds the 552,000 token
// library of the concordance scale test, where "der" occurs 55,200 times, and
// holds that the check of a due word's introducing occurrence costs the same
// database work for it as for a rare word, and that the search for another
// valid occurrence stops at the first it finds.
func TestStudyCorrectionWorkHoweverCommonTheWordIs(t *testing.T) {
	t.Parallel()
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-correction-work")
	require.NoError(t, err)
	books := seedScaleLibrary(t, ctx, store, owner.ID, documentationScaleLibrary)
	bookIndex := 5
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, books[bookIndex])
	der := domain.StudyItem{Language: "de", CanonicalLemma: "der", UPOS: "DET"}
	aufstehen := domain.StudyItem{Language: "de", CanonicalLemma: "aufstehen", UPOS: "VERB"}

	// occurrenceAt names the token a sentence's token holds, the way a Study
	// word's introducing occurrence is located.
	occurrenceAt := func(sentence, token int64) domain.StudyOccurrenceRef {
		unitIndex, within := sentence/int64(documentationScaleLibrary.sentencesPerUnit), sentence%int64(documentationScaleLibrary.sentencesPerUnit)
		start := within*60 + token*6
		return domain.StudyOccurrenceRef{
			BookID: books[bookIndex], AnalysisRunID: run, CorpusID: corpus, SentenceOrdinal: sentence, TokenOrdinal: token,
			UnitID: fmt.Sprintf("epub-unit-v1:%d:scale-%d-%d", unitIndex, bookIndex, unitIndex), StartOffset: start, EndOffset: start + 5,
		}
	}
	// find is the measured lookup; it leaves the occurrences in found.
	find := func(t *testing.T, identity domain.StudyItem, source domain.StudyOccurrenceRef, found *[]domain.StudyOccurrenceRef) func() {
		t.Helper()
		return func() {
			var findErr error
			*found, findErr = store.FindStudyOccurrences(ctx, owner.ID, identity, source)
			require.NoError(t, findErr)
		}
	}
	// measured measures one lookup, for a comparison between words.
	measured := func(t *testing.T, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, testutil.DatabaseWork) {
		t.Helper()
		var found []domain.StudyOccurrenceRef
		work := testutil.MeasureDatabaseWork(t, ctx, store.Pool(), find(t, identity, source, &found))
		return found, work
	}
	// measuredWithin repeats a lookup over budget, so a one-off spike on a
	// loaded server does not fail it (testutil.MeasureDatabaseWorkWithin).
	measuredWithin := func(t *testing.T, identity domain.StudyItem, source domain.StudyOccurrenceRef, budget int64) ([]domain.StudyOccurrenceRef, testutil.DatabaseWork) {
		t.Helper()
		var found []domain.StudyOccurrenceRef
		work := testutil.MeasureDatabaseWorkWithin(t, ctx, store.Pool(), budget, nil, find(t, identity, source, &found))
		return found, work
	}
	// Warm the connection and the statement cache with another word.
	_, _ = measured(t, aufstehen, occurrenceAt(3, 4))

	t.Run("a frequent word whose introducing occurrence still resolves costs what a rare word's does", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		found, frequent := measured(t, der, source)
		t.Run("the frequent word resolves at its introducing occurrence", func(t *testing.T) {
			require.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		})
		source = occurrenceAt(53, 4)
		found, rare := measured(t, aufstehen, source)
		t.Run("the rare word resolves at its introducing occurrence", func(t *testing.T) {
			require.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		})
		t.Logf("frequent word %d blocks, rare word %d blocks", frequent.Total, rare.Total)
		t.Run("the frequent word's check costs no more than the rare word's", func(t *testing.T) {
			require.LessOrEqual(t, frequent.Total, rare.Total*studyCorrectionFrequentToRareWorkFactor,
				"the check of a word with 55,200 occurrences touched %d blocks; a rare word touched %d", frequent.Total, rare.Total)
		})
	})
	t.Run("an Analysis update re-published the occurrence in a new run", func(t *testing.T) {
		current := occurrenceAt(2000, 0)
		old := current
		old.AnalysisRunID, old.CorpusID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
		old.SentenceOrdinal, old.TokenOrdinal = 7, 3
		found, work := measuredWithin(t, der, old, studyCorrectionRelocationWorkBudget)
		t.Run("the token is found at its locator in the current run", func(t *testing.T) {
			require.Equal(t, []domain.StudyOccurrenceRef{current}, found)
		})
		t.Run("the relocation stays within its work budget", func(t *testing.T) {
			work.RequireWithin(t, "relocation to the current run", studyCorrectionRelocationWorkBudget)
		})
	})
	t.Run("a source with no locator that left the current analysis finds another occurrence", func(t *testing.T) {
		old := occurrenceAt(2000, 0)
		old.AnalysisRunID, old.CorpusID, old.UnitID, old.StartOffset, old.EndOffset = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "", 0, 0
		found, work := measuredWithin(t, der, old, studyCorrectionSearchWorkBudget)
		require.Len(t, found, 1)
		foundCorpus, foundRun := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, found[0].BookID)
		t.Run("the occurrence is in its Book's current analysis", func(t *testing.T) {
			require.Equal(t, foundRun, found[0].AnalysisRunID, "the occurrence is found in its Book's current analysis")
			require.Equal(t, foundCorpus, found[0].CorpusID)
		})
		t.Run("the search stays within its work budget", func(t *testing.T) {
			work.RequireWithin(t, "searching for another occurrence", studyCorrectionSearchWorkBudget)
		})
	})

	t.Run("an excluded source finds another valid occurrence without listing them all", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		insertOccurrenceDecision(t, ctx, store, owner.ID, source.BookID, corpus, run, source.UnitID, source.StartOffset, source.EndOffset, "", true)
		found, work := measuredWithin(t, der, source, studyCorrectionSearchWorkBudget)
		require.Len(t, found, 1)
		t.Run("the occurrence is not the excluded source", func(t *testing.T) {
			require.NotEqual(t, source, found[0])
		})
		t.Run("the search past an excluded occurrence stays within its work budget", func(t *testing.T) {
			work.RequireWithin(t, "searching past an excluded occurrence", studyCorrectionSearchWorkBudget)
		})
	})
}
