package fixtures

// Contract status: contractual. Production choice transitions must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProductionChoices returns the learner's Production choices in the
// study language, keyed by the word's vocabulary identity. The language is
// normalized, and an identity with no choice is absent.
func (s *Store) ListStudyProductionChoices(_ context.Context, owner, language string) (map[domain.StudyItem]domain.StudyProductionChoice, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	choices := map[domain.StudyItem]domain.StudyProductionChoice{}
	for _, item := range s.studyProductionChoices {
		if item.OwnerID == owner && item.Language == language {
			choices[item.StudyItem] = item.Choice
		}
	}
	return choices, nil
}

// SetStudyProductionChoice records the learner's choice for the word whose
// Study progress the card named. The latest choice wins; a same-value repeat
// is a no-op that moves no time. ErrNotFound means the word is not the
// learner's in the language; ErrInvalidStudyProductionChoice means the item is
// an Idiom or the choice is not include or exclude.
//
//nolint:gocognit // the choice update and its ineligible plan amendment stay in one locked pass.
func (s *Store) SetStudyProductionChoice(_ context.Context, owner, language, progressID string, choice domain.StudyProductionChoice, chosenAt time.Time) (domain.StudyProductionChoiceChange, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	progress := s.progressByIDLocked(owner, progressID)
	if progress == nil || progress.Language != language {
		return domain.StudyProductionChoiceChange{}, errNotFound
	}
	if progress.IsIdiom() {
		return domain.StudyProductionChoiceChange{}, domain.ErrInvalidStudyProductionChoice
	}
	parsed, ok := domain.ParseStudyProductionChoice(string(choice))
	if !ok {
		return domain.StudyProductionChoiceChange{}, domain.ErrInvalidStudyProductionChoice
	}
	choice = parsed
	for i := range s.studyProductionChoices {
		item := &s.studyProductionChoices[i]
		if item.OwnerID != owner || item.StudyItem != progress.StudyItem {
			continue
		}
		change := domain.StudyProductionChoiceChange{
			PreviousChoice: item.Choice, PreviousChosenAt: item.ChosenAt,
		}
		if item.Choice == choice {
			change.Current = *item
			return change, nil
		}
		item.Choice = choice
		item.ChosenAt = chosenAt.UTC()
		updated := chosenAt.UTC()
		if !updated.After(item.UpdatedAt) {
			updated = item.UpdatedAt.Add(time.Microsecond)
		}
		item.UpdatedAt = updated
		s.setStudyProductionChoiceActionLocked(item.ID)
		if choice == domain.StudyProductionExclude {
			if err := s.markIneligibleProductionPlanItemsLocked(owner, progress.Language, domain.StudyDay(chosenAt), progress.StudyItem, chosenAt); err != nil {
				return domain.StudyProductionChoiceChange{}, err
			}
		}
		change.Current, change.Changed = *item, true
		return change, nil
	}
	s.studyProductionChoiceSeq++
	item := domain.StudyProductionChoiceRecord{
		ID: fmt.Sprintf("fixture-study-production-choice-%d", s.studyProductionChoiceSeq), OwnerID: owner,
		StudyItem: progress.StudyItem, Choice: choice,
		ChosenAt: chosenAt.UTC(), CreatedAt: chosenAt.UTC(), UpdatedAt: chosenAt.UTC(),
	}
	s.studyProductionChoices = append(s.studyProductionChoices, item)
	s.setStudyProductionChoiceActionLocked(item.ID)
	if choice == domain.StudyProductionExclude {
		if err := s.markIneligibleProductionPlanItemsLocked(owner, progress.Language, domain.StudyDay(chosenAt), progress.StudyItem, chosenAt); err != nil {
			return domain.StudyProductionChoiceChange{}, err
		}
	}
	return domain.StudyProductionChoiceChange{Current: item, Changed: true}, nil
}

// StudyProductionChoiceUndoable returns the stored choice when Undo is still
// offered for the receipt: the row is the learner's in the language, its
// current choice is exclude, its updated_at equals the receipt's, no same-
// language Study action followed, and no same-language Production review was
// logged after it. A missing, foreign or stale row is not undoable.
func (s *Store) StudyProductionChoiceUndoable(_ context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt) (domain.StudyProductionChoiceRecord, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	index := s.studyProductionChoiceIndexLocked(owner, receipt.ID)
	if index < 0 {
		return domain.StudyProductionChoiceRecord{}, false, nil
	}
	record := s.studyProductionChoices[index]
	if !s.studyProductionChoiceUndoMatchesLocked(record, owner, language, receipt) {
		return record, false, nil
	}
	if s.studyActionSince(owner, language, s.studyProductionChoiceActions[record.ID], false) {
		return record, false, nil
	}
	if s.studyProductionReviewSinceLocked(owner, language, record.UpdatedAt) {
		return record, false, nil
	}
	return record, true, nil
}

