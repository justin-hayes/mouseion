package webapp

import (
	"context"
	"errors"
	"log"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyKeepGoingStartParam marks the first pull of a Keep going session, the
// one Today's link opens. It is separate from the marker every form carries, so
// a reveal or any later pull never plans again.
const (
	studyKeepGoingStartParam = "keep-going-start"
	studyKeepGoingStartOn    = "1"

	// studyKeepGoingCardParam names the card a Keep going Show answer reveals,
	// so the answer page shows the card the learner was on even when the
	// selector would now choose another.
	studyKeepGoingCardParam = "card"
)

// The Keep going marker is where a Study request stands in Keep going, in the
// address: its forms carry it so each action returns the learner to the Keep
// going page instead of Today.
const (
	studyKeepGoingParam = "keep-going"
	studyKeepGoingOn    = "1"
)

// keepGoingReviewStore is the data the Review-context selector reads once per
// Keep going request: the language's ready contexts, the Read text they must
// lie in, and the forms Study has shown.
type keepGoingReviewStore interface {
	ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error)
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
	StudyEvidenceForms(ctx context.Context, owner, language string) (domain.StudyEvidenceForms, error)
}

// keepGoingReadingStore is the reading weight's inputs: the language-wide
// signals that weight every candidate and explain the card, and the occurrence
// counts of the words Keep going may score.
type keepGoingReadingStore interface {
	StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error)
	ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error)
}

// keepGoingMaterialStore is a Keep going card's own read: the Study material it
// shows.
type keepGoingMaterialStore interface {
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
}

// keepGoingCardStore is what introducing the chosen new word takes: the write
// that introduces it and the material the card shows.
type keepGoingCardStore interface {
	IntroduceStudyWord(ctx context.Context, owner, language string, now time.Time, word domain.StudyBatchItem) (domain.StudyProgress, error)
	keepGoingMaterialStore
}

// keepGoingStore is the aggregate the Keep going handler group holds (ADR
// 0164): the language's Study status and the learner's progress, the words Keep
// going may introduce or review, the Review-context data the selector reads,
// the material a card shows, what deciding Keep going may open reads, and the
// Production card's reads and writes. It is composed of the narrow seams the
// family's helpers take — the shared studyKeepGoingReviewData reads through
// keepGoingReviewStore, for example, and keepGoingRevealCard through
// keepGoingMaterialStore — and the Study store embeds the aggregate, so wiring
// still passes one value (ADR 0088). No interface grows past ten entries.
type keepGoingStore interface {
	keepGoingReviewStore
	keepGoingReadingStore
	keepGoingCardStore
	studyProgressStore
	studyStatusReadStore
	StudyEvidenceStore
	StudyReportEndingStore
	studyBatchOfferStore
	studyProductionRevealStore
	studyReasonStore
}

// studyKeepGoingOf reads a request's Keep going marker. Only its one value
// counts, so a malformed parameter returns the learner to Today.
func studyKeepGoingOf(values url.Values) bool {
	return values.Get(studyKeepGoingParam) == studyKeepGoingOn
}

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
	open, err := h.loadStudyKeepGoingView(r, h.services.Store.Study, owner, &view)
	if err != nil {
		fail(w, err)
		return
	}
	if !open {
		redirect(w, r, studyLanguagePath(pageKindStudy, language))
		return
	}
	view.SourceNotices = h.pageSourceNotices(r.Context(), h.services.Store.Study, owner, view)
	render(w, r, StudyKeepGoingPage(user(r), h.csrf(w, r), view))
}

