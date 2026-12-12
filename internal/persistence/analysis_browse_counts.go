package persistence

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
)

// BrowseCountAnalysis is the current analysis a queued Browse count rebuild
// builds from: its Source material, run, Corpus and language.
type BrowseCountAnalysis struct {
	SourceMaterialID string
	AnalysisRunID    string
	CorpusID         string
	Language         string
}

// BrowseCountRebuildTarget names one Book whose Browse candidate counts are not
// ready for its current analysis at the Browse count builder version.
type BrowseCountRebuildTarget struct {
	OwnerID       string
	BookID        string
	AnalysisRunID string
}

// LoadBrowseCountAnalysisTx reads the current analysis a queued Browse count
// rebuild builds from. A run that is no longer current has no row, and the
// caller treats that as an obsolete projection (ADR 0087).
func (s *PostgresStore) LoadBrowseCountAnalysisTx(ctx context.Context, tx pgx.Tx, owner, book, run string) (BrowseCountAnalysis, error) {
	row, err := sqlcgen.New(tx).LoadBrowseCountAnalysis(ctx, sqlcgen.LoadBrowseCountAnalysisParams{
		OwnerID: owner, BookID: book, AnalysisRunID: run,
	})
	if err != nil {
		return BrowseCountAnalysis{}, fmt.Errorf("load current analysis for Browse rebuild: %w", err)
	}
	return BrowseCountAnalysis{
		SourceMaterialID: row.SourceMaterialID,
		AnalysisRunID:    row.AnalysisRunID,
		CorpusID:         row.CorpusID,
		Language:         row.Language,
	}, nil
}

// BrowseCountIdentityIsCurrentTx reports whether the analysis a rebuild scanned
// is still the Book's current analysis. A rebuild publishes in the transaction
// that built the counts and rolls back when this is false, so a new analysis is
// never overwritten by a rebuild that raced it (ADR 0087).
func (s *PostgresStore) BrowseCountIdentityIsCurrentTx(ctx context.Context, tx pgx.Tx, owner, book, run, corpus string) (bool, error) {
	current, err := sqlcgen.New(tx).BrowseCountIdentityIsCurrent(ctx, sqlcgen.BrowseCountIdentityIsCurrentParams{
		OwnerID: owner, BookID: book, AnalysisRunID: run, CorpusID: corpus,
	})
	if err != nil {
		return false, fmt.Errorf("verify Browse rebuild identity: %w", err)
	}
	return current, nil
}

// ListBrowseCountRebuildTargetsTx lists the Books whose Browse candidate counts
// are not ready for their current analysis at the builder version, so
// reconciliation queues one rebuild for each.
func (s *PostgresStore) ListBrowseCountRebuildTargetsTx(ctx context.Context, tx pgx.Tx) ([]BrowseCountRebuildTarget, error) {
	rows, err := sqlcgen.New(tx).ListBrowseCountRebuildTargets(ctx, vocabularyBrowseCountBuilderVersion)
	if err != nil {
		return nil, fmt.Errorf("find Books missing ready Browse counts: %w", err)
	}
	targets := make([]BrowseCountRebuildTarget, len(rows))
	for i, row := range rows {
		targets[i] = BrowseCountRebuildTarget{OwnerID: row.OwnerID, BookID: row.BookID, AnalysisRunID: row.AnalysisRunID}
	}
	return targets, nil
}

// BrowseCountCurrentRunTx reads the current analysis run of a Book. A Book
// without a current analysis returns pgx.ErrNoRows, so the caller queues
// nothing.
func (s *PostgresStore) BrowseCountCurrentRunTx(ctx context.Context, tx pgx.Tx, owner, book string) (string, error) {
	run, err := sqlcgen.New(tx).BrowseCountCurrentRun(ctx, sqlcgen.BrowseCountCurrentRunParams{
		OwnerID: owner, BookID: book,
	})
	if err != nil {
		return "", fmt.Errorf("load current analysis for Browse rebuild: %w", err)
	}
	return run, nil
}

// BrowseCountsAreReadyTx reports whether a Book's current analysis has a ready
// Browse count projection at the builder version.
func (s *PostgresStore) BrowseCountsAreReadyTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error) {
	ready, err := sqlcgen.New(tx).BrowseCountsAreReady(ctx, sqlcgen.BrowseCountsAreReadyParams{
		BuilderVersion: vocabularyBrowseCountBuilderVersion, OwnerID: owner, BookID: book,
	})
	if err != nil {
		return false, fmt.Errorf("check Browse rebuild readiness: %w", err)
	}
	return ready, nil
}

// BrowseCountIdiomCountsAreReadyTx reports whether a Book's Idiom candidate
// counts are ready for its current analysis at the Idiom count builder version.
func (s *PostgresStore) BrowseCountIdiomCountsAreReadyTx(ctx context.Context, tx pgx.Tx, owner, book string) (bool, error) {
	ready, err := sqlcgen.New(tx).BrowseCountIdiomCountsAreReady(ctx, sqlcgen.BrowseCountIdiomCountsAreReadyParams{
		BuilderVersion: IdiomCountBuilderVersion, OwnerID: owner, BookID: book,
	})
	if err != nil {
		return false, fmt.Errorf("check Idiom count readiness: %w", err)
	}
	return ready, nil
}
