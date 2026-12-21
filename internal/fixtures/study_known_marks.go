package fixtures

// Contract status: contractual. Marked known words (ADR 0206) must match the
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureStudyKnownMarkEvent is one recorded mark or unmark event, kept for the
// Undo window and Study evidence (ADR 0206 §11). DueShift is nil when the event
// applied no due-date shift.
type fixtureStudyKnownMarkEvent struct {
	OwnerID, BatchID, Language string
	StudyItem                  domain.StudyItem
	Action                     string
	ReplacedDiscard            bool
	HeldSince                  time.Time
	DueShift                   *time.Duration
	OccurredAt                 time.Time
	RecordedAt                 time.Time
}

// MarkStudyWordsKnown holds each word the learner marks known (ADR 0206 §3, §4,
// §7). A word with no held row gains a Marked known study_discard row, keeps
// its Study progress, loses its active plan entries for today with reason
// marked_known, and records one mark event under a fresh batch ID. A single
// word whose held row is a Discard replaces that Discard in place, keeping its
// hold start and saved progress (ADR 0206 §6); any other held word (already
// Marked known, or Discarded in a batch of more than one word) is skipped.
//
//nolint:gocognit // the hold, plan removal and event commit together.
func (s *Store) MarkStudyWordsKnown(_ context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyKnownMarkBatchSeq++
	batchID := fmt.Sprintf("fixture-study-known-mark-batch-%d", s.studyKnownMarkBatchSeq)
	single := len(words) == 1
	marked := 0
	skippedDiscarded := 0
	items := make([]domain.StudyItem, 0, len(words))
	for _, word := range words {
		if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
			continue
		}
		identity := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
		existingIndex := -1
		for i, discard := range s.studyDiscards {
			if discard.OwnerID == owner && discard.StudyItem == identity {
				existingIndex = i
				break
			}
		}
		replaced := false
		heldSince := now
		if existingIndex >= 0 {
			if !single || !fixtureDiscardIsDiscarded(s.studyDiscards[existingIndex]) {
				if !single && fixtureDiscardIsDiscarded(s.studyDiscards[existingIndex]) {
					skippedDiscarded++
				}
				continue
			}
			replaced = true
			heldSince = s.studyDiscards[existingIndex].DiscardedAt.UTC()
		}
		if marked == 0 {
			// Note the action before storing its rows, as DiscardStudyItem does,
			// so a row's Undo window excludes its own action.
			s.noteStudyActionLocked(owner, language)
			s.noteStudyKnownMarkBatchActionLocked(batchID)
		}
		if replaced {
			existing := &s.studyDiscards[existingIndex]
			existing.Disposition = domain.StudyDiscardMarkedKnown
			existing.DispositionAt = now
		} else {
			s.storeStudyDiscardLocked(domain.StudyDiscard{
				ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: identity,
				DiscardedAt: now, Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: now,
			})
		}
		if err := s.removeStudyDayPlanItemsForIdentityLocked(owner, language, identity, domain.StudyDayPlanRemovedMarkedKnown, now); err != nil {
			return domain.StudyKnownMarkBatch{}, err
		}
		s.studyKnownMarkEvents = append(s.studyKnownMarkEvents, fixtureStudyKnownMarkEvent{
			OwnerID: owner, BatchID: batchID, Language: language, StudyItem: identity,
			Action: domain.StudyKnownMarkActionMark, ReplacedDiscard: replaced, HeldSince: heldSince, OccurredAt: now, RecordedAt: now,
		})
		items = append(items, identity)
		marked++
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionMark, Count: marked,
		Items: items, SkippedDiscarded: skippedDiscarded, RecordedAt: now,
	}, nil
}

