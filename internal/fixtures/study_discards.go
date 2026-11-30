package fixtures

// Contract status: contractual. Study discards (ADR 0146) must match the
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// studyDiscardedLocked reports whether the learner discarded the item. The
// caller holds s.mu.
func (s *Store) studyDiscardedLocked(owner string, identity domain.StudyItem) bool {
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == identity {
			return true
		}
	}
	return false
}

// DiscardStudyItem records the discard of the item whose card the learner was
// shown. A card answered or replaced since is domain.ErrStudyStale. A word with
// no graded review has its Study progress removed, keeping what Undo needs; a
// repeat of that discard returns it.
func (s *Store) DiscardStudyItem(_ context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	progress := s.progressByIDLocked(owner, record.ProgressID)
	if progress == nil {
		for _, discard := range s.studyDiscards {
			if discard.OwnerID == owner && record.MaterialID != "" && discard.MaterialID == record.MaterialID {
				return discard, nil
			}
		}
		return domain.StudyDiscard{}, errNotFound
	}
	if progress.Withdrawn || progress.Memory.Reps != record.ExpectedReps || (record.MaterialID != "" && progress.MaterialID != record.MaterialID) {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == progress.StudyItem {
			return discard, nil
		}
	}
	discard := domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscards)+1), OwnerID: owner, StudyItem: progress.StudyItem,
		DiscardedAt: record.DiscardedAt.UTC(),
	}
	s.noteStudyActionLocked(owner, progress.Language)
	if progress.Memory.Reps == 0 {
		// A word never graded has no Study progress worth keeping.
		discard.MaterialID, discard.IntroducedAt = progress.MaterialID, progress.IntroducedAt
		s.removeStudyProgressLocked(owner, progress.ID)
	}
	s.studyDiscards = append(s.studyDiscards, discard)
	return discard, nil
}

// ListStudyDiscards returns the learner's discards in a study language, oldest
// first.
func (s *Store) ListStudyDiscards(_ context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	discards := []domain.StudyDiscard{}
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.Language == canonicalization.NormalizeLanguage(language) {
			discards = append(discards, discard)
		}
	}
	return discards, nil
}

// RestoreStudyDiscard deletes the discard. An item that kept its Study progress
// has its due time moved later by the time it was discarded.
func (s *Store) RestoreStudyDiscard(_ context.Context, owner, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, discard := range s.studyDiscards {
		if discard.OwnerID != owner || discard.ID != id {
			continue
		}
		s.studyDiscards = append(s.studyDiscards[:i], s.studyDiscards[i+1:]...)
		for j := range s.studyProgress {
			if progress := &s.studyProgress[j]; progress.OwnerID == owner && progress.StudyItem == discard.StudyItem {
				progress.Memory.Due = domain.StudyHeldDue(progress.Memory.Due, discard.DiscardedAt, now).UTC()
				progress.UpdatedAt = now.UTC()
			}
		}
		return nil
	}
	return errNotFound
}
