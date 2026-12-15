//go:build integration

package persistence

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// newScreeningFailureStore is a store with one learner's Screening words, in a
// database a test may damage.
func newScreeningFailureStore(t *testing.T) (context.Context, *PostgresStore, string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	t.Cleanup(cancel)
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, _, _, _, _ := seedScreeningWriteBook(t, ctx, store, fmt.Sprintf("f%d", time.Now().UnixNano()))
	return ctx, store, owner
}

// TestListStudyScreeningCandidatesReportsStorageFailures holds each read of the
// Screening candidate list: an identity query that cannot run, an empty
// identity set, a candidate read that cannot run, and a frequency-form read
// that cannot run.
func TestListStudyScreeningCandidatesReportsStorageFailures(t *testing.T) {
	t.Parallel()
	t.Run("the identity query fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE corpus_named_entities CASCADE`)
		require.NoError(t, err)
		_, err = store.ListStudyScreeningCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
	t.Run("no identity is vocabulary evidence", func(t *testing.T) {
		t.Parallel()
		ctx := context.Background()
		store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
		owner, err := store.CreateUser(ctx, "study-screening-det-"+uuid.NewString())
		require.NoError(t, err)
		const text = "Der"
		unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
		book := newUpcomingBook(t, ctx, store, owner.ID, "det", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
			upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
				concordanceToken{Surface: "Der", Lemma: "der", Upos: "DET", Dependency: "det", Start: 0, End: 3}),
		})
		unitID, start, end := book.sentenceBounds(t, 0)
		book.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))

		candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
		require.NoError(t, err)
		assert.Empty(t, candidates, "a determiner is not a vocabulary identity")
	})
	t.Run("the candidate read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE vocabulary_browse_counts CASCADE`)
		require.NoError(t, err)
		_, err = store.ListStudyScreeningCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
	t.Run("the frequency-form read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `ALTER TABLE corpus_tokens RENAME COLUMN surface TO surface_hidden`)
		require.NoError(t, err)
		_, err = store.ListStudyScreeningCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
}

// TestRecordStudyScreeningPageReportsStorageFailures holds each read inside the
// page's transaction: a broken eligibility read, a frequency-form read that
// cannot run on the transaction's one connection, and a first-review load that
// cannot run.
func TestRecordStudyScreeningPageReportsStorageFailures(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	answer := func() domain.StudyScreeningAnswer {
		return domain.StudyScreeningAnswer{
			Words: []domain.StudyItem{domain.WordItem("de", "haus", "NOUN", "")}, AnsweredAt: now,
		}
	}
	t.Run("the eligibility read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_screening_not_yet CASCADE`)
		require.NoError(t, err)
		_, err = store.RecordStudyScreeningPage(ctx, owner, "de", answer())
		require.Error(t, err)
	})
	t.Run("the frequency-form read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `ALTER TABLE corpus_tokens RENAME COLUMN surface TO surface_hidden`)
		require.NoError(t, err)
		_, err = store.RecordStudyScreeningPage(ctx, owner, "de", answer())
		require.ErrorContains(t, err, "list study frequency forms")
	})
	t.Run("the first-review load fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_review_log CASCADE`)
		require.NoError(t, err)
		_, err = store.RecordStudyScreeningPage(ctx, owner, "de", answer())
		require.Error(t, err)
	})
}

