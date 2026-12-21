package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// readingFeedStub answers the Reading feed lookup with err, or a file when err
// is nil.
type readingFeedStub struct{ err error }

func (s readingFeedStub) GetCurrentLibraryFile(context.Context, string, string) (domain.ReadingFeedFile, error) {
	if s.err != nil {
		return domain.ReadingFeedFile{}, s.err
	}
	return domain.ReadingFeedFile{SHA256: "digest"}, nil
}

func TestBookFeedHintFollowsTheReadingFeed(t *testing.T) {
	t.Parallel()
	running := &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleRunning}
	failed := &domain.EPUBAcquisitionStatus{Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed}
	tests := []struct {
		name string
		feed BookReadingFeedStore
		book domain.MyBook
		want bookFeedHint
	}{
		{name: "no feed store says nothing", book: domain.MyBook{HasPendingLibraryFile: true}, want: bookFeedHintNone},
		{name: "a Book the feed serves gets the hint", feed: readingFeedStub{}, want: bookFeedHintAvailable},
		{name: "a served Book keeps the hint while a newer push is acquired", feed: readingFeedStub{}, book: domain.MyBook{HasPendingLibraryFile: true, EPUBAcquisition: running}, want: bookFeedHintAvailable},
		{name: "a pushed file being acquired is not available yet", feed: readingFeedStub{err: domain.ErrNotFound}, book: domain.MyBook{HasPendingLibraryFile: true, EPUBAcquisition: running}, want: bookFeedHintPending},
		{name: "a pushed file waiting for its job is not available yet", feed: readingFeedStub{err: domain.ErrNotFound}, book: domain.MyBook{HasPendingLibraryFile: true}, want: bookFeedHintPending},
		{name: "a failed acquisition says nothing here", feed: readingFeedStub{err: domain.ErrNotFound}, book: domain.MyBook{HasPendingLibraryFile: true, EPUBAcquisition: failed}, want: bookFeedHintNone},
		{name: "a Book without a Library file says nothing", feed: readingFeedStub{err: domain.ErrNotFound}, want: bookFeedHintNone},
		{name: "a failed read says nothing", feed: readingFeedStub{err: errors.New("database down")}, book: domain.MyBook{HasPendingLibraryFile: true}, want: bookFeedHintNone},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{services: Services{Store: StoreDependencies{ReadingFeed: tt.feed}}}
			request := httptestRequest(t)
			assert.Equal(t, tt.want, h.loadBookFeedHint(request, "owner", tt.book))
		})
	}
}

func httptestRequest(t *testing.T) *http.Request {
	t.Helper()
	request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "/books/book", http.NoBody)
	require.NoError(t, err)
	return request
}

func TestBookDetailSaysHowToReadTheBookInKOReader(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		feed BookReadingFeedStore
		want string
		omit []string
	}{
		{name: "available", feed: readingFeedStub{}, want: `<span data-feed-hint="available">Read it in KOReader; it arrives through the <a href="/devices#reading-feed">reading feed</a>.</span>`, omit: []string{"Not available for e-readers yet"}},
		{name: "none", feed: readingFeedStub{err: domain.ErrNotFound}, omit: []string{"data-feed-hint", "KOReader", "e-readers"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingFeed = tt.feed })
			response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
			require.Equal(t, http.StatusOK, response.Code)
			_, summary, found := strings.Cut(response.Body.String(), `id="book-detail-summary"`)
			require.True(t, found)
			summary, _, _ = strings.Cut(summary, `aria-label="Key figures"`)
			if tt.want != "" {
				assert.Contains(t, summary, tt.want)
			}
			for _, omit := range tt.omit {
				assert.NotContains(t, summary, omit)
			}
			assert.NotContains(t, response.Body.String(), "Open book", "there is no in-app reader")
		})
	}
}

