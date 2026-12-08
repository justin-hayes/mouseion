//go:build integration

package persistence

import (
	"context"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestConcordanceSearchesTheCorpus holds that Concordance's library scope is
// the Corpus, every analysed Book of the language whatever its bucket (ADR 0136
// §2, ADR 0167): a Read Book is searched, and so is a To Read Book. The
// Review-context worker draws its candidate contexts from this lookup, so it
// never draws a new context from a Book outside the Corpus.
func TestConcordanceSearchesTheCorpus(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "concordance-corpus")
	require.NoError(t, err)
	books := seedScaleLibrary(t, ctx, store, owner.ID, scaleLibrary{books: 2, units: 1, sentencesPerUnit: 10})
	require.NoError(t, store.MarkBookPreviouslyRead(ctx, owner.ID, books[0]))

	searched := func() map[string]bool {
		found := map[string]bool{}
		for page := 1; ; page++ {
			result, lookupErr := store.ListVocabularyConcordance(ctx, owner.ID, "de", domain.ConcordanceLookup{Term: "der", Match: domain.ConcordanceMatchLemma, Page: page})
			require.NoError(t, lookupErr)
			for _, occurrence := range result.Occurrences {
				found[occurrence.BookID] = true
			}
			if !result.HasNext {
				return found
			}
			require.Less(t, page, 50)
		}
	}
	assert.Equal(t, map[string]bool{books[0]: true, books[1]: true}, searched(), "a Read Book and a To Read Book are in the Corpus")

	evidenced, err := sqlcgen.New(store.Pool()).ConcordanceLemmaEvidenced(ctx, sqlcgen.ConcordanceLemmaEvidencedParams{Owner: owner.ID, Language: "de", Term: "der"})
	require.NoError(t, err)
	assert.True(t, evidenced, "the Books evidence the lemma")
}
