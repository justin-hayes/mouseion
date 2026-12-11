package webapp

import (
	"context"
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyScreeningPageView is what a Screening page renders: the words the
// learner could screen, in order, and nothing about any of them beyond the
// citation headword and its part of speech (ADR 0179 §2).
type studyScreeningPageView struct {
	Language, LanguageLabel string
	Words                   []studyScreeningWordView
	// Total is how many words are eligible, which may be more than Words holds.
	Total int
}

// studyScreeningWordView is one word on a Screening page: its citation
// headword, with its article for a German noun the dictionary index gives one
// for, and its part of speech.
type studyScreeningWordView struct {
	Headword, PartOfSpeech string
}

// studyScreening serves /{language}/study/screening: the next page of words the
// learner could screen. It reads no Study material, sentence, Gloss or
// New-word reason and asks for no preparation (ADR 0179 §2). A language that
// does not offer Screening goes back to its Study page.
func (h *Handler) studyScreening(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	status, err := h.studyStatus(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	if !h.studyScreeningOffered(language, status) {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	candidates, err := h.studyScreeningCandidates(r.Context(), owner, language, status)
	if err != nil {
		fail(w, err)
		return
	}
	view := studyScreeningPageView{Language: language, LanguageLabel: label, Total: len(candidates)}
	if len(candidates) > domain.ScreeningPageSize {
		candidates = candidates[:domain.ScreeningPageSize]
	}
	for _, candidate := range candidates {
		view.Words = append(view.Words, h.studyScreeningWordView(r.Context(), language, candidate.StudyItem))
	}
	render(w, r, StudyScreeningPage(user(r), h.csrf(w, r), view))
}

// studyScreeningOffered reports whether the language offers Screening: Study
// serves it, it is Acquiring, and it has External frequency evidence to order
// the words by (ADR 0179 §1, §12).
func (h *Handler) studyScreeningOffered(language string, status domain.StudyStatus) bool {
	if !h.services.StudyAvailable(language) {
		return false
	}
	return status == domain.StudyStatusAcquiring && h.studyFrequencyTable(language) != nil
}

// studyScreeningCandidates is the language's eligible words in Screening order.
// The store supplies the Corpus facts; the learner state and the status decide
// eligibility, and the domain orders what passes.
func (h *Handler) studyScreeningCandidates(ctx context.Context, owner, language string, status domain.StudyStatus) ([]domain.StudyScreeningCandidate, error) {
	store := h.services.Store.Study
	candidates, err := store.ListStudyScreeningCandidates(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	if len(candidates) == 0 {
		return nil, nil
	}
	progress, err := store.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	held, discarded, err := h.studyHolds(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	inStudy := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		inStudy[item.StudyItem] = true
	}
	heldSet := make(map[domain.StudyItem]bool, len(held))
	for _, item := range held {
		heldSet[item] = true
	}
	discardedSet := make(map[domain.StudyItem]bool, len(discarded))
	for _, item := range discarded {
		discardedSet[item] = true
	}
	table := h.studyFrequencyTable(language)
	eligible := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.InStudy = inStudy[candidate.StudyItem]
		candidate.Held = heldSet[candidate.StudyItem]
		candidate.Discarded = discardedSet[candidate.StudyItem]
		if domain.StudyScreeningEligible(candidate, status, table) {
			eligible = append(eligible, candidate)
		}
	}
	return domain.OrderStudyScreening(eligible, table), nil
}

// studyScreeningWordView is one word's citation headword and part of speech.
func (h *Handler) studyScreeningWordView(ctx context.Context, language string, item domain.StudyItem) studyScreeningWordView {
	headword, _, _ := h.studyCitationHeadword(ctx, language, item)
	view := studyScreeningWordView{Headword: headword}
	if !item.IsIdiom() && item.UPOS != "" {
		view.PartOfSpeech = capitalized(concordancePartOfSpeechName(item.UPOS))
	}
	return view
}

// loadStudyScreeningLink fills Today's link to Screening while the language is
// Acquiring, has frequency data and has words waiting. A failed read is a
// degraded capability, not a failed page: the link is left out and the error
// logged.
func (h *Handler) loadStudyScreeningLink(ctx context.Context, owner string, view *studyPageView) {
	if !h.studyScreeningOffered(view.Language, view.Status) {
		return
	}
	candidates, err := h.studyScreeningCandidates(ctx, owner, view.Language, view.Status)
	if err != nil {
		log.Printf("mouseion: list Screening words for the Study link: %v", err)
		return
	}
	if len(candidates) == 0 {
		return
	}
	view.ScreeningWaiting = len(candidates)
}
