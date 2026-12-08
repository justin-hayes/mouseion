package webapp

import (
	"context"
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
	open, err = h.studyKeepGoingReady(r, owner, view.Language, status, progress, now)
	if err != nil || !open {
		return open, err
	}
	return h.loadStudyKeepGoingCard(r, owner, view, status, progress, now)
}

// studyKeepGoingReady reports whether the learner may be in Keep going now: a
// word taken earlier but not introduced is still Today's card, and an undecided
// batch is Today's answer, so neither leaves Today Done. A same-day repeat is
// Keep going's, so grading Again there stays in the stream.
func (h *Handler) studyKeepGoingReady(r *http.Request, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time) (bool, error) {
	offer, err := h.studyBatchOffer(r, owner, language, status, progress, now)
	if err != nil {
		return false, err
	}
	if len(domain.StudyUnintroduced(progress, now)) > 0 {
		return false, nil
	}
	return domain.StudyTodayDoneForKeepGoing(progress, offer.Ledger, len(offer.Batch) > 0, now), nil
}

// loadStudyKeepGoingCard loads the card Keep going serves next, or leaves the view
// ready for "Nothing worth studying now".
func (h *Handler) loadStudyKeepGoingCard(r *http.Request, owner string, view *studyPageView, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time) (bool, error) {
	ctx, store := r.Context(), h.services.Store.Study
	if h.services.StudyScheduler == nil || h.services.StudyRecaller == nil {
		return false, errors.New("study keep going needs a scheduler and a recaller")
	}
	reading, err := h.loadStudyKeepGoingReading(ctx, owner, view.Language, progress, now)
	if err != nil {
		return false, err
	}
	item, found, err := domain.NextStudyKeepGoing(progress, status, reading, now, h.services.StudyScheduler, h.services.StudyRecaller)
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
	// An Early review says why it was offered, from the same signals read that
	// weighted its score. A same-day repeat is not an Early review and carries
	// no reason; an introduction carries the New-word reason the card already
	// read.
	if item.Memory.State == domain.StudyStateReview {
		if err := h.loadKeepGoingReason(ctx, owner, view.Language, item, reading.Signals, now, view.Card); err != nil {
			return false, err
		}
	}
	// Keep going has no batch, so the card carries no batch progress.
	view.Batch = nil
	return true, nil
}

// loadStudyKeepGoingReading reads the reading weight's inputs for the words Keep
// going may score as an Early review: one language-wide reading-signals read,
// and the library occurrence count of just those words. It skips the read when
// no word can be scored, so an ending page or a same-day repeat pays nothing.
func (h *Handler) loadStudyKeepGoingReading(ctx context.Context, owner, language string, progress []domain.StudyProgress, now time.Time) (domain.KeepGoingReading, error) {
	identities := make([]domain.StudyItem, 0, len(progress))
	for _, item := range progress {
		if domain.StudyKeepGoingCandidate(item, now) {
			identities = append(identities, item.StudyItem)
		}
	}
	if len(identities) == 0 {
		return domain.KeepGoingReading{}, nil
	}
	store := h.services.Store.Study
	signals, err := store.StudyReadingSignals(ctx, owner, language)
	if err != nil {
		return domain.KeepGoingReading{}, err
	}
	candidates, err := store.ListStudyCandidatesAmong(ctx, owner, language, identities)
	if err != nil {
		return domain.KeepGoingReading{}, err
	}
	occurrences := make(map[domain.StudyItem]int64, len(candidates))
	for _, candidate := range candidates {
		occurrences[candidate.StudyItem] = candidate.Occurrences
	}
	return domain.KeepGoingReading{Signals: signals, Occurrences: occurrences}, nil
}

// loadKeepGoingReason puts the Early review's reason on its card, in the order
// the ticket gives: "Coming up N× in Title" when a Started Book is about to need
// the word, else "You looked this up M×", else "Due in N days". The Book's title
// is read only when the reason names it, and nothing is stored.
func (h *Handler) loadKeepGoingReason(ctx context.Context, owner, language string, item domain.StudyProgress, signals domain.StudyReadingSignals, now time.Time, card *studyCardView) error {
	reason := domain.StudyKeepGoingReason(item, signals, now)
	if reason.BookID != "" {
		detail, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, reason.BookID)
		if err == nil {
			bookLanguage := detail.Book.LanguageTag
			if bookLanguage == "" {
				bookLanguage = language
			}
			card.Reason = &newWordReason{Count: reason.Count, BookTitle: myBookDisplayTitle(detail), Language: bookLanguage}
			return nil
		}
		if !errors.Is(err, domain.ErrNotFound) {
			return err
		}
		// The Book has left the library, so its title cannot be named: fall
		// through to the next reason the card can honestly give.
	}
	if reason.LookupCount > 0 {
		card.Reason = &newWordReason{LookupCount: reason.LookupCount}
		return nil
	}
	card.Reason = &newWordReason{DueInDays: reason.DueInDays}
	return nil
}
