package fixtures

// Contract status: contractual. Marked known words (ADR 0206) must match the
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureStudyKnownMarkEvent is one recorded mark or unmark event, kept for the
// Undo window and Study evidence (ADR 0206 §11). DueShift is nil when the event
// applied no due-date shift. RemovedPlanItemIDs are the plan entries a mark
// removed; PriorDispositionAt is the disposition time of the row the event
// replaced or deleted, and MaterialID and IntroducedAt the introduction
// progress an unmarked row had saved, so Undo reverses exactly this event.
type fixtureStudyKnownMarkEvent struct {
	OwnerID, BatchID, Language string
	StudyItem                  domain.StudyItem
	Action                     string
	ReplacedDiscard            bool
	HeldSince                  time.Time
	DueShift                   *time.Duration
	OccurredAt                 time.Time
	RecordedAt                 time.Time
	RemovedPlanItemIDs         []string
	PriorDispositionAt         time.Time
	MaterialID                 string
	IntroducedAt               time.Time
}

// studyKnownMarkActionKey names a mark batch's Study action, so its Undo can
// withdraw it.
func studyKnownMarkActionKey(batchID string) string { return "known-mark-batch:" + batchID }

// MarkStudyWordsKnown holds each word the learner marks known (ADR 0206 §3, §4,
// §7). A word with no held row gains a Marked known study_discard row, keeps
// its Study progress, loses its active plan entries for today with reason
// marked_known, and records one mark event naming them under a fresh batch
// ID. A row's own Mark of one Discarded word replaces that Discard in place,
// keeping its hold start and saved progress (ADR 0206 §6); a page's bulk Mark
// skips Discarded words, even one alone, and counts them. A word already
// Marked known is skipped.
//
//nolint:gocognit // each word's held row, event and plan removal apply together with the batch's skip count.
func (s *Store) MarkStudyWordsKnown(_ context.Context, owner, language string, words []domain.StudyItem, scope domain.StudyKnownMarkScope, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyKnownMarkBatchSeq++
	batchID := fmt.Sprintf("fixture-study-known-mark-batch-%d", s.studyKnownMarkBatchSeq)
	items := domain.StudyKnownMarkWords(language, words)
	replace := scope.ReplacesDiscard(len(items))
	batch := domain.StudyKnownMarkBatch{ID: batchID, Language: language, Action: domain.StudyKnownMarkActionMark, RecordedAt: now}
	for _, identity := range items {
		existingIndex := s.studyHeldRowIndexLocked(owner, identity)
		replaced := false
		heldSince := now
		var prior time.Time
		if existingIndex >= 0 {
			existing := s.studyDiscards[existingIndex]
			if !replace || !fixtureDiscardIsDiscarded(existing) {
				if fixtureDiscardIsDiscarded(existing) {
					batch.SkippedDiscarded++
				}
				continue
			}
			replaced, heldSince, prior = true, existing.DiscardedAt.UTC(), existing.DispositionAt.UTC()
		}
		if batch.Count == 0 {
			// Note the action before storing its rows, as DiscardStudyItem does,
			// so a row's Undo window excludes its own action.
			s.noteStudyActionKeyedLocked(owner, language, studyKnownMarkActionKey(batchID))
			s.noteStudyKnownMarkBatchActionLocked(batchID)
		}
		if replaced {
			existing := &s.studyDiscards[existingIndex]
			existing.Disposition, existing.DispositionAt, existing.ReplacedMarkAt = domain.StudyDiscardMarkedKnown, now, time.Time{}
		} else {
			s.storeStudyDiscardLocked(domain.StudyDiscard{
				ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: identity,
				DiscardedAt: now, Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: now,
			})
		}
		removed, err := s.removeStudyDayPlanRecognitionItemsForIdentityReturningLocked(owner, language, identity, domain.StudyDayPlanRemovedMarkedKnown, now)
		if err != nil {
			return domain.StudyKnownMarkBatch{}, err
		}
		s.studyKnownMarkEvents = append(s.studyKnownMarkEvents, fixtureStudyKnownMarkEvent{
			OwnerID: owner, BatchID: batchID, Language: language, StudyItem: identity,
			Action: domain.StudyKnownMarkActionMark, ReplacedDiscard: replaced, HeldSince: heldSince, OccurredAt: now, RecordedAt: now,
			RemovedPlanItemIDs: removed, PriorDispositionAt: prior,
		})
		batch.Items = append(batch.Items, identity)
		batch.Count++
	}
	return batch, nil
}

