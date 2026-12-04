package webapp

import (
	"bytes"
	"context"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderHero(t *testing.T, item readingBookView) string {
	t.Helper()
	var output bytes.Buffer
	require.NoError(t, CurrentReadingHero(item, "csrf-token", false).Render(context.Background(), &output))
	return output.String()
}

func heroTestBook() readingBookView {
	item := testReadingBook("goal", "Der lange Weg nach Hause", testAnalyzed)
	item.Book.BookAuthor = "A. Reader"
	item.Book.AnalysisRunID = "run"
	item.Book.CorpusID = "corpus"
	item.Cover = domain.BookCover{State: domain.BookCoverAvailable, Width: 200, Height: 300}
	item.ReadingSince = time.Date(2026, time.January, 3, 12, 0, 0, 0, time.UTC)
	item.Coverage = &domain.AnalysisCoverage{AnalyzableTokenCount: 1000, MatureTokenCount: 925, InStudyTokenCount: 950}
	return item
}

func requireInOrder(t *testing.T, html string, parts ...string) {
	t.Helper()
	last := -1
	for _, part := range parts {
		index := strings.Index(html, part)
		require.GreaterOrEqual(t, index, 0, "missing %q in %s", part, html)
		require.Greater(t, index, last, "%q is out of order in %s", part, html)
		last = index
	}
}

func TestCurrentReadingHeroShowsEveryElementInOrder(t *testing.T) {
	t.Parallel()
	html := renderCurrentReadingSection(t, func() *readingBookView { item := heroTestBook(); return &item }(), "", "", "")

	requireInOrder(t, html,
		`aria-labelledby="current-reading-title"`,
		`class="book-cover-media__image"`,
		`Currently reading`,
		`<h2 id="current-reading-title" class="current-hero__title" lang="de"><a href="/books/goal">Der lange Weg nach Hause</a></h2>`,
		`<span class="current-hero__author" lang="de">A. Reader</span>`,
		`· reading since <time datetime="2026-01-03">January 3, 2026</time>`,
		`data-comprehension-mature`,
		`Book details</a>`,
	)
	assert.NotContains(t, html, "Mark reading finished", "Finish is retired")
	assert.NotContains(t, html, "End current reading", "End is retired")
	assert.NotContains(t, html, "data-needs-action", "a ready Book has no status line")
	assert.NotContains(t, html, "Analysis details")
	assert.Contains(t, html, `id="journey-book-goal"`, "the hero keeps the Book anchor for focus")
	assert.NotContains(t, html, `aria-label="Current reading"`)
}

func TestCurrentReadingHeroIsAbsentWithoutACurrentReading(t *testing.T) {
	t.Parallel()
	html := renderCurrentReadingSection(t, nil, "", "", "")
	assert.NotContains(t, html, "current-hero")
	assert.NotContains(t, html, "Book details")
	assert.Contains(t, html, "No current Book yet")
}

func TestCurrentReadingHeroKeepsItsShapeWithoutACover(t *testing.T) {
	t.Parallel()
	item := heroTestBook()
	item.Cover = domain.BookCover{State: domain.BookCoverUnavailable}
	html := renderHero(t, item)
	assert.Contains(t, html, `class="book-cover-media__placeholder"`)
	assert.Contains(t, html, `class="title-plate__title">Der lange Weg nach Hause</span>`)
	assert.NotContains(t, html, "book-cover-media__image")
	requireInOrder(t, html, "current-hero__cover", "Currently reading", "current-hero__title", "Book details")
}

func TestCurrentReadingHeroStatusLineAppearsOnlyWhenTheBookNeedsAction(t *testing.T) {
	t.Parallel()
	ready := heroTestBook()
	assert.NotContains(t, renderHero(t, ready), "data-needs-action")

	updating := heroTestBook()
	updating.Coverage = nil
	updating.CountsUpdating = true
	assert.NotContains(t, renderHero(t, updating), "data-needs-action", "an updating Book needs nothing from the learner")

	queued := testReadingBook("queued", "Queued", testQueued)
	assert.NotContains(t, renderHero(t, queued), "data-needs-action")

	for _, test := range []struct {
		name  string
		item  func() readingBookView
		label string
	}{
		{"failed analysis", func() readingBookView {
			item := testReadingBook("failed", "Failed", testFailed)
			item.Book.Source.MediaType = "application/epub+zip"
			return item
		}, "Analysis failed."},
		{"stale analysis", func() readingBookView { return testReadingBook("stale", "Stale", testStale) }, "Analysis out of date."},
		{"failed re-analysis", func() readingBookView {
			item := heroTestBook()
			item.Book.Signals.LatestRun = domain.RunFailed
			return item
		}, "Re-analysis failed."},
		{"missing Book language", func() readingBookView {
			item := heroTestBook()
			item.LanguageMissing = true
			return item
		}, "Choose a Book language."},
	} {
		t.Run(test.name, func(t *testing.T) {
			html := renderHero(t, test.item())
			assert.Contains(t, html, `data-needs-action`)
			assert.Contains(t, html, "<strong>"+test.label+"</strong>")
			requireInOrder(t, html, "current-hero__title", "data-needs-action", "current-hero__actions")
		})
	}
}

func TestCurrentReadingHeroLinksTheTitleToBookDetailEvenWithoutReadyAnalysis(t *testing.T) {
	t.Parallel()
	html := renderHero(t, testReadingBook("goal", "Not yet", testNoContent))
	assert.Contains(t, html, `<h2 id="current-reading-title" class="current-hero__title" lang="de"><a href="/books/goal">Not yet</a></h2>`)
	assert.Contains(t, html, `Book details</a>`)
	assert.NotContains(t, html, "Open Book", "there is no in-app reader to open")
}

func TestCurrentReadingHeroShowsAClassicalWorkOnce(t *testing.T) {
	t.Parallel()
	item := heroTestBook()
	item.Book.BookTitle = "Iliad (registered copy)"
	item.Book.BookAuthor = "Homer"
	item.Book.Source.Language = "grc"
	item.ReadingUnit = &domain.BookReadingUnit{WorkTitle: "Iliad", OriginalTitle: "Ἰλιάς"}
	html := renderHero(t, item)
	assert.Equal(t, 1, strings.Count(html, "<article"), "one hero")
	assert.Contains(t, html, `class="current-hero__title" lang="grc"><a href="/books/goal">Iliad</a>`, "the Work title, not the registered copy")
	assert.NotContains(t, html, "registered copy")
	assert.Contains(t, html, `<p class="current-hero__original" lang="grc">Ἰλιάς</p>`)
	requireInOrder(t, html, "current-hero__title", "current-hero__original", "current-hero__author")
}

func TestCurrentReadingHeroStatusLineForClassicalPreparation(t *testing.T) {
	t.Parallel()
	prepared := func(status domain.ClassicalPreparationStatus) readingBookView {
		book := classicalStatusBook(status)
		item := testReadingBook("greek", "Anabasis", testNoContent)
		item.ReadingUnit = book.ReadingUnit
		item.ClassicalPreparation = book.ClassicalPreparation
		return item
	}

	running := renderHero(t, prepared(domain.ClassicalPreparationStatus{State: domain.ClassicalPreparationRunning, CurrentRevision: 1}))
	assert.NotContains(t, running, "data-needs-action", "preparation in progress needs nothing from the learner")

	failed := renderHero(t, prepared(domain.ClassicalPreparationStatus{Stage: domain.BookPreparationStageFetch, CurrentRevision: 1}))
	assert.Contains(t, failed, "data-needs-action")
	assert.Contains(t, failed, "<strong>"+classicalAssessmentUnavailable+".</strong>")
}

func TestCurrentReadingHeroShowsReadyCoverageAsTheComprehensionBar(t *testing.T) {
	t.Parallel()
	html := renderHero(t, heroTestBook())
	requireInOrder(t, html,
		`How much of this book you can read`,
		`1,000 word occurrences`,
		`class="comprehension-bar" role="img" aria-label="92.5% Mature, 2.5% in study, 5.0% not yet studied"`,
		`style="width:92.500%;"`,
		`style="width:2.500%;"`,
		`Mature</span>`,
		`data-comprehension-mature>92.5%</span>`,
		`In study</span>`,
		`data-comprehension-in-study>2.5%</span>`,
		`To reach 95%`,
		`data-comprehension-gap>25 <span class="comprehension-figures__unit">words</span>`,
		`current-hero__actions`,
	)
	assert.NotContains(t, html, "Coverage returns when the counts are ready.")
	assert.NotContains(t, html, "Target coverage")
	assert.NotContains(t, html, "coverage-bar", "the Comprehension bar replaces the old coverage bar")
}

func TestCurrentReadingHeroLeavesOutTheGapAtTheTopBand(t *testing.T) {
	t.Parallel()
	item := heroTestBook()
	item.Coverage = &domain.AnalysisCoverage{AnalyzableTokenCount: 1000, MatureTokenCount: 995, InStudyTokenCount: 1000}
	html := renderHero(t, item)
	assert.Contains(t, html, "data-comprehension-mature>99.5%</span>")
	assert.NotContains(t, html, "To reach")
	assert.NotContains(t, html, "data-comprehension-gap")
}

func TestCurrentReadingHeroShowsUpdatingAndUnavailableCoverageAsWords(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name string
		edit func(*readingBookView)
		word string
	}{
		{"updating", func(item *readingBookView) { item.Coverage = nil; item.CountsUpdating = true }, "Updating"},
		{"unavailable", func(item *readingBookView) { item.Coverage = nil }, "Unavailable"},
		{"statistics unavailable", func(item *readingBookView) { item.StatisticsUnavailable = true }, "Unavailable"},
		{"no analyzable words", func(item *readingBookView) { item.Coverage = &domain.AnalysisCoverage{} }, "Unavailable"},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := heroTestBook()
			test.edit(&item)
			html := renderHero(t, item)
			assert.Equal(t, 2, strings.Count(html, ">"+test.word+"</span>"), "both figures read %q", test.word)
			assert.Contains(t, html, "How much of this book you can read")
			assert.Contains(t, html, "Coverage returns when the counts are ready.")
			assert.NotContains(t, html, "0.0%")
			assert.NotContains(t, html, "comprehension-bar", "no coverage, no bar")
			assert.NotContains(t, html, "word occurrences")
			assert.NotContains(t, html, "data-needs-action", "words in place of figures are not a status line")
		})
	}
}

