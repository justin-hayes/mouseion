//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAHighlightOverAMultiwordTokenStudiesItsWrittenFormOnce reads the study
// link of Highlights over "Er geht zum Haus." in which zum is expanded to zu +
// dem, which share its span. The Highlight over zum covers the token once: its
// written form is the target surface and its words are the emphasised range.
func TestAHighlightOverAMultiwordTokenStudiesItsWrittenFormOnce(t *testing.T) {
	s := newLookupsSetup(t)
	ctx := t.Context()
	book, source, runID := seedTextBook(t, ctx, s.store, s.alice.ID, "resolution", "Er geht zum Haus.")
	pool := s.store.Pool()
	for _, statement := range []string{
		`UPDATE corpus_tokens SET token_ordinal=4 WHERE analysis_run_id=$1 AND surface='Haus'`,
		`UPDATE corpus_tokens SET surface='zu', raw_lemma='zu', canonical_lemma='zu', upos='ADP' WHERE analysis_run_id=$1 AND surface='zum'`,
		`INSERT INTO corpus_tokens(owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,token_ordinal,surface,raw_lemma,canonical_lemma,upos,dependency,head,morphology,start_offset,end_offset)
			SELECT owner_id,language,analysis_run_id,corpus_id,sentence_ordinal,3,'dem','der','der','DET',dependency,head,morphology,start_offset,end_offset
			  FROM corpus_tokens WHERE analysis_run_id=$1 AND surface='zu'`,
		`INSERT INTO corpus_multiword_tokens(owner_id,analysis_run_id,corpus_id,sentence_ordinal,first_word_ordinal,last_word_ordinal,written_form,start_offset,end_offset)
			SELECT owner_id,analysis_run_id,corpus_id,sentence_ordinal,2,3,'zum',start_offset,end_offset
			  FROM corpus_tokens WHERE analysis_run_id=$1 AND surface='zu'`,
	} {
		_, err := pool.Exec(ctx, statement, runID)
		require.NoError(t, err)
	}
	setup := &resolutionSetup{lookupsSetup: s, book: book, source: source, runID: runID}
	setup.resolvedHighlights(t,
		highlightJSON("alone", "zum", "", 1),
		highlightJSON("after", "zum Haus", "", 1),
		highlightJSON("before", "geht zum", "", 1),
		highlightJSON("plain", "Er geht", "", 1))
	detail := setup.detail(t)

	study := func(text string) url.Values {
		href := studyHref(detail, text)
		require.NotEmpty(t, href, text)
		link, err := url.Parse(href)
		require.NoError(t, err)
		return link.Query()
	}
	alone := study("zum")
	assert.Equal(t, "2", alone.Get("target"))
	assert.Equal(t, "3", alone.Get("through"), "the token's last word")
	assert.Equal(t, "zum", alone.Get("target_surface"), "the written form, once")

	after := study("zum Haus")
	assert.Equal(t, "2", after.Get("target"))
	assert.Equal(t, "4", after.Get("through"))
	assert.Equal(t, "zum", after.Get("target_surface"))

	before := study("geht zum")
	assert.Equal(t, "1", before.Get("target"))
	assert.Equal(t, "3", before.Get("through"), "through the last word of zum")
	assert.Equal(t, "geht", before.Get("target_surface"))

	plain := study("Er geht")
	assert.Equal(t, "0", plain.Get("target"))
	assert.Equal(t, "1", plain.Get("through"))
	assert.Equal(t, "Er", plain.Get("target_surface"))
}