// studyHeldRowIndexLocked is the index of the word's held row, either
// disposition, or -1. The caller holds s.mu.
func (s *Store) studyHeldRowIndexLocked(owner string, identity domain.StudyItem) int {
	for i, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == identity {
			return i
		}
	}
	return -1
}

// MarkStudyCardKnown marks the word whose card, an introduction or a review,
// the learner marked known (ADR 0206 §10). A card answered or replaced since
// it was shown is domain.ErrStudyStale, while material refreshed to another
// material of the same word counts (ADR 0193 §B3). An unknown card or one of
// another language is errNotFound, and a word already held is ignored with no
// row written. When the card is the word's introduction, its never-graded
// progress is removed and its material and introduced time are saved on the
// Marked known row so Undo restores them. Today's active plan entries leave
// with reason marked_known and one mark event naming them is recorded under a
// fresh batch ID.
func (s *Store) MarkStudyCardKnown(_ context.Context, owner string, record domain.StudyKnownMarkRecord) (domain.StudyKnownMarkBatch, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	progress := s.progressByIDLocked(owner, record.ProgressID)
	if progress == nil || progress.Language != canonicalization.NormalizeLanguage(record.Language) {
		return domain.StudyKnownMarkBatch{}, errNotFound
	}
	if progress.IsIdiom() ||
		domain.StudyCardStale(*progress, record.ExpectedReps, "", domain.StudyCardMaterialExact, false, false) ||
		s.studyAnswerMaterialStaleLocked(owner, progress, record.MaterialID) {
		return domain.StudyKnownMarkBatch{}, domain.ErrStudyStale
	}
	if s.studyDiscardedLocked(owner, progress.StudyItem) {
		return domain.StudyKnownMarkBatch{Language: progress.Language, Action: domain.StudyKnownMarkActionMark}, nil
	}
	markedAt := record.MarkedAt.UTC()
	s.studyKnownMarkBatchSeq++
	batchID := fmt.Sprintf("fixture-study-known-mark-batch-%d", s.studyKnownMarkBatchSeq)
	// Note the action before storing its row and event, as DiscardStudyItem
	// does, so the batch's Undo window excludes its own action.
	s.noteStudyActionKeyedLocked(owner, progress.Language, studyKnownMarkActionKey(batchID))
	s.noteStudyKnownMarkBatchActionLocked(batchID)
	discard := domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: progress.StudyItem,
		DiscardedAt: markedAt, Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: markedAt,
	}
	identity := progress.StudyItem
	if progress.Memory.Reps == 0 {
		// A word never graded on its introduction has no Study progress worth
		// keeping; Undo restores it from the saved material and time.
		discard.MaterialID, discard.IntroducedAt = progress.MaterialID, progress.IntroducedAt
		s.removeStudyProgressLocked(owner, progress.ID)
	}
	s.storeStudyDiscardLocked(discard)
	removed, err := s.removeStudyDayPlanRecognitionItemsForIdentityReturningLocked(owner, identity.Language, identity, domain.StudyDayPlanRemovedMarkedKnown, markedAt)
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	s.studyKnownMarkEvents = append(s.studyKnownMarkEvents, fixtureStudyKnownMarkEvent{
		OwnerID: owner, BatchID: batchID, Language: identity.Language, StudyItem: identity,
		Action: domain.StudyKnownMarkActionMark, HeldSince: markedAt, OccurredAt: markedAt, RecordedAt: markedAt,
		RemovedPlanItemIDs: removed,
	})
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: identity.Language, Action: domain.StudyKnownMarkActionMark,
		Count: 1, Items: []domain.StudyItem{identity}, RecordedAt: markedAt,
	}, nil
}

