//go:build integration

package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestLookupOnAMultiwordTokenListsItsWordsInOrder resolves a plugin Lookup of
// zum in "Er geht zum Haus." stored with zum expanded to zu + dem (which share
// its span), a Lookup of Haus in the same sentence, and the same Lookup of zum
// against an analysis stored without Multiword tokens.
func TestLookupOnAMultiwordTokenListsItsWordsInOrder(t *testing.T) {
	s := newLookupsSetup(t)
	ctx := t.Context()
	book, source, runID := seedTextBook(t, ctx, s.store, s.alice.ID, "lookupmwt", "Er geht zum Haus.")
	pool := s.store.Pool()
	setup := &resolutionSetup{lookupsSetup: s, book: book, source: source, runID: runID}
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		lookupJSON{Digest: lookupsDigest, Word: "zum", Selection: "zum", ContextBefore: "Er geht", ContextAfter: "Haus.", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Er geht zum", ContextAfter: ".", LookedUpAt: 1790000002},
	))
	require.Equal(t, 200, status, body)
	setup.link(t)
	require.NoError(t, s.store.SetBookDisposition(ctx, s.alice.ID, book.ID, domain.BookDispositionToRead))

	t.Run("an analysis without Multiword tokens resolves to the one word", func(t *testing.T) {
		setup.resolve(t)
		item := lookupItem(setup.detail(t), "zum")
		assert.Contains(t, item, `term=zum&amp;upos=NOUN`)
		assert.NotContains(t, item, "data-lookup-multiword")
	})

	// Expand zum (token 2) into zu and dem, which share its span.
	_, err := pool.Exec(ctx, `UPDATE corpus_tokens SET token_ordinal=4 WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='Haus'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE corpus_tokens SET surface='zu', raw_lemma='zu', canonical_lemma='zu', upos='ADP' WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zum'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset)
		SELECT owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,3,'dem','der','der','DET',dependency,head,'{}',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
		SELECT owner_id,analysis_run_id,corpus_id,sentence_ordinal,2,3,'zum',start_offset,end_offset
		  FROM corpus_tokens WHERE analysis_run_id=$1 AND sentence_ordinal=0 AND surface='zu'`, runID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `DELETE FROM lookup_resolutions`)
	require.NoError(t, err)
	setup.resolve(t)
	detail := setup.detail(t)

	t.Run("the Lookup of zum lists zu and dem in order", func(t *testing.T) {
		item := lookupItem(detail, "zum")
		assert.Contains(t, item, "data-lookup-multiword")
		zu, dem := strings.Index(item, ">zu<"), strings.Index(item, ">dem<")
		assert.GreaterOrEqual(t, zu, 0, item)
		assert.Greater(t, dem, zu, "dem follows zu: %s", item)
	})

	t.Run("a Lookup outside any Multiword token behaves as before", func(t *testing.T) {
		item := lookupItem(detail, "Haus")
		assert.Contains(t, item, `term=haus&amp;upos=NOUN`)
		assert.NotContains(t, item, "data-lookup-multiword")
	})
}
