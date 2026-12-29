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

// The grouped plan count is one read across languages of the Study day's plans:
// it counts incomplete entries of every kind, leaves out completed and removed
// entries, and ignores another day's plans and another learner's.
func TestCountIncompleteStudyDayPlanItemsByLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-plan-due-count")
	require.NoError(t, err)

	now := time.Date(2026, 11, 26, 9, 0, 0, 0, time.UTC)
	earlier := now.Add(-48 * time.Hour)
	due := now.Add(-time.Hour)
	for _, seed := range []struct{ language, lemma string }{
		{"de", "haus"}, {"de", "buch"}, {"de", "tisch"}, {"it", "casa"},
	} {
		seedStudyDueWord(t, ctx, store, owner.ID, seed.language, seed.lemma, "word", "review", due, &earlier)
	}

	german, err := store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
	require.NoError(t, err)
	require.Len(t, german.Items, 3)
	italian, err := store.EnsureStudyDayPlan(ctx, owner.ID, "it", now)
	require.NoError(t, err)
	require.Len(t, italian.Items, 1)
	// Another day's plan and an empty today plan are not counted at now.
	_, err = store.EnsureStudyDayPlan(ctx, owner.ID, "de", now.AddDate(0, 0, -1))
	require.NoError(t, err)
	empty, err := store.EnsureStudyDayPlan(ctx, owner.ID, "fr", now)
	require.NoError(t, err)
	assert.Empty(t, empty.Items)

	// Complete one German entry, remove another, and add an incomplete entry of
	// a non-review kind: only the review still left and the new-word count.
	_, err = store.Pool().Exec(ctx, `UPDATE study_day_plan_item SET completed_at=$1 WHERE owner_id=$2 AND id=$3`, now, owner.ID, german.Items[0].ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE study_day_plan_item SET removed_at=$1, removed_reason='setting' WHERE owner_id=$2 AND id=$3`, now, owner.ID, german.Items[1].ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_day_plan_item (owner_id, plan_id, position, kind, item_kind, canonical_lemma, upos, lexical_discriminator)
VALUES ($1, $2, 3, 'new-word', 'word', 'neu', 'NOUN', '')`, owner.ID, german.ID)
	require.NoError(t, err)

	counts, err := store.CountIncompleteStudyDayPlanItemsByLanguage(ctx, owner.ID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"de": 2, "it": 1}, counts)

	// Completing the remaining entries leaves their languages absent.
	_, err = store.Pool().Exec(ctx, `UPDATE study_day_plan_item SET completed_at=$1 WHERE owner_id=$2 AND plan_id=$3`, now, owner.ID, german.ID)
	require.NoError(t, err)
	counts, err = store.CountIncompleteStudyDayPlanItemsByLanguage(ctx, owner.ID, now)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"it": 1}, counts)

	other, err := store.CreateUser(ctx, "study-plan-due-count-other")
	require.NoError(t, err)
	none, err := store.CountIncompleteStudyDayPlanItemsByLanguage(ctx, other.ID, now)
	require.NoError(t, err)
	assert.Empty(t, none, "another learner has no plans to count")

	t.Run("a failed read is returned", func(t *testing.T) {
		t.Parallel()
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := store.CountIncompleteStudyDayPlanItemsByLanguage(canceled, owner.ID, now)
		require.Error(t, err)
	})
}

// TestStudyDayPlanFillReadsNoCorpusWithoutReadyMaterial locks the Corpus and
// checks an empty plan again. Every page ensures the plan for the due chip, so
// a fill that cannot add a word must not read the Corpus (ADR 0193 A4).
func TestStudyDayPlanFillReadsNoCorpusWithoutReadyMaterial(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "plan-fill-corpus")
	require.NoError(t, err)
	now := time.Date(2026, 12, 29, 9, 0, 0, 0, time.UTC)
	plan, err := store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
	require.NoError(t, err)
	require.Empty(t, plan.Items)
	_, reserved, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "haus", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, reserved)

	lock, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	t.Cleanup(func() { assert.NoError(t, lock.Rollback(context.Background())) })
	_, err = lock.Exec(ctx, `LOCK TABLE corpus_tokens IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)

	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	again, err := store.EnsureStudyDayPlan(bounded, owner.ID, "de", now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, plan.ID, again.ID)
	assert.Empty(t, again.Items)
}