func TestBookProvenanceSaysPendingAndPushedInLocalTime(t *testing.T) {
	t.Parallel()
	// 23:30 UTC on December 2 is already December 3 in Berlin.
	pushedAt := time.Date(2026, 12, 2, 23, 30, 0, 0, time.UTC)
	view := bookDetailView{Pushed: &domain.BookPushProvenance{LibraryName: "Justin's Library", PushedAt: pushedAt}, FeedHint: bookFeedHintPending}
	var output bytes.Buffer
	require.NoError(t, bookProvenance(view).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, `Pushed from Justin&#39;s Library on <time datetime="2026-12-03">December 3, 2026</time>`)
	assert.Contains(t, html, `<span data-feed-hint="pending">Not available for e-readers yet.</span>`)
	assert.NotContains(t, html, "reading feed")

	output.Reset()
	require.NoError(t, bookProvenance(bookDetailView{}).Render(context.Background(), &output))
	assert.Empty(t, strings.TrimSpace(output.String()), "a Book never pushed and not in the feed has no line")
}

func TestBookKeyFiguresShowOnlyTheFiguresTheBookHas(t *testing.T) {
	t.Parallel()
	analysed := domain.MyBook{
		Book:                  domain.Book{ID: "book", LanguageTag: "de"},
		Acquired:              &domain.SourceMaterialSummary{Signals: testAnalyzed},
		CoverageMatureTokens:  974,
		CoverageInStudyTokens: 981,
		CoverageTotalTokens:   1000,
	}
	render := func(view bookDetailView) string {
		var output bytes.Buffer
		require.NoError(t, BookKeyFigures(view).Render(context.Background(), &output))
		return output.String()
	}

	html := render(bookDetailView{Book: analysed, ReadingTime: bookReadingTimeView{Time: domain.BookReadingTime{Total: 28 * time.Minute, Visits: 9}, Days: domain.BookReadingDays{Count: 4}}})
	requireInOrder(t, html,
		`data-reading-position="none">No position yet<`,
		`<time data-reading-time-total datetime="PT0H28M0S">28 min</time>`,
		`on <span data-reading-days-count>4</span> days`,
		`data-comprehension-mature>97.4%<`, `974 of 1,000 occurrences`,
		`data-comprehension-in-study>0.7%<`, `data-comprehension-gap>16 more words to reach 99%<`,
	)
	assert.NotContains(t, html, "with words in study", "In study is the share in study but not yet Mature")

	bare := render(bookDetailView{Book: domain.MyBook{Book: domain.Book{ID: "book"}}})
	for _, absent := range []string{"Reading time", "Mature", "In study", "0.0%"} {
		assert.NotContains(t, bare, absent, "a figure the Book does not have is left out")
	}
	assert.Contains(t, bare, "No position yet")

	failed := render(bookDetailView{Book: analysed, ReadingTime: bookReadingTimeView{Failed: true}})
	assert.NotContains(t, failed, "data-reading-time-total", "a failed Reading time read shows no figure")
}

func TestBookKeyFiguresShowThePositionDeviceAndAge(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	position := &domain.ReadingPosition{Fraction: 0.375, Source: domain.PositionSourceProgressSync, DeviceName: "Palma 2", RecordedAt: now.Add(-2 * time.Hour)}
	var output bytes.Buffer
	require.NoError(t, bookPositionFigure(position, now).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, `data-reading-position="37">37%<`)
	assert.Contains(t, html, `from Palma 2, <time`)
	assert.Contains(t, html, `title="December 3, 2026, 11:00">2 hours ago</time>`, "the tooltip is local time")
}

