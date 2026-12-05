//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyCorrectionFrequentToRareWorkFactor bounds how much more database work
// the check of a word that occurs 55,200 times may cost than one that occurs a
// handful of times. Both measured the same, about 3,300-4,400 blocks (a ratio
// of 1.0, at most 1.02 across runs): the check stops at the introducing
// occurrence's token and never lists the word's occurrences.
const studyCorrectionFrequentToRareWorkFactor = 2

// studyCorrectionRelocationWorkBudget is the database work finding an
// occurrence an Analysis update re-published may cost. Measured 3,210-4,370
// blocks across runs.
const studyCorrectionRelocationWorkBudget int64 = 13000

// studyCorrectionSearchWorkBudget is the database work finding another valid
// occurrence may cost when the source no longer resolves. Measured
// 296,000-877,000 blocks across runs; it holds the search to the first page of
// occurrences, so listing every occurrence of "der" (#2705) would run this
// hundreds of times over.
const studyCorrectionSearchWorkBudget int64 = 2600000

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
	owner, err := store.CreateUser(ctx, "study-correction-work", false)
	require.NoError(t, err)
	library := scaleLibrary{books: 12, units: 20, sentencesPerUnit: 230}
	books := seedScaleLibrary(t, ctx, store, owner.ID, library)
	bookIndex := 5
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, books[bookIndex])
	der := domain.StudyItem{Language: "de", CanonicalLemma: "der", UPOS: "DET"}
	aufstehen := domain.StudyItem{Language: "de", CanonicalLemma: "aufstehen", UPOS: "VERB"}

	// occurrenceAt names the token a sentence's token holds, the way a Study
	// word's introducing occurrence is located.
	occurrenceAt := func(sentence, token int64) domain.StudyOccurrenceRef {
		unitIndex, within := sentence/int64(library.sentencesPerUnit), sentence%int64(library.sentencesPerUnit)
		start := within*60 + token*6
		return domain.StudyOccurrenceRef{
			BookID: books[bookIndex], AnalysisRunID: run, CorpusID: corpus, SentenceOrdinal: sentence, TokenOrdinal: token,
			UnitID: fmt.Sprintf("epub-unit-v1:%d:scale-%d-%d", unitIndex, bookIndex, unitIndex), StartOffset: start, EndOffset: start + 5,
		}
	}
	measured := func(identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, testutil.DatabaseWork) {
		var found []domain.StudyOccurrenceRef
		work := testutil.MeasureDatabaseWork(t, ctx, store.Pool(), func() {
			var findErr error
			found, findErr = store.FindStudyOccurrences(ctx, owner.ID, identity, source)
			require.NoError(t, findErr)
		})
		return found, work
	}
	// Warm the connection and the statement cache with another word.
	_, _ = measured(aufstehen, occurrenceAt(3, 4))

	t.Run("a frequent word whose introducing occurrence still resolves costs what a rare word's does", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		found, frequent := measured(der, source)
		assert.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		source = occurrenceAt(53, 4)
		found, rare := measured(aufstehen, source)
		assert.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		t.Logf("frequent word %d blocks, rare word %d blocks", frequent.Total, rare.Total)
		assert.LessOrEqual(t, frequent.Total, rare.Total*studyCorrectionFrequentToRareWorkFactor,
			"the check of a word with 55,200 occurrences touched %d blocks; a rare word touched %d", frequent.Total, rare.Total)
	})
	t.Run("an Analysis update re-published the occurrence in a new run", func(t *testing.T) {
		current := occurrenceAt(2000, 0)
		old := current
		old.AnalysisRunID, old.CorpusID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
		old.SentenceOrdinal, old.TokenOrdinal = 7, 3
		found, work := measured(der, old)
		assert.Equal(t, []domain.StudyOccurrenceRef{current}, found, "the same token is found at its locator in the current run")
		work.RequireWithin(t, "relocation to the current run", studyCorrectionRelocationWorkBudget)
	})
	t.Run("a source with no locator that left the current analysis finds another occurrence", func(t *testing.T) {
		old := occurrenceAt(2000, 0)
		old.AnalysisRunID, old.CorpusID, old.UnitID, old.StartOffset, old.EndOffset = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "", 0, 0
		found, work := measured(der, old)
		require.Len(t, found, 1)
		foundCorpus, foundRun := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, found[0].BookID)
		assert.Equal(t, foundRun, found[0].AnalysisRunID, "the occurrence is found in its Book's current analysis")
		assert.Equal(t, foundCorpus, found[0].CorpusID)
		work.RequireWithin(t, "searching for another occurrence", studyCorrectionSearchWorkBudget)
	})

	t.Run("an excluded source finds another valid occurrence without listing them all", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		insertOccurrenceDecision(t, ctx, store, owner.ID, source.BookID, corpus, run, source.UnitID, source.StartOffset, source.EndOffset, "", true)
		found, work := measured(der, source)
		require.Len(t, found, 1)
		assert.NotEqual(t, source, found[0])
		work.RequireWithin(t, "searching past an excluded occurrence", studyCorrectionSearchWorkBudget)
	})
}
