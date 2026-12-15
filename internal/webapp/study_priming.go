package webapp

import (
	"context"
	"log"
	"net/http"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyPrimerSessionParam is the hidden field, and the session view's query
// parameter, that carries one Primer session's ID. Every continuation request of
// a session carries it, so the server addresses the session it started rather
// than "the latest" (ADR 0190 §3).
const studyPrimerSessionParam = "session"

// studyPrimingStore is what the span choice reads: the learner's progress, the
// span's signals and material, and the facts selection reads.
type studyPrimingStore interface {
	ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error)
	primerOfferStore
}

// studyPrimingStartStore is what starting a session reads and writes.
type studyPrimingStartStore interface {
	studyPrimingStore
	primerSessionStore
}

// studyPrimingPageView is the span choice: the source Book, how many Primer
// words the default span holds, and the three spans, the default one preselected
// (ADR 0190 §2, §9).
type studyPrimingPageView struct {
	Language, LanguageLabel string
	BookTitle               string
	// Source reports that the language has a Primer source Book at all.
	Source bool
	// Words is how many Primer words the default span holds.
	Words int
	Spans []studyPrimingSpanView
}

// NothingToPrime reports whether the language has no source Book to prime
// from, which is the only case the page says there is nothing to prime
// (ADR 0190 §9). A source Book whose default span holds no word still offers
// the spans: a longer span may hold some, and the session says when none is
// ready yet.
func (v studyPrimingPageView) NothingToPrime() bool { return !v.Source }

// studyPrimingSpanView is one span on the picker: its word-token span, its
// approximate page count, and whether it is the preselected default.
type studyPrimingSpanView struct {
	Span, Pages int
	Selected    bool
}

// studyPrimingOffered reports whether the language offers Priming: Study serves
// it, and it offers Priming under ADR 0190 §4 — an Acquiring or Maintaining
// language whose card policy is the modern-language one (never Latin or Ancient
// Greek).
func (h *Handler) studyPrimingOffered(language string, status domain.StudyStatus) bool {
	return h.studyChecklistSources(language, status).ComingUp
}

// studyPriming serves /{language}/study/priming: the span choice, computed afresh
// from the current Reading position every time. A plain GET never resumes a
// session (ADR 0190 §3). A language not offered Priming goes back to its Study
// page.
func (h *Handler) studyPriming(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if !h.studyPrimingOffered(language, status) {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	view, err := h.loadStudyPrimingView(r.Context(), h.services.Store.Study, owner, language, label)
	if err != nil {
		fail(w, err)
		return
	}
	render(w, r, StudyPrimingPage(user(r), h.csrf(w, r), view))
}

// loadStudyPrimingView reads the span choice: the source Book and the default
// span's Primer word count. The count is every qualifying Primer word in the
// span, the ones still being prepared included; a session serves the ready ones
// (ADR 0190 §2-§3).
func (h *Handler) loadStudyPrimingView(ctx context.Context, store studyPrimingStore, owner, language, label string) (studyPrimingPageView, error) {
	view := studyPrimingPageView{Language: language, LanguageLabel: label}
	for _, span := range domain.StudyPrimerSpans {
		view.Spans = append(view.Spans, studyPrimingSpanView{
			Span: span, Pages: domain.StudyPrimerSpanPages(span), Selected: span == domain.PrimerSpanDefault,
		})
	}
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return view, err
	}
	signals, words, _, err := h.primerSpanSelection(ctx, store, newPrimerDay(owner, language), progress, domain.PrimerSpanDefault)
	if err != nil {
		return view, err
	}
	if signals.Source.BookID == "" {
		return view, nil
	}
	view.Source = true
	view.Words = len(words)
	view.BookTitle = h.studyBookTitle(ctx, owner, signals.Source.BookID)
	return view, nil
}

// studyPrimingSession is the old Primer-session address. From #4087 a session
// is started in the Checklist's Coming-up source and is never resumed from a
// historical or pre-cutover batch (ADR 0190 §3, ADR 0191 §8), so the old
// address redirects to the Coming-up picker with the session dropped.
func (h *Handler) studyPrimingSession(w http.ResponseWriter, r *http.Request) {
	language, _ := activeStudyLanguageForContext(r.Context())
	redirect(w, r, studyChecklistComingUpPath(language))
}

// studyBookTitle is a Book's title for the Priming pages. A failed read leaves
// the name out rather than failing the page, as the Screening link degrades.
func (h *Handler) studyBookTitle(ctx context.Context, owner, bookID string) string {
	book, err := h.services.Store.Reading.GetBook(ctx, owner, bookID)
	if err != nil {
		log.Printf("mouseion: load Priming source Book: %v", err)
		return ""
	}
	return strings.TrimSpace(book.Title)
}

// studyPrimingPath is the span choice's address in a language.
func studyPrimingPath(language string) string {
	return studyLanguagePath(pageKindStudyPriming, language)
}

// studySessionFormBack reads the session a Primer form was scoped to and checks
// the posted card belongs to it. scoped is false for a form that carries no
// session, which keeps its own return page. ok is false when the session is not
// the learner's or the card is not in it, so a cross-session submission changes
// nothing.
func (h *Handler) studySessionFormBack(ctx context.Context, store primerSessionStore, owner, language string, r *http.Request) (back string, scoped, ok bool) {
	sessionID := strings.TrimSpace(r.FormValue(studyPrimerSessionParam))
	if sessionID == "" {
		return "", false, true
	}
	if _, err := store.StudyPrimerSession(ctx, owner, language, sessionID); err != nil {
		return "", true, false
	}
	if cardID := strings.TrimSpace(r.FormValue("card")); cardID != "" {
		cards, err := store.StudyPrimerSessionCards(ctx, owner, language, sessionID)
		if err != nil {
			return "", true, false
		}
		if !slices.ContainsFunc(cards, func(card domain.StudyPrimerCard) bool { return card.ID == cardID }) {
			return "", true, false
		}
	}
	return studyChecklistComingUpSessionPath(language, sessionID), true, true
}

// loadStudyPrimingLink fills the Study page's link to Priming: the source Book
// and the default span's Primer word count. A source Book with no word in the
// default span still shows the link, with a zero count, since a longer span may
// hold some and the session says when none is ready; only a language with no
// source Book hides it (ADR 0190 §9). A failed read is a degraded capability,
// not a failed page: the link is left out and the error logged.
func (h *Handler) loadStudyPrimingLink(ctx context.Context, owner string, view *studyPageView) {
	if !h.studyPrimingOffered(view.Language, view.Status) {
		return
	}
	store := h.services.Store.Study
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		log.Printf("mouseion: list progress for the Priming link: %v", err)
		return
	}
	signals, words, _, err := h.primerSpanSelection(ctx, store, newPrimerDay(owner, view.Language), progress, domain.PrimerSpanDefault)
	if err != nil {
		log.Printf("mouseion: select Primer words for the Study link: %v", err)
		return
	}
	if signals.Source.BookID == "" {
		return
	}
	view.Priming = true
	view.PrimingBook = h.studyBookTitle(ctx, owner, signals.Source.BookID)
	view.PrimerWords = len(words)
}