func TestBookProgressShowsCellsRecentUnitsAndUnplacedSpans(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	share := bookReadingShareView{Total: 58, Units: []bookReadingShareUnit{
		{Title: "Kapitel Eins", Share: 100, LastRead: now.Add(-48 * time.Hour)},
		{Title: "Kapitel Zwei", Share: 75, LastRead: now.Add(-2 * time.Hour)},
		{Title: "Kapitel Drei"},
	}}
	view := bookDetailView{Now: now, ReadingShare: share, ReadSpans: bookReadSpansView{Total: 2, Counts: []bookReadSpanReasonCount{{Label: "another file", Count: 2}}}}
	var output bytes.Buffer
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))
	html := output.String()
	assert.Contains(t, html, `aria-label="Reading progress by section: Kapitel Eins 100%, Kapitel Zwei 75%, 1 other section not read"`)
	assert.Equal(t, 3, strings.Count(html, `class="book-progress__cell"`), "one cell per selected unit")
	assert.Contains(t, html, `style="height:75%;"`)
	_, recent, found := strings.Cut(html, `aria-label="Read most recently"`)
	require.True(t, found)
	recent, _, _ = strings.Cut(recent, "</ul>")
	requireInOrder(t, recent, "Kapitel Zwei", "Kapitel Eins")
	assert.NotContains(t, recent, "Kapitel Drei", "a unit never read is not among the recent ones")
	assert.Equal(t, 3, strings.Count(html, "data-reading-share-unit>"), "every unit stays listed behind the disclosure")
	assert.Contains(t, html, `id="book-detail-read-spans"`)
	assert.Contains(t, html, "2 reading stretches couldn&#39;t be placed")

	output.Reset()
	require.NoError(t, BookProgress(bookDetailView{Now: now}).Render(context.Background(), &output))
	assert.Empty(t, strings.TrimSpace(output.String()), "nothing read, nothing unplaced and no anchored sentence shows no card")
}

func TestBookReadingShareLabelCountsTheUnreadSections(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Reading progress by section: no section read yet", bookReadingShareLabel(bookReadingShareView{Units: []bookReadingShareUnit{{Title: "Eins"}}}))
	assert.Equal(t, "Reading progress by section: Eins 100%", bookReadingShareLabel(bookReadingShareView{Units: []bookReadingShareUnit{{Title: "Eins", Share: 100}}}))
	assert.Equal(t, "Reading progress by section: Eins 16%, 2 other sections not read", bookReadingShareLabel(bookReadingShareView{Units: []bookReadingShareUnit{{Title: "Eins", Share: 16}, {Title: "Zwei"}, {Title: "Drei"}}}))
	first, last := bookReadingShareEnds(bookReadingShareView{Units: []bookReadingShareUnit{{Title: "Eins"}}})
	assert.Empty(t, first+last, "a single unit has no end labels")
}

func TestBookReadingDaysUseShortDatesAndBarsAgainstTheLongestDay(t *testing.T) {
	t.Parallel()
	days := []domain.ReadingDayTime{{Day: "2026-12-03", Total: 6 * time.Minute}, {Day: "2026-11-29", Total: 15 * time.Minute}}
	assert.Equal(t, "Dec 3, 2026", bookReadingDayLabel("2026-12-03"))
	assert.Equal(t, "not-a-day", bookReadingDayLabel("not-a-day"))
	assert.Equal(t, "width:40.000%", bookReadingDayWidth(days, days[0]))
	assert.Equal(t, "width:100.000%", bookReadingDayWidth(days, days[1]))
	assert.Equal(t, "width:0.000%", bookReadingDayWidth([]domain.ReadingDayTime{{Day: "2026-12-03"}}, domain.ReadingDayTime{Day: "2026-12-03"}))
}

func TestBookDocumentDigestKeepsBothEnds(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "ec9ea0ac…8fd9fe8d", bookDocumentDigest("ec9ea0ac11111111111111111111111111111111111111118fd9fe8d"))
	assert.Equal(t, "short", bookDocumentDigest("short"))
}

func TestBookLanguageNameIsTheEnglishName(t *testing.T) {
	t.Parallel()
	named := func(tag string) domain.MyBook {
		return domain.MyBook{Book: domain.Book{LanguageTag: tag}}
	}
	for _, test := range []struct {
		name string
		tag  string
		want string
	}{
		{"German", "de", "German"},
		{"Italian", "it", "Italian"},
		{"French", "fr", "French"},
		{"Greek", "el", "Greek"},
		{"Latin", "la", "Latin"},
		{"Ancient Greek", "grc", "Ancient Greek"},
	} {
		t.Run(test.name, func(t *testing.T) {
			require.Equal(t, test.want, bookLanguageName(named(test.tag)))
		})
	}
	t.Run("an unparseable tag is shown as it is", func(t *testing.T) {
		require.Equal(t, "!!", bookLanguageName(named("!!")))
	})
}

