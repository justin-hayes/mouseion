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

// A word the learner discarded is Discarded in Browse (ADR 0146 §8), whether it
// is held in study or not. The row carries the id Restore addresses, and
// another learner's discard never shows.
func TestVocabularyBrowseShowsDiscardedWordsOfTheOwnerOnly(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "discard-browse-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "discard-browse-bob")
	require.NoError(t, err)
	for _, owner := range []string{alice.ID, bob.ID} {
		_, source := createConcordanceBook(t, ctx, store, owner, "Discards "+owner, "discards-"+owner, []domain.ExtractedUnit{
			concordanceUnit(0, "discards", "Haus Heim", 0, 9),
		})
		insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
			UnitID: "epub-unit-v1:0:discards", Ordinal: 0, Text: "Haus Heim", Start: 0, End: 9,
			Tokens: []concordanceToken{{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 0, End: 4}, {Surface: "Heim", Lemma: "heim", Upos: "NOUN", Start: 5, End: 9}},
		}})
	}
	// Alice's "haus" is Mature and discarded; her "heim" is only discarded.
	seedCoverageStudyWord(t, ctx, store, alice.ID, "de", "haus", "NOUN", true)
	// "heim" is in study but not Mature when it is discarded.
	seedCoverageStudyWord(t, ctx, store, alice.ID, "de", "heim", "NOUN", false)
	for _, lemma := range []string{"haus", "heim"} {
		_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at) VALUES ($1,'de',$2,'NOUN',now())`, alice.ID, lemma)
		require.NoError(t, err)
	}
	buildBrowseProjectionsForOwner(t, ctx, store, alice.ID)
	buildBrowseProjectionsForOwner(t, ctx, store, bob.ID)

	rows := func(owner string) map[string]domain.VocabularyBrowseRow {
		page, err := store.ListVocabularyBrowsePage(ctx, owner, "de", domain.VocabularyBrowseQuery{Page: 1})
		require.NoError(t, err)
		byLemma := map[string]domain.VocabularyBrowseRow{}
		for _, row := range page.Rows {
			byLemma[row.CanonicalLemma] = row
		}
		return byLemma
	}
	aliceRows := rows(alice.ID)
	discards, err := store.ListStudyDiscards(ctx, alice.ID, "de")
	require.NoError(t, err)
	ids := map[string]string{}
	for _, discard := range discards {
		ids[discard.CanonicalLemma] = discard.ID
	}
	for _, lemma := range []string{"haus", "heim"} {
		assert.Equal(t, domain.VocabularyStudyDiscarded, aliceRows[lemma].StudyState, lemma)
		assert.Equal(t, ids[lemma], aliceRows[lemma].DiscardID, lemma)
	}
	for lemma, row := range rows(bob.ID) {
		assert.Equal(t, domain.VocabularyStudyNotIntroduced, row.StudyState, "a discard must not leak to another learner: %s", lemma)
		assert.Empty(t, row.DiscardID)
	}

	require.NoError(t, store.RestoreStudyDiscard(ctx, alice.ID, ids["heim"], time.Now()))
	assert.Equal(t, domain.VocabularyStudyInStudy, rows(alice.ID)["heim"].StudyState)
}

// A Marked known word is held, not Discarded: Browse shows its progress state
// and carries no Restore id (ADR 0206 §11).
func TestVocabularyBrowseShowsAMarkedKnownWordAsItsProgressState(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "marked-known-browse")
	require.NoError(t, err)
	_, source := createConcordanceBook(t, ctx, store, alice.ID, "Marked known", "marked-known", []domain.ExtractedUnit{
		concordanceUnit(0, "marked", "Haus Heim", 0, 9),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: "epub-unit-v1:0:marked", Ordinal: 0, Text: "Haus Heim", Start: 0, End: 9,
		Tokens: []concordanceToken{{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 0, End: 4}, {Surface: "Heim", Lemma: "heim", Upos: "NOUN", Start: 5, End: 9}},
	}})
	seedCoverageStudyWord(t, ctx, store, alice.ID, "de", "haus", "NOUN", true)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at, disposition) VALUES ($1, 'word', 'de', 'haus', 'NOUN', now(), 'marked_known')`, alice.ID)
	require.NoError(t, err)
	buildBrowseProjectionsForOwner(t, ctx, store, alice.ID)

	page, err := store.ListVocabularyBrowsePage(ctx, alice.ID, "de", domain.VocabularyBrowseQuery{Page: 1})
	require.NoError(t, err)
	require.Len(t, page.Rows, 2)
	byLemma := map[string]domain.VocabularyBrowseRow{}
	for _, row := range page.Rows {
		byLemma[row.CanonicalLemma] = row
	}
	assert.Equal(t, domain.VocabularyStudyMature, byLemma["haus"].StudyState)
	assert.Empty(t, byLemma["haus"].DiscardID)
	assert.Equal(t, domain.VocabularyStudyNotIntroduced, byLemma["heim"].StudyState)
}
