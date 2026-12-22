//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyWordsInStudyReadsOnlyTheAskedWords holds the read Book detail's
// Lookups use to leave a too-rare word that is in study unmarked (ADR 0160):
// only the asked identities with this learner's progress in the language come
// back, and an Idiom never does.
func TestStudyWordsInStudyReadsOnlyTheAskedWords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "study-words-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "study-words-bob")
	require.NoError(t, err)

	due := time.Date(2026, 11, 26, 9, 0, 0, 0, domain.StudyLocation())
	seedStudyDueWord(t, ctx, store, alice.ID, "de", "haus", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, alice.ID, "de", "tisch", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, alice.ID, "it", "casa", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, bob.ID, "de", "hund", "word", "review", due, &due)

	inStudy, err := store.StudyWordsInStudy(ctx, alice.ID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "katze", "NOUN", ""),
		domain.WordItem("de", "hund", "NOUN", ""),
		domain.WordItem("it", "casa", "NOUN", ""),
		domain.IdiomItem("de", "ins gras beissen"),
	})
	require.NoError(t, err)

	assert.True(t, inStudy[domain.WordItem("de", "haus", "NOUN", "")],
		"the learner's word in the asked language is in study")
	assert.False(t, inStudy[domain.WordItem("de", "katze", "NOUN", "")],
		"a word with no progress is not in study")
	assert.False(t, inStudy[domain.WordItem("de", "hund", "NOUN", "")],
		"another learner's progress does not count")
	assert.False(t, inStudy[domain.WordItem("it", "casa", "NOUN", "")],
		"another language's progress does not count")
	assert.NotContains(t, inStudy, domain.IdiomItem("de", "ins gras beissen"),
		"an Idiom is no word identity here")
}

// TestListStudyProgressUnderAReusedIndexPlan holds that listing a language
// never casts its empty progress ID to a uuid. A reused generic plan can reach
// the ID through an index, which evaluates the cast before any guard beside it.
// PostgreSQL picks that plan only when one language is a small part of a
// large enough table, so the test seeds one.
func TestListStudyProgressUnderAReusedIndexPlan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	config, err := pgxpool.ParseConfig(integrationDatabase(t, ctx))
	require.NoError(t, err)
	config.ConnConfig.RuntimeParams["plan_cache_mode"] = "force_generic_plan"
	pool, err := pgxpool.NewWithConfig(ctx, config)
	require.NoError(t, err)
	t.Cleanup(pool.Close)
	store := NewStore(pool)
	owner, err := store.CreateUser(ctx, "study-generic-plan")
	require.NoError(t, err)
	due := time.Date(2026, 11, 26, 9, 0, 0, 0, domain.StudyLocation())
	_, materialID := seedStudyDueWord(t, ctx, store, owner.ID, "de", "haus", "word", "review", due, &due)
	_, err = pool.Exec(ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, due)
SELECT $1, (ARRAY['de', 'it', 'el', 'fr', 'la', 'grc', 'es', 'pt', 'nl', 'sv'])[1 + n % 10], 'word' || n, 'NOUN', $2, $3, 'seeded', $3
  FROM generate_series(1, 6000) AS n`, owner.ID, materialID, due)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `ANALYZE study_progress, study_material`)
	require.NoError(t, err)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 601)
	for _, word := range progress {
		require.Equal(t, "de", word.Language)
	}

	one, err := store.GetStudyProgress(ctx, owner.ID, progress[0].ID)
	require.NoError(t, err)
	assert.Equal(t, progress[0].ID, one.ID)
}

// TestListStudyProgressReadsAScreeningAnswerAsMatureAwaitingItsFirstMaterial
// holds ADR 0197 §3: a word answered Already known on a retired Checklist page
// keeps its Mature progress, its first review due on its spread day, its
// Already-known event with source screening, and its superseded placeholder
// waiting for the first Study material prepared from Read text (ADR 0179 §8).
// The real material that replaces the placeholder completes the word without
// marking it corrected.
func TestListStudyProgressReadsAScreeningAnswerAsMatureAwaitingItsFirstMaterial(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-first-material")
	require.NoError(t, err)

	answeredAt := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	due := domain.NextStudyDayStart(answeredAt)
	var placeholderID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, omission_reason, superseded_at)
VALUES($1, 'de', 'haus', 'NOUN', 'unpreparable', 'screening', $2)
RETURNING id::text`, owner.ID, answeredAt).Scan(&placeholderID))
	var progressID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress(owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES($1, 'de', 'haus', 'NOUN', $2, $3, 'haus', 'review', $4, 30, 5, 30, 1, $3)
RETURNING id::text`,
		owner.ID, placeholderID, answeredAt, due).Scan(&progressID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'haus', 'NOUN', '', $2, $3, 'screening', $4, $5)`,
		owner.ID, progressID, placeholderID, answeredAt, domain.StudyDay(answeredAt))
	require.NoError(t, err)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word := progress[0]
	assert.True(t, domain.IsStudyMature(word), "the recorded answer stays Mature")
	assert.True(t, due.Equal(word.Memory.Due), "its first review is due on its spread day")
	assert.True(t, word.Reintroducing, "the placeholder is superseded")
	assert.True(t, word.AwaitingFirstMaterial, "it is the word's first material waiting, not a correction")
	assert.False(t, word.Corrected())
	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	events := facts.Histories[domain.WordItem("de", "haus", "NOUN", "")].AlreadyKnown
	require.Len(t, events, 1, "the evidence query reads the recorded answer")
	assert.True(t, answeredAt.Equal(events[0].At))
	var source, eventProgressID, eventMaterialID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT source, progress_id::text, material_id::text
  FROM study_already_known_event WHERE owner_id=$1 AND language='de'`, owner.ID).Scan(&source, &eventProgressID, &eventMaterialID))
	assert.Equal(t, string(domain.StudyAlreadyKnownScreening), source)
	assert.Equal(t, placeholderID, eventMaterialID)
	assert.Equal(t, progressID, eventProgressID)

	// The material prepared from Read text replaces the placeholder: the word
	// was never corrected, only answered Already known on a Screening page.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
VALUES($1, 'de', 'haus', 'NOUN', 'ready', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Anna ist nicht mit dem Haus.', 'Haus', 'house', 'Anna is not with the house.')`, owner.ID)
	require.NoError(t, err)
	require.NoError(t, store.CompleteStudyReintroductions(ctx, owner.ID, "de", due.Add(time.Hour)))

	progress, err = store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word = progress[0]
	assert.False(t, word.Reintroducing)
	assert.False(t, word.AwaitingFirstMaterial)
	assert.True(t, word.CorrectedAt.IsZero(), "a first material is not a correction")
	assert.False(t, word.Corrected())
}