func TestBookWordsRecoveryNamesTheStudyLanguageInEnglish(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	require.NoError(t, BookWords(bookWordsView{BookID: "book", Language: "fr", Problem: bookWordsFailed}).Render(t.Context(), &output))
	require.Contains(t, output.String(), "Study language: French.")
	require.NotContains(t, output.String(), "Study language: fr")
}

func TestBookAnalysisCardSaysTheStateAndKeepsCodesBehindTechnicalDetails(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	analysed := domain.MyBook{
		Book:                 domain.Book{ID: "book", LanguageTag: "de"},
		Acquired:             &domain.SourceMaterialSummary{Signals: testAnalyzed, AnalysisRunID: "run-1"},
		CoverageMatureTokens: 10, CoverageTotalTokens: 100,
	}
	failed := domain.MyBook{Book: analysed.Book, Acquired: &domain.SourceMaterialSummary{Signals: testFailed}}
	updating := domain.MyBook{Book: analysed.Book, Acquired: &domain.SourceMaterialSummary{Signals: testAnalyzed}}
	render := func(book domain.MyBook) string {
		var output bytes.Buffer
		require.NoError(t, BookDetailActions(book, domain.ClassifyBookState(book, now, nil), "csrf", false, now).Render(context.Background(), &output))
		return output.String()
	}

	html := render(analysed)
	assert.Contains(t, html, `book-analysis__dot--green`)
	assert.Contains(t, html, `>Analysed.<`)
	_, technical, found := strings.Cut(html, "<summary>Technical details</summary>")
	require.True(t, found, "codes sit behind the Technical details disclosure")
	assert.Contains(t, technical, "<code>run-1</code>")
	before, _, _ := strings.Cut(html, "Technical details")
	assert.NotContains(t, before, "<code>", "no code outside the disclosure")

	failedHTML := render(failed)
	assert.Contains(t, failedHTML, `book-analysis__dot--red`)
	assert.Contains(t, failedHTML, "Analysis failed.")

	assert.Contains(t, render(updating), "Coverage updating.")
	assert.Contains(t, render(domain.MyBook{Book: analysed.Book}), "No analysis evidence for this Book yet.")
}

func TestBookDetailOffersNoRecoveryForAnUnavailableBook(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	ready := domain.NewReadyLanguages([]string{"de"})
	signals := testFailed
	signals.FailureCode = domain.BookPreparationCodeDependencyParsingUnavailable
	book := domain.MyBook{
		Book:     domain.Book{ID: "book", Title: "Le livre indisponible", LanguageTag: "fr"},
		Acquired: &domain.SourceMaterialSummary{Signals: signals},
	}
	state := domain.ClassifyBookState(book, now, ready)
	require.Equal(t, domain.BookStateUnavailable, state.Group)
	view := bookDetailView{Book: book, Now: now, Ready: ready, State: state}

	var summary bytes.Buffer
	require.NoError(t, BookDetailSummary(view, "csrf").Render(context.Background(), &summary))
	t.Run("the status line is calm", func(t *testing.T) {
		require.Contains(t, summary.String(), `class="book-hero__status book-hero__status--calm"`)
		require.NotContains(t, summary.String(), `data-needs-action`)
	})
	t.Run("the status line explains in plain words", func(t *testing.T) {
		require.Contains(t, summary.String(), "This server can&#39;t analyse this Book&#39;s language. You can still read it without word counts.")
	})
	t.Run("the status line offers no action", func(t *testing.T) {
		require.NotContains(t, summary.String(), "<form")
	})

	var actions bytes.Buffer
	require.NoError(t, BookDetailActions(book, state, "csrf", false, now).Render(context.Background(), &actions))
	t.Run("the Analysis card offers no retry", func(t *testing.T) {
		require.NotContains(t, actions.String(), "/reanalyze")
		require.NotContains(t, actions.String(), "Retry")
	})
	t.Run("the Analysis card offers no Remove", func(t *testing.T) {
		require.NotContains(t, actions.String(), "Remove from Reading", "Book detail no longer removes a Book")
	})

	var more bytes.Buffer
	require.NoError(t, BookMoreActions(book, state, "csrf").Render(context.Background(), &more))
	t.Run("More actions offers no retry", func(t *testing.T) {
		require.NotContains(t, more.String(), "/reanalyze")
	})
	t.Run("More actions offers no Remove", func(t *testing.T) {
		require.NotContains(t, more.String(), "Remove from Reading")
	})
	t.Run("More actions renders no empty disclosure", func(t *testing.T) {
		require.Empty(t, strings.TrimSpace(more.String()), "a Book with no action gets no disclosure")
	})
}

