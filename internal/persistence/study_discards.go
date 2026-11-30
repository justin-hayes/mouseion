package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// DiscardStudyItem records the learner's discard of the item whose card they
// were shown (ADR 0146). The word is locked first, as a grade locks it, so a
// card answered or replaced since it was shown is domain.ErrStudyStale. A word
// with no graded review has no Study progress worth keeping: it is removed, as
// a Wrong-word report removes it, so it leaves its batch and the day's cap, and
// the discard keeps the material and time Undo needs to put it back. A word
// with graded reviews keeps its progress. A repeat of a discard that removed
// the word's progress returns that discard. ErrNotFound means the word is not
// the learner's.
func (s *PostgresStore) DiscardStudyItem(ctx context.Context, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	if !validUUID(record.ProgressID) {
		return domain.StudyDiscard{}, ErrNotFound
	}
	var discard domain.StudyDiscard
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		discard, err = discardStudyItem(ctx, sqlcgen.New(tx), owner, record)
		return err
	})
	if err != nil {
		return domain.StudyDiscard{}, err
	}
	return discard, nil
}

func discardStudyItem(ctx context.Context, q *sqlcgen.Queries, owner string, record domain.StudyDiscardRecord) (domain.StudyDiscard, error) {
	row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
	if errors.Is(err, pgx.ErrNoRows) {
		return repeatedStudyDiscard(ctx, q, owner, record)
	}
	if err != nil {
		return domain.StudyDiscard{}, fmt.Errorf("lock study progress: %w", err)
	}
	progress := studyProgressFromRow(row)
	if progress.Withdrawn || progress.Memory.Reps != record.ExpectedReps || (record.MaterialID != "" && progress.MaterialID != record.MaterialID) {
		return domain.StudyDiscard{}, domain.ErrStudyStale
	}
	params := sqlcgen.InsertStudyDiscardParams{
		Owner: owner, ItemKind: progress.ItemKind.String(), Language: progress.Language, CanonicalLemma: progress.CanonicalLemma,
		Upos: progress.UPOS, LexicalDiscriminator: progress.LexicalDiscriminator, DiscardedAt: record.DiscardedAt.UTC(),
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
	rows, err := sqlcgen.New(s.pool).ListStudyDiscards(ctx, sqlcgen.ListStudyDiscardsParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study discards: %w", err)
	}
	discards := make([]domain.StudyDiscard, 0, len(rows))
	for _, row := range rows {
		discards = append(discards, studyDiscardFromRow(row))
	}
	return discards, nil
}

func studyDiscardFromRow(row sqlcgen.StudyDiscard) domain.StudyDiscard {
	discard := domain.StudyDiscard{
		ID: row.ID, OwnerID: row.OwnerID,
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: row.Upos, LexicalDiscriminator: row.LexicalDiscriminator,
		DiscardedAt: row.DiscardedAt,
	}
	if row.ProgressMaterialID.Valid {
		discard.MaterialID = uuidString(row.ProgressMaterialID)
		discard.IntroducedAt = row.ProgressIntroducedAt.Time
	}
	return discard
}
