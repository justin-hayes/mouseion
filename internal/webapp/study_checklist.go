package webapp

import (
	"context"
	"log"
	"net/http"
	"strconv"
	"strings"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyChecklistEntry is the one Checklist entry shown on the Study page, Done
// page and Study overview row. A nil source means the source is not offered;
// zero counts are real figures.
type studyChecklistEntry struct {
	MostCommon *studyChecklistMostCommonFigures
	ComingUp   *studyChecklistComingUpFigures
}

// studyChecklistMostCommonFigures holds the Most common source's figures:
// Waiting is how many eligible most-common words wait, and Checked is the
// CountStudyScreenedWords figure: the words answered Already known on
// Most-common Checklist pages. Not-yet and Discarded answers are not counted as
// checked.
type studyChecklistMostCommonFigures struct {
	Waiting int
	Checked int
}

// studyChecklistComingUpFigures holds the Coming up source's figures: the
// source Book and the default span's Primer word count (every qualifying Primer
// word, ready or not).
type studyChecklistComingUpFigures struct {
	BookTitle string
	Words     int
}

// studyChecklistLandingView is the Checklist landing page: the sources the
// language offers and their figures.
type studyChecklistLandingView struct {
	Language, LanguageLabel string
	studyChecklistEntry
	ComingUpPicker *studyChecklistComingUpPicker
}

// studyChecklistPageView is the shared Checklist page: a source-agnostic list
// of up to 40 words, each starting Already known, with one Confirm form.
type studyChecklistPageView struct {
	Language, LanguageLabel string
	Title, Description      string
	Heading                 string
	Note                    string
	Action                  string
	Session                 string
	Words                   []studyChecklistWordView
	Total                   int
	Skipped                 int
	EmptyTitle, EmptyBody   string
}

// studyChecklistWordView is one word on a Checklist page: the opaque form key
// in source order, its citation headword and part of speech, and the name its
// Discard control carries.
type studyChecklistWordView struct {
	Key                                  string
	Headword, PartOfSpeech               string
	DiscardHeadword, DiscardPartOfSpeech string
}

// checklistWordView turns a Screening word view into a Checklist row, encoding
// its vocabulary identity as the form key.
func checklistWordView(word studyScreeningWordView) studyChecklistWordView {
	return studyChecklistWordView{
		Key:                 screeningWordValue(word.Identity),
		Headword:            word.Headword,
		PartOfSpeech:        word.PartOfSpeech,
		DiscardHeadword:     word.DiscardHeadword,
		DiscardPartOfSpeech: word.DiscardPartOfSpeech,
	}
}

// studyChecklistSources reports which Checklist sources a language offers,
// reading Study availability, card policy and External frequency evidence
// through the one domain rule.
func (h *Handler) studyChecklistSources(language string, status domain.StudyStatus) domain.StudyChecklistSources {
	return domain.StudyChecklistOffered(
		status,
		h.services.StudyAvailable(language),
		cardpolicy.For(language).SourceEvidence,
		h.studyFrequencyTable(h.services.Store.Study, language) != nil,
	)
}

// studyChecklistMostCommonFigures reads the Most common source's waiting and
// checked figures for the given language and status.
func (h *Handler) studyChecklistMostCommonFigures(ctx context.Context, owner, language string, status domain.StudyStatus) (*studyChecklistMostCommonFigures, error) {
	reserved, err := h.activePlannedNewWords(ctx, owner, language, h.now())
	if err != nil {
		return nil, err
	}
	return h.studyChecklistMostCommonFiguresWithReserved(ctx, owner, language, status, reserved)
}

// studyChecklistMostCommonFiguresWithReserved reads the Most common figures
// using active planned new-word reservations already read from the day's plan.
func (h *Handler) studyChecklistMostCommonFiguresWithReserved(ctx context.Context, owner, language string, status domain.StudyStatus, reserved map[domain.StudyItem]bool) (*studyChecklistMostCommonFigures, error) {
	candidates, err := h.studyScreeningCandidatesWithReserved(ctx, owner, language, status, reserved)
	if err != nil {
		return nil, err
	}
	checked, err := h.services.Store.Study.CountStudyScreenedWords(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return &studyChecklistMostCommonFigures{Waiting: len(candidates), Checked: checked}, nil
}

// loadStudyChecklistLink fills the Study page's one Checklist entry with each
// offered source's figures. A failed read is a degraded capability, not a
// failed page: the failed source's figure is omitted and the error logged,
// never shown as a false zero, and the entry is left nil when every offered
// source's figure is unavailable or no source is offered (ADR 0191 §7).
func (h *Handler) loadStudyChecklistLink(ctx context.Context, owner string, view *studyPageView) {
	view.Checklist = h.studyChecklistLink(ctx, owner, view.Language, view.Status)
}

// studyChecklistLink builds the one Checklist entry shared by the Study page,
// Done page and Study overview row: each offered source's figures, or nil when
// no source is offered or every figure read failed.
func (h *Handler) studyChecklistLink(ctx context.Context, owner, language string, status domain.StudyStatus) *studyChecklistEntry {
	return h.studyChecklistLinkWithReservations(ctx, owner, language, status, h.activePlannedNewWords)
}

// studyChecklistLinkReadOnly is studyChecklistLink for a page that records
// nothing when opened: it reads reservations from an existing plan only.
func (h *Handler) studyChecklistLinkReadOnly(ctx context.Context, owner, language string, status domain.StudyStatus) *studyChecklistEntry {
	return h.studyChecklistLinkWithReservations(ctx, owner, language, status, h.plannedNewWordsReadOnly)
}

func (h *Handler) studyChecklistLinkWithReservations(ctx context.Context, owner, language string, status domain.StudyStatus, readReservations plannedNewWordsRead) *studyChecklistEntry {
	sources := h.studyChecklistSources(language, status)
	if !sources.MostCommon && !sources.ComingUp {
		return nil
	}
	entry := &studyChecklistEntry{}
	if sources.MostCommon {
		reserved, err := readReservations(ctx, owner, language, h.now())
		if err != nil {
			log.Printf("mouseion: list Most common figures for the Checklist link: %v", err)
		} else if figures, err := h.studyChecklistMostCommonFiguresWithReserved(ctx, owner, language, status, reserved); err != nil {
			log.Printf("mouseion: list Most common figures for the Checklist link: %v", err)
		} else {
			entry.MostCommon = figures
		}
	}
	if sources.ComingUp {
		figures, err := h.loadStudyChecklistComingUpLinkWithReservations(ctx, owner, language, readReservations)
		if err != nil {
			log.Printf("mouseion: load Coming up figures for the Checklist link: %v", err)
		} else {
			entry.ComingUp = figures
		}
	}
	if entry.MostCommon == nil && entry.ComingUp == nil {
		return nil
	}
	return entry
}

// studyChecklistEntryPlainText is the Checklist entry's figures as plain text,
// for a link's accessible name; the template renders the same wording as
// markup.
func studyChecklistEntryPlainText(entry studyChecklistEntry) string {
	parts := make([]string, 0, 2)
	if entry.ComingUp != nil {
		text := checklistComingUpLinkText(entry.ComingUp.Words)
		if entry.ComingUp.BookTitle != "" {
			text += " in " + entry.ComingUp.BookTitle
		}
		parts = append(parts, text)
	}
	if entry.MostCommon != nil {
		parts = append(parts, checklistMostCommonLinkText(entry.MostCommon.Waiting, entry.MostCommon.Checked))
	}
	return strings.Join(parts, " · ")
}

// loadStudyChecklistComingUpLinkWithReservations reads the Coming up source's
// entry figures: the source Book's title and the default span's qualifying
// Primer word count (ADR 0191 §2).
func (h *Handler) loadStudyChecklistComingUpLinkWithReservations(ctx context.Context, owner, language string, readReservations plannedNewWordsRead) (*studyChecklistComingUpFigures, error) {
	store := h.services.Store.Study
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	signals, words, _, err := h.primerSpanSelectionWith(ctx, store, newPrimerDay(owner, language), progress, domain.PrimerSpanDefault, readReservations)
	if err != nil {
		return nil, err
	}
	bookTitle := ""
	if signals.Source.BookID != "" {
		bookTitle = h.studyBookTitle(ctx, owner, signals.Source.BookID)
	}
	return &studyChecklistComingUpFigures{BookTitle: bookTitle, Words: len(words)}, nil
}

// studyChecklist serves /{language}/study/checklist: the Checklist landing
// page listing the sources the language offers. A language with no source
// offered goes back to its Study page.
func (h *Handler) studyChecklist(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.MostCommon && !sources.ComingUp {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
		fail(w, err)
		return
	}
	view := studyChecklistLandingView{Language: language, LanguageLabel: label}
	if sources.MostCommon {
		figures, err := h.studyChecklistMostCommonFigures(r.Context(), owner, language, status)
		if err != nil {
			fail(w, err)
			return
		}
		view.MostCommon = figures
	}
	if sources.ComingUp {
		bookTitle, words, picker, err := h.loadStudyChecklistComingUp(r.Context(), h.services.Store.Study, owner, language)
		if err != nil {
			fail(w, err)
			return
		}
		view.ComingUp = &studyChecklistComingUpFigures{BookTitle: bookTitle, Words: words}
		view.ComingUpPicker = &picker
	}
	render(w, r, StudyChecklistLanding(user(r), h.csrf(w, r), view))
}

// studyChecklistMostCommon serves /{language}/study/checklist/most-common: the
// next Checklist page of the language's most common met words, computed and
// ordered as Screening is. It reads no Study material and makes no provider call.
// A language that does not offer the source goes to the landing page when
// another source is offered, otherwise to its Study page.
func (h *Handler) studyChecklistMostCommon(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.MostCommon {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return
	}
	if _, err := h.ensureStudyDayPlan(r.Context(), owner, language, h.now()); err != nil {
		fail(w, err)
		return
	}
	candidates, err := h.studyScreeningCandidates(r.Context(), owner, language, status)
	if err != nil {
		fail(w, err)
		return
	}
	view := studyChecklistPageView{
		Language: language, LanguageLabel: label,
		Title:       "Checklist",
		Description: "Words from your reading, most common in the language first.",
		Heading:     "Most common",
		Note:        "Words you confirm as Already known become Mature at once.",
		Action:      "/study/checklist/most-common/confirm",
		Total:       len(candidates),
		Skipped:     screeningSkipped(r),
		EmptyTitle:  "No words left to check",
		EmptyBody:   "You have checked every word you have met in this language. Read more, and the words you meet will appear here.",
	}
	if len(candidates) > domain.ScreeningPageSize {
		candidates = candidates[:domain.ScreeningPageSize]
	}
	for _, candidate := range candidates {
		view.Words = append(view.Words, checklistWordView(h.studyScreeningWordView(r.Context(), language, candidate.StudyItem)))
	}
	render(w, r, StudyChecklistPage(user(r), h.csrf(w, r), view))
}

// confirmStudyChecklistMostCommon records a confirmed Most-common Checklist
// page with Screening's unchanged transaction, then sends the learner on to the
// next page or the empty state. A language that no longer offers the source
// records nothing and goes back to the landing page or Study.
func (h *Handler) confirmStudyChecklistMostCommon(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, user(r).ID, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.MostCommon {
		redirect(w, r, studyChecklistSourceRefusalPath(language, sources))
		return
	}
	skipped, ok := h.recordScreeningAnswer(w, r, language)
	if !ok {
		return
	}
	target := studyLanguagePath(pageKindStudyChecklistMostCommon, language)
	if skipped > 0 {
		target = studyBackWith(target, "skipped="+strconv.Itoa(skipped))
	}
	redirect(w, r, target)
}
