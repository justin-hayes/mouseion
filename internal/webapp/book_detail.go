package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookDetailView is the Book detail page: the Book, the analysis actions it
// hosts, and the read-only list of its words by Study state.
type bookDetailView struct {
	Book          domain.MyBook
	Language      string
	LanguageLabel string
	// Words is nil when the Book has no chosen language, so no word list exists.
	Words *bookWordsView
	// Boosts are the Book's active Boosts with their progress, most recent
	// first.
	Boosts []domain.BoostProgress
	// CanBoost offers the Boost action. Every Book in Reading offers it, so a
	// refusal (no Book language, no current analysis) shows its reason.
	CanBoost bool
	// CanExportAnalysis offers the CoNLL-U download: the Book has a published
	// analysis.
	CanExportAnalysis bool
	// PositionInput fills the Reading position form: what the learner typed
	// before a refusal, or the remembered page count.
	PositionInput readingPositionInput
	// Pushed names the Calibre library that pushed the Book and when. It is nil
	// for a Book that was never pushed.
	Pushed *domain.BookPushProvenance
	// Lookups is one page of the Book's Lookups; empty when it has none.
	Lookups bookLookupsView
	// Highlights is one page of the Book's Highlights; empty when it has none.
	Highlights bookHighlightsView
	// ReadingTime is the Book's Reading time; empty when it has no Page visits.
	ReadingTime bookReadingTimeView
	// ReadSpans is the Book's unplaced Read spans, by reason; empty when every
	// span is placed.
	ReadSpans bookReadSpansView
	// Now is the time a device position's age counts from.
	Now time.Time
}

// bookDetailPage serves a Book's detail page (ADR 0136 §5). It replaces the
// Reading working desk: the Book's analysis actions are the only writes on the
// page, and the word list edits nothing.
func (h *Handler) bookDetailPage(w http.ResponseWriter, r *http.Request) {
	owner := user(r)
	detail, ok := h.bookDetailWithChapter(w, r, owner.ID, r.PathValue("id"))
	if !ok {
		return
	}
	adoptDetailLanguage(r.Context(), detail)
	language, languageLabel := activeStudyLanguageForContext(r.Context())
	if bookLanguage := bookStudyLanguage(detail); detail.Book.LanguageState == domain.LanguageChosen && bookLanguage != "" {
		language = bookLanguage
	}
	if err := h.annotateBookToReadLanguage(r.Context(), owner.ID, language, &detail); err != nil {
		fail(w, err)
		return
	}
	boosts, err := h.loadBookBoosts(r, owner.ID, detail.Book.ID)
	if err != nil {
		fail(w, err)
		return
	}
	view := bookDetailView{Book: detail, Language: language, LanguageLabel: languageLabel, Boosts: boosts, CanBoost: h.services.Store.Study != nil, CanExportAnalysis: h.services.Store.AnalysisExport != nil && analysisExportOffered(detail), PositionInput: readingPositionInputFrom(r.URL.Query(), detail.RememberedPageCount), Now: h.now()}
	if h.services.Store.PushProvenance != nil {
		provenance, pushed, err := h.services.Store.PushProvenance.BookPushProvenance(r.Context(), owner.ID, detail.Book.ID)
		if err != nil {
			fail(w, err)
			return
		}
		if pushed {
			view.Pushed = &provenance
		}
	}
	view.Lookups = h.loadBookLookups(r, owner.ID, detail.Book.ID)
	highlightsLanguage := ""
	if bookLanguage := bookStudyLanguage(detail); detail.Book.LanguageState == domain.LanguageChosen {
		highlightsLanguage = bookLanguage
	}
	view.Highlights = h.loadBookHighlights(r, owner.ID, detail.Book.ID, highlightsLanguage)
	view.ReadingTime = h.loadBookReadingTime(r, owner.ID, detail.Book.ID)
	view.ReadSpans = h.loadBookReadSpans(r, owner.ID, detail.Book.ID)
	status := http.StatusOK
	if detail.Book.LanguageState == domain.LanguageChosen && language != "" {
		words, wordsStatus := h.loadBookWords(r.Context(), r, owner.ID, language, detail.Book.ID)
		view.Words, status = &words, wordsStatus
	}
	csrf := h.csrf(w, r)
	if view.Words != nil {
		view.Words.CSRF = csrf
	}
	query := r.URL.Query()
	renderStatus(w, r, status, BookDetailPage(owner, csrf, view, query.Get("message"), query.Get("error")))
}

// bookDetailWordKeys are the word-list state a retired working-desk address
// carries over to the Book detail page.
var bookDetailWordKeys = []string{"q", "rev", "row", "page"}

// redirectReadingToBookDetail moves the retired working-desk address
// (/reading?reading={id}) to the named Book's detail page, keeping the prefix,
// revision, row and page the word list still understands. It reports whether
// the request named a Book; a request that does not belongs to Reading.
func redirectReadingToBookDetail(w http.ResponseWriter, r *http.Request) bool {
	query := r.URL.Query()
	bookID := strings.TrimSpace(query.Get("reading"))
	if bookID == "" {
		return false
	}
	location := bookDetailURL(bookID)
	values := url.Values{}
	for _, key := range bookDetailWordKeys {
		// Page 1 is the default, so it adds nothing to the address.
		if value := query.Get(key); value != "" && (key != "page" || value != "1") {
			values.Set(key, value)
		}
	}
	if encoded := values.Encode(); encoded != "" {
		location += "?" + encoded
	}
	redirect(w, r, location)
	return true
}

// withdrawReadingPositionURL is the route that undoes the last manual entry.
func withdrawReadingPositionURL(bookID string) string {
	return readingPositionURL(bookID) + "/withdraw"
}

// readingPositionURL is the route that records a Reading position for a Book.
func readingPositionURL(bookID string) string {
	return "/library/books/" + url.PathEscape(bookID) + "/position"
}