func TestBookAnalysisCardShowsADeviceFileFailureNoticeOnlyWhileItFailed(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	book := domain.MyBook{
		Book:        domain.Book{ID: "book-1", Title: "Anabasis", LanguageTag: "grc"},
		ReadingUnit: &domain.BookReadingUnit{WorkTitle: "Anabasis"},
	}
	render := func(book domain.MyBook) string {
		var output bytes.Buffer
		require.NoError(t, BookDetailActions(book, domain.ClassifyBookState(book, now, nil), "csrf", false, now).Render(context.Background(), &output))
		return output.String()
	}

	assert.NotContains(t, render(book), "device file", "nothing failed, so no notice")

	failed := book
	failed.ClassicalGeneration = &domain.ClassicalGenerationFailure{Code: domain.BookPreparationCodeClassicalGenerationMismatch}
	html := render(failed)
	requireMarkup(t, html,
		`data-classical-generation-failed`,
		`<strong>Couldn&#39;t make the device file.</strong>`,
		`The text no longer matches the published analysis, so no device file was made.`,
		`action="/reading/books/book-1/retry-device-file"`,
		`<input type="hidden" name="return_to" value="/books/book-1">`,
		`aria-label="Retry making the device file for Anabasis">Retry</button>`,
	)

	withdrawn := book
	withdrawn.ClassicalGeneration = &domain.ClassicalGenerationFailure{Code: domain.BookPreparationCodeDefinitionWithdrawn}
	assert.Contains(t, render(withdrawn), "definition was withdrawn")

	unrecorded := book
	unrecorded.ClassicalGeneration = &domain.ClassicalGenerationFailure{}
	assert.Contains(t, render(unrecorded), "The device file could not be made.", "an unrecorded code still explains the failure")
}

func TestBookAnalysisTechnicalDetailsShowTheActiveJobInUTC(t *testing.T) {
	t.Parallel()
	since := time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	book := domain.MyBook{
		Book:            domain.Book{ID: "book", LanguageTag: "de"},
		ReadingBucket:   domain.ReadingBucketToRead,
		EPUBAcquisition: &domain.EPUBAcquisitionStatus{State: domain.JobLifecycleRunning, Since: since},
	}
	details := map[string]string{}
	for _, detail := range bookAnalysisTechnicalDetails(book) {
		details[detail.Term] = detail.Value
	}
	assert.Equal(t, "2026-12-03T08:00:00Z", details["Job since"])
	assert.Contains(t, details["Job"], string(domain.JobLifecycleRunning))
	assert.Equal(t, PillBlue, bookAnalysisDotTone(book, domain.ClassifyBookState(book, since, nil), comprehensionView{}))
}

