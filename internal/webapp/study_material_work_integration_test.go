//go:build integration

package webapp

import (
	"fmt"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

// TestStudyMaterialWorkOnALibraryOutsideReadText holds one material job to a
// block budget when the word's occurrences lie outside Read text (#3441). An
// unread Library Book quotes nothing, so the job reads the word's whole
// concordance before it decides the word waits for reading. The learner has
// read a long Book, so the word's Encounter history is a real read.
//
// It seeds its own library rather than the evidence-scale fixture. That
// fixture's Books are each one 100,000-sentence unit, and on it a single
// whole-lookup Encounter read (ListReadSpanEncounterOccurrences) measured about
// 650 million blocks, so it would measure that query's plan, not this job's
// number of reads.
//
// Unlike the other scale-work budgets, this one is not three times the
// measured value. The learner read the whole Book in one piece, so the one
// Encounter read probes the tokens of all its 5,000 sentences, about 15,500
// blocks (#3451); reading the whole-lookup Encounter history once per
// concordance page would read it 16 times. The budget sits well below that.
// The call count is the exact guard; the budget catches other growth.
func TestStudyMaterialWorkOnALibraryOutsideReadText(t *testing.T) {
	t.Parallel()
	// The learner has read readWords words a hundred times each.
	const readWords = 50
	s := newScaleWorkStudyHarness(t)
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor("baum")}))
	read := make([]testutil.CorpusWord, 0, readWords)
	for index := range readWords {
		read = append(read, testutil.CorpusWord{Lemma: fmt.Sprintf("gelesen%c%c", 'a'+index%26, 'a'+index/26), UPOS: "NOUN", Occurrences: 100})
	}
	s.readWholeBook(t, s.seedBook("reading", read...))
	s.clearBookReadText(t, s.seedBook("library", testutil.CorpusWord{Lemma: "baum", UPOS: "NOUN", Occurrences: 400}))

	// No River client runs, so planning reserves the word and its job waits
	// for the measured call below to run it.
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	var material string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT id::text FROM study_material WHERE owner_id=$1 AND canonical_lemma='baum'`, s.owner.ID).Scan(&material))
	worker := &study.MaterialWorker{
		Store:    s.store,
		Enricher: enrichment.NewService(enrichment.Config{ExternalEnabled: true, UserOptIn: true, MaxAttempts: 1}, s.provider),
	}
	job := &river.Job[study.PrepareMaterialArgs]{Args: study.PrepareMaterialArgs{OwnerID: s.owner.ID, MaterialID: material}}

	var workErr error
	work := testutil.MeasureDatabaseWork(t, s.ctx, s.store.Pool(), func() { workErr = worker.Work(s.ctx, job) })
	require.NoError(t, workErr)

	t.Run("every sentence of the word lies outside Read text, so it waits for reading", func(t *testing.T) {
		var waiting bool
		require.NoError(t, s.store.Pool().QueryRow(s.ctx,
			`SELECT state='pending' AND reading_evidence_fingerprint IS NOT NULL FROM study_material WHERE id=$1`, material).Scan(&waiting))
		require.True(t, waiting)
	})
	t.Run("the job reads the word's whole concordance, page by page", func(t *testing.T) {
		require.GreaterOrEqual(t, statementCalls(work, "ListVocabularyConcordance"), int64(16))
	})
	t.Run("the job reads the word's Encounter history once, however many pages it reads", func(t *testing.T) {
		require.Equal(t, int64(1), statementCalls(work, "ListReadSpanEncounterOccurrences"))
	})
	t.Run("the job stays within its work budget", func(t *testing.T) {
		// measured 31,757 blocks, 15,501 of them the one Encounter read
		work.RequireWithin(t, "one material job outside Read text", 50_000)
	})
}

// statementCalls is how many times the measured call ran the named sqlc query.
func statementCalls(work testutil.DatabaseWork, name string) int64 {
	var calls int64
	for _, statement := range work.Statements {
		if strings.Contains(statement.Query, "-- name: "+name+" ") {
			calls += statement.Calls
		}
	}
	return calls
}
