package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// listedRowIDs are the Book rows the "Your books" list shows, in order.
func listedRowIDs(body string) []string {
	var ids []string
	for _, match := range regexp.MustCompile(`id="book-row-([^"]+)" class="library-book"`).FindAllStringSubmatch(body, -1) {
		ids = append(ids, match[1])
	}
	return ids
}

// attentionRowIDs are the Book rows the attention block shows, in order.
func attentionRowIDs(body string) []string {
	var ids []string
	for _, match := range regexp.MustCompile(`id="book-row-([^"]+)" class="attention-row"`).FindAllStringSubmatch(body, -1) {
		ids = append(ids, match[1])
	}
	return ids
}

func TestReadingAttentionBlockListsEveryBookThatNeedsAction(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := catalogPage(t, h, cookies, "/reading")
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()

	attention := attentionRowIDs(body)
	assert.ElementsMatch(t, []string{
		"fixture-cancelled", "fixture-failed", "fixture-publication-failed", "fixture-reanalysis-failed",
		"fixture-reanalysis-running", "fixture-acquisition-failed", "fixture-route-unavailable",
		"fixture-orphaned", "fixture-unusable-file", "fixture-edge-content",
	}, attention)
	assert.Contains(t, body, `<h2 id="reading-attention-heading">Needs your attention</h2>`)
	assert.Contains(t, body, `<p class="reading-attention__summary">5 to retry · 3 may be stuck · 1 needs a new file · 1 stopped</p>`)
	assert.Contains(t, body, `href="/reading?filter=needs-action">Show only these</a>`)
	for _, id := range attention {
		assert.NotContains(t, listedRowIDs(body), id, "a Book that needs action is listed only above")
	}

	failed := myBookRowHTML(t, body, "fixture-failed")
	assert.Contains(t, failed, `data-book-state="retry"`)
	assert.Contains(t, failed, `status-pill--red`)
	assert.Contains(t, failed, `· analysis failed</span>`)
	assert.Contains(t, failed, `action="/reading/books/fixture-failed/reanalyze"`)
	assert.Contains(t, failed, `>Retry analysis</button>`)
	assert.Contains(t, failed, `aria-label="Details for Fehlgeschlagene Analyse">Details</a>`)

	stuck := myBookRowHTML(t, body, "fixture-reanalysis-running")
	assert.Contains(t, stuck, `status-pill--amber`)
	assert.Contains(t, stuck, `Taking long`)
	assert.Contains(t, stuck, `Taking longer than usual · Usually takes about 10 minutes.`)
	assert.NotContains(t, stuck, `<button`, "a job taking longer than usual offers no action")

	deadEnd := myBookRowHTML(t, body, "fixture-unusable-file")
	assert.Contains(t, deadEnd, `data-book-state="dead-end"`)
	assert.Contains(t, deadEnd, `New file`)
	assert.Contains(t, deadEnd, "The pushed file isn&#39;t a usable EPUB")
	assert.NotContains(t, deadEnd, "catalog file")
	assert.Contains(t, deadEnd, `href="/devices#calibre-plugin">How to push again</a>`)
	assert.NotContains(t, deadEnd, "/remove", "Reading no longer removes a Book")
	assert.NotContains(t, deadEnd, "Retry", "a dead end never offers Retry")

	stopped := myBookRowHTML(t, body, "fixture-cancelled")
	assert.Contains(t, stopped, `Stopped`)
	assert.Contains(t, stopped, `>Start again</button>`)
	assert.NotContains(t, stopped, "Remove", "Reading no longer removes a Book")
}

