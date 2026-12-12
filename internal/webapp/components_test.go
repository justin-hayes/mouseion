package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"regexp"
	"testing"
	"time"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderPattern(t *testing.T, component templ.Component, child string) string {
	t.Helper()
	ctx := context.Background()
	if child != "" {
		ctx = templ.WithChildren(ctx, templ.Raw(child))
	}
	var output bytes.Buffer
	require.NoError(t, component.Render(ctx, &output), "render component")
	return output.String()
}

func TestActiveStudyLanguageSwitcherMarksReadOnlyAndNewOptions(t *testing.T) {
	t.Parallel()
	view := &shellView{
		LastLanguage: "de",
		PageLanguage: "de",
		PageKind:     pageKindStudy,
		Options: []activeStudyLanguageOption{
			{Language: "de", DisplayName: "German", HasBooks: true},
			{Language: "it", DisplayName: "Italian", HasBooks: true, NewArrival: true},
			{Language: "el", DisplayName: "Greek", HasBooks: true},
			{Language: "la", DisplayName: "Latin", HasBooks: true},
			{Language: "grc", DisplayName: "Ancient Greek", HasBooks: true},
			{Language: "fr", DisplayName: "French"},
		},
	}
	html := renderPattern(t, ActiveStudyLanguageSwitcher(view, NavigationReading), "")
	requireMarkup(t, html,
		`<select id="active-study-language" name="lang"`,
		`<label for="active-study-language"><span class="site-header__language-label">Study language</span>`,
		`German`,
		`Italian (new)`,
		`Greek`,
		`Latin`,
		`Ancient Greek`,
		`French (no books)`,
		`value="fr"`,
		`<noscript><button class="btn btn-primary" type="submit">Switch language</button></noscript>`,
		`method="get" action="/study-language"`,
	)
	assert.NotContains(t, html, "German (de)")
	assert.NotContains(t, html, "Greek (el)")
	assert.NotContains(t, html, `value="">Choose a study language`, "active language switcher exposes a selectable empty option")
}

func TestActiveStudyLanguageSwitcherIsHiddenWithoutAPageLanguage(t *testing.T) {
	t.Parallel()
	view := &shellView{
		LastLanguage: "de",
		Options:      []activeStudyLanguageOption{{Language: "de", DisplayName: "German", HasBooks: true}},
	}
	html := renderPattern(t, ActiveStudyLanguageSwitcher(view, NavigationReading), "")
	assert.Empty(t, html, "job status and other pages without a language have no picker")
}

func TestActiveStudyLanguageSwitcherIsHiddenOnBookAddressedPages(t *testing.T) {
	t.Parallel()
	// A Book-addressed page (lemma review, deck preparation) has the Book's
	// language as its page language but is not a per-language page kind.
	view := &shellView{
		LastLanguage: "it",
		PageLanguage: "de",
		Options:      []activeStudyLanguageOption{{Language: "de", DisplayName: "German", HasBooks: true}, {Language: "it", DisplayName: "Italian", HasBooks: true}},
	}
	html := renderPattern(t, ActiveStudyLanguageSwitcher(view, NavigationReading), "")
	assert.Empty(t, html, "Book-addressed pages have no picker")
}

func TestActiveStudyLanguageSwitcherIsHiddenWithoutOptions(t *testing.T) {
	t.Parallel()
	html := renderPattern(t, ActiveStudyLanguageSwitcher(&shellView{}, NavigationReading), "")
	assert.Empty(t, html, "empty language switcher rendered markup")
}

func requireMarkup(t *testing.T, html string, fragments ...string) {
	t.Helper()
	for _, fragment := range fragments {
		assert.Contains(t, html, fragment, "markup missing %q\n%s", fragment, html)
	}
}

func TestPageHeaderPattern(t *testing.T) {
	t.Parallel()
	html := renderPattern(t, PageHeader("Reading", "Choose a book to continue.", StatusBadge("Analyzed", StatusSuccess)), `<button type="button">Choose a book</button>`)
	requireMarkup(t, html,
		`<header class="page-header">`,
		`<h1>Reading</h1>`,
		`<p>Choose a book to continue.</p>`,
		`class="page-header__status"`,
		`Analyzed`,
		`<div class="page-header__actions">`,
		`<button type="button">Choose a book</button>`,
	)
}

func TestBreadcrumbPattern(t *testing.T) {
	t.Parallel()
	html := renderPattern(t, Breadcrumb("/reading", "Reading"), "")
	requireMarkup(t, html,
		`<nav class="breadcrumb" aria-label="Breadcrumb">`,
		`href="/reading"`,
		`← Reading`,
	)
}

