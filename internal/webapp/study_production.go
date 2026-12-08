package webapp

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// A Production card is Keep going's cloze (ADR 0166, ticket #3506): a Mature
// word's sentence with the word blanked, the sentence's translation above and
// the part of speech below. The learner recalls the word, shows the answer and
// grades Again or Got it; a grade writes only the word's Production progress,
// never Study progress or the review log.

// studyProductionCardView is one Production card.
type studyProductionCardView struct {
	cardFace
	// ProgressID is the word's Study progress, which the grade names; Reps is
	// its production rep count as shown, so a double tap grades once.
	ProgressID string
	Reps       int64
	// Reason is why Keep going offered the card, under the Early review's
	// rules (ADR 0166 decision 7).
	Reason *studyCardReason
}

// newStudyProductionCardView builds the card from the word, its Study material
// and its Production progress. A zero Production progress is a first attempt,
// whose Reps is 0.
func newStudyProductionCardView(language string, candidate domain.StudyProductionCandidate, showAnswer bool) *studyProductionCardView {
	material := candidate.Material
	face := newCardFace(language, candidate.Progress, material.Sentence, material.TargetWord, material.SentenceTranslation, showAnswer)
	face.Gloss = material.Gloss
	return &studyProductionCardView{cardFace: face, ProgressID: candidate.Progress.ID, Reps: candidate.Production.Memory.Reps}
}

// studyKeepGoingProduction reads the Production candidates Keep going may serve
// now: the language's Production progress, the current Study material and, when
// a Book leaves text outside Read text, the material's positions. It returns
// every Production progress row too, because the day's first-attempt cap counts
// them, including the rows of words that are no longer candidates. Only a Mature
// word can produce, so a page with none reads nothing here.
func (h *Handler) studyKeepGoingProduction(ctx context.Context, owner, language string, progress []domain.StudyProgress, readText []domain.StudyBookReadText) ([]domain.StudyProductionCandidate, []domain.ProductionProgress, error) {
	if !keepGoingHasMatureWord(progress) {
		return nil, nil, nil
	}
	store := h.services.Store.Study
	production, err := store.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	material, err := store.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	var positions map[string]domain.StudyMaterialPosition
	if materialBookRestrictsReadText(readText, material) {
		positions, err = store.ListStudyMaterialPositions(ctx, owner, language)
		if err != nil {
			return nil, nil, err
		}
	}
	byWord := make(map[string]domain.ProductionProgress, len(production))
	for _, item := range production {
		byWord[item.ProgressID] = item
	}
	byMaterial := make(map[string]domain.StudyMaterial, len(material))
	for _, item := range material {
		byMaterial[item.ID] = item
	}
	candidates := make([]domain.StudyProductionCandidate, 0, len(progress))
	for _, item := range progress {
		wordMaterial, ok := byMaterial[item.MaterialID]
		if !ok || !domain.StudyProductionEligible(item, wordMaterial, positions[item.MaterialID], readText) {
			continue
		}
		// A sentence the card cannot blank would give the answer away.
		if _, _, _, marked := markTarget(wordMaterial.Sentence, wordMaterial.TargetWord); !marked {
			continue
		}
		candidates = append(candidates, domain.StudyProductionCandidate{Progress: item, Production: byWord[item.ID], Material: wordMaterial})
	}
	return candidates, production, nil
}

// keepGoingHasMatureWord reports whether any word may rotate: only such a word
// can carry a Production card, and Keep going reads the Review-context and
// Read-text data for it already.
func keepGoingHasMatureWord(progress []domain.StudyProgress) bool {
	return slices.ContainsFunc(progress, domain.StudyReviewRotates)
}