func TestReadingListGroupsTheRemainingBooksByState(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	body := catalogPage(t, h, cookies, "/reading").Body.String()

	_, preparing, found := strings.Cut(body, `id="reading-preparing"`)
	require.True(t, found, "the Preparing section is missing")
	preparing, _, _ = strings.Cut(preparing, "</section>")
	assert.Contains(t, preparing, `Preparing <span aria-hidden="true">·</span> <span class="numeric">4</span>`)
	for _, id := range []string{"fixture-running", "fixture-empty", "fixture-not-analyzed", "fixture-publication-pending"} {
		assert.Contains(t, preparing, `id="book-row-`+id+`"`)
	}
	running := myBookRowHTML(t, body, "fixture-running")
	assert.Contains(t, running, `Analysing text`)
	assert.Contains(t, running, `Analysis running for`)
	notStarted := myBookRowHTML(t, body, "fixture-not-analyzed")
	assert.Contains(t, notStarted, `Waiting to start`)
	assert.Contains(t, notStarted, `>Start now</button>`)
	assert.Less(t, strings.Index(body, `id="reading-preparing"`), strings.Index(body, `id="reading-started"`), "Preparing comes first")

	assert.Contains(t, myBookRowHTML(t, body, "fixture-book"), `data-book-state="fine"`)
	assert.Contains(t, myBookRowHTML(t, body, "fixture-route-match"), `data-book-state="degraded"`, "coverage counts not ready")
	assert.Contains(t, myBookRowHTML(t, body, "fixture-stale"), `data-book-state="updates"`)
	assert.NotContains(t, body, "data-needs-action", "the list carries no needs-action status lines any more")
}

func TestReadingSegmentedFilterKeepsItsChoiceInTheAddress(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	all := catalogPage(t, h, cookies, "/reading").Body.String()
	assert.Contains(t, all, `<nav id="reading-filter" class="segmented" aria-label="Filter books" data-reading-filter>`)
	assert.Contains(t, all, `href="/reading" data-filter="all" aria-current="page">All</a>`)
	assert.Contains(t, all, `href="/reading?filter=needs-action" data-filter="needs-action">Needs action · 10</a>`)
	assert.Contains(t, all, `href="/reading?filter=preparing" data-filter="preparing">Preparing · 4</a>`)

	needs := catalogPage(t, h, cookies, "/reading?filter=needs-action").Body.String()
	assert.Contains(t, needs, `data-filter="needs-action" aria-current="page"`)
	assert.Contains(t, needs, `Needs action · 10 (listed above)`)
	assert.Empty(t, listedRowIDs(needs))
	assert.Len(t, attentionRowIDs(needs), 10)
	assert.NotContains(t, needs, "Show only these")
	assert.Contains(t, needs, `<input type="hidden" name="filter" value="needs-action">`, "search keeps the filter")

	preparing := catalogPage(t, h, cookies, "/reading?filter=preparing").Body.String()
	assert.ElementsMatch(t, []string{"fixture-running", "fixture-empty", "fixture-not-analyzed", "fixture-publication-pending"}, listedRowIDs(preparing))
	assert.Len(t, attentionRowIDs(preparing), 10, "the attention block stays")
	assert.Contains(t, preparing, `4 books found`)

	search := catalogPage(t, h, cookies, "/reading?filter=preparing&q=noch").Body.String()
	assert.Equal(t, []string{"fixture-not-analyzed"}, listedRowIDs(search))
	assert.Contains(t, search, `Preparing · 4</a>`, "the counts do not follow the search")

	legacy := catalogPage(t, h, cookies, "/reading?needs=action&q=faust&sort=readable")
	require.Equal(t, http.StatusSeeOther, legacy.Code)
	assert.Equal(t, "/reading?filter=needs-action&q=faust&sort=readable", legacy.Header().Get("Location"))

	assert.Equal(t, http.StatusNotFound, catalogPage(t, h, cookies, "/reading?filter=other").Code)
	assert.Equal(t, http.StatusNotFound, catalogPage(t, h, cookies, "/reading?needs=other").Code)
}

func TestReadingUpdatesNoticeCountsUpdatesApart(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	body := catalogPage(t, h, cookies, "/reading").Body.String()
	assert.Contains(t, body, `<p class="reading-notice__text"><strong>1 update available:</strong> a new analysis for Veraltete Analyse. Your progress is kept.</p>`)
	assert.Contains(t, body, `href="/reading#book-row-fixture-stale">Review updates</a>`)
	assert.NotContains(t, attentionRowIDs(body), "fixture-stale", "an update never needs action")
}