// TestRecordStudyScreeningPageRollsBackThePageWhenAWriteFails holds the page's
// one transaction: a write that fails after earlier words claims none of them.
// Each case fails a different insert of the page, Baum's, so the words before
// it were written and must roll back.
func TestRecordStudyScreeningPageRollsBackThePageWhenAWriteFails(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	for _, tc := range []struct {
		table     string
		notYet    bool
		discarded bool
	}{
		{table: "study_material"},
		{table: "study_progress"},
		{table: "study_already_known_event"},
		{table: "study_screening_not_yet", notYet: true},
		{table: "study_discard", discarded: true},
	} {
		t.Run(tc.table, func(t *testing.T) {
			t.Parallel()
			ctx := context.Background()
			store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
			owner, _, _, wiese, baum := seedScreeningWriteBook(t, ctx, store, fmt.Sprintf("%x", uuid.New())[:16])
			// One word already in study and one already discarded, so a rollback
			// that also removed earlier state would fail the assertions below.
			_, err := store.Pool().Exec(ctx, `
WITH m AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason)
  VALUES ($1, 'de', 'hund', 'NOUN', 'unpreparable', 'sentence-quality')
  RETURNING id)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', 'hund', 'NOUN', id, $2, 'seeded', 'review', $3, 5, 5, 1, 1, $2 FROM m`,
				owner, now, now.AddDate(0, 0, 1))
			require.NoError(t, err)
			_, err = store.Pool().Exec(ctx, `
INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'de', 'tisch', 'NOUN', $2)`, owner, now)
			require.NoError(t, err)
			_, err = store.Pool().Exec(ctx, `
CREATE FUNCTION reject_baum_write() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.canonical_lemma = 'baum' THEN RAISE EXCEPTION 'rejected for the test'; END IF;
  RETURN NEW;
END $$;`)
			require.NoError(t, err)
			_, err = store.Pool().Exec(ctx,
				`CREATE TRIGGER reject_baum_write BEFORE INSERT ON `+tc.table+` FOR EACH ROW EXECUTE FUNCTION reject_baum_write();`)
			require.NoError(t, err)

			answer := domain.StudyScreeningAnswer{Words: []domain.StudyItem{wiese, baum}, AnsweredAt: now}
			if tc.notYet {
				answer.NotYet = []domain.StudyItem{baum}
			}
			if tc.discarded {
				answer.Discarded = []domain.StudyItem{baum}
			}
			_, err = store.RecordStudyScreeningPage(ctx, owner, "de", answer)
			require.Error(t, err)

			progress, err := store.ListStudyProgress(ctx, owner, "de")
			require.NoError(t, err)
			require.Len(t, progress, 1, "the existing progress survives the rollback")
			assert.Equal(t, "hund", progress[0].CanonicalLemma)
			events, err := store.ListStudyAlreadyKnownEvents(ctx, owner, "de")
			require.NoError(t, err)
			assert.Empty(t, events)
			var material, answers int
			require.NoError(t, store.Pool().QueryRow(ctx,
				`SELECT count(*) FROM study_material WHERE owner_id=$1`, owner).Scan(&material))
			assert.Equal(t, 1, material, "the existing material survives the rollback")
			require.NoError(t, store.Pool().QueryRow(ctx,
				`SELECT count(*) FROM study_screening_not_yet WHERE owner_id=$1`, owner).Scan(&answers))
			assert.Zero(t, answers, "no Not yet answer remains")
			discards, err := store.ListStudyDiscards(ctx, owner, "de")
			require.NoError(t, err)
			require.Len(t, discards, 1, "the existing discard survives the rollback")
			assert.Equal(t, "tisch", discards[0].CanonicalLemma)
		})
	}
}

// screeningFailureWords is the words newScreeningFailureStore's Read text meets.
var screeningFailureWords = []domain.StudyItem{
	domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", ""),
	domain.WordItem("de", "wiese", "NOUN", ""), domain.WordItem("de", "baum", "NOUN", ""),
}

