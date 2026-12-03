package webapp

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/study"
)

// reconcileStudyCorrections applies the learner's corrections to the words in
// study (ADR 0134 §6). A word is checked when it is next due: if its
// introducing occurrence no longer resolves to its identity under current
// evidence, its Study material is replaced and prepared again, and the word is
// re-introduced there with its FSRS state kept; if no valid occurrence of its
// identity remains, the word is withdrawn with its progress kept. A withdrawn
// word returns when evidence reappears. The identity a correction points to is
// never put into study: this only acts on words already in it.
func (h *Handler) reconcileStudyCorrections(ctx context.Context, owner, language string, now time.Time) error {
	store := h.services.Store.Study
	if err := h.completeStudyMaterial(ctx, store, owner, language, now); err != nil {
		return err
	}
	progress, err := h.keepIdiomsReviewable(ctx, owner, language)
	if err != nil {
		return err
	}
	// Withdrawn words return as soon as their evidence does.
	checked, changed, err := h.reviewWithdrawnWords(ctx, owner, progress, now)
	if err != nil {
		return err
	}
	// The word about to be shown is verified first. One that changed leaves the
	// next in line to be checked, so every card shown has a valid sentence.
	for {
		if changed {
			if progress, err = store.ListStudyProgress(ctx, owner, language); err != nil {
				return err
			}
		}
		next, ok := domain.NextStudyReview(progress, now)
		if !ok || checked[next.ID] {
			return nil
		}
		checked[next.ID] = true
		if changed, err = h.reviewStudyWord(ctx, owner, next, now); err != nil || !changed {
			return err
		}
	}
}

// completeStudyMaterial applies a refresh prepared after an Analysis update
// changed a word's sentence and any re-introduction a correction prepared. A
// refresh becomes current before any card is shown; it never waits for a
// correction (ADR 0154).
func (h *Handler) completeStudyMaterial(ctx context.Context, store StudyCorrectionsStore, owner, language string, now time.Time) error {
	if err := store.CompleteStudyRefreshes(ctx, owner, language, now); err != nil {
		return err
	}
	return store.CompleteStudyReintroductions(ctx, owner, language, now)
}

// keepIdiomsReviewable reads the learner's progress, after returning each Idiom
// that waits for new material to its last one while the language's idiom switch
// is off: no replacement is prepared then, so it would never be reviewed again.
func (h *Handler) keepIdiomsReviewable(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	progress, err := h.services.Store.Study.ListStudyProgress(ctx, owner, language)
	if err != nil || h.services.Study == nil {
		return progress, err
	}
	changed := false
	for _, word := range progress {
		kept, err := h.services.Study.KeepIdiomReviewable(ctx, owner, word)
		if err != nil {
			return nil, err
		}
		changed = changed || kept
	}
	if !changed {
		return progress, nil
	}
	return h.services.Store.Study.ListStudyProgress(ctx, owner, language)
}

// reviewWithdrawnWords checks every withdrawn word against current evidence. It
// returns the words checked and whether any of them changed.
func (h *Handler) reviewWithdrawnWords(ctx context.Context, owner string, progress []domain.StudyProgress, now time.Time) (checked map[string]bool, changed bool, err error) {
	checked = map[string]bool{}
	for _, word := range progress {
		if !word.Withdrawn {
			continue
		}
		checked[word.ID] = true
		moved, err := h.reviewStudyWord(ctx, owner, word, now)
		if err != nil {
			return nil, false, err
		}
		changed = changed || moved
	}
	return checked, changed, nil
}

// reviewStudyWord checks one word's introducing occurrence against current
// evidence and applies what that requires; see study.ReviewWord. An Idiom has
// no introducing word occurrence: see study.Service.ReviewIdiom.
func (h *Handler) reviewStudyWord(ctx context.Context, owner string, word domain.StudyProgress, now time.Time) (bool, error) {
	if word.IsIdiom() {
		if h.services.Study == nil {
			return false, nil
		}
		return h.services.Study.ReviewIdiom(ctx, owner, word, now)
	}
	return study.ReviewWord(ctx, h.services.Store.Study, owner, word, now)
}