// UnmarkStudyWords ends the hold on each Marked known word (ADR 0206 §5, §7):
// a word with a Marked known row loses it, a word in study has its due date
// moved later by the time it was held, and one unmark event per word is
// recorded under a fresh batch ID with the held-since time, the due shift
// applied and the deleted row's own disposition time and saved introduction
// progress. A word without a Marked known row (including a Discarded word) is
// skipped, and a word whose Marked known row kept removed introduction
// progress gains no progress back, so it is a new-word candidate again.
func (s *Store) UnmarkStudyWords(_ context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyKnownMarkBatchSeq++
	batchID := fmt.Sprintf("fixture-study-known-mark-batch-%d", s.studyKnownMarkBatchSeq)
	batch := domain.StudyKnownMarkBatch{ID: batchID, Language: language, Action: domain.StudyKnownMarkActionUnmark, RecordedAt: now}
	for _, identity := range domain.StudyKnownMarkWords(language, words) {
		index := s.markedKnownDiscardIndexLocked(owner, identity)
		if index < 0 {
			continue
		}
		discard := s.studyDiscards[index]
		if batch.Count == 0 {
			// Note the action before storing its events, as MarkStudyWordsKnown
			// does, so the batch's Undo window excludes its own action.
			s.noteStudyActionKeyedLocked(owner, language, studyKnownMarkActionKey(batchID))
			s.noteStudyKnownMarkBatchActionLocked(batchID)
		}
		s.studyDiscards = append(s.studyDiscards[:index], s.studyDiscards[index+1:]...)
		var dueShift *time.Duration
		if progressIndex := s.progressIndexLocked(owner, identity); progressIndex >= 0 {
			progress := &s.studyProgress[progressIndex]
			originalDue := progress.Memory.Due
			progress.Memory.Due = domain.StudyHeldDue(originalDue, discard.DiscardedAt, now).UTC()
			progress.UpdatedAt = now
			shift := progress.Memory.Due.Sub(originalDue)
			dueShift = &shift
		}
		s.studyKnownMarkEvents = append(s.studyKnownMarkEvents, fixtureStudyKnownMarkEvent{
			OwnerID: owner, BatchID: batchID, Language: language, StudyItem: identity,
			Action: domain.StudyKnownMarkActionUnmark, HeldSince: discard.DiscardedAt.UTC(),
			DueShift: dueShift, OccurredAt: now, RecordedAt: now,
			PriorDispositionAt: discard.DispositionAt.UTC(), MaterialID: discard.MaterialID, IntroducedAt: discard.IntroducedAt,
		})
		batch.Items = append(batch.Items, identity)
		batch.Count++
	}
	return batch, nil
}

// StudyKnownMarkBatchUndoable returns the learner's mark or unmark batch when
// Undo is still offered: the batch's events exist for the learner and no other
// Study action in the language followed it. The caller does not hold s.mu.
func (s *Store) StudyKnownMarkBatchUndoable(_ context.Context, owner, batchID string) (domain.StudyKnownMarkBatch, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.studyKnownMarkBatchEventsLocked(owner, batchID)
	if len(events) == 0 {
		return domain.StudyKnownMarkBatch{}, false, nil
	}
	batch := fixtureStudyKnownMarkBatch(events)
	return batch, !s.studyActionSince(owner, batch.Language, s.studyKnownMarkBatchActions[batchID]), nil
}

