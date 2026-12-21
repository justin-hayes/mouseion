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
				continue
			}
			replaced = true
			heldSince = s.studyDiscards[existingIndex].DiscardedAt.UTC()
		}
		if marked == 0 {
			// Note the action before storing its rows, as DiscardStudyItem does,
			// so a row's Undo window excludes its own action.
			s.noteStudyActionLocked(owner, language)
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
		marked++
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionMark, Count: marked, RecordedAt: now,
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
		unmarked++
	}
	return domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionUnmark, Count: unmarked, RecordedAt: now,
	}, nil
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
