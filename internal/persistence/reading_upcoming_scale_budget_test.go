//go:build integration && budget

package persistence

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyReadingSignalsBudget is how long the language-wide reading signals may
// take on a library of several novel-length Started Books. The read is the input
// of every batch offer and every planning run, and of the New-word reason per
// card shown; it must stay interactive (spec #3261, Further Notes). Before the
// horizon bound it measured about 3.1 s for four 100,000-token Books on a
// 16-core machine, nearly all of it reading the rest of each Book once. Reading
// only to the horizon in keyset pages brought it to about 0.19 s; the budget
// keeps a loaded CI machine's headroom while still catching a return to a read
// per Book.
const studyReadingSignalsBudget = 750 * time.Millisecond

// TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks seeds four Started
// Books of about 100,000 tokens each, the shape of a learner's open novels, and
// holds that the language-wide read, the tier Book read and the stream ordering
// stay interactive. Before the batched read, the store ran one query per Started
// Book and recomputed each placement per comparison.
func TestStudyReadingSignalsStayInteractiveOnNovelLengthBooks(t *testing.T) {
	if testing.Short() {
		t.Skip("seeds a large corpus")
	}
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "reading-signals-scale", false)
	require.NoError(t, err)
	// 4 Books × 20 units × 500 sentences × 10 tokens = 400,000 tokens.
	library := scaleLibrary{books: 4, units: 20, sentencesPerUnit: 500}
	books := seedScaleLibrary(t, ctx, store, owner.ID, library)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "reading-signals-"+uuid.NewString(), "keyhash")
	require.NoError(t, err)
	now := time.Now().UTC()
	for i, book := range books {
		corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, book)
		_, err = store.Pool().Exec(ctx, `INSERT INTO vocabulary_browse_count_readiness(owner_id,book_id,language,analysis_run_id,corpus_id,builder_version)
			VALUES($1,$2,'de',$3,$4,5)`, owner.ID, book, run, corpus)
		require.NoError(t, err)
		digest := fmt.Sprintf("%032x", i)
		_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, owner.ID, digest, book)
		require.NoError(t, err)
		receipt, err := store.RecordBookStatuses(ctx, owner.ID, device.ID, domain.BookStatusBatch{
			Documents: []domain.BookStatusDocument{{Digest: digest, Title: "Scale", Authors: "Scale"}},
			Statuses:  []domain.BookStatusReport{{Digest: digest, Status: domain.BookStatusReading, StatusDate: now.Format(time.DateOnly), ObservedAt: now}},
		}, now)
		require.NoError(t, err)
		require.Equal(t, 1, receipt.Accepted)
	}
	// One qualifying visit makes the first Book the Current reading, so both the
	// Current-reading counts and the other Books' counts are measured.
	digest := strings.ReplaceAll(uuid.NewString(), "-", "")
	_, err = store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, owner.ID, digest, books[0])
	require.NoError(t, err)
	_, err = store.RecordPageVisits(ctx, owner.ID, device.ID, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: digest, Title: "Scale", Authors: "Scale"}},
		Visits:    []domain.PageVisit{{Digest: digest, Page: 1, TotalPages: 100, Start: now.Add(-time.Hour), Duration: 600}},
	}, now)
	require.NoError(t, err)
	// Build the Browse projection the stream's candidates come from, and let
	// the planner see the freshly loaded corpus as a deployed database does.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,lexical_discriminator)
		SELECT t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos,
		       count(*), COALESCE(t.lexical_discriminator, '')
		  FROM corpus_tokens t
		  JOIN current_analysis_identity cai ON cai.owner_id = t.owner_id AND cai.analysis_run_id = t.analysis_run_id
		   AND cai.corpus_id = t.corpus_id
		 WHERE t.owner_id = $1
		 GROUP BY t.owner_id, cai.book_id, t.language, t.analysis_run_id, t.corpus_id, t.canonical_lemma, t.upos, t.lexical_discriminator`, owner.ID)
	require.NoError(t, err)
	// Person entities at a novel's density: one in every other sentence,
	// spanning two words. Joined set-based, they once made the upcoming read
	// compare every page token with every person token of the Book.
	_, err = store.Pool().Exec(ctx, `
		INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,type)
		SELECT s.owner_id, s.analysis_run_id, s.corpus_id, s.sentence_ordinal, 1, 2, 'person'
		  FROM corpus_sentences s
		 WHERE s.owner_id = $1 AND s.sentence_ordinal % 2 = 0`, owner.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `ANALYZE corpus_tokens, corpus_sentences, current_analysis_identity, corpus_named_entities, occurrence_lemma_corrections, vocabulary_browse_counts`)
	require.NoError(t, err)
	t.Logf("the scale library holds %d Books (%d tokens)",
		len(books), len(books)*library.units*library.sentencesPerUnit*10)

	repetitions, err := testutil.BudgetRepetitions()
	require.NoError(t, err)

	signalsRuns := make([]time.Duration, repetitions)
	var signals domain.StudyReadingSignals
	for i := range signalsRuns {
		started := time.Now()
		signals, err = store.StudyReadingSignals(ctx, owner.ID, "de")
		signalsRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyReadingSignals", i+1, repetitions, signalsRuns[i]))
		require.NoError(t, err)
	}
	signalsElapsed := testutil.FastestRun(signalsRuns)
	t.Log(testutil.BudgetVerdictLog("StudyReadingSignals", signalsElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("the language-wide read answers every Started Book", func(t *testing.T) {
		require.Len(t, signals.Unread, len(books), "every Started Book contributes an unread start")
		require.Len(t, signals.UpcomingOther, len(books)-1)
		require.NotEmpty(t, signals.UpcomingCurrent)
	})
	t.Run("StudyReadingSignals stays within the deadline", func(t *testing.T) {
		require.Less(t, signalsElapsed, studyReadingSignalsBudget)
	})

	var item domain.StudyItem
	for identity, count := range signals.UpcomingCurrent {
		if count >= domain.UpcomingMinCount {
			item = identity
			break
		}
	}
	require.NotEmpty(t, item)
	tierRuns := make([]time.Duration, repetitions)
	var tierBook string
	for i := range tierRuns {
		started := time.Now()
		tierBook, err = store.StudyTierBook(ctx, owner.ID, item)
		tierRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("StudyTierBook", i+1, repetitions, tierRuns[i]))
		require.NoError(t, err)
	}
	tierElapsed := testutil.FastestRun(tierRuns)
	t.Log(testutil.BudgetVerdictLog("StudyTierBook", tierElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("StudyTierBook names the Current reading", func(t *testing.T) {
		require.Equal(t, books[0], tierBook, "a tier-2 word names the Current reading")
	})
	t.Run("StudyTierBook stays within the deadline", func(t *testing.T) {
		require.Less(t, tierElapsed, studyReadingSignalsBudget)
	})

	candidates, err := store.ListStudyCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.NotEmpty(t, candidates)
	t.Logf("%d candidates to order", len(candidates))
	orderRuns := make([]time.Duration, repetitions)
	var order domain.StudyOrder
	for i := range orderRuns {
		started := time.Now()
		order = domain.OrderStudyStream(candidates, signals)
		orderRuns[i] = time.Since(started)
		t.Log(testutil.BudgetRunLog("OrderStudyStream", i+1, repetitions, orderRuns[i]))
	}
	orderElapsed := testutil.FastestRun(orderRuns)
	t.Log(testutil.BudgetVerdictLog("OrderStudyStream", orderElapsed, repetitions, studyReadingSignalsBudget))
	t.Run("OrderStudyStream orders every candidate", func(t *testing.T) {
		require.Len(t, order.Candidates, len(candidates))
	})
	t.Run("OrderStudyStream stays within the deadline", func(t *testing.T) {
		require.Less(t, orderElapsed, studyReadingSignalsBudget)
	})
}
