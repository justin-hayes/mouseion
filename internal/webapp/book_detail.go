package webapp

import (
	"context"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookDetailView is the Book detail page: the Book, the analysis actions it
// hosts, and the list of its words by Study state with its Restore, Mark as
// known, Unmark and bulk action forms.
type bookDetailView struct {
	Book          domain.MyBook
	Language      string
	LanguageLabel string
	// Words is nil when the Book's language is empty, so no word list exists.
	Words *bookWordsView
	// CanExportAnalysis offers the CoNLL-U download: the Book has a published
	// analysis.
	CanExportAnalysis bool
	// Pushed names the Calibre library that pushed the Book and when. It is nil
	// for a Book that was never pushed.
	Pushed *domain.BookPushProvenance
	// Lookups is one page of the Book's Lookups; empty when it has none.
	Lookups bookLookupsView
	// Highlights is one page of the Book's Highlights; empty when it has none.
	Highlights bookHighlightsView
	// ReadingTime is the Book's Reading time; empty when it has no Page visits.
	ReadingTime bookReadingTimeView
	// ReadingShare is what the learner read of the Book's selected units; empty
	// when it has no counting placed Read span in its current analysis.
	ReadingShare bookReadingShareView
	// ReadSpans is the Book's unplaced Read spans, by reason; empty when every
	// span is placed.
	ReadSpans bookReadSpansView
	// OlderCopyDevices are the Devices reading an older copy of the Book; empty
	// when none are.
	OlderCopyDevices bookOlderCopyDevicesView
	// FeedHint is what the page says about reading the Book in KOReader.
	FeedHint bookFeedHint
	// Now is the time a device position's age and a job's running time count
	// to.
	Now time.Time
	// Ready are the languages the NLP service reports ready for dependency
	// parsing, so a failed analysis in one of them offers Retry.
	Ready domain.ReadyLanguages
	// State is the Book's state from the one classifier, read once per render
	// so every part of the page agrees on it.
	State domain.BookState
	// KnownMark is the Mark or Unmark batch whose Undo the page still offers
	// (ADR 0206 §8); nil when there is none or it is no longer undoable.
	KnownMark *bookKnownMarkOffer
}

// bookKnownMarkOffer is the Undo offer of a Mark or Unmark batch on a Book's
// detail page (ADR 0206 §8): the batch, its notice and the list address Undo
// returns to.
type bookKnownMarkOffer struct {
	BatchID  string
	Language string
	Notice   string
	Back     string
}

// knownMarkBatchNotice names a batch when the page has no other notice.
func knownMarkBatchNotice(batch domain.StudyKnownMarkBatch) string {
	noun := "words"
	if batch.Count == 1 {
		noun = "word"
	}
	if batch.Action == domain.StudyKnownMarkActionUnmark {
		return fmt.Sprintf("Unmarked %d %s.", batch.Count, noun)
	}
	return fmt.Sprintf("Marked %d %s known.", batch.Count, noun)
}

// bookDetailNotice is the notice the page shows above its columns: the
// action's own message when present, else the Undo batch's.
func bookDetailNotice(message string, offer *bookKnownMarkOffer) string {
	if message != "" || offer == nil {
		return message
	}
	return offer.Notice
}

// bookDetailBack is the Book detail page's current list address without the
// one-time notice and batch parameters, so Undo returns to the list as it was.
func bookDetailBack(r *http.Request) string {
	query := r.URL.Query()
	query.Del(knownBatchParam)
	query.Del("message")
	query.Del("error")
	back := r.URL.Path
	if encoded := query.Encode(); encoded != "" {
		back += "?" + encoded
	}
	return back
}

// loadKnownMarkOffer reads the batch a Book detail page was asked to offer
// Undo of. It is absent unless the batch is the learner's, in the Book's study
// language, and no later Study action followed it (ADR 0206 §8).
func (h *Handler) loadKnownMarkOffer(ctx context.Context, owner, batchID, language string) (bookKnownMarkOffer, bool, error) {
	batchID = strings.TrimSpace(batchID)
	if batchID == "" {
		return bookKnownMarkOffer{}, false, nil
	}
	batch, undoable, err := h.services.Store.Study.StudyKnownMarkBatchUndoable(ctx, owner, batchID)
	if err != nil {
		return bookKnownMarkOffer{}, false, err
	}
	if !undoable || batch.ID == "" || batch.Language != language {
		return bookKnownMarkOffer{}, false, nil
	}
	return bookKnownMarkOffer{
		BatchID: batch.ID, Language: batch.Language, Notice: knownMarkBatchNotice(batch),
	}, true, nil
}

// bookDetailPage serves a Book's detail page (ADR 0136 §5). It replaces the
// Reading working desk: its analysis actions and its word list's Restore, Mark
// as known, Unmark and bulk actions are the page's writes.
func (h *Handler) bookDetailPage(w http.ResponseWriter, r *http.Request) {
	owner := user(r)
	detail, ok := h.bookDetailWithChapter(w, r, owner.ID, r.PathValue("id"))
	if !ok {
		return
	}
	adoptDetailLanguage(r.Context(), detail)
	language, languageLabel := activeStudyLanguageForContext(r.Context())
	if bookLanguage := bookStudyLanguage(detail); bookLanguage != "" {
		language = bookLanguage
	}
	h.annotateBookToReadLanguage(r.Context(), owner.ID, language, &detail)
	books := []domain.MyBook{detail}
	h.annotateSourceStructureUpdates(r.Context(), owner.ID, books)
	detail = books[0]
	h.loadBookSnapshotConvention(r.Context(), owner.ID, &detail)
	h.loadUnmatchedVerseLayout(r.Context(), owner.ID, &detail)
	view := bookDetailView{Book: detail, Language: language, LanguageLabel: languageLabel, CanExportAnalysis: h.services.Store.AnalysisExport != nil && analysisExportOffered(detail), Now: h.now(), Ready: h.readyLanguages(r.Context())}
	view.State = domain.ClassifyBookState(detail, view.Now, view.Ready)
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
	view.Lookups = h.loadBookLookups(r, owner.ID, detail.Book.ID, bookStudyLanguage(detail))
	highlightsLanguage := ""
	if bookLanguage := bookStudyLanguage(detail); bookLanguage != "" {
		highlightsLanguage = bookLanguage
	}
	view.Highlights = h.loadBookHighlights(r, owner.ID, detail.Book.ID, highlightsLanguage)
	view.ReadingTime = h.loadBookReadingTime(r, owner.ID, detail.Book.ID)
	view.ReadingShare = h.loadBookReadingShare(r, owner.ID, detail.Book.ID)
	view.ReadSpans = h.loadBookReadSpans(r, owner.ID, detail.Book.ID)
	view.OlderCopyDevices = h.loadBookOlderCopyDevices(r, owner.ID, detail.Book.ID)
	view.FeedHint = h.loadBookFeedHint(r, owner.ID, detail)
	status := http.StatusOK
	if language != "" {
		words, wordsStatus := h.loadBookWords(r.Context(), r, owner.ID, language, detail.Book.ID, bookWordsComingUpOfferOf(detail))
		view.Words, status = &words, wordsStatus
	} else if query := r.URL.Query(); query.Has("upcoming") {
		view.Words = &bookWordsView{
			BookID: detail.Book.ID, RequestedUpcoming: upcomingQueryValue(query),
			Problem: bookWordsUpcomingMalformed,
		}
		status = http.StatusBadRequest
	}
	csrf := h.csrf(w, r)
	query := r.URL.Query()
	if view.Words != nil {
		view.Words.CSRF = csrf
		view.Words.Carry = bookDetailCarry(query, bookLookupsParams, bookHighlightsParams, bookReadingDaysParams)
	}
	view.Lookups.Carry = bookDetailCarry(query, bookWordsParams, bookHighlightsParams, bookReadingDaysParams)
	view.Highlights.Carry = bookDetailCarry(query, bookWordsParams, bookLookupsParams, bookReadingDaysParams)
	view.ReadingTime.Carry = bookDetailCarry(query, bookWordsParams, bookLookupsParams, bookHighlightsParams)
	offer, offered, err := h.loadKnownMarkOffer(r.Context(), owner.ID, query.Get(knownBatchParam), language)
	if err != nil {
		fail(w, err)
		return
	}
	if offered {
		offer.Back = bookDetailBack(r)
		view.KnownMark = &offer
	}
	renderStatus(w, r, status, BookDetailPage(owner, csrf, view, knownMarkReceiptNotice(query, offered), query.Get("error")))
}

// bookDetailWordKeys are the word-list state a retired working-desk address
// carries over to the Book detail page.
var bookDetailWordKeys = []string{"q", "rev", "row", "page"}

// redirectReadingToBookDetail moves the retired working-desk address
// (/reading?reading={id}) to the named Book's detail page, keeping the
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
