package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyReviewContexts returns the learner's Review contexts, oldest first:
// all of a language's when progressID is empty, or one word's. A disagreeing
// context is included as evidence; the card shows only agreeing, unused ones.
func (s *PostgresStore) ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyReviewContexts(ctx, sqlcgen.ListStudyReviewContextsParams{
		Owner: owner, Language: language, Progress: progressID,
	})
	if err != nil {
		return nil, fmt.Errorf("list study review contexts: %w", err)
	}
	contexts := make([]domain.ReviewContext, 0, len(rows))
	for _, row := range rows {
		item := domain.ReviewContext{
			ID: row.ID, OwnerID: owner, ProgressID: row.ProgressID, ItemKind: studyItemKind(row.ItemKind),
			Agreement: domain.FluencyAgreement(row.Agreement), Reason: domain.FluencyReason(row.Reason),
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
			Sentence: row.Sentence, TargetWord: row.TargetWord, Gloss: row.Gloss, SentenceTranslation: row.SentenceTranslation,
			Form:        domain.FluencyForm{Surface: row.FormSurface, Features: row.FormFeatures, Split: row.FormSplit},
			RankingStep: row.RankingStep, SeededFromFluencyContextID: row.SeededFromFluencyContextID,
			Cited:     domain.StudyCitations{SenseIDs: row.CitedSenseIds, EntryIDs: row.CitedEntryIds, DictionaryPin: row.DictionaryPin},
			Used:      row.Used,
			CreatedAt: row.CreatedAt,
		}
		if err := json.Unmarshal(row.SentenceTranslationTargets, &item.SentenceTranslationTargets); err != nil {
			return nil, fmt.Errorf("decode review context targets: %w", err)
		}
		contexts = append(contexts, item)
	}
	return contexts, nil
}

// NextStudyReviewContext returns the oldest ready, unused Review context of a
// word: agreeing, and not yet shown in a graded review. ok is false when the
// word has none.
func (s *PostgresStore) NextStudyReviewContext(ctx context.Context, owner, progressID string) (domain.ReviewContext, bool, error) {
	contexts, err := s.ListStudyReviewContexts(ctx, owner, "", progressID)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	for _, item := range contexts {
		if item.Agreement == domain.FluencyAgrees && !item.Used {
			return item, true, nil
		}
	}
	return domain.ReviewContext{}, false, nil
}

// RecordStudyReviewContextExhausted records that a scan of the word, begun at
// scannedAt, found no unassessed Review-context candidate in the Corpus
// (ADR 0157 §9). It returns ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyReviewContextExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error {
	if !validUUID(progressID) {
		return ErrNotFound
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: progressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	if err := q.UpsertStudyReviewContextScan(ctx, sqlcgen.UpsertStudyReviewContextScanParams{Owner: owner, Progress: progressID, ExhaustedAt: scannedAt}); err != nil {
		return fmt.Errorf("record study review context exhausted: %w", err)
	}
	return nil
}

// ListStudyReviewContextScans returns the recorded Review-context scans of the
// learner's words in the study language, each with the word's last lapse (the
// zero time when it never lapsed).
func (s *PostgresStore) ListStudyReviewContextScans(ctx context.Context, owner, language string) ([]domain.ReviewContextScan, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyReviewContextScans(ctx, sqlcgen.ListStudyReviewContextScansParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study review context scans: %w", err)
	}
	scans := make([]domain.ReviewContextScan, 0, len(rows))
	for _, row := range rows {
		scans = append(scans, domain.ReviewContextScan{ProgressID: row.ProgressID, ExhaustedAt: row.ExhaustedAt, LastLapseAt: epochAsZero(row.LastLapseAt)})
	}
	return scans, nil
}

// RecordStudyReviewContext stores one assessed occurrence of a word. It returns
// domain.ErrReviewContextNotStored when the occurrence was already assessed,
// and ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyReviewContext(ctx context.Context, owner string, record domain.ReviewContextRecord) error {
	if !validUUID(record.ProgressID) || !validUUID(record.BookID) || !validUUID(record.AnalysisRunID) || !validUUID(record.CorpusID) {
		return ErrNotFound
	}
	if record.RankingStep < 1 || record.RankingStep > 4 {
		return fmt.Errorf("record study review context: ranking step %d is not 1-4", record.RankingStep)
	}
	reason, ok := domain.ParseFluencyReason(string(record.Reason))
	if !ok || reason.Agreement() != record.Agreement {
		return fmt.Errorf("record study review context: reason %q does not give agreement %q", record.Reason, record.Agreement)
	}
	targets := record.SentenceTranslationTargets
	if targets == nil {
		targets = []string{}
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return fmt.Errorf("encode review context targets: %w", err)
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: record.ProgressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	_, err = q.InsertStudyReviewContext(ctx, sqlcgen.InsertStudyReviewContextParams{
		Owner: owner, Progress: record.ProgressID, Agreement: string(record.Agreement), Reason: string(record.Reason),
		Book: record.BookID, AnalysisRun: record.AnalysisRunID, Corpus: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss, SentenceTranslation: record.SentenceTranslation,
		SentenceTranslationTargets: encoded,
		CitedSenseIds:              nonNilStrings(record.Cited.SenseIDs), CitedEntryIds: nonNilStrings(record.Cited.EntryIDs), DictionaryPin: record.Cited.DictionaryPin,
		FormSurface: record.Form.Surface, FormFeatures: record.Form.Features, FormSplit: record.Form.Split,
		RankingStep: record.RankingStep, SeededFromFluencyContextID: nullableUUIDArg(record.SeededFromFluencyContextID),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrReviewContextNotStored
	}
	if err != nil {
		return fmt.Errorf("record study review context: %w", err)
	}
	return nil
}
