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
// Undo window and Study evidence (ADR 0206 §11).
type fixtureStudyKnownMarkEvent struct {
	OwnerID, BatchID, Language string
	StudyItem                  domain.StudyItem
	Action                     string
	ReplacedDiscard            bool
	HeldSince                  time.Time
	DueShift                   time.Duration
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
