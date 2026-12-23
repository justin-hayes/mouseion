package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// bookDetailView is the Book detail page: the Book, the analysis actions it
// hosts, and the summary of its words by Study state.
type bookDetailView struct {
	Book domain.MyBook
	// Words is nil when the Book's language is empty, so no word card exists.
	Words *bookWordSummaryView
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

// loadKnownMarkOffer reads the batch a list page was asked to offer Undo of.
// It is absent unless the batch is the learner's, in the page's study language,
// and no later Study action followed it (ADR 0206 §8).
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

// bookDetailPage serves a Book's detail page (ADR 0136 §5, ADR 0208 §5). It
// replaces the Reading working desk: its analysis actions are the page's writes,
// and its Words in this book card summarises the Book's words with links into
// Vocabulary. Old addresses that filtered the word list redirect to Vocabulary.
func (h *Handler) bookDetailPage(w http.ResponseWriter, r *http.Request) {
	owner := user(r)
	detail, ok := h.bookDetailWithChapter(w, r, owner.ID, r.PathValue("id"))
	if !ok {
		return
	}
	bookLanguage := bookStudyLanguage(detail)
	if bookLanguage != "" {
		if location, ok := bookDetailWordAddressRedirect(r, bookLanguage, detail.Book.ID); ok {
			redirect(w, r, location)
			return
		}
	}
	adoptDetailLanguage(r.Context(), detail)
	h.annotateBookToReadLanguage(r.Context(), owner.ID, bookLanguage, &detail)
	books := []domain.MyBook{detail}
	h.annotateSourceStructureUpdates(r.Context(), owner.ID, books)
	detail = books[0]
	h.loadBookSnapshotConvention(r.Context(), owner.ID, &detail)
	h.loadUnmatchedVerseLayout(r.Context(), owner.ID, &detail)
	view := bookDetailView{Book: detail, CanExportAnalysis: h.services.Store.AnalysisExport != nil && analysisExportOffered(detail), Now: h.now(), Ready: h.readyLanguages(r.Context())}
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
	if bookLanguage != "" {
		summary := h.loadBookWordSummary(r.Context(), owner.ID, bookLanguage, detail.Book.ID, bookComingUpOfferOf(detail), vocabularyBookHasCurrentAnalysis(detail))
		view.Words = &summary
	}
	csrf := h.csrf(w, r)
	query := r.URL.Query()
	view.Lookups.Carry = bookDetailCarry(query, bookHighlightsParams, bookReadingDaysParams)
	view.Highlights.Carry = bookDetailCarry(query, bookLookupsParams, bookReadingDaysParams)
	view.ReadingTime.Carry = bookDetailCarry(query, bookLookupsParams, bookHighlightsParams)
	renderStatus(w, r, http.StatusOK, BookDetailPage(owner, csrf, view, query.Get("message"), query.Get("error")))
}

// bookDetailWordAddress is the query keys that named the retired Book word
// list. Any one present, even empty, sends the address to Vocabulary.
var bookDetailWordAddress = []string{"q", "state", "upcoming", "page", "rev", "row"}

// bookDetailWordPassThrough are the old word-list query keys the redirect
// carries to Vocabulary unchanged.
var bookDetailWordPassThrough = []string{"q", "state", "upcoming"}

// rawQueryHasKey reports whether a raw query names any of the keys, keeping
// pairs whose encoding ParseQuery would discard.
func rawQueryHasKey(rawQuery string, keys []string) bool {
	for part := range strings.SplitSeq(rawQuery, "&") {
		if part == "" {
			continue
		}
		if slices.Contains(keys, rawQueryPartKey(part)) {
			return true
		}
	}
	return false
}

// rawQueryPassThrough collects the named keys from a raw query: well-formed
// pairs become values, and malformed pairs stay exactly as received so a page
// that explains malformed parameters can still see them.
func rawQueryPassThrough(rawQuery string, keys []string) (url.Values, []string) {
	values := url.Values{}
	var malformed []string
	for part := range strings.SplitSeq(rawQuery, "&") {
		if part == "" {
			continue
		}
		key := rawQueryPartKey(part)
		if !slices.Contains(keys, key) {
			continue
		}
		rawKey, rawValue, _ := strings.Cut(part, "=")
		decodedKey, keyErr := url.QueryUnescape(rawKey)
		decodedValue, valueErr := url.QueryUnescape(rawValue)
		if keyErr != nil || valueErr != nil || strings.Contains(part, ";") {
			malformed = append(malformed, part)
			continue
		}
		values.Add(decodedKey, decodedValue)
	}
	return values, malformed
}

// bookDetailWordAddressRedirect builds the Vocabulary address an old Book word
// list address moves to: the Book selected plus every raw q, state and upcoming
// value exactly as received. Page, revision, row and every other parameter are
// dropped (ADR 0208 §5).
func bookDetailWordAddressRedirect(r *http.Request, language, bookID string) (string, bool) {
	if !rawQueryHasKey(r.URL.RawQuery, bookDetailWordAddress) {
		return "", false
	}
	values, malformed := rawQueryPassThrough(r.URL.RawQuery, bookDetailWordPassThrough)
	values.Set("book", bookID)
	location := vocabularyURLFromValues(language, values)
	if len(malformed) > 0 {
		location += "&" + strings.Join(malformed, "&")
	}
	return location, true
}

// loadBookWordSummary reads the Book's Not yet introduced words in the default
// most-frequent order and the counts of all its Study states from the same
// Vocabulary read. A failed or timed-out read leaves zero counts and a failed
// problem, which the card reports without failing the rest of the page. The
// loaded Book's analysis status is kept so no completed analysis still wins
// over a failed read.
func (h *Handler) loadBookWordSummary(ctx context.Context, owner, language, bookID string, comingUp bookComingUpOffer, hasCurrentAnalysis bool) bookWordSummaryView {
	view := bookWordSummaryView{
		BookID: bookID, Language: language,
		HasCurrentAnalysis: hasCurrentAnalysis,
		ComingUpAvailable:  comingUp == bookComingUpOffered,
	}
	address := vocabularyAddress{Books: []string{bookID}, State: string(domain.VocabularyStudyNotIntroduced)}
	readCtx, cancel := context.WithTimeout(ctx, h.interactiveReadTimeout())
	defer cancel()
	page, err := h.services.Store.Reading.ListVocabularyBrowsePage(readCtx, owner, language, vocabularyQuery(language, address))
	if err != nil {
		log.Printf("mouseion: load Book word summary: %v", err)
		if vocabularyBrowseErrorStatus(err, readCtx) == http.StatusGatewayTimeout {
			view.Problem = bookWordsTimedOut
		} else {
			view.Problem = bookWordsFailed
		}
		return view
	}
	view.Page = page
	return view
}

// redirectReadingToBookDetail moves the retired working-desk address
// (/reading?reading={id}) to the named Book's detail page, keeping only q. It
// reports whether the request named a Book; a request that does not belongs to
// Reading.
func redirectReadingToBookDetail(w http.ResponseWriter, r *http.Request) bool {
	query := r.URL.Query()
	bookID := strings.TrimSpace(query.Get("reading"))
	if bookID == "" {
		return false
	}
	location := bookDetailURL(bookID)
	q, malformed := rawQueryPassThrough(r.URL.RawQuery, []string{"q"})
	if encoded := q.Encode(); encoded != "" {
		location += "?" + encoded
		if len(malformed) > 0 {
			location += "&" + strings.Join(malformed, "&")
		}
	} else if len(malformed) > 0 {
		location += "?" + strings.Join(malformed, "&")
	}
	redirect(w, r, location)
	return true
}