func TestCurrentReadingHeroOffersBoostAndListsActiveBoostProgress(t *testing.T) {
	t.Parallel()
	item := heroTestBook()
	item.CanBoost = true
	html := renderHero(t, item)
	assert.Contains(t, html, `action="/books/goal/boost"`)
	assert.Contains(t, html, `name="csrf_token" value="csrf-token"`)
	assert.Contains(t, html, `data-boost-book`)
	assert.NotContains(t, html, `name="return_to"`, "the hero returns to Reading, the default")
	assert.NotContains(t, html, "data-current-reading-boost", "no active Boost, no progress line")

	item.Boosts = []domain.BoostProgress{{Done: 3, Total: 30}, {Done: 30, Total: 30}}
	html = renderHero(t, item)
	assert.Equal(t, 2, strings.Count(html, "data-current-reading-boost"))
	assert.Contains(t, html, "3 of 30")
	assert.Contains(t, html, "30 of 30")
	requireInOrder(t, html, "data-comprehension-mature", "data-current-reading-boost", "current-hero__actions", "data-boost-book")
	assert.Contains(t, html, `aria-describedby="current-reading-boost-hint"`)
	assert.Contains(t, html, "Boost studies this book's most frequent new words first.")
}

func TestCurrentReadingBoostIsOfferedOnlyWhereTheServerWouldAcceptIt(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		change func(*readingBookView)
		want   bool
	}{
		{"ready", func(*readingBookView) {}, true},
		{"missing Book language", func(item *readingBookView) { item.LanguageMissing = true }, false},
		{"counts updating", func(item *readingBookView) { item.Coverage = nil; item.CountsUpdating = true }, false},
		{"statistics unavailable", func(item *readingBookView) { item.Coverage = nil; item.StatisticsUnavailable = true }, false},
		{"no coverage loaded", func(item *readingBookView) { item.Coverage = nil }, false},
		{"stale analysis", func(item *readingBookView) { *item = testReadingBook("stale", "Stale", testStale) }, false},
		{"failed analysis", func(item *readingBookView) { *item = testReadingBook("failed", "Failed", testFailed) }, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			item := heroTestBook()
			test.change(&item)
			assert.Equal(t, test.want, canBoostReading(item))
		})
	}
	assert.NotContains(t, renderHero(t, heroTestBook()), "data-boost-book", "a view that cannot boost offers no button")
}

