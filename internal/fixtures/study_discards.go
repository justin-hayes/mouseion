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

// markDiscardedVocabularyRows shows the learner's discarded and Marked known
// words in a Book's word list: a Discarded word carries the id its Restore
// addresses, and a Marked known word shows Marked known with no Restore id
// (ADR 0206 §7, §11).
func (s *Store) markDiscardedVocabularyRows(owner, language string, rows []domain.VocabularyBrowseRow) []domain.VocabularyBrowseRow {
	s.mu.Lock()
	defer s.mu.Unlock()
	marked := append([]domain.VocabularyBrowseRow(nil), rows...)
	for i, row := range marked {
		for _, discard := range s.studyDiscards {
			if discard.OwnerID != owner || discard.StudyItem != domain.WordItem(language, row.CanonicalLemma, row.UPOS, row.LexicalDiscriminator) {
				continue
			}
			switch {
			case fixtureDiscardIsDiscarded(discard):
				marked[i].StudyState, marked[i].DiscardID = domain.VocabularyStudyDiscarded, discard.ID
			case discard.Disposition == domain.StudyDiscardMarkedKnown:
				marked[i].StudyState, marked[i].DiscardID = domain.VocabularyStudyMarkedKnown, ""
			}
		}
	}
	return marked
}

// fixtureDiscardIsDiscarded reports whether the fixture row is a Discard rather
// than a Marked known word. A zero-value disposition reads as Discarded.
func fixtureDiscardIsDiscarded(discard domain.StudyDiscard) bool {
	return discard.Disposition == "" || discard.Disposition == domain.StudyDiscardDiscarded
}

// DiscardStudyItem records the discard of the item whose card the learner was
// shown. A card answered or replaced since it was shown is
// domain.ErrStudyStale, while material refreshed to another material of the
// same word counts (ADR 0193 §B3). A word with no graded review has its Study
// progress removed, keeping what Undo needs; a repeat of that discard returns
// it.
func (s *Store) DiscardStudyItem(_ context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	progress := s.progressByIDLocked(owner, record.ProgressID)
	if progress == nil {
		for _, discard := range s.studyDiscards {
			if discard.OwnerID == owner && fixtureDiscardIsDiscarded(discard) &&
				record.MaterialID != "" && discard.MaterialID == record.MaterialID {
				return discard, nil
			}
		}
		return domain.StudyDiscard{}, errNotFound
	}
	if domain.StudyCardStale(*progress, record.ExpectedReps, "", domain.StudyCardMaterialExact, false, false) ||
		s.studyAnswerMaterialStaleLocked(owner, progress, record.MaterialID) {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	if err := s.requireStudyProductionRepsLocked(owner, progress.ID, record.ExpectedProductionReps); err != nil {
		return domain.StudyDiscard{}, err
	}
	if index := s.studyHeldRowIndexLocked(owner, progress.StudyItem); index >= 0 {
		return s.replaceStudyKnownMarkWithDiscardLocked(index, record.DiscardedAt)
	}
	discard := domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: progress.StudyItem,
		DiscardedAt: record.DiscardedAt.UTC(),
		Disposition: domain.StudyDiscardDiscarded, DispositionAt: record.DiscardedAt.UTC(),
	}
	s.noteStudyActionKeyedLocked(owner, progress.Language, studyDiscardActionKey(discard.ID))
	if progress.Memory.Reps == 0 {
		// A word never graded has no Study progress worth keeping.
		discard.MaterialID, discard.IntroducedAt = progress.MaterialID, progress.IntroducedAt
		s.removeStudyProgressLocked(owner, progress.ID)
	}
	s.storeStudyDiscardLocked(discard)
	if err := s.removeStudyDayPlanItemsForIdentityLocked(owner, progress.Language, progress.StudyItem, domain.StudyDayPlanRemovedDiscarded, record.DiscardedAt); err != nil {
		return domain.StudyDiscard{}, err
	}
	return discard, nil
}

// replaceStudyKnownMarkWithDiscardLocked answers a Discard of a held word: a
// repeat Discard is the Discard that stands, and a Marked known word's mark is
// replaced in place (ADR 0206 §6), keeping its hold start and saved progress,
// with the mark's time kept so the Discard's Undo turns it back. The Discard
// stops both tracks at its own action time: every active entry of the identity
// leaves today's plan with reason discarded (ADR 0207 §3). The caller holds
// s.mu.
func (s *Store) replaceStudyKnownMarkWithDiscardLocked(index int, discardedAt time.Time) (domain.StudyDiscard, error) {
	existing := &s.studyDiscards[index]
	if fixtureDiscardIsDiscarded(*existing) {
		return *existing, nil
	}
	existing.ReplacedMarkAt = existing.DispositionAt
	existing.Disposition, existing.DispositionAt = domain.StudyDiscardDiscarded, discardedAt.UTC()
	s.noteStudyActionKeyedLocked(existing.OwnerID, existing.Language, studyDiscardActionKey(existing.ID))
	s.studyDiscardSeq[existing.ID] = len(s.studyActions)
	if err := s.removeStudyDayPlanItemsForIdentityLocked(existing.OwnerID, existing.Language, existing.StudyItem, domain.StudyDayPlanRemovedDiscarded, discardedAt.UTC()); err != nil {
		return domain.StudyDiscard{}, err
	}
	return *existing, nil
}