// loadStudyKeepGoingView decides whether Keep going may be shown and loads its
// card. open is false when the learner arrived too early: Today is not Done, or
// the language is Paused. A card is loaded when the selector has something
// worth studying; otherwise the view is ready for "Nothing worth studying now".
// The first pull of a session, the one carrying the start marker, also plans
// Review contexts for the leading Mature candidates; nothing waits for it.
func (h *Handler) loadStudyKeepGoingView(r *http.Request, store keepGoingStore, owner string, view *studyPageView) (open bool, err error) {
	ctx, now := r.Context(), h.now()
	status, plan, ok, err := h.studyKeepGoingPlan(ctx, store, owner, view, now)
	if err != nil || !ok {
		return false, err
	}
	// A report or discard made in Keep going is shown here as Today shows it:
	// the reported card once more, or the Undo offer above the next card. A
	// report whose Undo window has closed ends now.
	if err := store.RetireClosedStudyReports(ctx, owner, view.Language, now); err != nil {
		return false, err
	}
	if err := h.loadReportedCard(r, owner, view); err != nil {
		return false, err
	}
	if err := h.loadDiscardedOffer(r, owner, view); err != nil {
		return false, err
	}
	if view.Reported != nil {
		// The reported card is shown with Undo; it is not a new card or offer.
		if err := h.loadStudyProductionChoiceUndo(r, owner, view); err != nil {
			return false, err
		}
		return true, nil
	}
	// The reported card and Undo offer are read, so the page's frequency reads
	// can share one read of each word's Corpus forms for the Study frequency
	// floor and the Production band, and its Production choice reads can share
	// one read of the language's choices (ADR 0192).
	r = r.WithContext(withStudyFormsRead(r.Context(), owner, view.Language))
	r = r.WithContext(withStudyProductionChoicesRead(r.Context(), owner, view.Language))
	ctx = r.Context()
	progress, err := store.ListStudyProgress(ctx, owner, view.Language)
	if err != nil {
		return false, err
	}
	progress, err = h.unintroducedAboveStudyFrequencyFloor(ctx, store, owner, view.Language, progress)
	if err != nil {
		return false, err
	}
	offer, open, err := h.studyKeepGoingReady(r, store, owner, view.Language, status, progress, now, plan)
	if err != nil || !open {
		return open, err
	}
	open, err = h.loadStudyKeepGoingCard(r, store, owner, view, status, progress, offer, plan, now)
	if err != nil || !open {
		return open, err
	}
	if err := h.loadStudyProductionChoiceUndo(r, owner, view); err != nil {
		return false, err
	}
	return true, nil
}

// studyKeepGoingPlan reads the language's status and, when Keep going is open
// to it, makes or reads today's plan. A Paused language is not open.
func (h *Handler) studyKeepGoingPlan(ctx context.Context, store keepGoingStore, owner string, view *studyPageView, now time.Time) (domain.StudyStatus, domain.StudyDayPlan, bool, error) {
	status, err := h.studyStatus(ctx, store, owner, view.Language)
	if err != nil {
		return domain.StudyStatusAcquiring, domain.StudyDayPlan{}, false, err
	}
	view.Status = status
	if status == domain.StudyStatusPaused {
		return status, domain.StudyDayPlan{}, false, nil
	}
	plan, err := h.ensureStudyDayPlan(ctx, owner, view.Language, now)
	if err != nil {
		return status, domain.StudyDayPlan{}, false, err
	}
	return status, plan, true, nil
}

// studyKeepGoingReady reports whether the learner may be in Keep going now: the
// unanswered words of a batch taken in Today are still Today's cards, and an
// undecided batch is Today's answer, so neither leaves Today Done. A word Keep
// going introduced is its own card and stays there, as does a same-day repeat:
// grading Again in Keep going keeps the stream. Showing a Keep going
// introduction's answer re-reads the page, and the card it reveals is the one
// Keep going just introduced; that form carries the Keep going marker, so the
// request is served rather than sent back to Today, while a taken batch's card
// (whose Today form carries no marker) still is.
func (h *Handler) studyKeepGoingReady(r *http.Request, store studyBatchOfferStore, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, now time.Time, plan domain.StudyDayPlan) (studyBatchOffer, bool, error) {
	offer, err := h.studyBatchOffer(r, store, owner, language, status, progress, now, plan)
	if err != nil {
		return offer, false, err
	}
	if len(domain.StudyUnintroducedBatchWords(progress, offer.Ledger, now)) > 0 && !studyKeepGoingReveals(r) {
		return offer, false, nil
	}
	today := domain.StudyToday{Remaining: plan.Remaining(), Finished: plan.Finished()}
	return offer, domain.TodayDone(today, offer.Ledger, len(offer.Batch) > 0), nil
}

// studyKeepGoingReveals reports whether the request is a Keep going card's Show
// answer, which re-reads the page to reveal it. A Keep going form carries the
// marker; Today's does not.
func studyKeepGoingReveals(r *http.Request) bool {
	return r.URL.Query().Get("answer") == "1" && studyKeepGoingOf(r.URL.Query())
}