// showStudyProductionCard puts one chosen Production card on the view: the
// blanked sentence and answer side, the reason Keep going offered it, and the
// forms line the answer shows. A sentence holding a Multiword token blanks its
// written form, as the recognition card marks it.
func (h *Handler) showStudyProductionCard(r *http.Request, owner string, view *studyPageView, candidate domain.StudyProductionCandidate, reading domain.KeepGoingReading, now time.Time) (bool, error) {
	showAnswer := r.URL.Query().Get("answer") == "1"
	view.Production = newStudyProductionCardView(view.Language, candidate, showAnswer)
	if err := h.markMultiwordCard(r.Context(), owner, candidate.Progress, candidate.Material.CorpusID, candidate.Material.SentenceOrdinal, candidate.Material.TokenOrdinal, &view.Production.cardFace); err != nil {
		return false, err
	}
	h.loadCardForms(r.Context(), view.Language, candidate.Progress, &view.Production.cardFace)
	reason, err := h.keepGoingReason(r.Context(), owner, view.Language, candidate.Progress, nil, reading, now)
	if err != nil {
		return false, err
	}
	view.Production.Reason = reason
	view.Batch = nil
	return true, nil
}

// gradeStudyProductionCard records the learner's grade for the Production card
// they were shown. It schedules the word's Production progress, creating it on
// the first grade, and appends the production review log; it never writes Study
// progress or the review log. A card already graded, or no longer eligible, is
// answered by returning the learner to Keep going.
func (h *Handler) gradeStudyProductionCard(w http.ResponseWriter, r *http.Request) {
	language, back, ok := h.studyForm(w, r)
	if !ok {
		return
	}
	grade, gradeOK := domain.ParseStudyGrade(r.FormValue("grade"))
	reps, repsErr := strconv.ParseInt(r.FormValue("reps"), 10, 64)
	progressID := strings.TrimSpace(r.FormValue("progress"))
	if !gradeOK || repsErr != nil || reps < 0 || progressID == "" {
		http.Error(w, "invalid grade", http.StatusBadRequest)
		return
	}
	if h.services.StudyScheduler == nil {
		fail(w, errors.New("study scheduler is not configured"))
		return
	}
	owner, store, now := user(r).ID, h.services.Store.Study, h.now()
	progress, err := store.ListStudyProgress(r.Context(), owner, language)
	if err != nil {
		fail(w, err)
		return
	}
	current := findStudyProgress(progress, progressID)
	if current == nil || !domain.StudyProductionStateEligible(*current) {
		redirect(w, r, back)
		return
	}
	before, productionOK, err := productionMemoryForGrade(r.Context(), store, owner, language, progressID, reps, now)
	if err != nil {
		fail(w, err)
		return
	}
	if !productionOK {
		redirect(w, r, back)
		return
	}
	after, err := h.services.StudyScheduler.Schedule(before, grade, now)
	if err != nil {
		fail(w, err)
		return
	}
	err = store.RecordStudyProductionGrade(r.Context(), owner, domain.StudyProductionGradeRecord{
		ProgressID: progressID, ExpectedReps: reps, Grade: grade, ReviewedAt: now, StudyDay: domain.StudyDay(now),
		After: after, ContextKind: domain.ReviewContextIntroducing,
	})
	switch {
	case err == nil:
		redirect(w, r, back)
	case errors.Is(err, domain.ErrStudyStale):
		redirect(w, r, back)
	default:
		fail(w, err)
	}
}

// productionMemoryForGrade is the production memory the grade schedules from: the
// word's stored one, or a new memory for a first attempt. ok is false when the
// card was shown with another rep count, so a repeated tap grades once.
func productionMemoryForGrade(ctx context.Context, store StudyStore, owner, language, progressID string, reps int64, now time.Time) (domain.StudyMemory, bool, error) {
	production, err := store.ListStudyProduction(ctx, owner, language)
	if err != nil {
		return domain.StudyMemory{}, false, err
	}
	for _, item := range production {
		if item.ProgressID != progressID {
			continue
		}
		if item.Memory.Reps != reps {
			return domain.StudyMemory{}, false, nil
		}
		return item.Memory, true, nil
	}
	if reps != 0 {
		return domain.StudyMemory{}, false, nil
	}
	return domain.NewProductionMemory(now), true, nil
}
