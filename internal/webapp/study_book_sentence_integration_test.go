//go:build integration

package webapp

import (
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
	"github.com/stretchr/testify/require"
)

// seedBookSentence gives the learner an analyzed German Book whose analysis
// holds word once, in sentence.
func (s *studyHarness) seedBookSentence(key string, word testutil.CorpusWord, sentence testutil.SeededSentence) domain.Book {
	s.t.Helper()
	book, source, corpus := seedAnalyzedBookIn(s.t, s.ctx, s.store, "de", s.owner.ID, key, "Study "+key,
		[]domain.LemmaOccurrence{{Language: "de", CanonicalLemma: word.Lemma, UPOS: word.UPOS, OccurrenceCount: 1}})
	var runID string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, s.owner.ID, book.ID).Scan(&runID))
	testutil.SeedCorpusSentence(s.t, s.ctx, s.store.Pool(), s.owner.ID, corpus.ID, "de", runID, domain.EPUBUnitID(0, key), 0, 0, sentence)
	tx, err := s.store.Pool().Begin(s.ctx)
	require.NoError(s.t, err)
	// Rolled back when an assertion aborts before the commit; a no-op after it.
	testutil.Cleanup(s.t, "transaction", func() error { return txcleanup.Rollback(s.ctx, tx) })
	require.NoError(s.t, persistence.BuildVocabularyBrowseCountsTx(s.ctx, tx, s.owner.ID, book.ID, source.ID, runID, corpus.ID, "de"))
	require.NoError(s.t, tx.Commit(s.ctx))
	s.seedWholeBookReadText(s.t, book.ID, runID, corpus.ID, domain.EPUBUnitID(0, key))
	return book
}
