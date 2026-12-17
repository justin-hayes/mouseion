package webapp

import (
	"net/http"
	"strconv"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyChecklistPageView is the Checklist page: a list of up to 40 words in
// source order, each starting Already known, with one Confirm form.
type studyChecklistPageView struct {
	Language, LanguageLabel string
	Title, Description      string
	Heading                 string
	Note                    string
	Action                  string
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

// studyChecklistOffered reports whether a language offers the Checklist,
// reading Study availability and External frequency evidence through the one
// domain rule (ADR 0196 §5).
func (h *Handler) studyChecklistOffered(language string, status domain.StudyStatus) bool {
	return domain.StudyChecklistOffered(
		status,
		h.services.StudyAvailable(language),
		h.studyFrequencyTable(h.services.Store.Study, language) != nil,
	)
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
	if !h.studyChecklistOffered(language, status) {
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
	if !h.studyChecklistOffered(language, status) {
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
// next page, or to the language's Study page when no word remains waiting. A
// language that no longer offers the source records nothing and goes to its
// Study page.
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
	if !h.studyChecklistOffered(language, status) {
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
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	target := studyLanguagePath(pageKindStudyChecklistMostCommon, language)
	if skipped > 0 {
		target = studyBackWith(target, "skipped="+strconv.Itoa(skipped))
	}
	redirect(w, r, target)
}
