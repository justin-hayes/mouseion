//go:build integration

package persistence

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study state filter of a Book's word list is a real filter: it keeps only
// the words in that state before paging, so Total counts them, and it never
// changes the scoped inventory or the evidence revision.
func TestVocabularyBrowseFiltersByStudyStateBeforePaging(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "state-filter-alice")
	require.NoError(t, err)
	book, source := createConcordanceBook(t, ctx, store, alice.ID, "State filter", "state-filter", []domain.ExtractedUnit{
		concordanceUnit(0, "states", "Haus Heim Hof Hut Baum", 0, 22),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: "epub-unit-v1:0:states", Ordinal: 0, Text: "Haus Heim Hof Hut Baum", Start: 0, End: 22,
		Tokens: []concordanceToken{
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Start: 0, End: 4},
			{Surface: "Heim", Lemma: "heim", Upos: "NOUN", Start: 5, End: 9},
			{Surface: "Hof", Lemma: "hof", Upos: "NOUN", Start: 10, End: 13},
			{Surface: "Hut", Lemma: "hut", Upos: "NOUN", Start: 14, End: 17},
			{Surface: "Baum", Lemma: "baum", Upos: "NOUN", Start: 18, End: 22},
		},
	}})
	// haus is Mature, heim in study, hof discarded, hut not yet introduced and
	// baum Marked known.
	seedCoverageStudyWord(t, ctx, store, alice.ID, "de", "haus", "NOUN", true)
	seedCoverageStudyWord(t, ctx, store, alice.ID, "de", "heim", "NOUN", false)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at) VALUES ($1,'de','hof','NOUN',now())`, alice.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at, disposition) VALUES ($1,'word','de','baum','NOUN',now(),'marked_known')`, alice.ID)
	require.NoError(t, err)
	buildBrowseProjectionsForOwner(t, ctx, store, alice.ID)

	list := func(state domain.VocabularyStudyState, prefix string) domain.VocabularyBrowsePage {
		page, err := store.ListVocabularyBrowsePage(ctx, alice.ID, "de", domain.VocabularyBrowseQuery{
			CurrentBookID: book.ID, ReadingBookID: book.ID, Sort: "occurrences", Page: 1, Prefix: prefix, StudyState: state,
		})
		require.NoError(t, err)
		return page
	}
	lemmas := func(page domain.VocabularyBrowsePage) []string {
		var out []string
		for _, row := range page.Rows {
			out = append(out, row.CanonicalLemma)
		}
		return out
	}

	all := list("", "")
	assert.Equal(t, int64(5), all.Total)
	for state, want := range map[domain.VocabularyStudyState]string{
		domain.VocabularyStudyMature:        "haus",
		domain.VocabularyStudyInStudy:       "heim",
		domain.VocabularyStudyDiscarded:     "hof",
		domain.VocabularyStudyNotIntroduced: "hut",
		domain.VocabularyStudyMarkedKnown:   "baum",
	} {
		page := list(state, "")
		assert.Equal(t, []string{want}, lemmas(page), state)
		assert.Equal(t, int64(1), page.Total, "Total counts only the kept words: %s", state)
		assert.Equal(t, all.ScopedInventoryTotal, page.ScopedInventoryTotal, "the filter leaves the Book's inventory alone: %s", state)
		assert.Equal(t, all.CorpusRevision, page.CorpusRevision, "the filter is not evidence: %s", state)
	}

	assert.Empty(t, lemmas(list(domain.VocabularyStudyMature, "he")), "prefix and state combine")
	assert.Equal(t, []string{"heim"}, lemmas(list(domain.VocabularyStudyInStudy, "he")))
	assert.Equal(t, int64(5), list("unknown", "").Total, "an unknown state filters nothing")
}
