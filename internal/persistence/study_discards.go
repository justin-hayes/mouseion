package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// DiscardStudyItem records the learner's discard of the item whose card they
// were shown (ADR 0146). The word is locked first, as a grade locks it, so a
// card answered or replaced since it was shown is domain.ErrStudyStale, while
// material refreshed to another material of the same word counts (ADR 0193
// §B3). A supplied Production rep count is checked against the word's stored
// Production progress under the same lock, as a Production report's is; a nil
// count is unchecked. A word with no graded review has no Study progress worth
// keeping: it is removed, as a Wrong-word report removes it, so it leaves the
// daily plan and no longer counts toward New words a day, and the discard keeps
// the material and time Undo needs to put it back. A word with graded reviews
// keeps its progress. A repeat
// of a discard that removed the word's progress returns that discard.
// ErrNotFound means the word is not the learner's.
func (s *PostgresStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	if !validUUID(record.ProgressID) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	var discard domain.StudyDiscard
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if err := lockStudyActionScopeForProgressTx(ctx, q, owner, record.ProgressID); err != nil {
			return err
		}
		var err error
		discard, err = discardStudyItem(ctx, q, owner, record)
		return err
	})
	if err != nil {
		return domain.StudyDiscard{}, err
	}
	return discard, nil
}

//nolint:gocognit // the discard, its replaced mark or progress removal and the plan amendment commit together.
func discardStudyItem(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return repeatedStudyDiscard(ctx, q, owner, record)
	}
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("lock study progress: %w", err)
	}
	progress := studyProgressFromRow(row)
	if domain.StudyCardStale(progress, record.ExpectedReps, "", domain.StudyCardMaterialExact, false, false) {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	if err := refuseStaleStudyAnswerMaterial(ctx, q, owner, progress, record.MaterialID); err != nil {
		return domain.StudyDiscard{}, err
	}
	if err := requireStudyProductionRepsTx(ctx, q, owner, progress.ID, record.ExpectedProductionReps); err != nil {
		return domain.StudyDiscard{}, err
	}
	// A repeat Discard is the Discard that stands. Discarding a Marked known
	// word replaces its mark in place (ADR 0206 §6): the word stays held from
	// when its hold began, keeps its progress and plan as the mark left them,
	// and the row keeps the mark's time so the Discard's Undo turns it back.
	existing, err := q.LockStudyDiscardOfIdentity(ctx, sqlcgen.LockStudyDiscardOfIdentityParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language,
		CanonicalLemma: progress.CanonicalLemma, Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator,
	})
	if err == nil && existing.Disposition == string(domain.StudyDiscardMarkedKnown) {
		replaced, err := q.ReplaceStudyKnownMarkWithDiscard(ctx, sqlcgen.ReplaceStudyKnownMarkWithDiscardParams{Owner: owner, ID: existing.ID})
		if err != nil {
			return domain.StudyDiscard{}, fmt.Errorf("replace study known mark with discard: %w", err)
		}
		// The Discard stops both tracks at its own action time, removing every
		// active entry of the identity with reason discarded (ADR 0207 §3). The
		// preserved Marked known hold start is not the Discard's action time.
		if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, progress.Language, progress.StudyItem, domain.StudyDayPlanRemovedDiscarded, record.DiscardedAt.UTC()); err != nil {
			return domain.StudyDiscard{}, err
		}
		return studyDiscardFromRow(replaced), nil
	}
	if err == nil {
		return studyDiscardFromRow(existing), nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDiscard{}, fmt.Errorf("lock study discard of identity: %w", err)
	}
	params := sqlcgen.InsertStudyDiscardParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: string(progress.UPOS), LexicalDiscriminator: progress.LexicalDiscriminator, DiscardedAt: record.DiscardedAt.UTC(),
	}
	if progress.Memory.Reps == 0 {
		removed, err := q.DeleteUnreviewedStudyProgress(ctx, sqlcgen.DeleteUnreviewedStudyProgressParams{Owner: owner, ID: record.ProgressID})
		if err != nil {
			return domain.StudyDiscard{}, fmt.Errorf("remove unreviewed study progress: %w", err)
		}
		if removed > 0 {
			params.ProgressMaterialID = uuidArg(progress.MaterialID)
			params.ProgressIntroducedAt = pgtype.Timestamptz{Time: progress.IntroducedAt.UTC(), Valid: true}
		}
	}
	created, err := q.InsertStudyDiscard(ctx, params)
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("insert study discard: %w", err)
	}
	if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, progress.Language, progress.StudyItem, domain.StudyDayPlanRemovedDiscarded, record.DiscardedAt); err != nil {
		return domain.StudyDiscard{}, err
	}
	return studyDiscardFromRow(created), nil
}

