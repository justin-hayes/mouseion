package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// PublishedAnalysis is one Book's published EPUB analysis with the pipeline
// identity its artifact recorded and the learner decisions made on it.
type PublishedAnalysis struct {
	SourceID, Language, RunID     string
	SnapshotID, ContentRevisionID string
	Identity                      domain.AnalysisPipelineIdentity
	Corrections, Exclusions       int
}

// ClassicalAnalysisUpdateCandidate is one imported classical Book's current
// Reading unit beside its prepared definition. A nil prepared field means the
// Book has no prepared-definition record.
type ClassicalAnalysisUpdateCandidate struct {
	SourceID, RunID               string
	InterpretationVersion         string
	SourceFileSHA256              string
	Revision                      int
	PreparedRevision              *int
	PreparedSourceFileSHA256      *string
	PreparedInterpretationVersion *string
	Corrections, Exclusions       int
}

// ListPublishedAnalysisUpdates reads the published EPUB analyses of the owner's
// sources an Analysis update offer asked about. The normalization identity comes
// from the artifact, so runs created before ADR 0107 are judged without a
// backfill.
func (s *PostgresStore) ListPublishedAnalysisUpdates(ctx context.Context, owner string, sourceIDs []string) ([]PublishedAnalysis, error) {
	rows, err := s.queries().ListPublishedAnalysisUpdates(ctx, sqlcgen.ListPublishedAnalysisUpdatesParams{
		OwnerID: owner, SourceIds: sourceIDs,
	})
	if err != nil {
		return nil, fmt.Errorf("load published analysis identities: %w", err)
	}
	published := make([]PublishedAnalysis, len(rows))
	for i, row := range rows {
		published[i] = publishedAnalysisFromRow(row)
	}
	return published, nil
}

// GetPublishedAnalysisUpdateTx reads one Book's published EPUB analysis inside
// the caller's transaction, so a confirmed update revalidates under the analysis
// lock. It returns pgx.ErrNoRows when the published analysis is no longer
// current.
func (s *PostgresStore) GetPublishedAnalysisUpdateTx(ctx context.Context, tx pgx.Tx, owner, book, source string) (PublishedAnalysis, error) {
	row, err := sqlcgen.New(tx).GetPublishedAnalysisUpdate(ctx, sqlcgen.GetPublishedAnalysisUpdateParams{
		OwnerID: owner, BookID: book, SourceMaterialID: source,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return PublishedAnalysis{}, err
	}
	if err != nil {
		return PublishedAnalysis{}, fmt.Errorf("load published analysis for update: %w", err)
	}
	return PublishedAnalysis{
		SourceID:          row.SourceMaterialID,
		Language:          row.Language,
		RunID:             row.AnalysisRunID,
		SnapshotID:        row.SnapshotID,
		ContentRevisionID: row.ContentRevisionID,
		Identity: domain.AnalysisPipelineIdentity{
			AnalyzerName:         row.AnalyzerName,
			AnalyzerVersion:      row.AnalyzerVersion,
			ConfigIdentity:       row.ConfigIdentity,
			NormalizationProfile: row.NormalizationProfile,
			NormalizationVersion: row.NormalizationVersion,
		},
		Corrections: int(row.Count),
		Exclusions:  int(row.Count_2),
	}, nil
}

func publishedAnalysisFromRow(row sqlcgen.ListPublishedAnalysisUpdatesRow) PublishedAnalysis {
	return PublishedAnalysis{
		SourceID:          row.SourceMaterialID,
		Language:          row.Language,
		RunID:             row.AnalysisRunID,
		SnapshotID:        row.SnapshotID,
		ContentRevisionID: row.ContentRevisionID,
		Identity: domain.AnalysisPipelineIdentity{
			AnalyzerName:         row.AnalyzerName,
			AnalyzerVersion:      row.AnalyzerVersion,
			ConfigIdentity:       row.ConfigIdentity,
			NormalizationProfile: row.NormalizationProfile,
			NormalizationVersion: row.NormalizationVersion,
		},
		Corrections: int(row.Count),
		Exclusions:  int(row.Count_2),
	}
}

// ListClassicalAnalysisUpdates reads the imported classical Books among the
// owner's sources, each with the Reading unit its prepared definition was made
// from. The prepared record is optional: a Book without one is offered an
// update.
func (s *PostgresStore) ListClassicalAnalysisUpdates(ctx context.Context, owner string, sourceIDs []string, mediaType string) ([]ClassicalAnalysisUpdateCandidate, error) {
	rows, err := s.queries().ListClassicalAnalysisUpdates(ctx, sqlcgen.ListClassicalAnalysisUpdatesParams{
		OwnerID: owner, SourceIds: sourceIDs, MediaType: mediaType,
	})
	if err != nil {
		return nil, fmt.Errorf("load classical analysis update identities: %w", err)
	}
	candidates := make([]ClassicalAnalysisUpdateCandidate, len(rows))
	for i, row := range rows {
		candidate := ClassicalAnalysisUpdateCandidate{
			SourceID:              row.SourceMaterialID,
			RunID:                 row.AnalysisRunID,
			InterpretationVersion: row.InterpretationVersion,
			SourceFileSHA256:      row.SourceFileSha256,
			Revision:              row.Revision,
			Corrections:           int(row.Count),
			Exclusions:            int(row.Count_2),
		}
		if row.DefinitionRevision.Valid {
			value := int(row.DefinitionRevision.Int32)
			candidate.PreparedRevision = &value
		}
		if row.SourceFileSha256_2.Valid {
			value := row.SourceFileSha256_2.String
			candidate.PreparedSourceFileSHA256 = &value
		}
		if row.InterpretationVersion_2.Valid {
			value := row.InterpretationVersion_2.String
			candidate.PreparedInterpretationVersion = &value
		}
		candidates[i] = candidate
	}
	return candidates, nil
}

// CompletedAnalysisRunMatchesTx reports whether a completed run's artifact
// records the target normalization identity. The Go-side parts are already in
// the run key.
func (s *PostgresStore) CompletedAnalysisRunMatchesTx(ctx context.Context, tx pgx.Tx, owner, runID string, target domain.AnalysisPipelineIdentity) (bool, error) {
	matches, err := sqlcgen.New(tx).CompletedAnalysisRunMatches(ctx, sqlcgen.CompletedAnalysisRunMatchesParams{
		OwnerID:              owner,
		RunID:                runID,
		NormalizationProfile: target.NormalizationProfile,
		NormalizationVersion: target.NormalizationVersion,
	})
	if err != nil {
		return false, fmt.Errorf("compare completed analysis identity: %w", err)
	}
	return matches, nil
}

// LockOwnerAnalysisTx serializes Analysis submissions and updates for one
// learner on the caller's transaction, so a confirmation revalidates against
// the analysis a concurrent update left behind (ADR 0010).
func (s *PostgresStore) LockOwnerAnalysisTx(ctx context.Context, tx pgx.Tx, owner string) error {
	return sqlcgen.New(tx).LockOwnerAnalysis(ctx, owner)
}