func TestCurrentReadingHeroShowsNoPositionYetAndNoEntryForm(t *testing.T) {
	t.Parallel()
	item := heroTestBook()
	html := renderHero(t, item)

	t.Run("says there is no position", func(t *testing.T) {
		assert.Contains(t, html, `data-reading-position="none"`)
		assert.Contains(t, html, "No position yet")
	})
	t.Run("offers no form", func(t *testing.T) {
		assert.NotContains(t, html, `action="/library/books/`+readingBookID(item)+`/position"`)
		assert.NotContains(t, html, "Page count")
		assert.NotContains(t, html, "Percentage read")
		assert.NotContains(t, html, "Record Reading position")
	})
	t.Run("sits below the hero actions", func(t *testing.T) {
		requireInOrder(t, html, `current-hero__actions`, `Reading position`, `data-reading-position="none"`)
	})
}

func TestCurrentReadingHeroShowsTheFullPosition(t *testing.T) {
	t.Parallel()
	recordedAt := time.Date(2026, time.November, 28, 9, 0, 0, 0, time.UTC)
	item := heroTestBook()
	item.Now = recordedAt.Add(2 * time.Hour)
	item.Position = &domain.ReadingPosition{
		Fraction: 0.352941, Source: domain.PositionSourceProgressSync, DeviceName: "Palma",
		RecordedAt: recordedAt,
	}
	html := renderHero(t, item)

	t.Run("shows the fraction, time and Device", func(t *testing.T) {
		require.Contains(t, html, "<strong>35%</strong>")
		require.Contains(t, html, `<time datetime="2026-11-28T09:00:00Z"`)
		require.Regexp(t, `from Palma, <time [^>]*>2 hours ago</time>`, html)
	})
	t.Run("shows no page place and no empty state", func(t *testing.T) {
		require.NotContains(t, html, "page")
		require.NotContains(t, html, "No position yet")
	})
}

func TestCurrentReadingHeroShowsTheChapterOfADevicePositionOnlyWithAnAnchor(t *testing.T) {
	t.Parallel()
	recordedAt := time.Date(2026, time.March, 2, 9, 0, 0, 0, time.UTC)
	item := heroTestBook()
	item.Now = recordedAt.Add(2 * time.Hour)
	item.Position = &domain.ReadingPosition{
		Fraction: 0.43, Source: domain.PositionSourceProgressSync, DeviceName: "Palma", RecordedAt: recordedAt,
		Chapter: &domain.ChapterAnchor{UnitID: "u", Title: "Zweites Kapitel", Ordinal: 2, UnitCount: 3},
	}
	t.Run("an anchor shows its chapter between the position and the Device", func(t *testing.T) {
		require.Regexp(t, `<strong>43%</strong>\s*· in <span data-reading-chapter>Zweites Kapitel</span>\s*· from Palma`, renderHero(t, item))
	})
	t.Run("no anchor adds nothing", func(t *testing.T) {
		item.Position.Chapter = nil
		require.NotContains(t, renderHero(t, item), "data-reading-chapter")
	})
}
