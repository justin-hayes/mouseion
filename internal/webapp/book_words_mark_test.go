package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderedBookWordRow(t *testing.T, html, lemma string) string {
	t.Helper()
	for _, row := range strings.Split(html, "<tr ")[1:] {
		row, _, _ = strings.Cut(row, "</tr>")
		if strings.Contains(row, "term="+lemma+"&amp;upos=") || strings.Contains(row, "term="+lemma+"&upos=") {
			return row
		}
	}
	require.Failf(t, "row not rendered", "no row for %s in %s", lemma, html)
	return ""
}

func TestBookWordsRowControlsByStudyState(t *testing.T) {
	t.Parallel()
	rows := []domain.VocabularyBrowseRow{
		{CanonicalLemma: "essen", UPOS: "VERB", StudyState: domain.VocabularyStudyNotIntroduced},
		{CanonicalLemma: "laufen", UPOS: "VERB", StudyState: domain.VocabularyStudyInStudy},
		{CanonicalLemma: "lesen", UPOS: "VERB", StudyState: domain.VocabularyStudyMature},
		{CanonicalLemma: "weg", UPOS: "VERB", StudyState: domain.VocabularyStudyDiscarded, DiscardID: "discard-7"},
		{CanonicalLemma: "klug", UPOS: "VERB", StudyState: domain.VocabularyStudyMarkedKnown},
	}
	page := domain.VocabularyBrowsePage{
		CurrentBookID: "book-1", Total: 5, InventoryTotal: 5, ScopedInventoryTotal: 5, CorpusRevision: "rev-1",
		Books: []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		Rows:  rows,
	}
	view := bookWordsView{
		BookID: "book-1", Language: "de", CSRF: "csrf-token", Prefix: "a", State: "in-study", Page: page,
		Query: domain.VocabularyBrowseQuery{Language: "de", CurrentBookID: "book-1", ReadingBookID: "book-1", Prefix: "a", StudyState: "in-study", Page: 2},
	}
	for _, row := range rows {
		view.Rows = append(view.Rows, bookWordRow{VocabularyBrowseRow: row, State: bookWordStateOf(row)})
	}
	html := renderUpcomingBookWords(t, view)

	for _, lemma := range []string{"essen", "laufen", "lesen"} {
		row := renderedBookWordRow(t, html, lemma)
		assert.Contains(t, row, `action="/study/known-marks"`, lemma)
		assert.Contains(t, row, `method="post"`, lemma)
		assert.Contains(t, row, `name="word" value="VERB:`+lemma+`"`, lemma)
		assert.Contains(t, row, `aria-label="Mark as known `+lemma+` (verb)"`, lemma)
		assert.Contains(t, row, `name="csrf_token" value="csrf-token"`, lemma)
		assert.Contains(t, row, `name="language" value="de"`, lemma)
		assert.Contains(t, row, `name="back" value="/books/book-1?page=2&amp;q=a&amp;rev=rev-1&amp;row=VERB%3A`+lemma+`&amp;state=in-study"`, lemma)
		assert.Equal(t, 1, strings.Count(row, "<form"), lemma)
		assert.NotContains(t, row, `/restore`, lemma)
	}

	discarded := renderedBookWordRow(t, html, "weg")
	assert.Contains(t, discarded, `data-study-state>Discarded</span>`)
	assert.Contains(t, discarded, `action="/study/discards/discard-7/restore"`)
	assert.Contains(t, discarded, `aria-label="Restore weg (verb)"`)
	assert.Contains(t, discarded, `action="/study/known-marks"`)
	assert.Contains(t, discarded, `method="post"`)
	assert.Contains(t, discarded, `name="word" value="VERB:weg"`)
	assert.Contains(t, discarded, `aria-label="Mark as known weg (verb)"`)
	assert.Contains(t, discarded, `name="csrf_token" value="csrf-token"`)
	assert.Contains(t, discarded, `name="language" value="de"`)
	assert.Equal(t, 2, strings.Count(discarded, "<form"), "Restore and Mark as known sit side by side")

	marked := renderedBookWordRow(t, html, "klug")
	assert.Contains(t, marked, `data-study-state>Marked known</span>`)
	assert.Contains(t, marked, `book-word__dot--marked-known`)
	assert.Contains(t, marked, `action="/study/known-marks/unmark"`)
	assert.Contains(t, marked, `method="post"`)
	assert.Contains(t, marked, `name="word" value="VERB:klug"`)
	assert.Contains(t, marked, `aria-label="Unmark klug (verb)"`)
	assert.Contains(t, marked, `name="csrf_token" value="csrf-token"`)
	assert.Contains(t, marked, `name="language" value="de"`)
	assert.Contains(t, marked, `name="back" value="/books/book-1?page=2&amp;q=a&amp;rev=rev-1&amp;row=VERB%3Aklug&amp;state=in-study"`)
	assert.Equal(t, 1, strings.Count(marked, "<form"))
	assert.NotContains(t, marked, `action="/study/known-marks"`)
	assert.NotContains(t, marked, `/restore`)
}