// studyKeepGoingNamesCard reports whether a Keep going request names the card to
// show: a Show answer, or a form returning to the card it came from (such as
// the Production choice's Undo). The card is revealed only when answer=1.
func studyKeepGoingNamesCard(r *http.Request) bool {
	query := r.URL.Query()
	return studyKeepGoingOf(query) && strings.TrimSpace(query.Get(studyKeepGoingCardParam)) != ""
}

// loadStudyKeepGoingCard loads the card Keep going serves next, or leaves the view
// ready for "Nothing worth studying now".
func (h *Handler) loadStudyKeepGoingCard(r *http.Request, store keepGoingStore, owner string, view *studyPageView, status domain.StudyStatus, progress []domain.StudyProgress, offer studyBatchOffer, plan domain.StudyDayPlan, now time.Time) (bool, error) {
	ctx := r.Context()
	if h.services.StudyScheduler == nil || h.services.StudyRecaller == nil {
		return false, errors.New("study keep going needs a scheduler and a recaller")
	}
	plannedProduction := plannedProductionIdentities(plan)
	selection, err := h.studyKeepGoingReviewData(ctx, store, owner, view.Language, progress)
	if err != nil {
		return false, err
	}
	readyContexts := domain.StudyKeepGoingReadyContexts(progress, selection.Contexts, selection.ReadText, selection.Shown)
	if ok, err := h.loadStudyKeepGoingReveal(r, store, owner, view, progress, selection, readyContexts, plannedProduction, now); err != nil {
		return false, err
	} else if ok {
		return true, nil
	}
	newWords, err := h.keepGoingNewWords(r, store, owner, view.Language, status, progress, offer, now)
	if err != nil {
		return false, err
	}
	reading, err := h.loadStudyKeepGoingReading(ctx, store, owner, view.Language, progress, newWords, readyContexts, selection.Shown, now)
	if err != nil {
		return false, err
	}
	h.planStudyKeepGoingReviewContexts(r, owner, view.Language, progress, readyContexts, reading, now)
	production, productionProgress, err := h.studyKeepGoingProduction(ctx, store, owner, view.Language, progress, selection.Contexts, selection.ReadText)
	if err != nil {
		return false, err
	}
	production = unplannedProductionCandidates(production, plannedProduction)
	choice, found, err := domain.NextStudyKeepGoing(progress, newWords, production, productionProgress, status, readyContexts, reading, now, h.services.StudyScheduler, h.services.StudyRecaller)
	if err != nil {
		return false, err
	}
	if !found {
		return true, nil
	}
	if choice.Production != nil {
		return h.showStudyProductionCard(r, store, owner, view, *choice.Production, reading, now)
	}
	card, progress, shown, err := h.keepGoingCard(r, store, owner, view.Language, choice, progress, now)
	if err != nil {
		return false, err
	}
	if !shown {
		// Another request introduced the word first, so Today now holds it.
		return false, nil
	}
	return h.showStudyKeepGoingCard(r, store, owner, view, card, progress, readyContexts, reading, now)
}

func unplannedProductionCandidates(candidates []domain.StudyProductionCandidate, planned map[domain.StudyItem]bool) []domain.StudyProductionCandidate {
	if len(planned) == 0 {
		return candidates
	}
	kept := make([]domain.StudyProductionCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if !planned[planItemIdentityForProduction(candidate.Progress.StudyItem)] {
			kept = append(kept, candidate)
		}
	}
	return kept
}

// plannedProductionIdentities names the words today's plan holds Production
// entries for, including completed entries, so Keep going does not also serve
// the same Production card.
func plannedProductionIdentities(plan domain.StudyDayPlan) map[domain.StudyItem]bool {
	planned := make(map[domain.StudyItem]bool)
	for _, item := range plan.Items {
		if item.Kind != domain.StudyDayPlanProductionReview && item.Kind != domain.StudyDayPlanFirstProduction {
			continue
		}
		planned[planItemIdentityForProduction(item.Item)] = true
	}
	return planned
}

func planItemIdentityForProduction(item domain.StudyItem) domain.StudyItem {
	item.Language = ""
	return item
}