// TestScreeningEligibleAmongReportsStorageFailures holds each learner-state
// read the write's eligibility check makes: progress, open reports and
// discards.
func TestScreeningEligibleAmongReportsStorageFailures(t *testing.T) {
	t.Parallel()
	t.Run("the progress read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_progress CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleAmong(ctx, owner, "de", screeningFailureWords, time.Now().UTC())
		require.Error(t, err)
	})
	t.Run("the open-report read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		held, heldMaterial := overviewWord(t, ctx, store, owner, "de", "heldwort", string(domain.StudyStateReview), time.Now().UTC(), nil)
		overviewReport(t, ctx, store, owner, held, heldMaterial, domain.StudyReportWrongWord, time.Now().UTC())
		// SELECT * is what the report list needs, so dropping the id makes
		// only that query fail.
		_, err := store.Pool().Exec(ctx, `ALTER TABLE study_report DROP COLUMN id CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleAmong(ctx, owner, "de", screeningFailureWords, time.Now().UTC())
		require.Error(t, err)
	})
	t.Run("the discard read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		// The discard list orders by the id, so dropping it makes only that
		// query fail.
		_, err := store.Pool().Exec(ctx, `ALTER TABLE study_discard DROP COLUMN id CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleAmong(ctx, owner, "de", screeningFailureWords, time.Now().UTC())
		require.Error(t, err)
	})
	t.Run("a held word is read", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		held, heldMaterial := overviewWord(t, ctx, store, owner, "de", "haus", string(domain.StudyStateReview), time.Now().UTC(), nil)
		overviewReport(t, ctx, store, owner, held, heldMaterial, domain.StudyReportWrongWord, time.Now().UTC())
		candidates, err := store.screeningEligibleAmong(ctx, owner, "de", screeningFailureWords, time.Now().UTC())
		require.NoError(t, err)
		eligible := make([]domain.StudyItem, 0, len(candidates))
		for _, candidate := range candidates {
			eligible = append(eligible, candidate.StudyItem)
		}
		assert.Equal(t, screeningFailureWords[1:], eligible, "the held word is not eligible; the rest keep Screening order")
	})
}

// TestScreeningCandidatesAmongReadsOnlyTheAskedWords holds the confirm step's
// identity-scoped read (#3828): a word it was not asked for is absent, nothing
// is read for an Idiom, another language or no language, and each read that
// cannot run fails it.
func TestScreeningCandidatesAmongReadsOnlyTheAskedWords(t *testing.T) {
	t.Parallel()
	t.Run("only the asked words are read", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		hund := screeningFailureWords[1]
		asked := []domain.StudyItem{{Language: "DE", CanonicalLemma: " hund ", UPOS: "noun"}, hund}
		candidates, err := store.screeningCandidatesAmong(ctx, owner, "de", asked)
		require.NoError(t, err)
		require.Len(t, candidates, 1, "a repeated or unnormalized identity is read once")
		assert.Equal(t, hund, candidates[0].StudyItem)
	})
	t.Run("nothing is asked for", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		for name, asked := range map[string][]domain.StudyItem{
			"an Idiom":         {domain.IdiomItem("de", "haus und hof")},
			"another language": {domain.WordItem("it", "casa", "NOUN", "")},
			"no word":          nil,
		} {
			candidates, err := store.screeningCandidatesAmong(ctx, owner, "de", asked)
			require.NoError(t, err, name)
			assert.Empty(t, candidates, name)
		}
		candidates, err := store.screeningCandidatesAmong(ctx, owner, "", screeningFailureWords)
		require.NoError(t, err)
		assert.Empty(t, candidates, "no language reads nothing")
	})
	t.Run("the analyses read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := store.screeningCandidatesAmong(canceled, owner, "de", screeningFailureWords)
		require.ErrorContains(t, err, "read the language's current analyses")
	})
	t.Run("the occurrence query fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_screening_not_yet CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningCandidatesAmong(ctx, owner, "de", screeningFailureWords)
		require.ErrorContains(t, err, "list Screening identities in Read text")
	})
	t.Run("the Read span read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE read_span_placements CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningCandidatesAmong(ctx, owner, "de", screeningFailureWords)
		require.ErrorContains(t, err, "read the placed Read spans of the language's Books")
	})
}

// TestCountStudyScreenedWordsReportsAStorageFailure holds the Study link's
// count error.
func TestCountStudyScreenedWordsReportsAStorageFailure(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store, err := Open(ctx, integrationDatabase(t, ctx))
	require.NoError(t, err)
	require.NoError(t, store.Close())
	_, err = store.CountStudyScreenedWords(ctx, "00000000-0000-0000-0000-000000000000", "de")
	require.Error(t, err)
}