// studyDiscardActionKey names a discard's Study action, so its Undo can
// withdraw it.
func studyDiscardActionKey(id string) string { return "discard:" + id }

// storeStudyDiscardLocked keeps the discard and how many Study actions there
// were when it was made, so Undo can tell whether another action followed. The
// caller holds s.mu.
func (s *Store) storeStudyDiscardLocked(discard domain.StudyDiscard) {
	if s.studyDiscardSeq == nil {
		s.studyDiscardSeq = map[string]int{}
	}
	s.studyDiscards = append(s.studyDiscards, discard)
	s.studyDiscardSeq[discard.ID] = len(s.studyActions)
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
		if discard.OwnerID != owner || discard.ID != id || !fixtureDiscardIsDiscarded(discard) {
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

// UndoStudyDiscard reverses a discard: it is removed, and a word whose
// never-graded progress it removed returns to its batch as it was introduced.
// It is domain.ErrStudyStale once another Study action of the learner in the
// language followed the discard. When the word's material is no longer ready
// and current the discard is still lifted. A Discard that replaced a Marked
// known word turns back to Marked known with the mark's own time (ADR 0206
// §6). The undone discard's action is withdrawn, so it no longer closes an
// earlier Undo.
func (s *Store) UndoStudyDiscard(_ context.Context, owner, id string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.studyDiscardIndexLocked(owner, id)
	if index < 0 {
		return errNotFound
	}
	discard := s.studyDiscards[index]
	if s.studyActionSince(owner, discard.Language, s.studyDiscardSeq[id]) {
		return domain.ErrStudyStale
	}
	s.withdrawStudyActionLocked(studyDiscardActionKey(id))
	if !discard.ReplacedMarkAt.IsZero() {
		actionAt := discard.DispositionAt.UTC()
		restored := &s.studyDiscards[index]
		restored.Disposition, restored.DispositionAt, restored.ReplacedMarkAt = domain.StudyDiscardMarkedKnown, discard.ReplacedMarkAt, time.Time{}
		// The Discard's Undo restores in place only the entries that Discard
		// itself removed on the same Study day, keyed to its own action time,
		// never the preserved older recognition hold start (ADR 0207 §3).
		return s.restoreStudyDayPlanItemsForIdentityLocked(owner, discard.Language, discard.StudyItem, domain.StudyDayPlanRemovedDiscarded, actionAt, now)
	}
	s.studyDiscards = append(s.studyDiscards[:index], s.studyDiscards[index+1:]...)
	if err := s.restoreStudyDayPlanItemsForIdentityLocked(owner, discard.Language, discard.StudyItem, domain.StudyDayPlanRemovedDiscarded, discard.DiscardedAt, now); err != nil {
		return err
	}
	if !discard.RemovedProgress() {
		return nil
	}
	material, ok := s.currentReadyMaterialLocked(owner, discard.Language, discard.MaterialID)
	if !ok || s.progressIndexLocked(owner, material.StudyItem) >= 0 || s.studyHeldLocked(owner, material.StudyItem) {
		return nil
	}
	s.studyProgress = append(s.studyProgress, domain.StudyProgress{
		ID: s.nextStudyProgressIDLocked(), OwnerID: owner, StudyItem: material.StudyItem,
		MaterialID: material.ID, IntroducedAt: discard.IntroducedAt.UTC(), LearnedMeaning: material.Gloss, LearnedCitations: material.Cited.Clone(),
		Memory:    domain.NewStudyMemory(discard.IntroducedAt),
		CreatedAt: discard.IntroducedAt.UTC(), UpdatedAt: discard.IntroducedAt.UTC(),
	})
	return nil
}

// StudyDiscardUndoable returns the learner's discard when no other Study
// action of the learner in its language followed it.
func (s *Store) StudyDiscardUndoable(_ context.Context, owner, id string) (domain.StudyDiscard, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	index := s.studyDiscardIndexLocked(owner, id)
	if index < 0 {
		return domain.StudyDiscard{}, false, nil
	}
	discard := s.studyDiscards[index]
	return discard, !s.studyActionSince(owner, discard.Language, s.studyDiscardSeq[id]), nil
}

func (s *Store) studyDiscardIndexLocked(owner, id string) int {
	for i, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.ID == id && fixtureDiscardIsDiscarded(discard) {
			return i
		}
	}
	return -1
}