// loadStudyKeepGoingReveal shows the card a Keep going request names, revealed
// when it is a Show answer, and reports whether it did. A Production card shows
// its own sentence; a recognition card is shown while it is still one Keep going
// may serve. ok is false when the request names no card or the card is no
// longer eligible, so the selector picks the next one.
func (h *Handler) loadStudyKeepGoingReveal(r *http.Request, store keepGoingStore, owner string, view *studyPageView, progress []domain.StudyProgress, selection studyReviewSelectionInput, readyContexts map[string]domain.ReviewContext, plannedProduction map[domain.StudyItem]bool, now time.Time) (bool, error) {
	if !studyKeepGoingNamesCard(r) {
		return false, nil
	}
	if studyProductionReveals(r) {
		cardID := strings.TrimSpace(r.URL.Query().Get(studyKeepGoingCardParam))
		if item := findStudyProgress(progress, cardID); item != nil && plannedProduction[planItemIdentityForProduction(item.StudyItem)] {
			return false, nil
		}
		return h.showStudyProductionReveal(r, store, owner, view, progress, readyContexts, selection, now)
	}
	card, ok, err := h.keepGoingRevealCard(r, store, owner, progress, readyContexts, now)
	if err != nil || !ok {
		return false, err
	}
	reading, err := h.loadStudyKeepGoingReading(r.Context(), store, owner, view.Language, progress, nil, readyContexts, selection.Shown, now)
	if err != nil {
		return false, err
	}
	return h.showStudyKeepGoingCard(r, store, owner, view, card, progress, readyContexts, reading, now)
}

// keepGoingRevealCard is the recognition card a Keep going request names, when
// the card is still one Keep going may show: due in Today, or an Early review
// with its ready Review context. ok is false when the request names no card, or
// the card is no longer eligible and the selector must choose another.
func (h *Handler) keepGoingRevealCard(r *http.Request, store keepGoingMaterialStore, owner string, progress []domain.StudyProgress, readyContexts map[string]domain.ReviewContext, now time.Time) (domain.StudyCard, bool, error) {
	id := strings.TrimSpace(r.URL.Query().Get(studyKeepGoingCardParam))
	if id == "" {
		return domain.StudyCard{}, false, nil
	}
	item := findStudyProgress(progress, id)
	if item == nil || !domain.StudyCardAnswerable(*item, true, readyContexts, now) {
		return domain.StudyCard{}, false, nil
	}
	material, err := store.GetStudyMaterial(r.Context(), owner, item.MaterialID)
	if errors.Is(err, domain.ErrNotFound) {
		return domain.StudyCard{}, false, nil
	}
	if err != nil {
		return domain.StudyCard{}, false, err
	}
	card := domain.StudyCard{Progress: *item, Material: material}
	if reviewContext, ok := readyContexts[item.ID]; ok {
		card.Context = &reviewContext
	}
	return card, true, nil
}

// showStudyKeepGoingCard puts one chosen card on the view: its Review context,
// the card face and answer side, and, for an Early review, why it was offered.
// Keep going has no batch, so the card carries no batch progress.
func (h *Handler) showStudyKeepGoingCard(r *http.Request, store studyCardStore, owner string, view *studyPageView, card domain.StudyCard, progress []domain.StudyProgress, readyContexts map[string]domain.ReviewContext, reading domain.KeepGoingReading, now time.Time) (bool, error) {
	if reviewContext, ok := readyContexts[card.Progress.ID]; ok {
		card.Context = &reviewContext
	}
	if err := h.loadStudyCard(r, store, owner, card, progress, now, view); err != nil {
		return false, err
	}
	// An Early review says why it was offered, from the same signals read that
	// weighted its score. A same-day repeat is not an Early review and carries
	// no reason; an introduction carries the New-word reason the card already
	// read.
	if card.Progress.Memory.State == domain.StudyStateReview {
		if err := h.loadKeepGoingReason(r.Context(), owner, view.Language, card.Progress, card.Context, reading, now, view.Card); err != nil {
			return false, err
		}
	}
	view.Batch = nil
	return true, nil
}

