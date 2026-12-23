package webapp

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderBookWordSummary(t *testing.T, view bookWordSummaryView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, BookWordSummary(view).Render(context.Background(), &output))
	return output.String()
}

func bookDetailWordCountsView(counts map[domain.VocabularyStudyState]int64) bookWordSummaryView {
	var total int64
	for _, count := range counts {
		total += count
	}
	page := domain.VocabularyBrowsePage{
		CurrentBookID: "book-1", Total: total, InventoryTotal: total, ScopedInventoryTotal: total, CorpusRevision: "rev",
		Books:            []domain.VocabularyBrowseBook{{ID: "book-1", Title: "Book", HasCurrentAnalysis: true, HasVocabularyEvidence: true}},
		StudyStateCounts: counts,
	}
	return bookWordSummaryView{
		BookID: "book-1", HasCurrentAnalysis: true, Language: "de", Page: page, ComingUpAvailable: true,
	}
}

func TestBookDetailWordCountStates(t *testing.T) {
	t.Parallel()

	t.Run("shows N lemmas and each state's count with only positive counts linked", func(t *testing.T) {
		counts := map[domain.VocabularyStudyState]int64{
			domain.VocabularyStudyNotIntroduced: 2,
			domain.VocabularyStudyInStudy:       1,
			domain.VocabularyStudyMature:        3,
			domain.VocabularyStudyMarkedKnown:   0,
			domain.VocabularyStudyDiscarded:     1,
		}
		html := renderBookWordSummary(t, bookDetailWordCountsView(counts))
		require.Contains(t, html, `<p class="book-words__lede numeric" data-lemma-count>7 lemmas</p>`)
		for _, want := range []struct {
			state string
			text  string
		}{
			{"not-introduced", "Not yet introduced, 2 words"},
			{"in-study", "In study, 1 word"},
			{"mature", "Mature, 3 words"},
			{"discarded", "Discarded, 1 word"},
		} {
			require.Contains(t, html, `<a href="/de/corpus/vocabulary?book=book-1&amp;state=`+want.state+`">`+want.text+`</a>`)
		}
		require.Contains(t, html, `<span>Marked known, 0 words</span>`)
		assert.NotContains(t, html, "state=marked-known", "a zero count is plain text, never a link")
		_, countsList, found := strings.Cut(html, `<ul class="book-words__state-counts"`)
		require.True(t, found)
		countsList, _, found = strings.Cut(countsList, `</ul>`)
		require.True(t, found)
		assert.NotContains(t, countsList, "All states", "the summary shows only the five states")

		ordered := []string{"Not yet introduced, 2 words", "In study, 1 word", "Mature, 3 words", "Marked known, 0 words", "Discarded, 1 word"}
		last := -1
		for _, text := range ordered {
			index := strings.Index(html, text)
			require.NotEqual(t, -1, index, text)
			assert.Greater(t, index, last, "%s follows the previous state", text)
			last = index
		}
	})

	t.Run("keeps counts when Not yet introduced is zero but the Book has words", func(t *testing.T) {
		counts := map[domain.VocabularyStudyState]int64{
			domain.VocabularyStudyNotIntroduced: 0,
			domain.VocabularyStudyInStudy:       2,
			domain.VocabularyStudyMature:        0,
			domain.VocabularyStudyMarkedKnown:   0,
			domain.VocabularyStudyDiscarded:     0,
		}
		html := renderBookWordSummary(t, bookDetailWordCountsView(counts))
		require.Contains(t, html, `<p class="book-words__lede numeric" data-lemma-count>2 lemmas</p>`)
		require.Contains(t, html, `<span>Not yet introduced, 0 words</span>`)
		require.Contains(t, html, `<a href="/de/corpus/vocabulary?book=book-1&amp;state=in-study">In study, 2 words</a>`)
		require.Contains(t, html, "No words left to introduce in this Book.", "the preview is replaced by a message")
		require.Contains(t, html, `href="/de/corpus/vocabulary?book=book-1">Browse all words</a>`)
		require.Contains(t, html, `href="/de/corpus/vocabulary?book=book-1&amp;upcoming=1">Coming up</a>`)
		assert.NotContains(t, html, "state=not-introduced")
	})

	t.Run("withholds counts with no completed analysis, failed read, updating or unavailable counts, or no words", func(t *testing.T) {
		positive := map[domain.VocabularyStudyState]int64{
			domain.VocabularyStudyNotIntroduced: 1,
			domain.VocabularyStudyInStudy:       1,
			domain.VocabularyStudyMature:        1,
			domain.VocabularyStudyMarkedKnown:   0,
			domain.VocabularyStudyDiscarded:     0,
		}
		cases := []struct {
			name   string
			mutate func(*bookWordSummaryView)
		}{
			{name: "no completed analysis", mutate: func(view *bookWordSummaryView) {
				view.HasCurrentAnalysis = false
			}},
			{name: "no completed analysis with failed read", mutate: func(view *bookWordSummaryView) {
				view.HasCurrentAnalysis = false
				view.Problem = bookWordsFailed
			}},
			{name: "failed read", mutate: func(view *bookWordSummaryView) {
				view.Problem = bookWordsFailed
			}},
			{name: "timed out read", mutate: func(view *bookWordSummaryView) {
				view.Problem = bookWordsTimedOut
			}},
			{name: "counts updating", mutate: func(view *bookWordSummaryView) {
				view.Page.BrowseCountsUpdating = true
			}},
			{name: "counts unavailable", mutate: func(view *bookWordSummaryView) {
				view.Page.BrowseCountsUnavailable = true
			}},
			{name: "Book with no words", mutate: func(view *bookWordSummaryView) {
				view.Page.ScopedInventoryTotal, view.Page.Total = 0, 0
				view.Page.StudyStateCounts = map[domain.VocabularyStudyState]int64{
					domain.VocabularyStudyNotIntroduced: 0,
					domain.VocabularyStudyInStudy:       0,
					domain.VocabularyStudyMature:        0,
					domain.VocabularyStudyMarkedKnown:   0,
					domain.VocabularyStudyDiscarded:     0,
				}
			}},
			{name: "Book inventory zero with counts present", mutate: func(view *bookWordSummaryView) {
				view.Page.ScopedInventoryTotal = 0
			}},
			{name: "five-count sum zero with scoped inventory present", mutate: func(view *bookWordSummaryView) {
				view.Page.StudyStateCounts = map[domain.VocabularyStudyState]int64{
					domain.VocabularyStudyNotIntroduced: 0,
					domain.VocabularyStudyInStudy:       0,
					domain.VocabularyStudyMature:        0,
					domain.VocabularyStudyMarkedKnown:   0,
					domain.VocabularyStudyDiscarded:     0,
				}
			}},
		}
		for _, tc := range cases {
			t.Run(tc.name, func(t *testing.T) {
				view := bookDetailWordCountsView(positive)
				tc.mutate(&view)
				html := renderBookWordSummary(t, view)
				assert.NotContains(t, html, "data-lemma-count")
				assert.NotContains(t, html, "lemmas")
				assert.NotContains(t, html, "data-book-word-preview")
				assert.NotContains(t, html, "upcoming=1", "Coming up is withheld with the counts and preview")
				switch tc.name {
				case "failed read", "timed out read":
					assert.Contains(t, html, "Words could not be loaded")
					assert.Contains(t, html, `href="/books/book-1">Try again</a>`)
					assert.NotContains(t, html, "Your search was not applied")
					assert.NotContains(t, html, "Clear search")
					assert.NotContains(t, html, "Prepare all words")
				case "counts updating", "counts unavailable":
					assert.Contains(t, html, `href="/books/book-1">Refresh status</a>`)
					assert.Contains(t, html, `href="/de/corpus/vocabulary?book=book-1">Browse all words</a>`)
				case "no completed analysis", "no completed analysis with failed read":
					assert.Contains(t, html, "This Book has no current completed analysis")
					assert.NotContains(t, html, "Words could not be loaded")
					assert.NotContains(t, html, "/de/corpus/vocabulary?book=book-1")
				default:
					assert.NotContains(t, html, "/de/corpus/vocabulary?book=book-1")
				}
			})
		}
	})
}