func TestStatusBadgePattern(t *testing.T) {
	t.Parallel()
	html := renderPattern(t, StatusBadge("Analysis running", StatusInfo), "")
	requireMarkup(t, html,
		`class="status-badge status-badge--info"`,
		`class="status-badge__shape status-badge__shape--ring" aria-hidden="true"`,
		`Analysis running`,
	)
}

func TestStatusBadgeShapeUsesCurrentReadyAndFailureMeaning(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		label, shape string
		tone         StatusTone
	}{
		{label: "Current reading", tone: StatusInfo, shape: "dot"},
		{label: "Deck ready", tone: StatusSuccess, shape: "dot"},
		{label: "Analysis completed", tone: StatusSuccess, shape: "ring"},
		{label: "Analysis queued", tone: StatusInfo, shape: "ring"},
		{label: "Analysis failed", tone: StatusDanger, shape: "diamond"},
	} {
		t.Run(tt.label, func(t *testing.T) {
			html := renderPattern(t, StatusBadge(tt.label, tt.tone), "")
			requireMarkup(t, html, `class="status-badge__shape status-badge__shape--`+tt.shape+`" aria-hidden="true"`)
		})
	}
}

func TestStatusBadgeKeepsOrdinaryReadAndInboxRingShapes(t *testing.T) {
	t.Parallel()
	for _, label := range []string{"To Read", "Inbox", "Read"} {
		t.Run(label, func(t *testing.T) {
			html := renderPattern(t, StatusBadge(label, StatusNeutral), "")
			requireMarkup(t, html, `class="status-badge__shape status-badge__shape--ring" aria-hidden="true"`)
		})
	}
}

func TestBookCoverPlaceholderRendersTitlePlateHiddenFromAssistiveTechnology(t *testing.T) {
	t.Parallel()
	plate := newTitlePlate("Die Verwandlung", "", "", "Franz Kafka")
	html := renderPattern(t, BookCoverMedia("book-1", plate, domain.BookCover{State: domain.BookCoverPending}), "")
	requireMarkup(t, html,
		`class="book-cover-media__placeholder" aria-hidden="true"`,
		`class="title-plate__title">Die Verwandlung</span>`,
		`class="title-plate__author">Franz Kafka</span>`,
		`class="book-cover-media__label">Cover pending</span>`,
	)
	assert.NotContains(t, html, "title-plate__greek")
	assert.NotContains(t, html, "book-cover-media__initial")
}

func TestTitlePlateCarriesOriginalTitleForClassicalBook(t *testing.T) {
	t.Parallel()
	plate := newTitlePlate("Iliad", " Ἰλιάς ", "grc", "Homer")
	html := renderPattern(t, BookCoverMedia("book-1", plate, domain.BookCover{}), "")
	requireMarkup(t, html,
		`class="title-plate__title">Iliad</span>`,
		`class="title-plate__greek" lang="grc">Ἰλιάς</span>`,
		`class="title-plate__author">Homer</span>`,
	)
}

func TestTitlePlateDropsAnOriginalTitleThatRepeatsTheEnglishTitle(t *testing.T) {
	t.Parallel()
	for name, original := range map[string]string{"identical": "Germania", "case": "GERMANIA", "spacing": "  Germania "} {
		t.Run(name, func(t *testing.T) {
			plate := newTitlePlate("Germania", original, "la", "Tacitus")

			assert.Empty(t, plate.OriginalTitle)
			assert.NotContains(t, renderPattern(t, BookCoverMedia("book-1", plate, domain.BookCover{}), ""), "title-plate__greek")
		})
	}
}

func TestBookCoverImageReplacesTitlePlate(t *testing.T) {
	t.Parallel()
	html := renderPattern(t, BookCoverMedia("book-1", newTitlePlate("T", "", "", "A"), domain.BookCover{State: domain.BookCoverAvailable, Width: 10, Height: 15}), "")
	assert.Contains(t, html, "book-cover-media__image")
	assert.NotContains(t, html, "title-plate")
}

func TestBookCoverPlaceholderLabelsEveryState(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		state domain.BookCoverState
		want  string
	}{
		{"none", domain.BookCoverNone, "No cover available"},
		{"pending", domain.BookCoverPending, "Cover pending"},
		{"available without dimensions", domain.BookCoverAvailable, "No cover available"},
		{"unavailable", domain.BookCoverUnavailable, "Cover unavailable"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			html := renderPattern(t, BookCoverMedia("book-1", newTitlePlate("T", "", "", "A"), domain.BookCover{State: tt.state}), "")
			requireMarkup(t, html, `class="book-cover-media__label">`+tt.want+`</span>`)
		})
	}
}

