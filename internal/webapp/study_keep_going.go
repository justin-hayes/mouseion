package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyKeepGoingStartParam marks the first pull of a Keep going session, the
// one Today's link opens. It is separate from the marker every form carries, so
// a reveal or any later pull never plans again.
const (
	studyKeepGoingStartParam = "keep-going-start"
	studyKeepGoingStartOn    = "1"
)

// studyKeepGoingPath is the Keep going page's address as Today links it. The
// start marker makes the visit the first pull of a session, the one that plans
// Review contexts for the leading Mature candidates; later pulls carry no
// marker.
func studyKeepGoingPath(language string) string {
	query := url.Values{studyKeepGoingStartParam: {studyKeepGoingStartOn}}
	return studyBackWith(studyLanguagePath(pageKindStudyKeepGoing, language), query.Encode())
}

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
// The first pull of a session, the one carrying the start marker, also plans
// Review contexts for the leading Mature candidates; nothing waits for it.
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
	// undecided batch is Today's answer: neither is Done. A same-day repeat is
	// Keep going's, so grading Again here stays in the stream.
	offer, err := h.studyBatchOffer(r, owner, view.Language, status, progress, now)
	if err != nil {
		return false, err
	}
	if len(domain.StudyUnintroduced(progress, now)) > 0 {
		return false, nil
	}
	if !domain.StudyTodayDoneForKeepGoing(progress, offer.Ledger, len(offer.Batch) > 0, now) {
		return false, nil
	}
	if h.services.StudyScheduler == nil || h.services.StudyRecaller == nil {
		return false, errors.New("study keep going needs a scheduler and a recaller")
	}
	contexts, readText, err := h.studyKeepGoingReviewData(ctx, store, owner, view.Language, progress)
	if err != nil {
		return false, err
	}
	readyContexts := domain.StudyKeepGoingReadyContexts(progress, contexts, readText)
	h.planStudyKeepGoingReviewContexts(r, owner, view.Language, progress, readyContexts, now)
	item, found, err := domain.NextStudyKeepGoing(progress, status, readyContexts, now, h.services.StudyScheduler, h.services.StudyRecaller)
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
	card := domain.StudyCard{Progress: item, Material: material}
	if context, ok := readyContexts[item.ID]; ok {
		card.Context = &context
	}
	if err := h.loadStudyCard(r, owner, card, progress, now, view); err != nil {
		return false, err
	}
	// Keep going has no batch, so the card carries no batch progress.
	view.Batch = nil
	return true, nil
}

// studyKeepGoingReviewData reads the Review contexts and Read text the selector
// needs, but only when a Mature word may rotate: an ordinary Early review pays
// for neither.
func (h *Handler) studyKeepGoingReviewData(ctx context.Context, store StudyStore, owner, language string, progress []domain.StudyProgress) ([]domain.ReviewContext, []domain.StudyBookReadText, error) {
	for _, item := range progress {
		if !domain.StudyReviewRotates(item) {
			continue
		}
		contexts, err := store.ListStudyReviewContexts(ctx, owner, language, "")
		if err != nil {
			return nil, nil, err
		}
		readText, err := store.StudyReadText(ctx, owner, language)
		if err != nil {
			return nil, nil, err
		}
		return contexts, readText, nil
	}
	return nil, nil, nil
}

// planStudyKeepGoingReviewContexts asks for a Review context for the leading
// Mature candidates that have none, at most KeepGoingContextPlanLimit, on the
// first pull of a session. It is best effort: the page never waits for
// preparation (ADR 0134 §8).
func (h *Handler) planStudyKeepGoingReviewContexts(r *http.Request, owner, language string, progress []domain.StudyProgress, readyContexts map[string]domain.ReviewContext, now time.Time) {
	if r.URL.Query().Get(studyKeepGoingStartParam) != studyKeepGoingStartOn || h.services.Study == nil {
		return
	}
	scored, err := domain.StudyKeepGoingEarlyReviews(progress, readyContexts, now, h.services.StudyScheduler, h.services.StudyRecaller)
	if err != nil {
		log.Printf("mouseion: score study keep going candidates: %v", err)
		return
	}
	// The service applies the needs-a-context predicate before its limit, so hand
	// it every leading candidate and let it fill the run's slots after filtering.
	words := domain.KeepGoingContextPlan(scored, len(scored))
	if len(words) == 0 {
		return
	}
	if err := h.services.Study.PlanReviewContexts(r.Context(), owner, language, words, domain.KeepGoingContextPlanLimit); err != nil {
		log.Printf("mouseion: plan study review contexts: %v", err)
	}
}
