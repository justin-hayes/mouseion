//go:build integration

package webapp

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// studyScaleIdentities is the number of vocabulary identities added to the
// learner's Book: about a deployed library's inventory (a 552,000-token library
// holds well over a hundred thousand identities across its Books).
const studyScaleIdentities = 250000

// studyScaleLibrary returns a database cloned from the template that holds a
// learner with the twelve prepared words and a Book inflated with identities
// vocabulary identities, seeded once per run. The key names the fixture, so
// tests that want the same fixture share one build.
func studyScaleLibrary(t *testing.T, ctx context.Context, identities int) string {
	t.Helper()
	return studyScaleTemplate(t, ctx,
		fmt.Sprintf("Study scale library with twelve prepared words, %d vocabulary identities", identities),
		identities, (*studyHarness).preparedTwelve)
}

// studyReportsScaleLibrary is studyScaleLibrary for the Study reports tests,
// whose fixture holds two prepared words instead of twelve.
func studyReportsScaleLibrary(t *testing.T, ctx context.Context, identities int) string {
	t.Helper()
	return studyScaleTemplate(t, ctx,
		fmt.Sprintf("Study reports scale library with two prepared words, %d vocabulary identities", identities),
		identities, (*studyHarness).prepared)
}

// studyScaleTemplate builds a migrated database, seeds it through prepare, and
// inflates its Library to identities vocabulary identities, then returns a
// clone of the resulting template.
func studyScaleTemplate(t *testing.T, ctx context.Context, key string, identities int, prepare func(*studyHarness)) string {
	t.Helper()
	databaseURL, _ := testutil.PostgresAt(t, ctx, key, func(databaseURL string) error {
		if err := persistence.Migrate(databaseURL); err != nil {
			return err
		}
		return seedStudyScaleLibrary(t, ctx, databaseURL, identities, prepare)
	})
	return databaseURL
}

// seedStudyScaleLibrary builds the scale fixture once per template: the learner
// and its prepared words through the same Study pipeline a test uses, then the
// inflation. The tests that clone it measure their own work, not the seeding.
func seedStudyScaleLibrary(t *testing.T, ctx context.Context, databaseURL string, identities int, prepare func(*studyHarness)) (err error) {
	t.Helper()
	seed := newStudyHarnessAt(t, ctx, databaseURL, studyHarnessOptions{capabilities: readyGerman()})
	// The template cannot be renamed while any session is connected to it. The
	// harness starts no River client, so its pool is the only one.
	defer func() { err = errors.Join(err, seed.store.Close()) }()
	prepare(seed)
	seed.inflateLibrary(identities)
	return nil
}

// inflateLibrary adds identities to a Book that rank after every word a test
// prepares, then plans against fresh statistics as a deployed database has. It
// runs in the scale-library template, once per run.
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

// settle opens the page and prepares the jobs it enqueues, so a timed request
// does not compete with the jobs of an earlier one.
func (s *studyHarness) settle() {
	s.t.Helper()
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	s.prepare("de")
	require.Equal(s.t, http.StatusOK, getAs(s.t, s.h, "/de/study", s.cookies).Code)
	s.prepare("de")
}
