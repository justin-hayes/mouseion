//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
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
	testutil.Cleanup(t, "corpus lock rollback", func() error { return txcleanup.Rollback(context.Background(), lock) })
	_, err = lock.Exec(ctx, `LOCK TABLE corpus_tokens IN ACCESS EXCLUSIVE MODE`)
	require.NoError(t, err)

	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	again, err := store.EnsureStudyDayPlan(bounded, owner.ID, "de", now.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, plan.ID, again.ID)
	assert.Empty(t, again.Items)
}

// First-plan creation takes the same per-learner-and-language serialization as
// New words a day and Study status writes, so a downgrade committing alongside
// it cannot leave a plan holding cards planned under the old setting, even
// before any setting row exists (ADR 0193 A1, A4).
func TestFirstPlanCreationSerializesWithSettingDowngrade(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name        string
		user        string
		suffix      string
		seedSetting bool
	}{
		{name: "existing setting row", user: "plan-downgrade-row", suffix: "row", seedSetting: true},
		{name: "no setting row yet", user: "plan-downgrade-none", suffix: "none", seedSetting: false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
			owner, err := store.CreateUser(ctx, tc.user)
			require.NoError(t, err)
			now := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
			seedPlanLockReadyWord(t, ctx, store, owner.ID, tc.suffix, now)
			if tc.seedSetting {
				require.NoError(t, store.SetStudyNewWordsPerDay(ctx, owner.ID, "de", 10, now))
			}

			// Hold the downgrade in an open transaction; first-plan creation must
			// wait for it before reading the setting.
			downgrade, err := store.Pool().Begin(ctx)
			require.NoError(t, err)
			testutil.Cleanup(t, "downgrade transaction rollback", func() error { return txcleanup.Rollback(context.Background(), downgrade) })
			_, err = store.changeStudyNewWordsPerDayTx(ctx, sqlcgen.New(downgrade), downgrade, owner.ID, "de", 0, now)
			require.NoError(t, err)

			type planResult struct {
				plan domain.StudyDayPlan
				err  error
			}
			done := make(chan planResult, 1)
			go func() {
				plan, err := store.EnsureStudyDayPlan(ctx, owner.ID, "de", now)
				done <- planResult{plan: plan, err: err}
			}()
			require.Eventually(t, func() bool {
				var waiting bool
				if err := store.Pool().QueryRow(ctx, `SELECT EXISTS(
					SELECT 1 FROM pg_stat_activity
					 WHERE datname = current_database()
					   AND wait_event_type = 'Lock' AND wait_event = 'advisory')`).Scan(&waiting); err != nil {
					return false
				}
				return waiting
			}, 5*time.Second, 10*time.Millisecond, "first-plan creation waits on the setting serialization")

			require.NoError(t, downgrade.Commit(ctx))
			select {
			case result := <-done:
				require.NoError(t, result.err)
				assert.Empty(t, result.plan.Items, "the downgraded setting applies to the first plan")
				assert.False(t, result.plan.Finished())
			case <-time.After(5 * time.Second):
				t.Fatal("first-plan creation did not finish after the downgrade committed")
			}
		})
	}
}

// seedPlanLockReadyWord seeds one analyzed Book, its Read text, Browse counts
// and ready new-word material for haus, so first-plan creation has one new word
// to plan under the old setting.
func seedPlanLockReadyWord(t *testing.T, ctx context.Context, store *PostgresStore, owner, suffix string, now time.Time) {
	t.Helper()
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"haus": 5}
		}
		return nil
	})
	const sentence = "Das Haus steht."
	unit := concordanceUnit(0, "chapter", sentence, 0, uint64(len(sentence)))
	reading := newUpcomingBook(t, ctx, store, owner, "planlock"+suffix, "", []domain.ExtractedUnit{unit},
		[]concordanceSentence{{
			UnitID: unit.ID, Ordinal: 0, Text: sentence, Start: 0, End: int64(len(sentence)),
			Tokens: []concordanceToken{
				{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
				{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Head: 1, Start: 4, End: 8},
				{Surface: "steht", Lemma: "stehen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
			},
		}})
	_, err := store.Pool().Exec(ctx, `
INSERT INTO vocabulary_browse_counts(owner_id, book_id, language, analysis_run_id, corpus_id, canonical_lemma, upos, occurrence_count, lexical_discriminator)
VALUES ($1, $2, 'de', $3, $4, 'haus', 'NOUN', 1, '')`,
		owner, reading.book.ID, reading.runID, reading.corpus)
	require.NoError(t, err)
	unitID, start, end := reading.sentenceBounds(t, 0)
	reading.placeReadSpan(t, unitID, start, end, 30, now.Add(-time.Hour))
	materialID, created, err := store.ReserveStudyMaterial(ctx, owner, domain.WordItem("de", "haus", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner, materialID, domain.StudyMaterialReadyContent{
		BookID: reading.book.ID, AnalysisRunID: reading.runID, CorpusID: reading.corpus,
		SentenceOrdinal: 0, TokenOrdinal: 1, Sentence: sentence, TargetWord: "Haus",
		Gloss: "house", SentenceTranslation: "The house stands.", SentenceTranslationTargets: []string{"house"},
	}))
}
