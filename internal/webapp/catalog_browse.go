package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/classical"
)

// catalogSectionPageSize is the one page size every Catalog section shares.
const catalogSectionPageSize = 12

// catalogClassicalSectionID names the Classical section in paging parameters.
const catalogClassicalSectionID = "classical"

// catalogLanguageOption is one language the Catalog filter offers. The empty
// value is "all languages".
type catalogLanguageOption struct {
	Value    string
	Label    string
	Selected bool
}

// catalogFilter is the one query and language narrow over the Classical
// catalog.
type catalogFilter struct {
	Query    string
	Language string
}

// browseURL is the Catalog location for this filter and the sections' pages.
func (f catalogFilter) browseURL(classicalPage int) string {
	values := url.Values{}
	if f.Query != "" {
		values.Set("q", f.Query)
	}
	values.Set("language", f.Language)
	if classicalPage > 1 {
		values.Set("page_"+catalogClassicalSectionID, strconv.Itoa(classicalPage))
	}
	return "/catalogs?" + values.Encode()
}

func (f catalogFilter) withoutQuery() catalogFilter {
	f.Query = ""
	return f
}

func (f catalogFilter) allLanguages() catalogFilter {
	f.Language = ""
	return f
}

// catalogSection is one source's matching cards and paging state. The
// Classical catalog renders through it.
type catalogSection struct {
	ID          string
	Title       string
	Page        int
	PageCount   int
	Total       int
	Cards       []catalogCard
	PreviousURL string
	NextURL     string
	// Attribution is the licence credit rendered as the section's footer.
	Attribution []classical.SourceAttribution
	// Notice explains why the section cannot offer Add.
	Notice string
}

// catalogCard is one Catalog text: one Classical Reading unit. Plate is the
// image slot.
type catalogCard struct {
	ID            string
	Title         string
	OriginalTitle string
	// OriginalLang is the Definition language the original title is set in.
	OriginalLang string
	Author       string
	// Detail is the one detail line, the Edition label for a Classical unit.
	Detail   string
	TitleURL string
	Plate    titlePlate
	// OwnedURL opens the owned Book. When empty the card offers Add and I've
	// read this at AddURL and ReadURL, both unavailable when AddURL is empty.
	OwnedURL string
	AddURL   string
	ReadURL  string
	// ReturnTo is posted by a Classical card so the Add returns to the Catalog.
	ReturnTo string
	// FilterLanguage is the Language filter the card was shown under; the card
	// posts it so the Add returns to the same filtered Catalog.
	FilterLanguage string
}

// catalogBrowseView is everything the Catalog results need: one search and
// language filter over the Classical catalog.
type catalogBrowseView struct {
	Query            string
	Language         string
	LanguageLabel    string
	LanguageOptions  []catalogLanguageOption
	Classical        catalogSection
	HasClassical     bool
	TotalResults     int
	ResultSummary    string
	EmptyTitle       string
	EmptyMessage     string
	EmptyActionLabel string
	EmptyActionURL   string
	ClearSearchURL   string
	ShowAllURL       string
	// AddedBookID is the Book an immediate Add named, after its alias was
	// verified owner-scoped. FocusAddedBook moves focus to that confirmation
	// after the ordinary POST redirect.
	AddedBookID    string
	FocusAddedBook bool
	// ReadBookID is the Book an immediate Previously read assertion named,
	// after its alias was verified owner-scoped. FocusReadBook moves focus to
	// that confirmation after the ordinary POST redirect.
	ReadBookID    string
	FocusReadBook bool
}

// loadCatalogBrowse applies one query and language filter to the Classical
// catalog.
func (h *Handler) loadCatalogBrowse(r *http.Request, classicalView classicalCatalogView) catalogBrowseView {
	hasClassical := h.services.Classical != nil && h.services.Classical.Counts().Works > 0
	var classicalLanguages []string
	if hasClassical {
		classicalLanguages = h.services.Classical.Languages()
	}
	filter := catalogBrowseQuery(r, classicalLanguages)
	view := catalogBrowseView{
		Query:           filter.Query,
		Language:        filter.Language,
		LanguageOptions: catalogLanguageOptions(filter.Language, classicalLanguages),
		HasClassical:    hasClassical,
	}
	view.LanguageLabel = catalogLanguageLabel(view.LanguageOptions, filter.Language)
	view.ClearSearchURL = filter.withoutQuery().browseURL(1)
	view.ShowAllURL = filter.allLanguages().browseURL(1)
	if hasClassical && (filter.Language == "" || slices.Contains(classicalLanguages, filter.Language)) {
		view.Classical = h.loadCatalogClassicalSection(r, filter, classicalView)
		if view.Classical.Page > 1 {
			view.Classical.PreviousURL = filter.browseURL(view.Classical.Page - 1)
		}
		if view.Classical.Page < view.Classical.PageCount {
			view.Classical.NextURL = filter.browseURL(view.Classical.Page + 1)
		}
	}
	view.TotalResults = view.Classical.Total
	view.ResultSummary = catalogResultSummary(view.TotalResults)
	view.EmptyTitle, view.EmptyMessage, view.EmptyActionLabel, view.EmptyActionURL = catalogEmptyState(view)
	return view
}