// repeatedStudyDiscard finds the discard a word with no Study progress left is
// named by: a word discarded before its first graded review has none, and a
// repeat of that discard is the discard, not a missing word.
func repeatedStudyDiscard(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	if !validUUID(record.MaterialID) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	existing, err := q.GetStudyDiscardOfMaterial(ctx, sqlcgen.GetStudyDiscardOfMaterialParams{Owner: owner, Material: uuidArg(record.MaterialID)})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("get study discard of material: %w", err)
	}
	return studyDiscardFromRow(existing), nil
}

// ListStudyDiscards returns the learner's discards in a study language, oldest
// first.
func (s *PostgresStore) ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	rows, err := s.queries().ListStudyDiscards(ctx, sqlcgen.ListStudyDiscardsParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study discards: %w", err)
	}
	discards := make([]domain.StudyDiscard, 0, len(rows))
	for _, row := range rows {
		discards = append(discards, studyDiscardFromRow(row))
	}
	return discards, nil
}

// RestoreStudyDiscard deletes the discard, so Study may offer the item again: an
// item never in study is a new-word candidate again, and an item that kept its
// Study progress resumes with its due time moved later by the time it was
// discarded, so the discard never makes it overdue (ADR 0146 §5). The delete
// itself requires the row to be a Discard and returns the row it deleted, so a
// Mark that replaced the Discard meanwhile is never deleted (ADR 0206 §6). A
// discard that is missing, foreign, already restored or no longer a Discard is
// ErrNotFound.
//
//nolint:gocognit // the Discard read, word lock, delete and due shift commit together.
func (s *PostgresStore) RestoreStudyDiscard(ctx context.Context, owner, id string, now time.Time) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.GetStudyDiscard(ctx, sqlcgen.GetStudyDiscardParams{Owner: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get study discard: %w", err)
		}
		if err := lockStudyActionScopeTx(ctx, q, owner, row.Language); err != nil {
			return err
		}
		kept, err := q.LockStudyProgressOfIdentity(ctx, sqlcgen.LockStudyProgressOfIdentityParams{
			Owner: owner, ItemKind: row.ItemKind, Language: row.Language, CanonicalLemma: row.CanonicalLemma, Upos: row.Upos, LexicalDiscriminator: row.LexicalDiscriminator,
		})
		hasProgress := err == nil
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return fmt.Errorf("lock study progress of discard: %w", err)
		}
		removed, err := q.DeleteStudyDiscard(ctx, sqlcgen.DeleteStudyDiscardParams{Owner: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("delete study discard: %w", err)
		}
		if !hasProgress {
			return nil
		}
		_, err = moveRestoredStudyDue(ctx, q, owner, kept, studyDiscardFromRow(removed), now)
		return err
	})
}

// moveRestoredStudyDue moves the due time of an item that kept its Study
// progress while held later by the time it was held, and returns the shift
// applied.
func moveRestoredStudyDue(ctx context.Context, q *sqlcgen.Queries, owner string, kept sqlcgen.StudyProgress, discard domain.StudyDiscard, now time.Time) (time.Duration, error) {
	original := studyProgressFromRow(kept).Memory.Due
	due := domain.StudyHeldDue(original, discard.DiscardedAt, now)
	if err := q.UpdateStudyProgressDue(ctx, sqlcgen.UpdateStudyProgressDueParams{Owner: owner, ID: kept.ID, Due: due.UTC()}); err != nil {
		return 0, fmt.Errorf("move study due: %w", err)
	}
	return due.Sub(original), nil
}

