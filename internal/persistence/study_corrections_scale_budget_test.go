//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// studyCorrectionCheckBudget is what the correction check that runs before
// every Study card may cost for a word that is still valid. It measured about
// 9 ms for a rare word, and 8 minutes for "der" when it listed every
// occurrence (#2705).
const studyCorrectionCheckBudget = 100 * time.Millisecond

// TestStudyCorrectionCheckStaysFastHoweverCommonTheWordIs seeds the 552,000
// token library of the concordance scale test, where "der" occurs 55,200
// times, and holds that the check of a due word's introducing occurrence costs
// the same for it as for a rare word, and that the search for another valid
// occurrence stops at the first it finds.
func TestStudyCorrectionCheckStaysFastHoweverCommonTheWordIs(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-correction-scale", false)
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
	timed := func(t *testing.T, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, time.Duration) {
		t.Helper()
		started := time.Now()
		found, err := store.FindStudyOccurrences(ctx, owner.ID, identity, source)
		elapsed := time.Since(started)
		require.NoError(t, err)
		return found, elapsed
	}
	// Warm the connection and the statement cache with another word.
	_, _ = timed(t, aufstehen, occurrenceAt(3, 4))

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)
	measure := func(t *testing.T, what string, budget time.Duration, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, time.Duration) {
		t.Helper()
		var found []domain.StudyOccurrenceRef
		runs := make([]time.Duration, repetitions)
		for i := range runs {
			var elapsed time.Duration
			found, elapsed = timed(t, identity, source)
			runs[i] = elapsed
			t.Log(testutil.BudgetRunLog(what, i+1, repetitions, elapsed))
		}
		fastest := testutil.FastestRun(runs)
		t.Log(testutil.BudgetVerdictLog(what, fastest, repetitions, budget))
		return found, fastest
	}

	t.Run("a frequent word whose introducing occurrence still resolves", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		found, elapsed := measure(t, "the check of a frequent word", studyCorrectionCheckBudget, der, source)
		assert.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		assert.Less(t, elapsed, studyCorrectionCheckBudget, "the check of a word with 55,200 occurrences took %s", elapsed)
	})
	t.Run("a rare word costs the same", func(t *testing.T) {
		source := occurrenceAt(53, 4)
		found, elapsed := measure(t, "the check of a rare word", studyCorrectionCheckBudget, aufstehen, source)
		assert.Equal(t, []domain.StudyOccurrenceRef{source}, found)
		assert.Less(t, elapsed, studyCorrectionCheckBudget)
	})
	t.Run("an Analysis update re-published the occurrence in a new run", func(t *testing.T) {
		current := occurrenceAt(2000, 0)
		old := current
		old.AnalysisRunID, old.CorpusID = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222"
		old.SentenceOrdinal, old.TokenOrdinal = 7, 3
		found, elapsed := measure(t, "relocation to a re-published occurrence", studyCorrectionCheckBudget, der, old)
		assert.Equal(t, []domain.StudyOccurrenceRef{current}, found, "the same token is found at its locator in the current run")
		assert.Less(t, elapsed, studyCorrectionCheckBudget, "relocation took %s", elapsed)
	})
	t.Run("a source with no locator that left the current analysis finds another occurrence", func(t *testing.T) {
		old := occurrenceAt(2000, 0)
		old.AnalysisRunID, old.CorpusID, old.UnitID, old.StartOffset, old.EndOffset = "11111111-1111-4111-8111-111111111111", "22222222-2222-4222-8222-222222222222", "", 0, 0
		found, elapsed := measure(t, "stopping at the first occurrence", concordanceScaleBudget, der, old)
		require.Len(t, found, 1)
		assert.NotEqual(t, old.AnalysisRunID, found[0].AnalysisRunID)
		assert.Less(t, elapsed, concordanceScaleBudget, "stopping at the first occurrence took %s", elapsed)
	})

	t.Run("an excluded source finds another valid occurrence without listing them all", func(t *testing.T) {
		source := occurrenceAt(1000, 0)
		insertOccurrenceDecision(t, ctx, store, owner.ID, source.BookID, corpus, run, source.UnitID, source.StartOffset, source.EndOffset, "", true)
		found, elapsed := measure(t, "stopping at the first valid occurrence after an exclusion", concordanceScaleBudget, der, source)
		require.Len(t, found, 1)
		assert.NotEqual(t, source, found[0])
		assert.Less(t, elapsed, concordanceScaleBudget, "stopping at the first occurrence took %s", elapsed)
	})
}
