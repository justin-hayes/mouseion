//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedStudyDueWord puts one word in Study with the given scheduling state, due
// time and last answer (nil for none), and returns its progress and material
// IDs. An Idiom carries no part of speech.
func seedStudyDueWord(t *testing.T, ctx context.Context, store *PostgresStore, owner, language, lemma, kind, state string, due time.Time, lastReview *time.Time) (progressID, materialID string) {
	t.Helper()
	upos := "NOUN"
	if kind == "idiom" {
		upos = ""
	}
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, state, omission_reason)
VALUES ($1, $2, $3, $4, $5, '', 'unpreparable', 'sentence-quality')
RETURNING id::text`, owner, kind, language, lemma, upos).Scan(&materialID))
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES ($1, $2, $3, $4, $5, '', $6, $7, 'seeded', $8, $9, 5, 5, 1, 1, $10)
RETURNING id::text`, owner, kind, language, lemma, upos, materialID, due.Add(-72*time.Hour), state, due, lastReview).Scan(&progressID))
	return progressID, materialID
}

// studyDueCount reads the chip's grouped count at now.
func studyDueCount(t *testing.T, ctx context.Context, store *PostgresStore, owner string, now time.Time) map[string]int {
	t.Helper()
	due, err := store.CountStudyReviewsDueByLanguage(ctx, owner, now)
	require.NoError(t, err)
	return due
}

// The chip's grouped count is the Study finish line in SQL: the reviews due on
// the Study day containing now, per language, leaving out a word answered
// since the day started, a withdrawn one, one whose material a correction
// superseded, a held one, a Discarded one, and one whose context was reported
// since the day started. The next Study day counts what yesterday's exclusions
// hid. Only languages with a due word appear, so the chip stays absent at zero.
func TestStudyDueCountIsTheFinishLinePerLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-due")
	require.NoError(t, err)

	dayStart := time.Date(2026, 11, 26, 5, 0, 0, 0, domain.StudyLocation())
	now := dayStart.Add(4 * time.Hour)
	nextDayStart := time.Date(2026, 11, 27, 5, 0, 0, 0, domain.StudyLocation())
	earlier := time.Date(2026, 11, 25, 22, 0, 0, 0, domain.StudyLocation())

	// The two reviews already due at the start of the day.
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "base-a", "word", "review", time.Date(2026, 11, 25, 20, 0, 0, 0, domain.StudyLocation()), &earlier)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "base-b", "word", "review", dayStart.Add(3*time.Hour), &earlier)
	// The boundary: due just before the next Study day starts counts, at it
	// waits for that day.
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "edge-in", "word", "review", nextDayStart.Add(-time.Second), &earlier)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "edge-out", "word", "review", nextDayStart, &earlier)
	// Answered today is not due again today; answered before today is.
	answeredToday := time.Date(2026, 11, 26, 7, 0, 0, 0, domain.StudyLocation())
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "answered-today", "word", "review", dayStart.Add(2*time.Hour), &answeredToday)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "answered-before", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	// A relearning word counts whatever its due time; a new or learning one
	// never does.
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "again-late", "word", "relearning", nextDayStart.Add(96*time.Hour), &earlier)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "fresh", "word", "new", dayStart.Add(2*time.Hour), nil)
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "stepping", "word", "learning", dayStart.Add(2*time.Hour), &earlier)
	// An Idiom review counts like a word.
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "auf einmal", "idiom", "review", dayStart.Add(2*time.Hour), &earlier)
	// Withdrawn by a correction: never counted.
	withdrawn, _ := seedStudyDueWord(t, ctx, store, owner.ID, "de", "withdrawn", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `UPDATE study_progress SET withdrawn_at=now() WHERE id=$1`, withdrawn)
	require.NoError(t, err)
	// Its material superseded by a correction: the word awaits new material.
	_, superseded := seedStudyDueWord(t, ctx, store, owner.ID, "de", "superseded", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `UPDATE study_material SET superseded_at=now() WHERE id=$1`, superseded)
	require.NoError(t, err)
	// Held by an open Wrong-word report.
	held, heldMaterial := seedStudyDueWord(t, ctx, store, owner.ID, "de", "held", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_report (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, kind, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, created_at)
VALUES ($1, 'word', 'de', 'held', 'NOUN', '', $2, $3, 'wrong_word', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus steht.', 'Haus', 'house', 'The house stands.', now())`, owner.ID, held, heldMaterial)
	require.NoError(t, err)
	// Discarded by the learner.
	seedStudyDueWord(t, ctx, store, owner.ID, "de", "discarded", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, discarded_at) VALUES ($1, 'word', 'de', 'discarded', 'NOUN', '', now())`, owner.ID)
	require.NoError(t, err)
	// A context reported during this Study day hides the word; one reported
	// before it does not.
	reported, reportedMaterial := seedStudyDueWord(t, ctx, store, owner.ID, "de", "reported", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_report (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, kind, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, created_at)
VALUES ($1, 'word', 'de', 'reported', 'NOUN', '', $2, $3, 'unsuitable_context', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus steht.', 'Haus', 'house', 'The house stands.', $4)`, owner.ID, reported, reportedMaterial, dayStart.Add(time.Hour))
	require.NoError(t, err)
	contextBefore, contextBeforeMaterial := seedStudyDueWord(t, ctx, store, owner.ID, "de", "context-before", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_report (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, kind, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, created_at)
VALUES ($1, 'word', 'de', 'context-before', 'NOUN', '', $2, $3, 'unsuitable_context', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Das Haus steht.', 'Haus', 'house', 'The house stands.', $4)`, owner.ID, contextBefore, contextBeforeMaterial, earlier)
	require.NoError(t, err)
	// Another language's due word is its own count; a language with only a
	// future review is left out.
	seedStudyDueWord(t, ctx, store, owner.ID, "it", "casa", "word", "review", dayStart.Add(2*time.Hour), &earlier)
	seedStudyDueWord(t, ctx, store, owner.ID, "fr", "maison", "word", "review", nextDayStart.Add(24*time.Hour), &earlier)

	assert.Equal(t, map[string]int{"de": 7, "it": 1}, studyDueCount(t, ctx, store, owner.ID, now),
		"the day's reviews, per language; Maintained contexts and the other exclusions leave their words out")

	assert.Equal(t, map[string]int{"de": 10, "it": 1}, studyDueCount(t, ctx, store, owner.ID, nextDayStart.Add(4*time.Hour)),
		"the next Study day counts the boundary word, yesterday's answer, yesterday's report and the now-due word")

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 7, domain.StudyFinishLine(progress, now).Remaining, "the SQL count agrees with the domain rule for the same rows")
	assert.Equal(t, 10, domain.StudyFinishLine(progress, nextDayStart.Add(4*time.Hour)).Remaining,
		"and agrees with it on the next Study day")

	t.Run("the per-language form is the grouped read's figure", func(t *testing.T) {
		t.Parallel()
		count, err := store.CountStudyReviewsDue(ctx, owner.ID, "de", now)
		require.NoError(t, err)
		assert.Equal(t, 7, count)
	})
	t.Run("a failed read is returned", func(t *testing.T) {
		t.Parallel()
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := store.CountStudyReviewsDue(canceled, owner.ID, "de", now)
		require.Error(t, err)
	})
}