func TestEnhancedSearchSwapsTheFilterSoItsLinksCarryTheSearch(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading?q=noch", nil)
	request.Header.Set("Hx-Request", "true")
	request.Header.Set("Hx-Request-Type", "partial")
	for _, cookie := range cookies {
		request.AddCookie(cookie)
	}
	response := httptest.NewRecorder()
	h.ServeHTTP(response, request)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, `id="reading-filter"`)
	assert.Contains(t, body, `hx-swap-oob="true"`)
	assert.Contains(t, body, `href="/reading?filter=preparing&amp;q=noch"`)
	assert.NotContains(t, body, "<html", "the partial stays a fragment")
}

func TestDetailsBelongsOnlyWhereNoOtherActionExplainsTheBook(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name  string
		state domain.BookState
		want  bool
	}{
		{"a retry", domain.BookState{Group: domain.BookStateRetry, Condition: domain.ConditionAnalysisFailed}, true},
		{"a dead end only a new file fixes", domain.BookState{Group: domain.BookStateDeadEnd, Condition: domain.ConditionUnusableFile}, false},
		{"a stopped re-analysis", domain.BookState{Group: domain.BookStateStopped, Condition: domain.ConditionReanalysisCancelled}, false},
		{"a stopped analysis", domain.BookState{Group: domain.BookStateStopped, Condition: domain.ConditionCancelled}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, bookStateOffersDetails(tc.state))
		})
	}
}

func TestAttentionSummaryNamesEachGroup(t *testing.T) {
	t.Parallel()
	stated := func(group domain.BookStateGroup, condition domain.BookCondition) myBooksStatedBook {
		return myBooksStatedBook{State: domain.BookState{Group: group, Condition: condition}}
	}
	assert.Equal(t, "2 to retry · 1 may be stuck · 2 need a new file · 1 stopped", attentionSummary([]myBooksStatedBook{
		stated(domain.BookStateRetry, domain.ConditionAnalysisFailed),
		stated(domain.BookStateRetry, domain.ConditionDownloadFailed),
		stated(domain.BookStateMaybeStuck, domain.ConditionOrphaned),
		stated(domain.BookStateDeadEnd, domain.ConditionUnusableFile),
		stated(domain.BookStateDeadEnd, domain.ConditionOversizeFile),
		stated(domain.BookStateStopped, domain.ConditionCancelled),
	}))
	assert.Empty(t, attentionSummary(nil))
}