// UndoStudyKnownMarkBatch reverses exactly one mark or unmark batch (ADR 0206
// §8): it restores a mark's prior state and exactly the plan entries it
// removed, in place, on the same Study day only, or puts an unmarked word's
// row back as it was with its due-date shift reversed and today's plan entries
// removed with reason marked_known. The batch's events are deleted and its
// action withdrawn, so it no longer closes an earlier Undo. It is
// domain.ErrStudyStale, changing nothing, once another Study action followed
// the batch or a word's held row is not what the batch left, and
// domain.ErrNotFound when the batch is missing or foreign.
func (s *Store) UndoStudyKnownMarkBatch(_ context.Context, owner, batchID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	events := s.studyKnownMarkBatchEventsLocked(owner, batchID)
	if len(events) == 0 {
		return errNotFound
	}
	batch := fixtureStudyKnownMarkBatch(events)
	if s.studyActionSince(owner, batch.Language, s.studyKnownMarkBatchActions[batchID]) {
		return domain.ErrStudyStale
	}
	for _, event := range events {
		if !s.studyKnownMarkEventUndoableLocked(owner, event) {
			return domain.ErrStudyStale
		}
	}
	now = now.UTC()
	for _, event := range events {
		if err := s.undoStudyKnownMarkEventLocked(owner, event, now); err != nil {
			return err
		}
	}
	remaining := make([]fixtureStudyKnownMarkEvent, 0, len(s.studyKnownMarkEvents)-len(events))
	for _, event := range s.studyKnownMarkEvents {
		if event.OwnerID != owner || event.BatchID != batchID {
			remaining = append(remaining, event)
		}
	}
	s.studyKnownMarkEvents = remaining
	s.withdrawStudyActionLocked(studyKnownMarkActionKey(batchID))
	delete(s.studyKnownMarkBatchActions, batchID)
	return nil
}

// studyKnownMarkEventUndoableLocked reports whether the word's held row is
// still what the event left: Marked known after a mark, not held after an
// unmark, with any shifted progress still there. The caller holds s.mu.
func (s *Store) studyKnownMarkEventUndoableLocked(owner string, event fixtureStudyKnownMarkEvent) bool {
	if event.Action == domain.StudyKnownMarkActionMark {
		return s.markedKnownDiscardIndexLocked(owner, event.StudyItem) >= 0
	}
	if s.studyHeldRowIndexLocked(owner, event.StudyItem) >= 0 {
		return false
	}
	return event.DueShift == nil || s.progressIndexLocked(owner, event.StudyItem) >= 0
}

// noteStudyKnownMarkBatchActionLocked records how many Study actions there
// were after this batch's own action, so its Undo excludes itself. The caller
// holds s.mu.
func (s *Store) noteStudyKnownMarkBatchActionLocked(batchID string) {
	if s.studyKnownMarkBatchActions == nil {
		s.studyKnownMarkBatchActions = map[string]int{}
	}
	s.studyKnownMarkBatchActions[batchID] = len(s.studyActions)
}

// studyKnownMarkBatchEventsLocked returns the learner's events in one batch.
// The caller holds s.mu.
func (s *Store) studyKnownMarkBatchEventsLocked(owner, batchID string) []fixtureStudyKnownMarkEvent {
	var events []fixtureStudyKnownMarkEvent
	for _, event := range s.studyKnownMarkEvents {
		if event.OwnerID == owner && event.BatchID == batchID {
			events = append(events, event)
		}
	}
	return events
}

// fixtureStudyKnownMarkBatch describes one batch from its events.
func fixtureStudyKnownMarkBatch(events []fixtureStudyKnownMarkEvent) domain.StudyKnownMarkBatch {
	items := make([]domain.StudyItem, 0, len(events))
	for _, event := range events {
		items = append(items, event.StudyItem)
	}
	batch := domain.StudyKnownMarkBatch{
		ID: events[0].BatchID, Language: events[0].Language, Action: events[0].Action,
		Count: len(events), Items: items, RecordedAt: events[0].RecordedAt,
	}
	for _, event := range events[1:] {
		if event.RecordedAt.Before(batch.RecordedAt) {
			batch.RecordedAt = event.RecordedAt
		}
	}
	return batch
}

// undoStudyKnownMarkEventLocked reverses one event's held row and plan effect.
// The caller holds s.mu.
func (s *Store) undoStudyKnownMarkEventLocked(owner string, event fixtureStudyKnownMarkEvent, now time.Time) error {
	switch event.Action {
	case domain.StudyKnownMarkActionMark:
		s.undoStudyKnownMarkLocked(owner, event, now)
		return nil
	case domain.StudyKnownMarkActionUnmark:
		return s.undoStudyKnownUnmarkLocked(owner, event, now)
	default:
		return fmt.Errorf("undo study known mark: unknown action %q", event.Action)
	}
}

