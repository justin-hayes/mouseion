package webapp

import (
	"errors"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyKeepGoing serves /{language}/study/keep-going: the optional stream after
// Today is Done (ADR 0164). It shows the item most worth the learner's time
// next, or "Nothing worth studying now" when none is, and its forms keep the
// learner in Keep going. Requesting it before Today is Done, or for a Paused
// language, returns the learner to Today.
func (h *Handler) studyKeepGoing(w http.ResponseWriter, r *http.Request) {
	owner := user(r).ID
	language, label := activeStudyLanguageForContext(r.Context())
	view := studyPageView{Language: language, LanguageLabel: label, Available: h.services.StudyAvailable(language), KeepGoing: true}
	if !view.Available {
		// Today says why Study does not serve the language.
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	open, err := h.loadStudyKeepGoingView(r, owner, &view)
	if err != nil {
		fail(w, err)
		return
	}
	if !open {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	view.SourceNotices = h.pageSourceNotices(r.Context(), owner, view)
	render(w, r, StudyKeepGoingPage(user(r), h.csrf(w, r), view))
}

// loadStudyKeepGoingView decides whether Keep going may be shown and loads its
// card. open is false when the learner arrived too early: Today is not Done, or
// the language is Paused. A card is loaded when the selector has something
// worth studying; otherwise the view is ready for "Nothing worth studying now".
func (h *Handler) loadStudyKeepGoingView(r *http.Request, owner string, view *studyPageView) (open bool, err error) {
	ctx, store, now := r.Context(), h.services.Store.Study, h.now()
	status, err := h.studyStatus(ctx, owner, view.Language)
	if err != nil {
		return false, err
	}
	view.Status = status
	if status == domain.StudyStatusPaused {
		return false, nil
	}
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		return false, err
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(ctx, owner, view.Language, progress)
	if err != nil {
		return false, err
	}
	offer, err := h.studyBatchOffer(r, owner, view.Language, status, progress, now)
	if err != nil {
		return false, err
	}
	if !h.keepGoingReady(r, progress, offer, now) {
		return false, nil
	}
	if h.services.StudyScheduler == nil || h.services.StudyRecaller == nil {
		return false, errors.New("study keep going needs a scheduler and a recaller")
	}
	newWords, err := h.keepGoingNewWords(r, owner, view.Language, status, progress, offer, now)
	if err != nil {
		return false, err
	}
	choice, found, err := domain.NextStudyKeepGoing(progress, newWords, status, now, h.services.StudyScheduler, h.services.StudyRecaller)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	card, progress, found, err := h.keepGoingCard(r, owner, view.Language, choice, progress, now)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	if err := h.loadStudyCard(r, owner, card, progress, now, view); err != nil {
		return false, err
	}
	// Keep going has no batch, so the card carries no batch progress.
	view.Batch = nil
	return true, nil
}

// keepGoingReady reports whether Keep going may be shown now: no word taken
// earlier waits for its answer on Today, and Today is Done as Keep going reads
// it (no review due, no undecided batch). A same-day repeat is Keep going's, so
// grading Again here stays in the stream. Showing an introduction's answer
// re-reads the page, and the card it reveals is the one Keep going just
// introduced, so that request is served rather than sent back to Today.
func (h *Handler) keepGoingReady(r *http.Request, progress []domain.StudyProgress, offer studyBatchOffer, now time.Time) bool {
	if len(domain.StudyUnintroduced(progress, now)) > 0 && r.URL.Query().Get("answer") != "1" {
		return false
	}
	return domain.StudyTodayDoneForKeepGoing(progress, offer.Ledger, len(offer.Batch) > 0, now)
}

// keepGoingNewWords are the new words Keep going may introduce now: the ready
// words at the front of the stream, carried-over words first, exactly as a batch
// would take them. The batch offer already holds them when it was read;
// otherwise they are read only while the day's allowance has room. An
// introduction being revealed is already in study, so it reads none.
func (h *Handler) keepGoingNewWords(r *http.Request, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, offer studyBatchOffer, now time.Time) ([]domain.StudyBatchItem, error) {
	if len(domain.StudyUnintroduced(progress, now)) > 0 || !domain.StudyKeepGoingNewWordsAllowed(progress, status, now) {
		return nil, nil
	}
	if len(offer.Batch) > 0 {
		return offer.Batch, nil
	}
	return h.nextStudyBatch(r, owner, language, progress, now)
}

// keepGoingCard is the card Keep going serves: the chosen review, or the chosen
// new word introduced now. found is false when the new word can no longer be
// introduced, which the caller shows as the ending view.
func (h *Handler) keepGoingCard(r *http.Request, owner, language string, choice domain.StudyKeepGoingChoice, progress []domain.StudyProgress, now time.Time) (domain.StudyCard, []domain.StudyProgress, bool, error) {
	store := h.services.Store.Study
	card := domain.StudyCard{Progress: choice.Progress}
	if choice.NewWord != nil {
		introduced, err := store.IntroduceStudyWord(r.Context(), owner, language, now, *choice.NewWord)
		if errors.Is(err, domain.ErrNotFound) {
			// The word was introduced by another request, or is no longer
			// ready; nothing is left to show from this pull.
			return domain.StudyCard{}, progress, false, nil
		}
		if err != nil {
			return domain.StudyCard{}, progress, false, err
		}
		progress = append(progress, introduced)
		card.Progress = introduced
	}
	material, err := store.GetStudyMaterial(r.Context(), owner, card.Progress.MaterialID)
	if err != nil {
		return domain.StudyCard{}, progress, false, err
	}
	card.Material = material
	return card, progress, true, nil
}