func TestFeedbackPatterns(t *testing.T) {
	t.Parallel()
	errorHTML := renderPattern(t, Feedback(FeedbackError, "Scope not saved", "Review the selected units and try again."), "")
	requireMarkup(t, errorHTML,
		`class="feedback feedback--error"`,
		`role="alert"`,
		`tabindex="-1"`,
		`<strong>Scope not saved</strong>`,
	)

	noticeHTML := renderPattern(t, Feedback(FeedbackInfo, "Analysis queued", "Mouseion will update this page."), "")
	requireMarkup(t, noticeHTML,
		`class="feedback feedback--info"`,
		`role="status"`,
		`aria-live="polite"`,
	)
}

func TestEmptyStatePattern(t *testing.T) {
	t.Parallel()
	empty := renderPattern(t, EmptyState("Your library is empty", "Add a book to begin."), `<a href="/catalogs">Acquire an EPUB</a>`)
	requireMarkup(t, empty,
		`class="empty-state"`,
		`<h2>Your library is empty</h2>`,
		`<div class="empty-state__actions">`,
	)
}

func TestEmptyStateWithIconPattern(t *testing.T) {
	t.Parallel()
	full := renderPattern(t, EmptyStateWithIcon(EmptyIconBook, "Nothing to study yet", "Add a book first."), `<a class="button" href="/catalogs">Browse the Catalog</a>`)
	requireMarkup(t, full,
		`class="empty-state"`,
		`<span class="empty-state__icon" aria-hidden="true">`,
		`<path d="`+string(EmptyIconBook)+`">`,
		`<h2>Nothing to study yet</h2>`,
		`<p>Add a book first.</p>`,
		`<a class="button" href="/catalogs">Browse the Catalog</a>`,
	)

	sentence := renderPattern(t, EmptyStateWithIcon(EmptyIconList, "", "Every document is linked."), "")
	requireMarkup(t, sentence, `<p>Every document is linked.</p>`)
	assert.NotContains(t, sentence, "<h2", "an empty title leaves the heading out")
}

func TestActionAndConfirmationPatterns(t *testing.T) {
	t.Parallel()
	actions := renderPattern(t, ActionGroup(), `<button>Retry</button><button>Cancel</button>`)
	requireMarkup(t, actions,
		`<div class="action-group">`,
		`<button>Retry</button>`,
	)

	confirmation := renderPattern(t, Confirmation("Remove connection", "The catalog connection can be added again later.", StatusDanger), `<form><button>Confirm removal</button></form>`)
	requireMarkup(t, confirmation,
		`<details class="confirmation confirmation--danger">`,
		`<summary>Remove connection</summary>`,
		`class="confirmation__body"`,
		`Confirm removal`,
	)
}

func TestDataDisplayPatterns(t *testing.T) {
	t.Parallel()
	table := renderPattern(t, ResponsiveTable("Analysis history"), `<thead><tr><th>Run</th></tr></thead>`)
	requireMarkup(t, table,
		`class="table-region"`,
		`role="region"`,
		`aria-label="Analysis history"`,
		`tabindex="0"`,
		`<table>`,
	)
}

func TestComponentStylesAvailable(t *testing.T) {
	t.Parallel()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/static/app.css", nil)
	response := httptest.NewRecorder()
	StaticHandler().ServeHTTP(response, request)
	assert.Equal(t, http.StatusOK, response.Code)

	css := response.Body.String()
	for _, selector := range []string{
		".page-header",
		".breadcrumb",
		".status-badge",
		".feedback",
		".empty-state",
		".action-group",
		".resource-card",
		".confirmation",
		".table-region",
		".async-status",
	} {
		assert.Contains(t, css, selector, "application CSS missing component selector %q", selector)
	}
	compactActions := regexp.MustCompile(`(?s)@media \(max-width: 40rem\).*?\.action-group\s*\{[^}]*flex-direction:\s*column`)
	assert.True(t, compactActions.MatchString(css), "compact component styles must stack action groups")
	assert.Contains(t, css, ".confirmation--danger summary", "danger confirmations need a distinct semantic treatment")
}

