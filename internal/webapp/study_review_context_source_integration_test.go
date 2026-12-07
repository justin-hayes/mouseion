//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyGreekReviewContextUsesTheSourceEvidencePass prepares a Mature Greek
// word's Review context through the Evidence-assisted pass, stores the sense the
// pass cites, and shows the context's Gloss and cited sense on the card.
func TestStudyGreekReviewContextUsesTheSourceEvidencePass(t *testing.T) {
	t.Parallel()
	g := newGreekStudyHarnessWith(t, true)
	g.seedGreekBook(testutil.CorpusWord{Lemma: greekStudyLemma, UPOS: "NOUN", Occurrences: 3})
	g.prepareGreek()
	g.addGreekSentence()

	require.Equal(t, http.StatusSeeOther, g.post("/study/batches/take", url.Values{"language": {"grc"}}).Code)
	word := g.makeMatureIn("grc", greekStudyLemma, 30)
	g.makeReviewDue(word.ID)
	// The Review-context pass cites the entry's second sense, so the card's
	// cited sense differs from the Learned meaning's.
	g.provider.citeLast = true
	materialRequests := len(g.provider.passRequests())

	require.Equal(t, http.StatusOK, getAs(t, g.h, "/grc/study", g.cookies).Code)
	var context domain.ReviewContext
	testutil.Eventually(t, 60*time.Second, "a ready Review context", func() (bool, string) {
		contexts, err := g.store.ListStudyReviewContexts(g.ctx, g.owner.ID, "grc", "")
		require.NoError(t, err)
		for _, item := range contexts {
			if item.ProgressID == word.ID && item.Agreement == domain.LearnedMeaningAgrees && !item.Used {
				context = item
				return true, ""
			}
		}
		return false, "the Review context is still being prepared"
	})
	assert.Equal(t, domain.StudyCitations{SenseIDs: []string{"lsj-logos.1"}, EntryIDs: []string{"lsj-logos"}, DictionaryPin: greekStudyDictionary}, context.Cited)
	assert.Equal(t, "word (gloss)", context.Gloss)
	assert.Len(t, g.provider.passRequests(), materialRequests+1, "the Review context runs the Evidence-assisted pass")

	card, err := g.store.NextStudyCard(g.ctx, g.owner.ID, "grc", g.clock.Now())
	require.NoError(t, err)
	require.NotNil(t, card.Context)
	require.Equal(t, context.ID, card.Context.ID, "the prepared context is the card")

	page := getAs(t, g.h, "/grc/study?answer=1", g.cookies).Body.String()
	assert.Contains(t, page, "word (gloss)", "the card shows the context's Gloss")
	marked := strings.Index(page, `class="study-sense study-sense--cited"`)
	require.NotEqual(t, -1, marked, "the context's cited sense is marked")
	assert.Contains(t, page[marked:min(len(page), marked+400)], "account", "the marked sense is the pass's, not the Learned meaning's")
	assert.NotContains(t, page, `class="study-passage"`, "a Review context has no stored passage, so the introducing passage is not credited")
}

// addGreekSentence appends another gate-passing sentence of the study word to
// the Greek Book's corpus, so the word has a Review context other than its
// introducing sentence.
func (g *greekStudyHarness) addGreekSentence() {
	g.t.Helper()
	sentence := testutil.GatePassingSentence("grc", testutil.CorpusWord{Lemma: greekStudyLemma, UPOS: "NOUN"})
	// A same-length subject keeps every token offset unchanged.
	sentence.Text = strings.Replace(sentence.Text, "οὗτος", "αὐτός", 1)
	sentence.Tokens[0].Surface, sentence.Tokens[0].RawLemma, sentence.Tokens[0].CanonicalLemma = "αὐτός", "αὐτός", "αὐτός"
	var runID, corpusID string
	var ordinal, offset int64
	require.NoError(g.t, g.store.Pool().QueryRow(g.ctx, `SELECT analysis_run_id::text, corpus_id::text, max(sentence_ordinal)+1, max(end_offset)+1 FROM corpus_sentences WHERE owner_id=$1 GROUP BY analysis_run_id, corpus_id ORDER BY max(sentence_ordinal) DESC LIMIT 1`, g.owner.ID).Scan(&runID, &corpusID, &ordinal, &offset))
	testutil.SeedCorpusSentence(g.t, g.ctx, g.store.Pool(), g.owner.ID, corpusID, "grc", runID, domain.EPUBUnitID(0, "anabasis"), ordinal, offset, sentence)
	var bookID string
	require.NoError(g.t, g.store.Pool().QueryRow(g.ctx, `SELECT id::text FROM books WHERE owner_id=$1 AND title=$2`, g.owner.ID, "Study anabasis").Scan(&bookID))
	g.seedBookReadSpanAt(g.t, bookID, runID, corpusID, domain.EPUBUnitID(0, "anabasis"), offset, offset+int64(utf8.RuneCountInString(sentence.Text)), g.clock.Now().Add(-time.Hour))
}
