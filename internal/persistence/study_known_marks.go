package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// MarkStudyWordsKnown holds each word the learner marks known (ADR 0206 §3, §4,
// §7): in one transaction it inserts a Marked known study_discard row for each
// word with no held row, removes its active plan entries for today with reason
// marked_known, and records one mark event under a fresh batch ID. A single
// word whose held row is a Discard replaces that Discard in place, keeping its
// hold start and saved progress (ADR 0206 §6); a word with any other held row
// (already Marked known, or Discarded in a batch of more than one word) is
// skipped, and Count is the number of words marked. A word in study keeps its
// Study progress.
//
//nolint:gocognit // the hold, plan removal and event commit together.
func (s *PostgresStore) MarkStudyWordsKnown(ctx context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	batchID := uuid.NewString()
	batch := domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionMark, RecordedAt: now,
	}
	single := len(words) == 1
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		for _, word := range words {
			if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
				continue
			}
			item := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
			// Lock the word's progress, if any, before the plan row or held row,
			// the order every plan and hold mutation follows.
			_, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
				Owner: owner, ItemKind: "word", Language: item.Language,
				CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock study progress for known mark: %w", err)
			}
			heldSince := now
			replaced := false
			if single {
				row, err := q.MarkStudyDiscardKnown(ctx, sqlcgen.MarkStudyDiscardKnownParams{
					DispositionAt: now, Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
					Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				})
				switch {
				case err == nil:
					replaced = true
					heldSince = row.DiscardedAt.UTC()
				case errors.Is(err, pgx.ErrNoRows):
				default:
					return fmt.Errorf("mark study discard known: %w", err)
				}
			}
			if !replaced {
				_, err = q.InsertStudyKnownMark(ctx, sqlcgen.InsertStudyKnownMarkParams{
					Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
					Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
					DiscardedAt: now,
				})
				if errors.Is(err, pgx.ErrNoRows) {
					continue
				}
				if err != nil {
					return fmt.Errorf("insert study known mark: %w", err)
				}
			}
			if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, item.Language, item, domain.StudyDayPlanRemovedMarkedKnown, now); err != nil {
				return err
			}
			event, err := q.InsertStudyKnownMarkEvent(ctx, sqlcgen.InsertStudyKnownMarkEventParams{
				Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				ReplacedDiscard: replaced, HeldSince: heldSince, OccurredAt: now,
			})
			if err != nil {
				return fmt.Errorf("insert study known mark event: %w", err)
			}
			if batch.Count == 0 {
				batch.RecordedAt = event.RecordedAt
			}
			batch.Count++
		}
		return nil
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}

// UnmarkStudyWords ends the hold on each Marked known word (ADR 0206 §5, §7):
// in one transaction it deletes the word's Marked known row, moves a word in
// study's due date later by the time it was held, and records one unmark event
// under a fresh batch ID with the held-since time and the due shift applied. A
// word without a Marked known row (including a Discarded word) is skipped, and a
// word whose Marked known row kept removed introduction progress gains no
// progress back, so it is a new-word candidate again.
//
//nolint:gocognit // the hold, due shift and event commit together.
func (s *PostgresStore) UnmarkStudyWords(ctx context.Context, owner, language string, words []domain.StudyItem, now time.Time) (domain.StudyKnownMarkBatch, error) {
	language = canonicalization.NormalizeLanguage(language)
	now = now.UTC()
	batchID := uuid.NewString()
	batch := domain.StudyKnownMarkBatch{
		ID: batchID, Language: language, Action: domain.StudyKnownMarkActionUnmark, RecordedAt: now,
	}
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		for _, word := range words {
			if word.IsIdiom() || strings.TrimSpace(word.CanonicalLemma) == "" || strings.TrimSpace(string(word.UPOS)) == "" {
				continue
			}
			item := domain.WordItem(language, word.CanonicalLemma, word.UPOS, word.LexicalDiscriminator)
			kept, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
				Owner: owner, ItemKind: "word", Language: item.Language,
				CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			hasProgress := err == nil
			if err != nil && !errors.Is(err, pgx.ErrNoRows) {
				return fmt.Errorf("lock study progress for known unmark: %w", err)
			}
			row, err := q.DeleteStudyKnownMarkOfIdentity(ctx, sqlcgen.DeleteStudyKnownMarkOfIdentityParams{
				Owner: owner, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
			})
			if errors.Is(err, pgx.ErrNoRows) {
				continue
			}
			if err != nil {
				return fmt.Errorf("delete study known mark: %w", err)
			}
			var dueShift pgtype.Interval
			if hasProgress {
				shift, err := moveRestoredStudyDue(ctx, q, owner, kept, studyDiscardFromRow(row), now)
				if err != nil {
					return err
				}
				dueShift = pgtype.Interval{Microseconds: shift.Microseconds(), Valid: true}
			}
			event, err := q.InsertStudyKnownUnmarkEvent(ctx, sqlcgen.InsertStudyKnownUnmarkEventParams{
				Owner: owner, BatchID: batchID, Language: item.Language, CanonicalLemma: item.CanonicalLemma,
				Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
				HeldSince: row.DiscardedAt, DueShift: dueShift, OccurredAt: now,
			})
			if err != nil {
				return fmt.Errorf("insert study known unmark event: %w", err)
			}
			if batch.Count == 0 {
				batch.RecordedAt = event.RecordedAt
			}
			batch.Count++
		}
		return nil
	})
	if err != nil {
		return domain.StudyKnownMarkBatch{}, err
	}
	return batch, nil
}