// keepGoingNewWords are the new words Keep going may introduce now: the ready
// words at the front of the stream, carried-over words first, exactly as a batch
// would take them. The batch offer already holds them when it was read;
// otherwise they are read only while the day's allowance has room and no due
// repeat is served first. An introduction being revealed is already in study,
// so it reads none.
func (h *Handler) keepGoingNewWords(r *http.Request, store studyBatchNextStore, owner, language string, status domain.StudyStatus, progress []domain.StudyProgress, offer studyBatchOffer, now time.Time) ([]domain.StudyBatchItem, error) {
	if len(domain.StudyUnintroduced(progress, now)) > 0 || domain.StudyKeepGoingDueRepeat(progress, now) || !domain.StudyKeepGoingNewWordsAllowed(progress, status, now) {
		return nil, nil
	}
	if len(offer.Batch) > 0 {
		return offer.Batch, nil
	}
	return h.nextStudyBatch(r, store, owner, language, progress, now)
}

// keepGoingCard is the card Keep going serves: the chosen review, or the chosen
// new word introduced now. shown is false when the new word can no longer be
// introduced, which the caller answers by returning the learner to Today.
func (h *Handler) keepGoingCard(r *http.Request, store keepGoingCardStore, owner, language string, choice domain.StudyKeepGoingChoice, progress []domain.StudyProgress, now time.Time) (domain.StudyCard, []domain.StudyProgress, bool, error) {
	card := domain.StudyCard{Progress: choice.Progress}
	if choice.NewWord != nil {
		introduced, err := store.IntroduceStudyWord(r.Context(), owner, language, now, *choice.NewWord)
		if errors.Is(err, domain.ErrNotFound) {
			// The word was introduced by another request, or is no longer
			// ready; Today is where it now belongs.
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

// studyReviewSelectionInput is the data the Review-context selector reads once
// per Keep going request: the ready contexts, the Read text they must lie in,
// and the forms Study has shown.
type studyReviewSelectionInput struct {
	Contexts []domain.ReviewContext
	ReadText []domain.StudyBookReadText
	Shown    domain.StudyEvidenceForms
}

// studyKeepGoingReviewData reads the Review contexts, Read text and shown forms
// the selector needs, but only when a Mature word may rotate: an ordinary Early
// review pays for none of them.
func (h *Handler) studyKeepGoingReviewData(ctx context.Context, store keepGoingReviewStore, owner, language string, progress []domain.StudyProgress) (studyReviewSelectionInput, error) {
	for _, item := range progress {
		if !domain.StudyReviewRotates(item) {
			continue
		}
		contexts, err := store.ListStudyReviewContexts(ctx, owner, language, "")
		if err != nil {
			return studyReviewSelectionInput{}, err
		}
		readText, err := store.StudyReadText(ctx, owner, language)
		if err != nil {
			return studyReviewSelectionInput{}, err
		}
		shownForms, err := store.StudyEvidenceForms(ctx, owner, language)
		if err != nil {
			return studyReviewSelectionInput{}, err
		}
		return studyReviewSelectionInput{Contexts: contexts, ReadText: readText, Shown: shownForms}, nil
	}
	return studyReviewSelectionInput{}, nil
}

// planStudyKeepGoingReviewContexts asks for a Review context for the leading
// Mature candidates that have none, at most KeepGoingContextPlanLimit, on the
// first pull of a session. It is best effort: the page never waits for
// preparation (ADR 0134 §8).
func (h *Handler) planStudyKeepGoingReviewContexts(r *http.Request, owner, language string, progress []domain.StudyProgress, readyContexts map[string]domain.ReviewContext, reading domain.KeepGoingReading, now time.Time) {
	if r.URL.Query().Get(studyKeepGoingStartParam) != studyKeepGoingStartOn || h.services.Study == nil {
		return
	}
	scored, err := domain.StudyKeepGoingEarlyReviews(progress, readyContexts, reading, now, h.services.StudyScheduler, h.services.StudyRecaller)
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

// loadStudyKeepGoingReading reads the reading weight's inputs for the words Keep
// going may score as an Early review or introduce as new words: one
// language-wide reading-signals read, and the library occurrence count of just
// those words. It reuses the shown forms the selector already read, so naming a
// Distinct form costs no further read, and skips the read when no word can be
// scored: an ending page or a same-day repeat pays nothing.
func (h *Handler) loadStudyKeepGoingReading(ctx context.Context, store keepGoingReadingStore, owner, language string, progress []domain.StudyProgress, newWords []domain.StudyBatchItem, readyContexts map[string]domain.ReviewContext, shown domain.StudyEvidenceForms, now time.Time) (domain.KeepGoingReading, error) {
	identities := make([]domain.StudyItem, 0, len(progress)+len(newWords))
	for _, item := range progress {
		if domain.StudyKeepGoingCandidate(item, readyContexts, now) {
			identities = append(identities, item.StudyItem)
		}
	}
	for _, word := range newWords {
		identities = append(identities, word.StudyItem)
	}
	if len(identities) == 0 {
		return domain.KeepGoingReading{}, nil
	}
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
	return domain.KeepGoingReading{Signals: signals, Occurrences: occurrences, Shown: shown}, nil
}

// loadKeepGoingReason puts the Early review's reason on its card. When the ready
// Review context shows a Distinct form, the form is named first: the Started
// Book about to need it most, or "New form" when none is (ADR 0165 decision 4).
// Otherwise it keeps the order the ticket gives: "Coming up N× in Title" when a
// Started Book is about to need the word, else "You looked this up M×", else
// "Due in N days". A Book's title is read only when the reason names it, and
// nothing is stored.
func (h *Handler) loadKeepGoingReason(ctx context.Context, owner, language string, item domain.StudyProgress, reviewContext *domain.ReviewContext, reading domain.KeepGoingReading, now time.Time, card *studyCardView) error {
	reason, err := h.keepGoingReason(ctx, owner, language, item, reviewContext, reading, now)
	if err != nil {
		return err
	}
	card.Reason = reason
	return nil
}

// keepGoingReason is the reason a Keep going card names why it was offered: the
// Distinct form its ready context would show, else the reading evidence, else
// the days until the word is due. A Book that has left the library cannot be
// named, so the reason falls through to the next one it can honestly give.
func (h *Handler) keepGoingReason(ctx context.Context, owner, language string, item domain.StudyProgress, reviewContext *domain.ReviewContext, reading domain.KeepGoingReading, now time.Time) (*studyCardReason, error) {
	if reviewContext != nil {
		if form, ok := domain.StudyKeepGoingFormReason(item, *reviewContext, reading); ok {
			return h.keepGoingFormReason(ctx, owner, language, form)
		}
	}
	reason := domain.StudyKeepGoingReason(item, reading.Signals, now)
	if reason.BookID != "" {
		title, bookLanguage, err := h.keepGoingReasonBook(ctx, owner, language, reason.BookID)
		switch {
		case err == nil:
			return &studyCardReason{Count: reason.Count, BookTitle: title, Language: bookLanguage}, nil
		case !errors.Is(err, domain.ErrNotFound):
			return nil, err
		}
	}
	if reason.LookupCount > 0 {
		return &studyCardReason{LookupCount: reason.LookupCount}, nil
	}
	return &studyCardReason{DueInDays: reason.DueInDays}, nil
}

// keepGoingFormReason names the Distinct form the card would show, and the Book
// about to need it most when one is. A Book that has left the library cannot be
// named, so the card says "New form" instead.
func (h *Handler) keepGoingFormReason(ctx context.Context, owner, language string, form domain.KeepGoingFormReason) (*studyCardReason, error) {
	reason := &studyCardReason{Form: form.Surface}
	if form.BookID != "" {
		title, bookLanguage, err := h.keepGoingReasonBook(ctx, owner, language, form.BookID)
		if err != nil && !errors.Is(err, domain.ErrNotFound) {
			return nil, err
		}
		if err == nil {
			reason.Count = form.Count
			reason.BookTitle = title
			reason.Language = bookLanguage
		}
	}
	return reason, nil
}

// keepGoingReasonBook reads the title and language of a Book a reason names.
// The caller decides what a missing Book means: an Early review falls through
// to its next reason, and a Distinct form says "New form".
func (h *Handler) keepGoingReasonBook(ctx context.Context, owner, language, bookID string) (title, bookLanguage string, err error) {
	detail, err := h.services.Store.MyBooks.GetBookDetail(ctx, owner, bookID)
	if err != nil {
		return "", "", err
	}
	bookLanguage = detail.Book.LanguageTag
	if bookLanguage == "" {
		bookLanguage = language
	}
	return myBookDisplayTitle(detail), bookLanguage, nil
}
