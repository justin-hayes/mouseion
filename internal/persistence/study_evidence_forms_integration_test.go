//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestStudyEvidenceFormsReadsEveryShownFormInTheLanguage holds the
// language-wide set the evidence page and Review-context preparation share: the
// material target a graded review or Already-known answer displayed (superseded
// material included), and the form a used Review context showed, for the
// language only.
func TestStudyEvidenceFormsReadsEveryShownFormInTheLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-shown-forms")
	require.NoError(t, err)
	now := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)

	material := func(language, lemma, target, supersededAt string) string {
		var id string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material (owner_id, language, canonical_lemma, upos, lexical_discriminator, state, target_word, superseded_at)
VALUES ($1, $2, $3, 'NOUN', '', 'pending', $4, NULLIF($5, '')::timestamptz)
RETURNING id::text`, owner.ID, language, lemma, target, supersededAt).Scan(&id))
		return id
	}
	progress := func(language, lemma, materialID string) string {
		var id string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	material_id, introduced_at, learned_meaning, state, due, scheduled_days, reps)
VALUES ($1, 'word', $2, $3, 'NOUN', '', $4, now(), 'a meaning', 'learning', now(), 0, 0)
RETURNING id::text`, owner.ID, language, lemma, materialID).Scan(&id))
		return id
	}
	review := func(progressID, materialID, contextKind, contextID string, at time.Time) {
		_, err := store.Pool().Exec(ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
VALUES ($1, $2, $3, 'got-it', $4, CURRENT_DATE, '{}'::jsonb, '{}'::jsonb, NULLIF($5, ''), NULLIF($6, '')::uuid)`,
			owner.ID, progressID, materialID, at, contextKind, contextID)
		require.NoError(t, err)
	}

	// A graded review shows the word's material target, and a later review
	// shows a target from material since superseded.
	hausMaterial := material("de", "haus", "Haus", "")
	hausProgress := progress("de", "haus", hausMaterial)
	review(hausProgress, hausMaterial, "", "", now)
	superseded := material("de", "haus", "Häusern", now.Add(time.Minute).Format(time.RFC3339))
	review(hausProgress, superseded, "", "", now.Add(2*time.Minute))

	// An Already-known answer shows its material target too.
	knownMaterial := material("de", "haus", "Gehäuse", now.Add(time.Minute).Format(time.RFC3339))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	progress_id, material_id, source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'haus', 'NOUN', '', $2, $3, 'introduction', $4, CURRENT_DATE)`,
		owner.ID, hausProgress, knownMaterial, now.Add(3*time.Minute))
	require.NoError(t, err)

	// A used Review context shows its own written form.
	var contextID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, ranking_step)
VALUES ($1, $2, 'agrees', 'same-meaning', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Die Häuser stehen.', 'Haus', 'a house', 'The houses stand.', 'Häuser', 1)
RETURNING id::text`, owner.ID, hausProgress).Scan(&contextID))
	review(hausProgress, hausMaterial, "review-context", contextID, now.Add(4*time.Minute))

	// A context no review showed is no shown form.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, ranking_step)
VALUES ($1, $2, 'agrees', 'same-meaning', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Die Häuser stehen.', 'Haus', 'a house', 'The houses stand.', 'Büchern', 2)`,
		owner.ID, hausProgress)
	require.NoError(t, err)

	// Another language's word contributes nothing to the German set.
	otherMaterial := material("it", "libro", "libro", "")
	otherProgress := progress("it", "libro", otherMaterial)
	review(otherProgress, otherMaterial, "", "", now)

	forms, err := store.StudyEvidenceForms(ctx, owner.ID, "de")
	require.NoError(t, err)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	for _, surface := range []string{"Haus", "Häusern", "Gehäuse", "Häuser"} {
		require.True(t, forms.Shown(haus, surface, now.Add(10*time.Minute)), "the shown set holds %q", surface)
	}
	require.True(t, forms[haus]["haus"].Equal(now), "a form keeps the moment it was first shown")
	require.False(t, forms.Shown(haus, "Bücher", now.Add(10*time.Minute)), "a form Study never showed is not in the set")
	require.False(t, forms.Shown(haus, "Büchern", now.Add(10*time.Minute)), "a context a review did not show contributes no form")
	require.Empty(t, forms.Surfaces(domain.WordItem("it", "libro", "NOUN", "")), "another language's forms are not read")
}
