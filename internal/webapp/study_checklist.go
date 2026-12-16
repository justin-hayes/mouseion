package webapp

import (
	"context"
	"log"
	"net/http"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyChecklistEntry is the one Checklist entry shown on the Study details
// page and Study overview row, holding Most common's figures. Nil means Most
// common is not offered or its figure read failed; zero counts are real
// figures.
type studyChecklistEntry struct {
	MostCommon *studyChecklistMostCommonFigures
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

// studyChecklistLink builds the one Checklist entry shared by the Study
// details page and Study overview row: Most common's figures, or nil when the
// source is not offered or its figure read failed.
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
	if !sources.MostCommon {
		return nil
	}
	reserved, err := readReservations(ctx, owner, language, h.now())
	if err != nil {
		log.Printf("mouseion: list Most common figures for the Checklist link: %v", err)
		return nil
	}
	figures, err := h.studyChecklistMostCommonFiguresWithReserved(ctx, owner, language, status, reserved)
	if err != nil {
		log.Printf("mouseion: list Most common figures for the Checklist link: %v", err)
		return nil
	}
	return &studyChecklistEntry{MostCommon: figures}
}

// studyChecklistEntryPlainText is the Checklist entry's figures as plain text,
// for a link's accessible name; the template renders the same wording as
// markup.
func studyChecklistEntryPlainText(entry studyChecklistEntry) string {
	if entry.MostCommon == nil {
		return ""
	}
	return checklistMostCommonLinkText(entry.MostCommon.Waiting, entry.MostCommon.Checked)
}

// studyChecklist serves /{language}/study/checklist: the Checklist landing
// address redirects straight to Most common when the language offers it and
// otherwise back to its Study page (ADR 0196 §5).
func (h *Handler) studyChecklist(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, _ := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if !h.studyChecklistSources(language, status).MostCommon {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	redirect(w, r, studyLanguagePath(pageKindStudyChecklistMostCommon, language))
}

// studyChecklistMostCommon serves /{language}/study/checklist/most-common: the
// next Checklist page of the language's most common met words, computed and
// ordered as Screening is. It reads no Study material and makes no provider call.
// A language that does not offer the source goes to its Study page.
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
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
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
// next page, or to the Study overview with its completion message when no word
// remains waiting (ADR 0195 §1). A language that no longer offers the source
// records nothing and goes to its Study page.
func (h *Handler) confirmStudyChecklistMostCommon(w http.ResponseWriter, r *http.Request) {
	language, _, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	owner := user(r).ID
	status, err := h.studyStatus(r.Context(), h.services.Store.Study, owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	sources := h.studyChecklistSources(language, status)
	if !sources.MostCommon {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	skipped, ok := h.recordScreeningAnswer(w, r, language)
	if !ok {
		return
	}
	remaining, err := h.studyScreeningCandidates(r.Context(), owner, language, status)
	if err != nil {
		fail(w, err)
		return
	}
	if len(remaining) == 0 {
		redirect(w, r, studyCompletionURL(studyCompletionChecklist, language))
		return
	}
	target := studyLanguagePath(pageKindStudyChecklistMostCommon, language)
	if skipped > 0 {
		target = studyBackWith(target, "skipped="+strconv.Itoa(skipped))
	}
	redirect(w, r, target)
}
