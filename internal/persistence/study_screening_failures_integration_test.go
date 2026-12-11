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
// page's transaction: a broken eligibility read, and a first-review load that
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
	t.Run("the first-review load fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_review_log CASCADE`)
		require.NoError(t, err)
		_, err = store.RecordStudyScreeningPage(ctx, owner, "de", answer())
		require.Error(t, err)
	})
}

// TestScreeningEligibleCandidatesReportsStorageFailures holds each learner-state
// read the write's eligibility check makes: progress, open reports and
// discards.
func TestScreeningEligibleCandidatesReportsStorageFailures(t *testing.T) {
	t.Parallel()
	t.Run("the progress read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		_, err := store.Pool().Exec(ctx, `DROP TABLE study_material CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
	t.Run("the open-report read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		held, heldMaterial := overviewWord(t, ctx, store, owner, "de", "heldwort", string(domain.StudyStateReview), time.Now().UTC(), nil)
		overviewReport(t, ctx, store, owner, held, heldMaterial, domain.StudyReportWrongWord, time.Now().UTC())
		// ListStudyProgress reads only named study_report columns; SELECT *
		// is what the report list needs, so dropping the id makes only that
		// query fail.
		_, err := store.Pool().Exec(ctx, `ALTER TABLE study_report DROP COLUMN id CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
	t.Run("the discard read fails", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		// ListStudyProgress reads study_discard's identity columns, never its
		// id; the discard list orders by it.
		_, err := store.Pool().Exec(ctx, `ALTER TABLE study_discard DROP COLUMN id CASCADE`)
		require.NoError(t, err)
		_, err = store.screeningEligibleCandidates(ctx, owner, "de")
		require.Error(t, err)
	})
	t.Run("a held word is read", func(t *testing.T) {
		t.Parallel()
		ctx, store, owner := newScreeningFailureStore(t)
		held, heldMaterial := overviewWord(t, ctx, store, owner, "de", "heldwort", string(domain.StudyStateReview), time.Now().UTC(), nil)
		overviewReport(t, ctx, store, owner, held, heldMaterial, domain.StudyReportWrongWord, time.Now().UTC())
		candidates, err := store.screeningEligibleCandidates(ctx, owner, "de")
		require.NoError(t, err)
		for _, candidate := range candidates {
			assert.NotEqual(t, "heldwort", candidate.CanonicalLemma, "a held word is not eligible")
		}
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