// undoStudyKnownMarkLocked drops a mark's held row or restores a Discard it
// replaced with its own disposition time, restores the introduction progress
// its row saved, and restores in place exactly the plan entries the mark
// removed. The caller holds s.mu.
func (s *Store) undoStudyKnownMarkLocked(owner string, event fixtureStudyKnownMarkEvent, now time.Time) {
	index := s.markedKnownDiscardIndexLocked(owner, event.StudyItem)
	if event.ReplacedDiscard {
		discard := &s.studyDiscards[index]
		discard.Disposition = domain.StudyDiscardDiscarded
		discard.DispositionAt = event.HeldSince.UTC()
		if !event.PriorDispositionAt.IsZero() {
			discard.DispositionAt = event.PriorDispositionAt.UTC()
		}
	} else {
		saved := s.studyDiscards[index]
		s.studyDiscards = append(s.studyDiscards[:index], s.studyDiscards[index+1:]...)
		if saved.RemovedProgress() {
			s.restoreMarkedKnownProgressLocked(owner, event.Language, saved)
		}
	}
	s.restoreStudyDayPlanItemsByIDLocked(owner, event.Language, event.RemovedPlanItemIDs, domain.StudyDayPlanRemovedMarkedKnown, event.OccurredAt, now)
}

// restoreMarkedKnownProgressLocked puts a word whose introduction progress a
// card mark removed back into its batch from the ready, current material and
// introduced time its Marked known row saved, as UndoStudyDiscard does for a
// discard. The caller holds s.mu and has deleted the held row.
func (s *Store) restoreMarkedKnownProgressLocked(owner, language string, saved domain.StudyDiscard) {
	material, ok := s.currentReadyMaterialLocked(owner, language, saved.MaterialID)
	if !ok || s.progressIndexLocked(owner, material.StudyItem) >= 0 || s.studyHeldLocked(owner, material.StudyItem) {
		return
	}
	s.studyProgress = append(s.studyProgress, domain.StudyProgress{
		ID: s.nextStudyProgressIDLocked(), OwnerID: owner, StudyItem: material.StudyItem,
		MaterialID: material.ID, IntroducedAt: saved.IntroducedAt.UTC(), LearnedMeaning: material.Gloss, LearnedCitations: material.Cited.Clone(),
		Memory:    domain.NewStudyMemory(saved.IntroducedAt),
		CreatedAt: saved.IntroducedAt.UTC(), UpdatedAt: saved.IntroducedAt.UTC(),
	})
}

// undoStudyKnownUnmarkLocked puts the Marked known row back as the unmark
// found it, moves a studied word's due date back by the recorded shift, and
// removes today's active plan entries with reason marked_known. The caller
// holds s.mu.
func (s *Store) undoStudyKnownUnmarkLocked(owner string, event fixtureStudyKnownMarkEvent, now time.Time) error {
	identity := event.StudyItem
	dispositionAt := event.HeldSince.UTC()
	if !event.PriorDispositionAt.IsZero() {
		dispositionAt = event.PriorDispositionAt.UTC()
	}
	restored := domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: identity,
		DiscardedAt: event.HeldSince.UTC(), Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: dispositionAt,
	}
	if _, ok := s.materialByIDLocked(owner, event.MaterialID); ok {
		restored.MaterialID, restored.IntroducedAt = event.MaterialID, event.IntroducedAt
	}
	s.storeStudyDiscardLocked(restored)
	if event.DueShift != nil {
		if index := s.progressIndexLocked(owner, identity); index >= 0 {
			progress := &s.studyProgress[index]
			progress.Memory.Due = progress.Memory.Due.Add(-*event.DueShift).UTC()
			progress.UpdatedAt = now
		}
	}
	return s.removeStudyDayPlanRecognitionItemsForIdentityLocked(owner, event.Language, identity, domain.StudyDayPlanRemovedMarkedKnown, now)
}

// markedKnownDiscardIndexLocked is the index of the word's Marked known row,
// or -1. The caller holds s.mu.
func (s *Store) markedKnownDiscardIndexLocked(owner string, identity domain.StudyItem) int {
	for i, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.StudyItem == identity && discard.Disposition == domain.StudyDiscardMarkedKnown {
			return i
		}
	}
	return -1
}