func TestBookWordsStateFilterIsARealFilter(t *testing.T) {
	t.Parallel()
	view, problem, status := parseBookWordsRequest(url.Values{"state": {"in-study"}, "q": {"ha"}}, "de", "book", bookWordsComingUpOffered)
	assert.Equal(t, bookWordsReady, problem)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, domain.VocabularyStudyInStudy, view.Query.StudyState)
	assert.True(t, view.Filtered())

	marked, problem, status := parseBookWordsRequest(url.Values{"state": {"marked-known"}}, "de", "book", bookWordsComingUpOffered)
	assert.Equal(t, bookWordsReady, problem)
	assert.Equal(t, http.StatusOK, status)
	assert.Equal(t, domain.VocabularyStudyMarkedKnown, marked.Query.StudyState)
	assert.Equal(t, "Marked known", bookWordStateLabel("marked-known"))
	require.Len(t, bookWordStateOptions, 6)
	assert.Equal(t, bookWordStateOption{Value: "marked-known", Label: "Marked known"}, bookWordStateOptions[4], "Marked known follows Mature in the filter")

	for _, malformed := range []string{"known", " mature", "Mature"} {
		_, problem, status = parseBookWordsRequest(url.Values{"state": {malformed}}, "de", "book", bookWordsComingUpOffered)
		assert.Equal(t, bookWordsStateMalformed, problem, malformed)
		assert.Equal(t, http.StatusBadRequest, status, malformed)
	}
	assert.Equal(t, "In study", bookWordStateLabel("in-study"))
	assert.Equal(t, "/books/book?state=mature", bookWordsClearPrefixURL(bookWordsView{BookID: "book", Prefix: "x", State: "mature"}))
	assert.Equal(t, "/books/book?q=x", bookWordsAllStatesURL(bookWordsView{BookID: "book", Prefix: "x", State: "mature"}))
	assert.Equal(t, "/books/book?q=x&state=mature", bookWordsFirstPageURL(bookWordsView{BookID: "book", Prefix: "x", State: "mature"}))
}

func TestBookWordsSummaryNamesTheAppliedFilters(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "1 word in this Book", bookWordsSummary(bookWordsView{Page: domain.VocabularyBrowsePage{Total: 1}}))
	assert.Equal(t, "1,204 words in this Book · In study · starting with “ha”", bookWordsSummary(bookWordsView{Prefix: "ha", State: "in-study", Page: domain.VocabularyBrowsePage{Total: 1204}}))
}

func TestBookDetailRefusesAnUnknownStudyStateWithAWayBack(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=known&q=ha", nil, cookies)
	require.Equal(t, http.StatusBadRequest, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "That Study state is not available")
	assert.Contains(t, body, "Not yet introduced, In study, Mature, Marked known or Discarded")
	assert.Contains(t, body, `href="/books/`+fixtures.BookID+`?q=ha">Show all states</a>`)
	assert.NotContains(t, body, `id="vocabulary-browse-results"`, "no results are substituted")
}

func TestBookDetailFiltersWordsByStudyState(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := readingFixtureSession(t)
	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=mature", nil, cookies)
	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	_, list, found := strings.Cut(body, `id="vocabulary-browse-results"`)
	require.True(t, found)
	assert.Contains(t, list, `data-study-state>Mature</span>`)
	assert.NotContains(t, list, `data-study-state>In study</span>`)
	assert.NotContains(t, list, `data-study-state>Not yet introduced</span>`)
	assert.Contains(t, list, "1 word in this Book · Mature")
	assert.Contains(t, list, `autofocus`, "a filtered view focuses the results heading")
	assert.Contains(t, body, `<option value="mature" selected>Mature</option>`)
	assert.Contains(t, list, "from_state=mature", "Concordance keeps the filter for the way back")

	empty := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=discarded", nil, cookies)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Contains(t, empty.Body.String(), "No words in this Book are Discarded.")
	assert.Contains(t, empty.Body.String(), ">Show all states</a>")

	both := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?state=mature&q=ge", nil, cookies)
	require.Equal(t, http.StatusOK, both.Code)
	assert.Contains(t, both.Body.String(), "No Mature words in this Book match this canonical-lemma prefix.")
	assert.Contains(t, both.Body.String(), ">Clear prefix</a>")
}

func TestBrowseOriginCarriesTheStudyStateFilter(t *testing.T) {
	t.Parallel()
	origin := parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyPrefix: {"ha"}, originKeyState: {"in-study"}, originKeyPage: {"2"}})
	require.True(t, origin.Active())
	assert.Equal(t, "in-study", origin.State)
	assert.Equal(t, "in-study", origin.Values().Get(originKeyState))
	assert.Equal(t, "/books/book?page=2&q=ha&state=in-study", origin.ReturnURL())
	assert.False(t, parseBrowseOrigin(url.Values{originKeyBook: {"book"}, originKeyState: {"known"}}).Active(), "an unknown state drops the whole origin")
	assert.True(t, safeConcordanceReturnKeys(url.Values{"term": {"haus"}, originKeyBook: {"book"}, originKeyState: {"mature"}}))
}