func studyDiscardFromRow(row sqlcgen.StudyDiscard) domain.StudyDiscard {
	discard := domain.StudyDiscard{
		ID: row.ID, OwnerID: row.OwnerID,
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
		DiscardedAt: row.DiscardedAt,
		Disposition: domain.StudyDiscardDisposition(row.Disposition), DispositionAt: row.DispositionAt,
	}
	if row.ReplacedMarkAt.Valid {
		discard.ReplacedMarkAt = row.ReplacedMarkAt.Time
	}
	if row.ProgressMaterialID.Valid {
		discard.MaterialID = uuidString(row.ProgressMaterialID)
		discard.IntroducedAt = row.ProgressIntroducedAt.Time
	}
	return discard
}

// UndoStudyDiscard reverses a discard as if it never happened (ADR 0146): the
// discard is deleted, a word whose never-graded progress it removed is put
// back into its batch, new and due as it was introduced, and an entry the
// discard removed from the same Study day's daily plan is restored in its place
// (ADR 0193 §7). A later day's undo leaves the old plan as it stands. It is refused with
// domain.ErrStudyStale once any other Study action of the learner in the
// language followed the discard: a graded review, a batch taken or declined, a
// report or another discard. A discard that is missing or foreign is
// ErrNotFound. When the word's material is no longer ready and current the
// discard is still lifted: the word is a new-word candidate again. A Discard
// that replaced a Marked known word turns back to Marked known with the mark's
// own time (ADR 0206 §6). The Undo window counts from the row's disposition
// time, when it became this Discard.
//
//nolint:gocognit // the discard, its replaced mark or restored progress and the in-place plan undo commit together.
func (s *PostgresStore) UndoStudyDiscard(ctx context.Context, owner, id string, now time.Time) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.GetStudyDiscard(ctx, sqlcgen.GetStudyDiscardParams{Owner: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("get study discard: %w", err)
		}
		if err := lockStudyActionScopeTx(ctx, q, owner, row.Language); err != nil {
			return err
		}
		locked, err := q.LockStudyDiscard(ctx, sqlcgen.LockStudyDiscardParams{Owner: owner, ID: id})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study discard: %w", err)
		}
		acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{Owner: owner, Language: locked.Language, Since: locked.DispositionAt, Discard: uuidArg(id), KnownMarkBatch: nullableUUIDArg("")})
		if err != nil {
			return fmt.Errorf("study action since: %w", err)
		}
		if acted {
			return domain.ErrStudyStale
		}
		if locked.ReplacedMarkAt.Valid {
			if _, err := q.RestoreStudyKnownMarkFromDiscard(ctx, sqlcgen.RestoreStudyKnownMarkFromDiscardParams{Owner: owner, ID: id}); err != nil {
				return fmt.Errorf("restore study known mark from discard: %w", err)
			}
			// The Discard stopped both tracks at its own action time and its Undo
			// restores in place only the plan entries it removed on the same
			// Study day, never those an earlier Discard removed before the mark
			// replaced it (ADR 0207 §3). The action time is the removal time
			// stamped on today's plan entries, not the preserved older hold
			// start.
			identity := studyItemOfPlanIdentity(locked.ItemKind, locked.Language, locked.CanonicalLemma, locked.Upos, locked.LexicalDiscriminator)
			actionAt, found, err := replacedMarkDiscardPlanActionTx(ctx, q, owner, locked, identity, now)
			if err != nil || !found {
				return err
			}
			return restoreStudyDayPlanItemsForIdentityTx(ctx, q, owner, locked.Language, identity, domain.StudyDayPlanRemovedDiscarded, actionAt, now)
		}
		if _, err := q.DeleteStudyDiscard(ctx, sqlcgen.DeleteStudyDiscardParams{Owner: owner, ID: id}); err != nil {
			return fmt.Errorf("delete study discard: %w", err)
		}
		if err := restoreDiscardedStudyWord(ctx, q, owner, locked); err != nil {
			return err
		}
		return restoreStudyDayPlanItemsForIdentityTx(ctx, q, owner, locked.Language,
			studyItemOfPlanIdentity(locked.ItemKind, locked.Language, locked.CanonicalLemma, locked.Upos, locked.LexicalDiscriminator),
			domain.StudyDayPlanRemovedDiscarded, locked.DiscardedAt, now)
	})
}