func TestEveryNeedsActionConditionHasAPillAPhraseAndAnAction(t *testing.T) {
	t.Parallel()
	states := []domain.BookState{
		{Group: domain.BookStateMaybeStuck, Condition: domain.ConditionTakingLong},
		{Group: domain.BookStateMaybeStuck, Condition: domain.ConditionOrphaned},
		{Group: domain.BookStateMaybeStuck, Condition: domain.ConditionInterrupted},
		{Group: domain.BookStateMaybeStuck, Condition: domain.ConditionPublicationFailed},
		{Group: domain.BookStateRetry, Condition: domain.ConditionDownloadFailed},
		{Group: domain.BookStateRetry, Condition: domain.ConditionAnalysisFailed},
		{Group: domain.BookStateRetry, Condition: domain.ConditionReanalysisFailed},
		{Group: domain.BookStateRetry, Condition: domain.ConditionContentUnavailable},
		{Group: domain.BookStateDeadEnd, Condition: domain.ConditionUnusableFile},
		{Group: domain.BookStateDeadEnd, Condition: domain.ConditionOversizeFile},
		{Group: domain.BookStateDeadEnd, Condition: domain.ConditionPushedFileMissing},
		{Group: domain.BookStateDeadEnd, Condition: domain.ConditionNotOnServer},
		{Group: domain.BookStateStopped, Condition: domain.ConditionCancelled},
		{Group: domain.BookStateStopped, Condition: domain.ConditionReanalysisCancelled},
	}
	for _, state := range states {
		assert.NotEmpty(t, attentionStatePill(state).Label, state)
		assert.NotEmpty(t, bookStatePhrase(state.Condition), state)
		assert.False(t, bookStateOffersRecovery(state) && state.Group == domain.BookStateDeadEnd, "a dead end never retries: %v", state)
		offersSomething := bookStateOffersRecovery(state) || bookStateOffersPushAgain(state)
		wantsAction := state.Condition != domain.ConditionTakingLong
		assert.Equal(t, wantsAction, offersSomething, "only a job taking longer than usual offers no main action: %v", state)
	}
	assert.Empty(t, attentionStatePill(domain.BookState{Group: domain.BookStateFine}).Label)
	assert.Empty(t, bookStatePhrase(domain.ConditionReadable))

	for _, condition := range []domain.BookCondition{
		domain.ConditionLanguageUnsupported, domain.ConditionAwaitingCatalogUpdate, domain.ConditionCatalogUnavailable,
	} {
		state := domain.BookState{Group: domain.BookStateUnavailable, Condition: condition}
		t.Run(string(condition)+" has no attention pill and no action", func(t *testing.T) {
			require.Empty(t, attentionStatePill(state).Label, "an Unavailable Book is never an attention row")
			require.False(t, bookStateOffersRecovery(state))
			require.False(t, bookStateOffersPushAgain(state))
			require.False(t, bookStateOffersDetails(state))
		})
		t.Run(string(condition)+" has one phrase and one status line", func(t *testing.T) {
			require.NotEmpty(t, bookStatePhrase(condition))
			require.NotEmpty(t, bookStateStatusLine(condition))
		})
	}
}

func TestWaitPillsNameQueuedRunningAndNotStarted(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Queued", waitStatePill(domain.ConditionQueued).Label)
	assert.Equal(t, "Analysing text", waitStatePill(domain.ConditionRunning).Label)
	assert.Equal(t, "Analysing text", waitStatePill(domain.ConditionPublishing).Label)
	assert.Equal(t, "Analysing text", waitStatePill(domain.ConditionReanalysing).Label)
	assert.Equal(t, "Waiting to start", waitStatePill(domain.ConditionNotStarted).Label)
}

func TestUpdatesNoticeNamesEachUpdate(t *testing.T) {
	t.Parallel()
	book := func(title string, condition domain.BookCondition) myBooksStatedBook {
		return myBooksStatedBook{Book: domain.MyBook{Book: domain.Book{ID: title, Title: title}}, State: domain.BookState{Group: domain.BookStateUpdates, Condition: condition}}
	}
	updates := []myBooksStatedBook{
		book("Tyll", domain.ConditionAnalysisUpdate),
		book("Tagebuch", domain.ConditionMainTextUpdate),
		book("Apology", domain.ConditionWithdrawn),
	}
	assert.Equal(t, "3 updates available:", updatesNoticeLead(len(updates)))
	assert.Equal(t, "a better analysis for Tyll, a new main-text choice for Tagebuch, Apology withdrawn from the Classical catalog. Your progress is kept.", updatesNoticeText(updates))
	assert.Equal(t, "/reading#book-row-Tyll", updatesReviewURL(MyBooksBrowseState{States: myBooksStates{Updates: updates}}))
	assert.Equal(t, "/reading", updatesReviewURL(MyBooksBrowseState{}))
}

func TestBookStateMessageUsesTheEvidenceWhateverTheReadingStatus(t *testing.T) {
	t.Parallel()
	finished := time.Date(2026, 11, 30, 9, 0, 0, 0, time.UTC)
	book := domain.MyBook{
		Book:               domain.Book{ID: "read", LanguageTag: "de"},
		Acquired:           &domain.SourceMaterialSummary{Signals: testFailed},
		ReadingBucket:      domain.ReadingBucketRead,
		LatestCompletionAt: &finished,
	}
	stated := myBooksStatedBook{Book: book, State: domain.ClassifyBookState(book, finished, nil)}
	assert.Equal(t, "Analysis failed.", bookStateMessage(stated, finished), "a Read Book's failure is explained, not its finished date")
	assert.Equal(t, bookLanguageUnsupportedMessage, bookStateMessage(myBooksStatedBook{State: domain.BookState{Group: domain.BookStateUnavailable, Condition: domain.ConditionLanguageUnsupported}}, finished))
	assert.NotContains(t, bookLanguageUnsupportedMessage, "Remove")
}