func TestLookupHeadWordFallsBackToTheMarkedText(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "Wort", lookupHeadWord(domain.BookLookup{Word: "Wort", Selection: "Wörter"}))
	assert.Equal(t, "Wörter", lookupHeadWord(domain.BookLookup{Selection: "Wörter"}))
	assert.Equal(t, "unknown", bookWordStateLabel("unknown"), "a value outside the filter is shown as it is")
}

func TestBookAnalysisTechnicalDetailsNameAnOrphanedRun(t *testing.T) {
	t.Parallel()
	signals := testRunning
	signals.RunWorkGone = true
	signals.RunSince = time.Date(2026, 12, 3, 8, 0, 0, 0, time.UTC)
	details := map[string]string{}
	for _, detail := range bookAnalysisTechnicalDetails(domain.MyBook{Acquired: &domain.SourceMaterialSummary{Signals: signals}}) {
		details[detail.Term] = detail.Value
	}
	assert.Equal(t, "orphaned: no live River job", details["Job runner"])
}

// technicalDetailsOf indexes a Book's Technical details by term.
func technicalDetailsOf(book domain.MyBook) map[string]string {
	details := map[string]string{}
	for _, detail := range bookAnalysisTechnicalDetails(book) {
		details[detail.Term] = detail.Value
	}
	return details
}

func TestBookAnalysisTechnicalDetailsNameTheMarkupConvention(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	book := domain.MyBook{Book: domain.Book{ID: "book", LanguageTag: "de"}}

	t.Run("a v2 snapshot under the base convention reads Base", func(t *testing.T) {
		t.Parallel()
		book := book
		book.SnapshotConvention = &domain.SnapshotConvention{SchemaVersion: domain.ExtractedUnitsSchemaVersionV2}
		assert.Equal(t, "Base", technicalDetailsOf(book)["Markup convention"])
	})
	t.Run("a v2 snapshot under a matched producer convention names it and its version", func(t *testing.T) {
		t.Parallel()
		book := book
		book.SnapshotConvention = &domain.SnapshotConvention{
			SchemaVersion:     domain.ExtractedUnitsSchemaVersionV2,
			MatchedConvention: domain.MatchedConvention{Identity: "reclam", Version: 1},
		}
		assert.Equal(t, "Reclam, version 1", technicalDetailsOf(book)["Markup convention"])
	})
	t.Run("a v1 snapshot has no Markup convention row", func(t *testing.T) {
		t.Parallel()
		book := book
		book.SnapshotConvention = &domain.SnapshotConvention{SchemaVersion: domain.ExtractedUnitsSchemaVersionV1}
		_, ok := technicalDetailsOf(book)["Markup convention"]
		assert.False(t, ok)
	})
	t.Run("a Book without a current snapshot has no Markup convention row", func(t *testing.T) {
		t.Parallel()
		_, ok := technicalDetailsOf(book)["Markup convention"]
		assert.False(t, ok)
	})
	t.Run("the rendered Analysis card shows the row behind Technical details", func(t *testing.T) {
		t.Parallel()
		reclam := book
		reclam.SnapshotConvention = &domain.SnapshotConvention{
			SchemaVersion:     domain.ExtractedUnitsSchemaVersionV2,
			MatchedConvention: domain.MatchedConvention{Identity: "reclam", Version: 1},
		}
		var output bytes.Buffer
		require.NoError(t, BookDetailActions(reclam, domain.ClassifyBookState(reclam, now, nil), "csrf", false, now).Render(context.Background(), &output))
		html := output.String()
		_, technical, found := strings.Cut(html, "<summary>Technical details</summary>")
		require.True(t, found)
		assert.Contains(t, technical, "<dt>Markup convention</dt>")
		assert.Contains(t, technical, "<dd><code>Reclam, version 1</code></dd>")
	})
}

