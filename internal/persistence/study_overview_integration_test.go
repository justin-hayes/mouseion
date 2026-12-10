//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// overviewWord puts one word in study with ready material, in the scheduling
// state, due time and last answer the Study overview's reads take. It returns
// the progress and material identities, which a report names.
func overviewWord(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, lemma, state string, due time.Time, lastReview *time.Time) (progressID, materialID string) {
	t.Helper()
	materialID, created, err := store.ReserveStudyMaterial(ctx, owner, domain.WordItem(language, lemma, "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner, materialID, domain.StudyMaterialReadyContent{
		BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
		SentenceOrdinal: 1, TokenOrdinal: 1, Sentence: "Das Haus steht.", TargetWord: "Haus",
		Gloss: "house", SentenceTranslation: "The house stands.", SentenceTranslationTargets: []string{"house"},
	}))
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES ($1, $2, $3, 'NOUN', $4, $5, 'seeded', $6, $7, 5, 5, 1, 1, $8)
RETURNING id::text`, owner, language, lemma, materialID, due.Add(-72*time.Hour), state, due, lastReview).Scan(&progressID))
	return progressID, materialID
}

// overviewReport opens a Study report on an overview word, as the report
// handler does.
func overviewReport(t *testing.T, ctx context.Context, store *PostgresStore, owner, progressID, materialID string, kind domain.StudyReportKind, at time.Time) {
	t.Helper()
	_, err := store.CreateStudyReport(ctx, owner, domain.StudyReportRecord{
		ProgressID: progressID, MaterialID: materialID, ExpectedReps: 1, Kind: kind, CreatedAt: at,
	})
	require.NoError(t, err)
}

// The grouped due count is domain.StudyCountsToday as one count per language:
// a review due before the next Study day and not answered since this one, or a
// relearning word; never a word that is new, learning, withdrawn, awaiting
// material, held by an open Wrong-word report or whose context was reported
// this Study day.
func TestCountStudyReviewsDueByLanguageCountsEachLanguageByTodaysRule(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-overview-due")
	require.NoError(t, err)

	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	dayStart, nextDay := domain.StudyDayStart(now), domain.NextStudyDayStart(now)
	answeredToday, answeredEarlier := dayStart.Add(2*time.Hour), dayStart.Add(-2*time.Hour)
	seed := func(language, lemma, state string, due time.Time, lastReview *time.Time) (string, string) {
		return overviewWord(t, ctx, store, owner.ID, language, lemma, state, due, lastReview)
	}

	seed("de", "due-this-day", string(domain.StudyStateReview), nextDay.Add(-time.Second), nil)
	seed("de", "due-next-day", string(domain.StudyStateReview), nextDay, nil)
	seed("de", "answered-today", string(domain.StudyStateReview), now, &answeredToday)
	seed("de", "answered-earlier", string(domain.StudyStateReview), now, &answeredEarlier)
	seed("de", "again-late", string(domain.StudyStateRelearning), nextDay.Add(72*time.Hour), &answeredEarlier)
	seed("de", "fresh", string(domain.StudyStateNew), now, nil)
	seed("de", "stepping", string(domain.StudyStateLearning), now, &answeredEarlier)
	withdrawn, _ := seed("de", "withdrawn", string(domain.StudyStateReview), now, nil)
	_, err = store.Pool().Exec(ctx, `UPDATE study_progress SET withdrawn_at = now() WHERE id = $1`, withdrawn)
	require.NoError(t, err)
	_, supersededMaterial := seed("de", "superseded", string(domain.StudyStateReview), now, nil)
	_, err = store.Pool().Exec(ctx, `UPDATE study_material SET superseded_at = now() WHERE id = $1`, supersededMaterial)
	require.NoError(t, err)
	seed("it", "casa", string(domain.StudyStateReview), now, nil)

	held, heldMaterial := seed("de", "held", string(domain.StudyStateReview), now, nil)
	overviewReport(t, ctx, store, owner.ID, held, heldMaterial, domain.StudyReportWrongWord, now)
	reported, reportedMaterial := seed("de", "reported", string(domain.StudyStateReview), now, nil)
	overviewReport(t, ctx, store, owner.ID, reported, reportedMaterial, domain.StudyReportUnsuitableContext, now)

	due, err := store.CountStudyReviewsDueByLanguage(ctx, owner.ID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 3, "it": 1}, due,
		"only the due-this-day, answered-earlier and relearning German words count")

	german, err := store.CountStudyReviewsDue(ctx, owner.ID, "de", now)
	require.NoError(t, err)
	assert.Equal(t, 3, german, "the per-language read agrees with the grouped one")
	french, err := store.CountStudyReviewsDue(ctx, owner.ID, "fr", now)
	require.NoError(t, err)
	assert.Zero(t, french, "a language with nothing due is absent from the grouped read and counts zero")
}

// The batch ledger is the queried Study day's own: yesterday's batches never
// count against today's, and another language's ledger is not this one's.
func TestStudyBatchLedgerCountsOnlyTheQueriedStudyDay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-overview-ledger")
	require.NoError(t, err)

	require.NoError(t, store.RecordStudyBatchOffer(ctx, owner.ID, "de", "2026-11-25", 2))

	today, err := store.StudyBatchLedger(ctx, owner.ID, "de", "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25", Offered: 2}, today)

	yesterday, err := store.StudyBatchLedger(ctx, owner.ID, "de", "2026-11-24")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-24"}, yesterday, "yesterday's batches do not count against today")

	anotherLanguage, err := store.StudyBatchLedger(ctx, owner.ID, "it", "2026-11-25")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyBatchLedger{StudyDay: "2026-11-25"}, anotherLanguage, "another language's ledger is not this one's")
}
