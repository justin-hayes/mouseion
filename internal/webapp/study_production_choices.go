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

// studyProductionChoiceStore is reading and setting a word's Production
// choice.
type studyProductionChoiceStore interface {
	studyProductionChoiceReadStore
	SetStudyProductionChoice(ctx context.Context, owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error)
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
// practise production gets none in #4097 (Don't practise producing arrives in
// #4098). The full domain rule decides, lazily: a state-failing card needs no
// choice or frequency read, and a choice-decided card needs no frequency read.
func (h *Handler) loadStudyProductionChoice(r *http.Request, store studyCardStore, owner, language string, progress domain.StudyProgress, view *studyCardView) error {
	if progress.IsIdiom() {
		view.ProductionChoice = nil
		return nil
	}
	practises, err := h.studyWordPractisesProduction(r.Context(), store, owner, language, progress)
	if err != nil {
		return err
	}
	if practises {
		view.ProductionChoice = nil
		return nil
	}
	headword, partOfSpeech := studyDiscardName(language, progress.StudyItem)
	view.ProductionChoice = &productionChoiceActionView{
		ProgressID: progress.ID, Choice: string(domain.StudyProductionInclude),
		Source: studyProductionChoiceSourceRecognition, Headword: headword, PartOfSpeech: partOfSpeech,
	}
	return nil
}

// studyWordPractisesProduction reports whether a word item practises production
// by the full domain rule, reading only what the answer still needs.
func (h *Handler) studyWordPractisesProduction(ctx context.Context, store studyCardStore, owner, language string, progress domain.StudyProgress) (bool, error) {
	if progress.IsIdiom() {
		return false, nil
	}
	if !domain.StudyProductionEligible(progress, domain.StudyProductionEligibility{Choice: domain.StudyProductionInclude}) {
		return false, nil
	}
	choices, err := h.studyProductionChoices(ctx, store, owner, language)
	if err != nil {
		return false, err
	}
	choice := choices[progress.StudyItem]
	if choice == domain.StudyProductionInclude {
		return true, nil
	}
	if choice != "" {
		return false, nil
	}
	table := h.studyFrequencyTable(store, language)
	if table == nil {
		return false, nil
	}
	forms, err := h.studyFrequencyForms(ctx, store, owner, language, []domain.StudyItem{progress.StudyItem})
	if err != nil {
		return false, err
	}
	mass := domain.StudyFrequencyTotal(progress.StudyItem, forms[progress.StudyItem], table)
	return domain.StudyProductionEligible(progress, domain.StudyProductionEligibility{FrequencyMass: mass}), nil
}

// setStudyProductionChoice records Practise producing on a recognition card
// (ADR 0192 §3, §4). In #4097 the endpoint accepts only choice=include from
// source=recognition; any other form is a bad request. The word is scoped to
// the learner and language; an unknown or foreign word is not found. The
// learner returns to the card they came from, still revealed: Today with
// answer=1, or Keep going with answer=1, keep-going=1 and the card's id.
func (h *Handler) setStudyProductionChoice(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	progressID := strings.TrimSpace(r.FormValue("progress"))
	choice, choiceOK := domain.ParseStudyProductionChoice(r.FormValue("choice"))
	source := strings.TrimSpace(r.FormValue("source"))
	if progressID == "" || !choiceOK || choice != domain.StudyProductionInclude || source != studyProductionChoiceSourceRecognition {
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
	if _, err := store.SetStudyProductionChoice(r.Context(), owner, language, progressID, choice, now); err != nil {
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
	query := url.Values{"answer": {"1"}}
	if studyVisitOf(r.Form).KeepGoing {
		query.Set(studyKeepGoingParam, studyKeepGoingOn)
		query.Set(studyKeepGoingCardParam, progressID)
	}
	redirect(w, r, studyBackWith(back, query.Encode()))
}
