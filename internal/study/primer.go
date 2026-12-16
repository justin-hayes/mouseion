package study

import (
	"context"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// plannerPrimerStore is the Pre-screened words that enter study once met in Read
// text (ADR 0190 §5, ADR 0194 §4), kept until #4147 retires the entrance. The
// stream, status and frequency reads come from plannerStreamStore.
type plannerPrimerStore interface {
	ListStudyPreScreenedWords(ctx context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error)
	RecordStudyPreScreenedEntrances(ctx context.Context, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error)
}

// enterPreScreenedWords enters study the Pre-screened words the learner has now
// met in Read text (ADR 0190 §5). It reads the language's Pre-screened words
// once, keeps those the domain says enter, and stores them in one transaction
// that rechecks live state. The entry takes Screening's write path and shares
// its first-review spread. The returned progress includes the entered words, so
// the plan does not prepare them as new words; a word whose material the entry
// kept stays current, and one whose material was superseded leaves current and
// states so the 48-hour first-material lane prepares it from Read text in this
// plan. #4147 owns retiring this entrance and WithPrimer.
func (s *Service) enterPreScreenedWords(ctx context.Context, owner, language string, progress []domain.StudyProgress, current map[domain.StudyItem]domain.StudyMaterial, states map[domain.StudyItem]domain.StudyMaterialState) ([]domain.StudyProgress, error) {
	if !s.primer {
		return progress, nil
	}
	candidates, err := s.primerRead.ListStudyPreScreenedWords(ctx, owner, language)
	if err != nil {
		return progress, err
	}
	met := make([]domain.StudyItem, 0, len(candidates))
	for _, candidate := range candidates {
		if domain.StudyPreScreenedEnters(candidate) {
			met = append(met, candidate.StudyItem)
		}
	}
	if len(met) == 0 {
		return progress, nil
	}
	entered, err := s.primerRead.RecordStudyPreScreenedEntrances(ctx, owner, language, met, s.now())
	if err != nil || len(entered) == 0 {
		return progress, err
	}
	// The entry's recheck may have skipped some words; read the stored progress
	// rather than assume which entered, so the plan and the first-material lane
	// see exactly what study holds.
	fresh, err := s.planning.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return progress, err
	}
	for _, entrance := range entered {
		if entrance.MaterialKept {
			continue
		}
		delete(current, entrance.StudyItem)
		delete(states, entrance.StudyItem)
	}
	return fresh, nil
}