// loadCatalogClassicalSection builds the Classical section from the release:
// one card per current Reading unit, ordered and paged like every other
// section.
func (h *Handler) loadCatalogClassicalSection(r *http.Request, filter catalogFilter, view classicalCatalogView) catalogSection {
	cards := classicalCatalogCardsIn(h.services.Classical.Authors(), filter.Query, filter.Language, view)
	for i := range cards {
		cards[i].FilterLanguage = filter.Language
	}
	page, pageCount := catalogClampPage(catalogPageParam(r, catalogClassicalSectionID), len(cards))
	offset := (page - 1) * catalogSectionPageSize
	end := min(offset+catalogSectionPageSize, len(cards))
	section := catalogSection{
		ID:          catalogClassicalSectionID,
		Title:       "Classical catalog",
		Page:        page,
		PageCount:   pageCount,
		Total:       len(cards),
		Attribution: h.services.Classical.SourceAttributions(),
	}
	if offset < end {
		section.Cards = cards[offset:end]
	}
	if !view.AddAvailable {
		section.Notice = view.AddUnavailableReason
	}
	return section
}

// catalogClampPage keeps a requested page inside the section's page range.
func catalogClampPage(page, total int) (int, int) {
	pageCount := catalogPageCount(total)
	return min(max(page, 1), pageCount), pageCount
}

// catalogBrowseQuery reads the filter. The Catalog has no page language, so the
// filter defaults to the Last study language when the Classical catalog has it,
// otherwise to no filter, and is never stored (ADR 0129, ADR 0131).
func catalogBrowseQuery(r *http.Request, classicalLanguages []string) catalogFilter {
	filter := catalogFilter{Query: strings.TrimSpace(r.URL.Query().Get("q"))}
	if last := canonicalization.NormalizeLanguage(shellViewFromContext(r.Context()).lastLanguage()); slices.Contains(classicalLanguages, last) {
		filter.Language = last
	}
	if r.URL.Query().Has("language") {
		filter.Language = canonicalization.NormalizeLanguage(r.URL.Query().Get("language"))
	}
	return filter
}

// catalogLanguageOptions lists the Classical catalog's languages. The empty
// value is first so "All languages" is always available, and a requested
// language is kept visible even when the Classical catalog has none of it.
func catalogLanguageOptions(requested string, classicalLanguages []string) []catalogLanguageOption {
	languages := slices.Clone(classicalLanguages)
	if requested != "" && !slices.Contains(languages, requested) {
		languages = append(languages, requested)
	}
	sort.Strings(languages)
	options := make([]catalogLanguageOption, 0, len(languages)+1)
	options = append(options, catalogLanguageOption{Value: "", Label: "All languages", Selected: requested == ""})
	for _, language := range languages {
		label := language
		if slices.Contains(classicalLanguages, language) {
			label = classical.DisplayName(language)
		}
		options = append(options, catalogLanguageOption{Value: language, Label: label, Selected: language == requested})
	}
	return options
}

func catalogLanguageLabel(options []catalogLanguageOption, language string) string {
	for _, option := range options {
		if option.Value == language {
			return option.Label
		}
	}
	return language
}

func catalogPageParam(r *http.Request, sectionID string) int {
	page, err := strconv.Atoi(r.URL.Query().Get("page_" + sectionID))
	if err != nil || page < 1 {
		return 1
	}
	return page
}

func catalogPageCount(total int) int {
	if total <= 0 {
		return 1
	}
	return (total + catalogSectionPageSize - 1) / catalogSectionPageSize
}

func catalogCountLabel(count int, singular, plural string) string {
	if count == 1 {
		return "1 " + singular
	}
	return strconv.Itoa(count) + " " + plural
}

func catalogBookInMyBooksURL(bookID string) string {
	return "/catalogs/books/" + url.PathEscape(bookID) + "/in-my-books"
}

func catalogResultSummary(total int) string {
	switch total {
	case 0:
		return ""
	case 1:
		return "1 result from 1 source."
	}
	return fmt.Sprintf("%d results from 1 source.", total)
}

// calibreLibrarySettingsURL is where the learner manages Calibre libraries.
const calibreLibrarySettingsURL = "/devices#calibre-plugin"

func catalogEmptyState(view catalogBrowseView) (title, message, actionLabel, actionURL string) {
	if view.TotalResults > 0 {
		return "", "", "", ""
	}
	if !view.HasClassical {
		return "", "", "", ""
	}
	if view.Query != "" {
		return "No matches", fmt.Sprintf("No entry in the Catalog matches “%s”. Try another search or clear it.", view.Query), "Clear search", view.ClearSearchURL
	}
	if view.Language != "" {
		return "Nothing in " + view.LanguageLabel, fmt.Sprintf("No Catalog entry is in %s.", view.LanguageLabel), "Show all languages", view.ShowAllURL
	}
	return "", "", "", ""
}