// UnmarkStudyWords ends the hold on each Marked known word (ADR 0206 §5, §7):
// a word with a Marked known row loses it, a word in study has its due date
// moved later by the time it was held, and one unmark event per word is
// recorded under a fresh batch ID with the held-since time and the due shift
// applied. A word without a Marked known row (including a Discarded word) is
// skipped, and a word whose Marked known row kept removed introduction progress
// gains no progress back, so it is a new-word candidate again.
func (s *Store) UnmarkStudyWords(_ context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	s.mu.Lock()
	defer s.mu.Unlock()
	s.studyKnownMarkBatchSeq++
	batchID := fmt.Sprintf("fixture-study-known-mark-batch-%d", s.studyKnownMarkBatchSeq)
	unmarked := 0
	items := make([]domain.StudyItem, 0, len(words))
	for _, word := range words {
		if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
			continue
		}
		identity := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
		index := s.markedKnownDiscardIndexLocked(owner, identity)
		if index < 0 {
			continue
		}
		discard := s.studyDiscards[index]
		if unmarked == 0 {
			// Note the action before storing its events, as MarkStudyWordsKnown
			// does, so the batch's Undo window excludes its own action.
			s.noteStudyActionLocked(owner, language)
			s.noteStudyKnownMarkBatchActionLocked(batchID)
		}
		s.studyDiscards = append(s.studyDiscards[:index], s.studyDiscards[index+1:]...)
		var dueShift *time.Duration
		for i := range s.studyProgress {
			progress := &s.studyProgress[i]
			if progress.OwnerID != owner || progress.StudyItem != identity {
				continue
			}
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
		})
		items = append(items, identity)
		unmarked++
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionUnmark, Count: unmarked,
		Items: items, RecordedAt: now,
	}, nil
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
// §8): it restores a mark's prior state or re-holds an unmarked word with its
// due-date shift reversed, restores or removes today's plan entries with
// reason marked_known on the same Study day only, and deletes the batch's
// events. It is domain.ErrStudyStale once another Study action followed the
// batch, and domain.ErrNotFound when the batch is missing or foreign.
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
	delete(s.studyKnownMarkBatchActions, batchID)
	return nil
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
	batch := domain.StudyKnownMarkBatch{
		ID: events[0].BatchID, Language: events[0].Language, Action: events[0].Action,
		Count: len(events), Items: make([]domain.StudyItem, 0, len(events)), RecordedAt: events[0].RecordedAt,
	}
	for i, event := range events {
		batch.Items = append(batch.Items, event.StudyItem)
		if i > 0 && event.RecordedAt.Before(batch.RecordedAt) {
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
		return s.undoStudyKnownMarkLocked(owner, event, now)
	case domain.StudyKnownMarkActionUnmark:
		return s.undoStudyKnownUnmarkLocked(owner, event, now)
	default:
		return fmt.Errorf("undo study known mark: unknown action %q", event.Action)
	}
}

// undoStudyKnownMarkLocked drops a mark's held row or restores a Discard it
// replaced, and restores today's plan entries the mark removed in place. The
// caller holds s.mu.
func (s *Store) undoStudyKnownMarkLocked(owner string, event fixtureStudyKnownMarkEvent, now time.Time) error {
	identity := event.StudyItem
	for i := range s.studyDiscards {
		discard := &s.studyDiscards[i]
		if discard.OwnerID != owner || discard.StudyItem != identity || discard.Disposition != domain.StudyDiscardMarkedKnown {
			continue
		}
		if event.ReplacedDiscard {
			discard.Disposition = domain.StudyDiscardDiscarded
			discard.DispositionAt = event.HeldSince.UTC()
		} else {
			s.studyDiscards = append(s.studyDiscards[:i], s.studyDiscards[i+1:]...)
		}
		break
	}
	return s.restoreStudyDayPlanItemsForIdentityLocked(owner, event.Language, identity, domain.StudyDayPlanRemovedMarkedKnown, event.OccurredAt, now)
}

// undoStudyKnownUnmarkLocked re-inserts the Marked known row with its
// held-since time, moves a studied word's due date back by the recorded shift,
// and removes today's active plan entries with reason marked_known. The caller
// holds s.mu.
func (s *Store) undoStudyKnownUnmarkLocked(owner string, event fixtureStudyKnownMarkEvent, now time.Time) error {
	identity := event.StudyItem
	s.storeStudyDiscardLocked(domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: identity,
		DiscardedAt: event.HeldSince.UTC(), Disposition: domain.StudyDiscardMarkedKnown, DispositionAt: event.HeldSince.UTC(),
	})
	if event.DueShift != nil {
		for i := range s.studyProgress {
			progress := &s.studyProgress[i]
			if progress.OwnerID != owner || progress.StudyItem != identity {
				continue
			}
			progress.Memory.Due = progress.Memory.Due.Add(-*event.DueShift).UTC()
			progress.UpdatedAt = now
		}
	}
	return s.removeStudyDayPlanItemsForIdentityLocked(owner, event.Language, identity, domain.StudyDayPlanRemovedMarkedKnown, now)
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