func TestUnavailableNoticeNamesEachBookAndFollowsTheLanguageFilter(t *testing.T) {
	t.Parallel()
	book := func(id, title, language string, condition domain.BookCondition) myBooksStatedBook {
		return myBooksStatedBook{
			Book:  domain.MyBook{Book: domain.Book{ID: id, Title: title, LanguageTag: language}},
			State: domain.BookState{Group: domain.BookStateUnavailable, Condition: condition},
		}
	}
	french := book("fr", "Le livre indisponible", "fr", domain.ConditionLanguageUnsupported)
	german := book("de", "Unbrauchbares Buch", "de", domain.ConditionAwaitingCatalogUpdate)
	render := func(browse MyBooksBrowseState) string {
		var out bytes.Buffer
		require.NoError(t, MyBooksUnavailableNotice(browse).Render(context.Background(), &out))
		return out.String()
	}
	browse := MyBooksBrowseState{States: myBooksStates{Unavailable: []myBooksStatedBook{french, german}}}
	body := render(browse)
	t.Run("the notice names every Unavailable Book and why", func(t *testing.T) {
		require.Contains(t, body, `data-unavailable-notice`)
		require.Contains(t, body, `<strong>2 books can&#39;t be prepared:</strong>`)
		require.Contains(t, body, "Le livre indisponible can&#39;t be analysed on this server")
		require.Contains(t, body, "Unbrauchbares Buch is waiting for a catalog update")
	})
	t.Run("Review books links to the first Book on the unfiltered page", func(t *testing.T) {
		require.Contains(t, body, `href="/reading#book-row-fr">Review books</a>`)
	})
	t.Run("the notice follows the language filter", func(t *testing.T) {
		browse.LanguageFilter = "fr"
		filtered := render(browse)
		require.Contains(t, filtered, "Le livre indisponible")
		require.NotContains(t, filtered, "Unbrauchbares Buch")
		require.Contains(t, filtered, "<strong>1 book can&#39;t be prepared:</strong>")
	})
	t.Run("no Unavailable Book, no notice", func(t *testing.T) {
		require.NotContains(t, render(MyBooksBrowseState{}), "data-unavailable-notice")
	})
}

func TestCancelledAnalysisOffersStartAgainAlone(t *testing.T) {
	t.Parallel()
	reanalysis := domain.ClassifyBookState(publicationBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCancelled}), time.Time{}, nil)
	first := domain.ClassifyBookState(publicationBook(testCancelled), time.Time{}, nil)
	require.Equal(t, domain.BookState{Group: domain.BookStateStopped, Condition: domain.ConditionReanalysisCancelled}, reanalysis)
	require.Equal(t, domain.BookState{Group: domain.BookStateStopped, Condition: domain.ConditionCancelled}, first)

	render := func(state domain.BookState, book domain.MyBook) string {
		var out bytes.Buffer
		require.NoError(t, BookStateActions("csrf", myBooksStatedBook{Book: book, State: state}, "").Render(context.Background(), &out))
		return out.String()
	}
	got := render(reanalysis, publicationBook(domain.AnalysisSignals{Content: domain.ContentCurrentEPUB, Published: domain.PublishedCurrent, LatestRun: domain.RunCancelled}))
	assert.Contains(t, got, `action="/reading/books/book/reanalyze"`)
	assert.NotContains(t, got, "/remove")
	assert.NotContains(t, got, ">Details</a>", "a stopped analysis offers Start again alone")

	got = render(first, publicationBook(testCancelled))
	assert.Contains(t, got, ">Start again</button>")
	assert.NotContains(t, got, "/remove")
	assert.NotContains(t, got, ">Details</a>")
}