// replacedMarkDiscardPlanActionTx returns the action time of the Discard that
// replaced a Marked known row, read from the plan entries it removed in today's
// plan for the identity: those removed for reason discarded strictly after the
// latest mark occurrence and the hold start, and never an earlier Discard's
// tombstones the mark kept removed (even when a Discard and the replacement
// mark share an action timestamp). It is false when the Discard removed no
// active entry.
func replacedMarkDiscardPlanActionTx(ctx context.Context, q *sqlcgen.Queries, owner string, row sqlcgen.StudyDiscard, identity domain.StudyItem, now time.Time) (time.Time, bool, error) {
	day, err := studyDayDate(domain.StudyDay(now))
	if err != nil {
		return time.Time{}, false, err
	}
	locked, err := q.LockStudyDayPlanOfDay(ctx, sqlcgen.LockStudyDayPlanOfDayParams{Owner: owner, Language: row.Language, StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return time.Time{}, false, nil
	}
	if err != nil {
		return time.Time{}, false, fmt.Errorf("lock study day plan of day: %w", err)
	}
	plan, err := studyDayPlanWithItemsTx(ctx, q, locked)
	if err != nil {
		return time.Time{}, false, err
	}
	lowerBound := row.DiscardedAt
	markOccurredAt, err := q.GetLatestStudyKnownMarkOccurredAt(ctx, sqlcgen.GetLatestStudyKnownMarkOccurredAtParams{
		Owner: owner, Language: row.Language, CanonicalLemma: row.CanonicalLemma,
		Upos: row.Upos, LexicalDiscriminator: row.LexicalDiscriminator,
	})
	switch {
	case err == nil && markOccurredAt.After(lowerBound):
		lowerBound = markOccurredAt
	case err != nil && !errors.Is(err, pgx.ErrNoRows):
		return time.Time{}, false, fmt.Errorf("read latest study known mark: %w", err)
	}
	var actionAt time.Time
	for _, item := range plan.Items {
		if item.RemovedAt.IsZero() || item.RemovedReason != domain.StudyDayPlanRemovedDiscarded || !planItemHasIdentity(item, identity) || !item.RemovedAt.After(lowerBound) {
			continue
		}
		if item.RemovedAt.After(actionAt) {
			actionAt = item.RemovedAt
		}
	}
	return actionAt, !actionAt.IsZero(), nil
}

// restoreDiscardedStudyWord puts the word a discard removed back into its batch
// from the material it was introduced with. A discard that removed no progress
// has nothing to restore.
func restoreDiscardedStudyWord(ctx context.Context, q *sqlcgen.Queries, owner string, discard sqlcgen.StudyDiscard) error {
	if !discard.ProgressMaterialID.Valid {
		return nil
	}
	_, err := q.RestoreDiscardedStudyWord(ctx, sqlcgen.RestoreDiscardedStudyWordParams{
		Owner: owner, Material: uuidString(discard.ProgressMaterialID), IntroducedAt: discard.ProgressIntroducedAt.Time,
	})
	if err != nil && !errors.Is(err, pgx.ErrNoRows) {
		return fmt.Errorf("restore discarded study word: %w", err)
	}
	return nil
}

// StudyDiscardUndoable returns the learner's discard when Undo is still
// offered: no other Study action of the learner in its language followed it.
func (s *PostgresStore) StudyDiscardUndoable(ctx context.Context, owner, id string) (domain.StudyDiscard, bool, error) {
	if !validUUID(id) {
		return domain.StudyDiscard{}, false, nil
	}
	q := sqlcgen.New(s.pool)
	row, err := q.GetStudyDiscard(ctx, sqlcgen.GetStudyDiscardParams{Owner: owner, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyDiscard{}, false, nil
	}
	if err != nil {
		return domain.StudyDiscard{}, false, fmt.Errorf("get study discard: %w", err)
	}
	acted, err := q.StudyActionSince(ctx, sqlcgen.StudyActionSinceParams{Owner: owner, Language: row.Language, Since: row.DispositionAt, Discard: uuidArg(id), KnownMarkBatch: nullableUUIDArg("")})
	if err != nil {
		return domain.StudyDiscard{}, false, fmt.Errorf("study action since: %w", err)
	}
	return studyDiscardFromRow(row), !acted, nil
}
