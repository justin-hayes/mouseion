//go:build integration

package webapp

import (
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyScaleIdentities is the number of vocabulary identities added to the
// learner's Book: about a deployed library's inventory (a 552,000-token library
// holds well over a hundred thousand identities across its Books).
const studyScaleIdentities = 250000

// inflateLibrary adds identities to the learner's analyzed Book that rank after
// every word the test prepares, then plans against fresh statistics as a
// deployed database has.
func (s *studyHarness) inflateLibrary(n int) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `
INSERT INTO vocabulary_browse_counts(owner_id,book_id,language,analysis_run_id,corpus_id,canonical_lemma,upos,occurrence_count,lexical_discriminator)
SELECT b.owner_id,b.book_id,b.language,b.analysis_run_id,b.corpus_id,'zz'||lpad(g::text,7,'0'),(ARRAY['NOUN','VERB','ADJ','ADV'])[g%4+1],1,''
  FROM generate_series(1,$2::int) g
 CROSS JOIN (SELECT owner_id,book_id,language,analysis_run_id,corpus_id FROM vocabulary_browse_counts WHERE owner_id=$1 LIMIT 1) b`, s.owner.ID, n)
	require.NoError(s.t, err)
	_, err = s.store.Pool().Exec(s.ctx, `ANALYZE vocabulary_browse_counts`)
	require.NoError(s.t, err)
}

// settle opens the page until the preparation it enqueues is done, so a timed
// request does not compete with the jobs of an earlier one.
func (s *studyHarness) settle() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(s.t, 60*time.Second, "preparation to settle", func() (bool, string) {
		return s.counts().Preparing == 0, "words are still being prepared"
	})
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	testutil.Eventually(s.t, 60*time.Second, "preparation to settle", func() (bool, string) {
		return s.counts().Preparing == 0, "words are still being prepared"
	})
}