func TestReadingShowsADependencyParsingFailureAsRetryOnlyWhenItsLanguageIsReady(t *testing.T) {
	t.Parallel()
	now := needsActionClock
	ready := domain.NewReadyLanguages([]string{"de"})
	signals := domain.AnalysisSignals{
		Content:     domain.ContentCurrentEPUB,
		Published:   domain.PublishedNone,
		LatestRun:   domain.RunFailed,
		FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable,
	}
	german := needsActionBook(signals)
	german.Book.ID = "german"
	french := needsActionBook(signals)
	french.Book.ID = "french"
	french.Book.Title = "french"
	french.Book.LanguageTag = "fr"
	books := []domain.MyBook{german, french}

	states := newMyBooksStates(books, now, ready)
	t.Run("only a ready language needs action", func(t *testing.T) {
		require.Len(t, states.Attention, 1)
		require.Equal(t, domain.BookState{Group: domain.BookStateRetry, Condition: domain.ConditionAnalysisFailed}, states.Attention[0].State, "a ready language retries")
	})
	t.Run("an unready language is Unavailable", func(t *testing.T) {
		require.Len(t, states.Unavailable, 1)
		require.Equal(t, domain.BookState{Group: domain.BookStateUnavailable, Condition: domain.ConditionLanguageUnsupported}, states.Unavailable[0].State, "an unready language is Unavailable")
		require.Equal(t, 1, states.Counts.Unavailable)
	})
	t.Run("an Unavailable Book is kept out of Needs action", func(t *testing.T) {
		require.Equal(t, 1, states.Counts.NeedsAction)
	})

	browse := MyBooksBrowseState{Now: now, Ready: ready, States: states}
	var out bytes.Buffer
	require.NoError(t, MyBooksAttention("csrf", browse).Render(context.Background(), &out))
	attention := out.String()
	t.Run("the attention block lists the ready language with Retry", func(t *testing.T) {
		require.Contains(t, attention, `id="book-row-german" class="attention-row" data-book-state="retry"`)
		require.Contains(t, attention, `action="/reading/books/german/reanalyze"`, "the Retry submits the existing retry route")
	})
	t.Run("the attention block never lists the Unavailable Book", func(t *testing.T) {
		require.NotContains(t, attention, `id="book-row-french"`)
	})

	out.Reset()
	require.NoError(t, MyBooksUnavailableNotice(browse).Render(context.Background(), &out))
	t.Run("the Unavailable notice names the unready Book", func(t *testing.T) {
		require.Contains(t, out.String(), "french can&#39;t be analysed on this server")
	})
	t.Run("the Unavailable Book stays in its Reading section", func(t *testing.T) {
		require.Equal(t, 1, myBooksListedCount(myBooksSections(books, browse)))
	})
}

// TestBookStateHelpersCoverTheirNeutralFallThroughs pins the shared case
// groups: conditions with no action fall to no action, no phrase and the plain
// title.
func TestBookStateHelpersCoverTheirNeutralFallThroughs(t *testing.T) {
	t.Parallel()
	assert.True(t, bookStateNeedsNewFile(domain.ConditionUnusableFile))
	assert.False(t, bookStateNeedsNewFile(domain.ConditionReadable))
	assert.Empty(t, bookStateStatusLine(domain.ConditionReadable))

	stated := func(title string, condition domain.BookCondition) myBooksStatedBook {
		return myBooksStatedBook{Book: domain.MyBook{Book: domain.Book{Title: title}}, State: domain.BookState{Condition: condition}}
	}
	assert.Equal(t, "Tyll", updateMention(stated("Tyll", domain.ConditionReadable)))
	assert.Equal(t, "Tyll", unavailableMention(stated("Tyll", domain.ConditionReadable)))
	assert.Equal(t, "Tyll is blocked by the Classical catalog", unavailableMention(stated("Tyll", domain.ConditionCatalogUnavailable)))
}