// UndoStudyProductionChoice reverses the learner's exclude choice for the
// receipt while Undo is still offered (ADR 0192 §4, §5). A previous choice
// restores that choice and its chosen_at on the same row, keeping created_at
// and advancing updated_at; no previous choice deletes the row. A missing or
// foreign row is ErrNotFound; a stale or superseded receipt is
// ErrStudyStale.
func (s *Store) UndoStudyProductionChoice(_ context.Context, owner, language string, receipt domain.StudyProductionChoiceReceipt, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	language = canonicalization.NormalizeLanguage(language)
	index := s.studyProductionChoiceIndexLocked(owner, receipt.ID)
	if index < 0 {
		return errNotFound
	}
	record := &s.studyProductionChoices[index]
	if record.Language != language {
		return errNotFound
	}
	if !s.studyProductionChoiceUndoMatchesLocked(*record, owner, language, receipt) {
		return domain.ErrStudyStale
	}
	if s.studyActionSince(owner, language, s.studyProductionChoiceActions[record.ID], false) ||
		s.studyProductionReviewSinceLocked(owner, language, record.UpdatedAt) {
		return domain.ErrStudyStale
	}
	excludedAt, identity := record.ChosenAt, record.StudyItem
	if receipt.PreviousChoice == "" {
		s.studyProductionChoices = append(s.studyProductionChoices[:index], s.studyProductionChoices[index+1:]...)
		delete(s.studyProductionChoiceActions, receipt.ID)
	} else {
		record.Choice = receipt.PreviousChoice
		record.ChosenAt = receipt.PreviousChosenAt.UTC()
		record.UpdatedAt = record.UpdatedAt.Add(time.Microsecond)
		delete(s.studyProductionChoiceActions, receipt.ID)
	}
	if domain.SameStudyDay(excludedAt, now) {
		if err := s.restoreEligibleIneligibleProductionPlanItemsLocked(owner, language, identity, now); err != nil {
			return err
		}
	}
	return nil
}

// restoreEligibleIneligibleProductionPlanItemsLocked clears the word's
// ineligible Production tombstones in the current Study day's plan when the
// restored choice makes it practise production and it still has a usable
// Production sentence. The caller holds s.mu.
func (s *Store) restoreEligibleIneligibleProductionPlanItemsLocked(owner, language string, identity domain.StudyItem, now time.Time) error {
	progress := s.listStudyProgressLocked(owner, language)
	var word *domain.StudyProgress
	for i := range progress {
		if planItemIdentity(progress[i].StudyItem) == planItemIdentity(identity) {
			word = &progress[i]
			break
		}
	}
	if word == nil {
		return nil
	}
	reads := s.readProductionPlanInputsLocked(owner, language, []domain.StudyProgress{*word})
	eligibility := domain.StudyProductionEligibility{
		FrequencyMass: domain.StudyFrequencyTotal(word.StudyItem, reads.forms[word.StudyItem], reads.table),
		Choice:        reads.choices[word.StudyItem],
	}
	if !domain.StudyProductionEligible(*word, eligibility) || !fixtureHasUsableProductionSentence(reads, *word) {
		return nil
	}
	return s.restoreIneligibleProductionPlanItemsLocked(owner, language, domain.StudyDay(now), word.StudyItem)
}

// studyProductionChoiceForItemLocked is the learner's stored choice for a
// word's identity, or nil. The caller holds s.mu.
func (s *Store) studyProductionChoiceForItemLocked(owner string, identity domain.StudyItem) *domain.StudyProductionChoiceRecord {
	for i := range s.studyProductionChoices {
		if s.studyProductionChoices[i].OwnerID == owner && s.studyProductionChoices[i].StudyItem == identity {
			return &s.studyProductionChoices[i]
		}
	}
	return nil
}

// studyProductionChoiceIndexLocked is the row index of the learner's choice
// with the id, or -1. The caller holds s.mu.
func (s *Store) studyProductionChoiceIndexLocked(owner, id string) int {
	for i := range s.studyProductionChoices {
		if s.studyProductionChoices[i].OwnerID == owner && s.studyProductionChoices[i].ID == id {
			return i
		}
	}
	return -1
}

// setStudyProductionChoiceActionLocked notes how many Study actions have
// happened when a choice row last changed. The caller holds s.mu.
func (s *Store) setStudyProductionChoiceActionLocked(id string) {
	if s.studyProductionChoiceActions == nil {
		s.studyProductionChoiceActions = map[string]int{}
	}
	s.studyProductionChoiceActions[id] = len(s.studyActions)
}

// studyProductionChoiceUndoMatchesLocked reports whether a stored choice is the
// exclude version the receipt names, owned by the learner in the language, with
// a usable previous choice. The caller holds s.mu.
func (s *Store) studyProductionChoiceUndoMatchesLocked(record domain.StudyProductionChoiceRecord, owner, language string, receipt domain.StudyProductionChoiceReceipt) bool {
	if record.OwnerID != owner || record.Language != language || record.ID != receipt.ID {
		return false
	}
	if record.Choice != domain.StudyProductionExclude {
		return false
	}
	if !record.UpdatedAt.Equal(receipt.ExpectedUpdatedAt) {
		return false
	}
	if receipt.PreviousChoice == "" {
		return receipt.PreviousChosenAt.IsZero()
	}
	if _, ok := domain.ParseStudyProductionChoice(string(receipt.PreviousChoice)); !ok {
		return false
	}
	return !receipt.PreviousChosenAt.IsZero()
}

// studyProductionReviewSinceLocked reports whether any Production card of the
// learner in the language was graded after since. The caller holds s.mu.
func (s *Store) studyProductionReviewSinceLocked(owner, language string, since time.Time) bool {
	languages := map[string]string{}
	for _, item := range s.studyProduction {
		if word := s.studyProgressByIDLocked(owner, item.ProgressID); item.OwnerID == owner && word != nil {
			languages[item.ID] = word.Language
		}
	}
	for _, entry := range s.studyProductionLog {
		if entry.OwnerID == owner && languages[entry.ProductionID] == language && entry.ReviewedAt.After(since) {
			return true
		}
	}
	return false
}
