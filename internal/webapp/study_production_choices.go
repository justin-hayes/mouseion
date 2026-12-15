package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// A Production choice is the learner's answer to whether a word practises
// production (ADR 0192 §3, §4): Practise producing records include and Don't
// practise producing records exclude. It is keyed by the word's vocabulary
// identity, changes no Study progress or Production progress, and the latest
// choice wins. Practise producing is offered on a recognition card's answer
// side whenever a word item does not practise production.

// The source of a Production choice form: a recognition card or a Production
// card, so the action returns to the card it came from.
const (
	studyProductionChoiceSourceRecognition = "recognition"
	studyProductionChoiceSourceProduction  = "production"
)

// studyProductionChoiceReadStore is the language's Production choices.
type studyProductionChoiceReadStore interface {
	ListStudyProductionChoices(ctx context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error)
}

// studyProductionChoiceStore is reading, setting and undoing a word's
// Production choice.
type studyProductionChoiceStore interface {
	studyProductionChoiceReadStore
	SetStudyProductionChoice(ctx context.Context, owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error)
	StudyProductionChoiceUndoable(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error)
	UndoStudyProductionChoice(ctx context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error
}

// studyProductionChoicesReadKey carries a studyProductionChoicesRead in a
// request's context.
type studyProductionChoicesReadKey struct{}

// studyProductionChoicesRead is the language's Production choices one Study
// page render has read. Keep going's candidate assembly, its reveal and the
// recognition card's control share the page's one read. It is read lazily, so
// a page whose cards never need choices reads none.
type studyProductionChoicesRead struct {
	owner, language string
	choices         map[domain.StudyItem]domain.StudyProductionChoice
	read            bool
}

// withStudyProductionChoicesRead lets the Production choice reads under ctx
// share one read of the language's choices for owner and language.
func withStudyProductionChoicesRead(ctx context.Context, owner, language string) context.Context {
	return context.WithValue(ctx, studyProductionChoicesReadKey{}, &studyProductionChoicesRead{
		owner: owner, language: canonicalization.NormalizeLanguage(language),
	})
}

// studyProductionChoices reads the learner's Production choices in the
// language, once per request when the context carries its shared read.
func (h *Handler) studyProductionChoices(ctx context.Context, store studyProductionChoiceReadStore, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	shared, ok := ctx.Value(studyProductionChoicesReadKey{}).(*studyProductionChoicesRead)
	if !ok || shared.owner != owner || shared.language != canonicalization.NormalizeLanguage(language) {
		return store.ListStudyProductionChoices(ctx, owner, language)
	}
	if !shared.read {
		choices, err := store.ListStudyProductionChoices(ctx, owner, language)
		if err != nil {
			return nil, err
		}
		shared.choices, shared.read = choices, true
	}
	return shared.choices, nil
}

// productionChoiceActionView is one Production choice control: the word's
// Study progress it names, the choice and source it posts, and the word and
// part of speech its label names.
type productionChoiceActionView struct {
	ProgressID, Choice, Source string
	Headword, PartOfSpeech     string
}

// Include reports whether the action records include (Practise producing);
// otherwise it records exclude (Don't practise producing).
func (a productionChoiceActionView) Include() bool {
	return a.Choice == string(domain.StudyProductionInclude)
}

// ButtonID is the control's element id: #study-practise-producing for include,
// #study-dont-practise-producing for exclude.
func (a productionChoiceActionView) ButtonID() string {
	if a.Include() {
		return "study-practise-producing"
	}
	return "study-dont-practise-producing"
}

// loadStudyProductionChoice puts the recognition card's Production choice
// control on the view. An Idiom never gets one. A word item that does not
// practise production gets Practise producing (include); a word that does
// practise production gets Don't practise producing (exclude) (ADR 0192 §4).
// The full domain rule decides, lazily: a state-failing card needs no choice or
// frequency read, and a choice-decided card needs no frequency read.
func (h *Handler) loadStudyProductionChoice(r *http.Request, store studyCardStore, owner, language string, progress domain.StudyProgress, view *studyCardView) error {
	if progress.IsIdiom() {
		view.ProductionChoice = nil
		return nil
	}
	practises, err := h.studyWordPractisesProduction(r.Context(), store, owner, language, progress)
	if err != nil {
		return err
	}
	headword, partOfSpeech := studyDiscardName(language, progress.StudyItem)
	choice := domain.StudyProductionInclude
	if practises {
		choice = domain.StudyProductionExclude
	}
	view.ProductionChoice = &productionChoiceActionView{
		ProgressID: progress.ID, Choice: string(choice),
		Source: studyProductionChoiceSourceRecognition, Headword: headword, PartOfSpeech: partOfSpeech,
	}
	return nil
}

// studyProductionChoiceScopeStore is what checking whether a card may record a
// Production choice reads: the learner's progress, Review-context readiness,
// the language's frequency data and its Production choices.
type studyProductionChoiceScopeStore interface {
	keepGoingReviewStore
	studyProductionEligibilityStore
}

// studyProductionChoiceOfferedOnRecognitionCard reports whether a recognition
// card may record the choice now: the card is answerable, and the choice is
// either the stored one (a no-op repeat) or the control the card offers.
func (h *Handler) studyProductionChoiceOfferedOnRecognitionCard(r *http.Request, store studyProductionChoiceScopeStore, owner, language string, progress []domain.StudyProgress, current *domain.StudyProgress, choice domain.StudyProductionChoice, now time.Time) (bool, error) {
	keepGoing := studyKeepGoingOf(r.Form)
	readyContexts, err := h.studyKeepGoingReadyContexts(r, store, owner, language, progress, keepGoing)
	if err != nil {
		return false, err
	}
	if !domain.StudyCardAnswerable(*current, keepGoing, readyContexts, now) {
		return false, nil
	}
	choices, err := h.studyProductionChoices(r.Context(), store, owner, language)
	if err != nil {
		return false, err
	}
	if choices[current.StudyItem] == choice {
		return true, nil
	}
	practises, err := h.studyWordPractisesProduction(r.Context(), store, owner, language, *current)
	if err != nil {
		return false, err
	}
	return (choice == domain.StudyProductionInclude && !practises) ||
		(choice == domain.StudyProductionExclude && practises), nil
}

// studyProductionChoiceOfferedOnProductionCard reports whether a Production
// card may record exclude: the word still practises production.
func (h *Handler) studyProductionChoiceOfferedOnProductionCard(r *http.Request, store studyProductionEligibilityStore, owner, language string, current *domain.StudyProgress) (bool, error) {
	eligibility, err := h.studyProductionEligibility(r.Context(), store, owner, language, current.StudyItem)
	if err != nil {
		return false, err
	}
	return domain.StudyProductionEligible(*current, eligibility), nil
}

// studyWordPractisesProduction reports whether a word item practises production
// by the full domain rule, reading only what the answer still needs.
func (h *Handler) studyWordPractisesProduction(ctx context.Context, store studyProductionEligibilityStore, owner, language string, progress domain.StudyProgress) (bool, error) {
	if progress.IsIdiom() {
		return false, nil
	}
	if !domain.StudyProductionEligible(progress, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
		return false, nil
	}
	eligibility, err := h.studyProductionEligibility(ctx, store, owner, language, progress.StudyItem)
	if err != nil {
		return false, err
	}
	return domain.StudyProductionEligible(progress, eligibility), nil
}

// validStudyProductionChoiceSource reports whether the choice may be posted
// from that card: Practise producing only from a recognition card, and Don't
// practise producing from a recognition or Production card.
func validStudyProductionChoiceSource(choice domain.StudyProductionChoice, source string) bool {
	switch choice {
	case domain.StudyProductionInclude:
		return source == studyProductionChoiceSourceRecognition
	case domain.StudyProductionExclude:
		return source == studyProductionChoiceSourceRecognition || source == studyProductionChoiceSourceProduction
	}
	return false
}

// setStudyProductionChoice records Practise producing (include) on a
// recognition card, or Don't practise producing (exclude) on a recognition or
// Production card (ADR 0192 §3, §4). Any other choice/source combination is a
// bad request. The word is scoped to the learner and language; an unknown or
// foreign word is not found. An exclude that changed the choice returns with a
// signed undo token; a recognition form also returns to its card still
// revealed (Today with answer=1, or Keep going with answer=1, keep-going=1 and
// the card's id).
func (h *Handler) setStudyProductionChoice(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	progressID := strings.TrimSpace(r.FormValue("progress"))
	choice, choiceOK := domain.ParseStudyProductionChoice(r.FormValue("choice"))
	source := strings.TrimSpace(r.FormValue("source"))
	if progressID == "" || !choiceOK || !validStudyProductionChoiceSource(choice, source) {
		http.Error(w, "invalid production choice", http.StatusBadRequest)
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, progressID)
	if current == nil {
		http.NotFound(w, r)
		return
	}
	if current.IsIdiom() {
		http.Error(w, "invalid production choice", http.StatusBadRequest)
		return
	}
	var offered bool
	if source == studyProductionChoiceSourceRecognition {
		offered, err = h.studyProductionChoiceOfferedOnRecognitionCard(r, store, owner, language, progress, current, choice, now)
	} else {
		offered, err = h.studyProductionChoiceOfferedOnProductionCard(r, store, owner, language, current)
	}
	if err != nil {
		fail(w, err)
		return
	}
	if !offered {
		redirect(w, r, back)
		return
	}
	change, err := store.SetStudyProductionChoice(r.Context(), owner, language, progressID, choice, now)
	if err != nil {
		switch {
		case errors.Is(err, domain.ErrInvalidStudyProductionChoice):
			http.Error(w, "invalid production choice", http.StatusBadRequest)
		case errors.Is(err, domain.ErrNotFound):
			http.NotFound(w, r)
		default:
			fail(w, err)
		}
		return
	}
	query, err := h.studyProductionChoiceRedirectQuery(r, owner, language, progressID, source, choice, change)
	if err != nil {
		fail(w, err)
		return
	}
	redirect(w, r, studyBackWith(back, query.Encode()))
}

// studyProductionChoiceRedirectQuery is the query a set choice returns with:
// a recognition form returns to its revealed card, and an effective exclude
// adds the signed undo token.
func (h *Handler) studyProductionChoiceRedirectQuery(r *http.Request, owner, language, progressID, source string, choice domain.StudyProductionChoice, change domain.StudyProductionChoiceChange) (url.Values, error) {
	query := url.Values{}
	if source == studyProductionChoiceSourceRecognition {
		query.Set("answer", "1")
		if studyVisitOf(r.Form).KeepGoing {
			query.Set(studyKeepGoingParam, studyKeepGoingOn)
			query.Set(studyKeepGoingCardParam, progressID)
		}
	}
	if choice == domain.StudyProductionExclude && change.Changed {
		token, err := h.signStudyProductionChoiceUndo(owner, language, change)
		if err != nil {
			return nil, err
		}
		query.Set(studyProductionChoiceUndoParam, token)
	}
	return query, nil
}
