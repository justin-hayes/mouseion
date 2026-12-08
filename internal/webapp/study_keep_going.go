package webapp

import (
	"errors"
	"net/http"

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
	// A word taken earlier but not introduced is still Today's card, and an
	// undecided batch is Today's answer: neither is Done, as studyRunWorkLeft
	// decides it for a run.
	offer, err := h.studyBatchOffer(r, owner, view.Language, status, progress, now)
	if err != nil {
		return false, err
	}
	if len(domain.StudyUnintroduced(progress, now)) > 0 {
		return false, nil
	}
	due, err := h.studyDueIn(ctx, shellViewFromContext(ctx), owner, view.Language, now)
	if err != nil {
		return false, err
	}
	today := domain.StudyToday{Remaining: due, Finished: due == 0}
	if !domain.TodayDone(today, offer.Ledger, len(offer.Batch) > 0) {
		return false, nil
	}
	if h.services.StudyScheduler == nil || h.services.StudyRecaller == nil {
		return false, errors.New("study keep going needs a scheduler and a recaller")
	}
	item, found, err := domain.NextStudyKeepGoing(progress, status, now, h.services.StudyScheduler, h.services.StudyRecaller)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	material, err := store.GetStudyMaterial(ctx, owner, item.MaterialID)
	if err != nil {
		return false, err
	}
	if err := h.loadStudyCard(r, owner, domain.StudyCard{Progress: item, Material: material}, progress, now, view); err != nil {
		return false, err
	}
	// Keep going has no batch, so the card carries no batch progress.
	view.Batch = nil
	return true, nil
}