func TestBookAnalysisTechnicalDetailsNameTheUnmatchedVerseLayoutValues(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	book := domain.MyBook{Book: domain.Book{ID: "book", LanguageTag: "de"}}
	book.SnapshotConvention = &domain.SnapshotConvention{SchemaVersion: domain.ExtractedUnitsSchemaVersionV2}

	t.Run("a firing diagnostic shows the rounded values from its result", func(t *testing.T) {
		t.Parallel()
		firing := book
		firing.UnmatchedVerseLayout = &domain.UnmatchedVerseLayoutResult{
			Judged: true,
			Fired:  true,
			S1:     0.551,
			S2:     33,
			S3:     0.1514,
		}
		assert.Equal(t, "bare line numbers 15%, median group 33 characters, open endings 55%",
			technicalDetailsOf(firing)["Unmatched verse layout"])
	})
	t.Run("percentages round half up to whole numbers", func(t *testing.T) {
		t.Parallel()
		half := book
		half.UnmatchedVerseLayout = &domain.UnmatchedVerseLayoutResult{
			Judged: true,
			Fired:  true,
			S1:     0.125,
			S2:     45,
			S3:     0.125,
		}
		assert.Equal(t, "bare line numbers 13%, median group 45 characters, open endings 13%",
			technicalDetailsOf(half)["Unmatched verse layout"])
	})
	t.Run("exact halves represented just below .5 still round half up", func(t *testing.T) {
		t.Parallel()
		exactHalf := book
		exactHalf.UnmatchedVerseLayout = &domain.UnmatchedVerseLayoutResult{
			Judged: true,
			Fired:  true,
			S1:     57.0 / 200.0,
			S2:     45,
			S3:     29.0 / 200.0,
		}
		assert.Equal(t, "bare line numbers 15%, median group 45 characters, open endings 29%",
			technicalDetailsOf(exactHalf)["Unmatched verse layout"])
	})
	t.Run("a judged diagnostic that did not fire has no row", func(t *testing.T) {
		t.Parallel()
		quiet := book
		quiet.UnmatchedVerseLayout = &domain.UnmatchedVerseLayoutResult{Judged: true}
		_, ok := technicalDetailsOf(quiet)["Unmatched verse layout"]
		assert.False(t, ok)
	})
	t.Run("an unjudged Book has no row", func(t *testing.T) {
		t.Parallel()
		_, ok := technicalDetailsOf(book)["Unmatched verse layout"]
		assert.False(t, ok)
	})
	t.Run("the rendered Analysis card shows the row after Markup convention behind Technical details", func(t *testing.T) {
		t.Parallel()
		firing := book
		firing.UnmatchedVerseLayout = &domain.UnmatchedVerseLayoutResult{
			Judged: true,
			Fired:  true,
			S1:     0.551,
			S2:     33,
			S3:     0.1514,
		}
		var output bytes.Buffer
		require.NoError(t, BookDetailActions(firing, domain.ClassifyBookState(firing, now, nil), "csrf", false, now).Render(context.Background(), &output))
		html := output.String()
		_, technical, found := strings.Cut(html, "<summary>Technical details</summary>")
		require.True(t, found)
		assert.Contains(t, technical,
			"<dt>Unmatched verse layout</dt><dd><code>bare line numbers 15%, median group 33 characters, open endings 55%</code></dd>")
		conventionAt := strings.Index(technical, "<dt>Markup convention</dt>")
		layoutAt := strings.Index(technical, "<dt>Unmatched verse layout</dt>")
		require.NotEqual(t, -1, conventionAt)
		require.NotEqual(t, -1, layoutAt)
		assert.Less(t, conventionAt, layoutAt, "Unmatched verse layout follows Markup convention")
	})
}

func TestBookReadingShareRecentKeepsTheNewestUnits(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 3, 12, 0, 0, 0, time.UTC)
	var share bookReadingShareView
	for i := range 5 {
		share.Units = append(share.Units, bookReadingShareUnit{Title: string(rune('A' + i)), Share: 10, LastRead: now.Add(time.Duration(i) * time.Hour)})
	}
	recent := bookReadingShareRecent(share, 3)
	require.Len(t, recent, 3)
	assert.Equal(t, []string{"E", "D", "C"}, []string{recent[0].Title, recent[1].Title, recent[2].Title})
}
