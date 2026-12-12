package webapp

import (
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/lemmareview"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func remediationBooksFor() []studyRemediationBook {
	return []studyRemediationBook{
		{ID: "book-one", Matches: []studyRemediationMatch{
			{Value: matchValue("book-one", "first")},
			{Value: matchValue("book-one", "second")},
		}},
		{ID: "book-two", Matches: []studyRemediationMatch{
			{Value: matchValue("book-two", "third")},
		}},
	}
}

// Only occurrences the Corpus offers are ticked, each under its own Book, and a
// repeat of one tick still decides it once.
func TestTickedMatchesGroupsTicksByTheirBook(t *testing.T) {
	t.Parallel()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
	require.NoError(t, err)
	request.Form = map[string][]string{"match": {
		matchValue("book-one", "first"),
		matchValue("book-one", "second"),
		matchValue("book-one", "first"),
		matchValue("book-two", "third"),
	}}
	ticked, err := tickedMatches(request, remediationBooksFor())
	require.NoError(t, err)
	assert.Equal(t, map[string][]string{
		"book-one": {"first", "second"},
		"book-two": {"third"},
	}, ticked)
}

// A tick the Corpus does not offer is rejected, never dropped, whether the value
// is malformed, names no offered occurrence or names a Book and occurrence that
// do not go together.
func TestTickedMatchesRefusesTicksTheCorpusDoesNotOffer(t *testing.T) {
	t.Parallel()
	for name, value := range map[string]string{
		"a value with no Book":        "first",
		"an occurrence in no Book":    matchValue("book-one", "unknown"),
		"a Book with another's token": matchValue("book-two", "first"),
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			request, err := http.NewRequestWithContext(t.Context(), http.MethodPost, "/", http.NoBody)
			require.NoError(t, err)
			request.Form = map[string][]string{"match": {value}}
			_, err = tickedMatches(request, remediationBooksFor())
			require.ErrorIs(t, err, domain.ErrLemmaReviewOccurrenceUnavailable)
		})
	}
}

// The screen groups the Corpus's other occurrences by Book in the order the
// Corpus lists them, naming each occurrence by its Book so two Books' copies of
// one token can be ticked apart.
func TestRemediationBooksGroupMatchesByBookInCorpusOrder(t *testing.T) {
	t.Parallel()
	first := domain.LemmaReviewOccurrence{OwnerID: "owner", BookID: "book-one", AnalysisRunID: "run", CorpusID: "corpus", SentenceOrdinal: 2, TokenOrdinal: 1, SentenceText: "Der Weg."}
	second := first
	second.SentenceOrdinal = 5
	elsewhere := first
	elsewhere.BookID = "book-two"
	elsewhere.SentenceOrdinal = 9

	books := remediationBooks([]lemmareview.CorpusMatch{
		{Occurrence: first, BookTitle: "Study one"},
		{Occurrence: second, BookTitle: "Study one"},
		{Occurrence: elsewhere, BookTitle: "Study two"},
	})
	require.Len(t, books, 2)
	assert.Equal(t, "book-one", books[0].ID)
	assert.Equal(t, "Study one", books[0].Title)
	assert.Equal(t, []studyRemediationMatch{
		{Value: matchValue("book-one", first.ID()), Sentence: "Der Weg."},
		{Value: matchValue("book-one", second.ID()), Sentence: "Der Weg."},
	}, books[0].Matches)
	assert.Equal(t, "book-two", books[1].ID)
	assert.Equal(t, []studyRemediationMatch{
		{Value: matchValue("book-two", elsewhere.ID()), Sentence: "Der Weg."},
	}, books[1].Matches)
}