func TestTitlePlateAppearsOnCatalogMyBooksAndReading(t *testing.T) {
	t.Parallel()
	unit := &domain.BookReadingUnit{WorkTitle: "Iliad", OriginalTitle: "Ἰλιάς"}
	book := domain.MyBook{
		Book:        domain.Book{ID: "book-1", Title: "Iliad", Author: "Homer", LanguageTag: "grc"},
		ReadingUnit: unit,
		Cover:       domain.BookCover{State: domain.BookCoverNone},
	}
	tests := []struct {
		name string
		html string
		want []string
	}{
		{
			name: "Classical card",
			html: renderPattern(t, CatalogEntryCard("csrf", classicalCatalogCard(
				classical.CatalogWork{Key: "iliad", Title: "Iliad", Author: "Homer", OriginalTitle: "Ἰλιάς", Language: "grc"},
				classical.CatalogUnit{Key: "iliad-unit", EditionLabel: "Monro 1902"},
				classicalCatalogView{AddAvailable: true})), ""),
			want: []string{`class="generated-cover__title" lang="grc">Ἰλιάς</span>`, `class="generated-cover__author">Homer</span>`, `class="catalog-entry__detail">Monro 1902</span>`, `<p class="sr-only" lang="grc">Ἰλιάς</p>`},
		},
		{
			name: "Reading row",
			html: renderPattern(t, MyBookRow("csrf", book, time.Time{}, nil, false, nil), ""),
			want: []string{`class="title-plate__title">Iliad</span>`, `class="title-plate__greek" lang="grc">Ἰλιάς</span>`, `class="title-plate__author">Homer</span>`},
		},
		{
			name: "Reading current Book",
			html: renderPattern(t, CurrentReadingHero(readingBookView{
				Book:        domain.SourceMaterialSummary{BookTitle: "Iliad", BookAuthor: "Homer", Source: domain.SourceMaterial{Language: "grc"}},
				Language:    "grc",
				BookID:      "book-1",
				ReadingUnit: unit,
			}, "csrf", false), ""),
			want: []string{`class="title-plate__title">Iliad</span>`, `class="title-plate__greek" lang="grc">Ἰλιάς</span>`, `class="title-plate__author">Homer</span>`},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			requireMarkup(t, tt.html, append(tt.want, `aria-hidden="true"`)...)
			assert.NotContains(t, tt.html, "book-cover-media__initial")
		})
	}
}

func TestTitlePlateRendersTheOriginalTitleInTheDefinitionLanguage(t *testing.T) {
	t.Parallel()
	plate := newTitlePlate("Aeneid", "Aeneis", "la", "Virgil")
	html := renderPattern(t, BookCoverMedia("book-1", plate, domain.BookCover{}), "")
	requireMarkup(t, html, `class="title-plate__greek" lang="la">Aeneis</span>`)
}

func TestGeneratedCoverShowsTheOriginalTitleOnTheLanguageSurface(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name                                     string
		language, title, original, author        string
		wantTone, wantLabel, wantTitle, wantLang string
		wantSize                                 string
	}{
		{"Greek", "grc", "Crito", "Κρίτων", "Plato", "greek", "Greek", "Κρίτων", "grc", ""},
		{"Latin", "la", "Against Catiline", "In L. Catilinam", "Cicero", "latin", "Latin", "In L. Catilinam", "la", ""},
		{"long Latin title", "la", "On Old Age", "Cato Maior De Senectute", "Cicero", "latin", "Latin", "Cato Maior De Senectute", "la", "long"},
		{"repeated original title shows the English title once", "la", "Germania", "germania", "Tacitus", "latin", "Latin", "Germania", "en", ""},
		{"long Greek title is set smaller", "grc", "Apology", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "Plato", "greek", "Greek", "Ἀπολογία Σωκράτους πρὸς τοὺς δικαστὰς καὶ τὴν πόλιν", "grc", "longer"},
		{"another language falls back to its code", "de", "Faust", "", "", "greek", "DE", "Faust", "en", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cover := newGeneratedCover(tt.language, tt.title, tt.original, tt.author)
			assert.Equal(t, tt.wantTone, cover.Tone)
			assert.Equal(t, tt.wantLabel, cover.LanguageLabel)
			assert.Equal(t, tt.wantTitle, cover.Title)
			assert.Equal(t, tt.wantLang, cover.TitleLang)
			assert.Equal(t, tt.wantSize, cover.Size)

			html := renderPattern(t, GeneratedCover(cover), "")
			requireMarkup(t, html, `aria-hidden="true"`, `generated-cover--`+tt.wantTone, `lang="`+tt.wantLang+`">`+tt.wantTitle+`</span>`)
			if tt.wantSize != "" {
				assert.Contains(t, html, `generated-cover--`+tt.wantSize)
			} else {
				assert.NotContains(t, html, `generated-cover--long`)
			}
			if tt.author == "" {
				assert.NotContains(t, html, "generated-cover__author")
			} else {
				assert.Contains(t, html, `class="generated-cover__author">`+tt.author+`</span>`)
			}
		})
	}
}
