package analysis

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/classical"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/selection"
)

// GreekImportStore is the persistence the Greek import writes through.
type GreekImportStore interface {
	corpusWriteStore
	publicationCarryOverStore
	classicalGenerationEligibilityStore
	PutImportedSourceMaterial(ctx context.Context, v domain.SourceMaterial, units domain.ExtractedUnits, bookID string) (domain.SourceMaterial, error)
	WriteImportedAnalysis(ctx context.Context, in persistence.ImportedAnalysisWrite, steps persistence.ImportedAnalysisSteps) (persistence.ImportedAnalysisResult, error)
}

// GreekImportWriter persists an imported classical analysis as an ordinary
// analysis run and publishes it. It never calls the NLP service and never
// enqueues a River job.
type GreekImportWriter struct {
	store GreekImportStore
	// clock stamps the Study planner trigger the publication queues.
	clock func() time.Time
}

// NewGreekImportWriter returns a writer over the store whose publications stamp
// their Study planner trigger with clock: the server passes the wall clock, and
// a test may fix it.
func NewGreekImportWriter(store GreekImportStore, clock func() time.Time) *GreekImportWriter {
	return &GreekImportWriter{store: store, clock: clock}
}

// WriteImportedAnalysis stores the imported source material and its analysis and
// publishes it. A repeat with the same pin and interpretation version finds the
// existing run and changes nothing.
func (w *GreekImportWriter) WriteImportedAnalysis(ctx context.Context, in ancientgreek.ImportWriteRequest) (ancientgreek.ImportWriteResult, error) {
	if w == nil || w.store == nil {
		return ancientgreek.ImportWriteResult{}, errors.New("analysis: Greek import writer store is required")
	}
	stored, err := w.store.PutImportedSourceMaterial(ctx, importedSourceMaterial(in), importedUnits(in), in.BookID)
	if err != nil {
		return ancientgreek.ImportWriteResult{}, fmt.Errorf("store imported source material: %w", err)
	}
	var args JobArgs
	var analyzed snapshotAnalysis
	write := persistence.ImportedAnalysisWrite{
		OwnerID:           in.OwnerID,
		BookID:            in.BookID,
		SourceMaterialID:  stored.ID,
		ContentRevisionID: stored.ContentRevisionID,
		ReadingUnitKey:    in.Definition.Key,
		AnalyzerName:      in.AnalyzerName,
		AnalyzerVersion:   in.AnalyzerVersion,
		ConfigIdentity:    in.ConfigIdentity,
		SyntaxState:       string(in.SyntaxState),
		NativeTagScheme:   in.NativeTagScheme,
	}
	steps := persistence.ImportedAnalysisSteps{
		WriteCorpus: func(ctx context.Context, tx pgx.Tx, run persistence.ImportedRun) (string, error) {
			args = JobArgs{OwnerID: in.OwnerID, SourceMaterialID: run.SourceMaterialID, RunID: run.RunID, Language: in.Definition.Language}
			var err error
			analyzed, err = importedAnalysis(in, args)
			if err != nil {
				return "", err
			}
			return writeImportedCorpus(ctx, w, tx, in, args, analyzed)
		},
		Publish: func(ctx context.Context, tx pgx.Tx, run persistence.ImportedRun) error {
			return publishImportedRun(ctx, w.store, w.store, tx, in, args, run.BookID, w.clock)
		},
	}
	written, err := w.store.WriteImportedAnalysis(ctx, write, steps)
	if err != nil {
		return ancientgreek.ImportWriteResult{}, err
	}
	return ancientgreek.ImportWriteResult{RunID: written.RunID, Reimported: written.Reimported}, nil
}

// writeImportedCorpus writes the corpus, its sentences and tokens in the
// import's transaction and returns the corpus id.
func writeImportedCorpus(ctx context.Context, writer *GreekImportWriter, tx pgx.Tx, in ancientgreek.ImportWriteRequest, args JobArgs, analyzed snapshotAnalysis) (string, error) {
	store := writer.store
	if err := store.InsertCorpusArtifactTx(ctx, tx, analyzed.artifact); err != nil {
		return "", err
	}
	if err := store.UpsertSharedLemmasTx(ctx, tx, analyzed.lemmas); err != nil {
		return "", err
	}
	corpusID, err := store.InsertCompletedCorpusTx(ctx, tx, persistence.CompletedCorpus{
		OwnerID:              args.OwnerID,
		SourceMaterialID:     args.SourceMaterialID,
		ArtifactHash:         analyzed.artifact.ContentHash,
		AnalysisRunID:        args.RunID,
		AnalyzableTokenCount: analyzed.statistics.AnalyzableTokenCount,
		DistinctLemmaCount:   analyzed.statistics.DistinctLemmaCount,
		TextProfile:          *analyzed.statistics.TextProfile,
	})
	if err != nil {
		return "", err
	}
	target := persistence.CorpusWriteTarget{
		OwnerID: in.OwnerID, AnalysisRunID: args.RunID, CorpusID: corpusID, Language: analyzed.result.Language,
	}
	if err := persistNormalizedCorpus(ctx, store, tx, target, analyzed.result); err != nil {
		return "", err
	}
	return corpusID, nil
}

// publishImportedRun builds the Construction occurrences and publishes the run.
func publishImportedRun(ctx context.Context, store publicationCarryOverStore, generationStore classicalGenerationEligibilityStore, tx pgx.Tx, in ancientgreek.ImportWriteRequest, args JobArgs, bookID string, now func() time.Time) error {
	// The Construction occurrences are built in the same transaction, before the
	// run publishes, so a published native_agdt run always has its current
	// marker and a failed build publishes nothing (ADR 0123).
	// Only Ancient Greek has Construction detectors; Latin Constructions fail
	// closed (ADR 0132), so a Latin run builds none.
	if in.Definition.Language == classical.Language {
		if err := persistence.BuildConstructionOccurrencesTx(ctx, tx, in.OwnerID, args.RunID); err != nil {
			return fmt.Errorf("build construction occurrences: %w", err)
		}
	}
	return publishEligibleAnalysis(ctx, store, generationStore, tx, args, bookID, in.RiverJobID, now)
}

// importedSourceMaterial builds the source-material row for an import. Only
// the Reading unit's text is stored, keyed by the permanent Reading-unit key;
// the whole work file stays in the installation-wide source store.
func importedSourceMaterial(in ancientgreek.ImportWriteRequest) domain.SourceMaterial {
	return domain.SourceMaterial{
		OwnerID:          in.OwnerID,
		Language:         in.Definition.Language,
		SourceIdentifier: in.Definition.Key,
		Title:            in.Definition.WorkTitle,
		MediaType:        ancientgreek.SourceMediaType,
		Content:          in.SourceBytes,
		FullText:         in.FullText,
	}
}

// importedUnits builds the single unit that carries the whole imported Reading
// unit. Its identity is the classical unit id the corpus sentences reference.
func importedUnits(in ancientgreek.ImportWriteRequest) domain.ExtractedUnits {
	return domain.ExtractedUnits{
		// Imported classical text records no EPUB markup structure. Keep the
		// historical text-only contract; v2 describes EPUB role spans.
		SchemaVersion: domain.ExtractedUnitsSchemaVersionV1,
		Units: []domain.ExtractedUnit{{
			ID:               in.UnitID,
			Order:            0,
			SpineIndex:       0,
			Title:            in.UnitTitle,
			TitleSource:      domain.UnitTitleManifestID,
			Text:             in.FullText,
			StartOffset:      0,
			EndOffset:        uint64(len([]rune(in.FullText))),
			PackagePath:      in.Definition.SourceFileName,
			ManifestID:       in.Definition.Key,
			SourceHref:       in.Definition.SourceFileName,
			ResolvedHref:     in.Definition.SourceFileName,
			MediaType:        ancientgreek.SourceMediaType,
			Linear:           true,
			Properties:       []string{},
			NavigationLabels: []string{},
			LandmarkTypes:    []string{},
		}},
	}
}

// importedAnalysis derives the artifact identity, shared lemmas and statistics
// from the source-neutral result.
func importedAnalysis(in ancientgreek.ImportWriteRequest, args JobArgs) (snapshotAnalysis, error) {
	artifactHash := normalizedArtifactHash(importedContentHash(in), "", "", args.AnalyzerName, args.AnalyzerVersion, in.ConfigIdentity, in.Result)
	lemmas, err := aggregateLemmas(artifactHash, in.Result)
	if err != nil {
		return snapshotAnalysis{}, fmt.Errorf("aggregate imported lemmas: %w", err)
	}
	return snapshotAnalysis{
		result:     in.Result,
		lemmas:     lemmas,
		statistics: selection.AnalyzableStatistics(in.Result, selection.DefaultConfig("")),
		artifact: domain.NormalizedArtifact{
			ContentHash:          artifactHash,
			Language:             in.Result.Language,
			SchemaVersion:        in.Result.SchemaVersion,
			NormalizationProfile: in.Result.NormalizationProfile.Name,
			NormalizationVersion: in.Result.NormalizationProfile.Version,
			AnalyzerName:         in.Result.Analysis.AnalyzerName,
			AnalyzerVersion:      in.Result.Analysis.AnalyzerVersion,
		},
	}, nil
}

// importedContentHash is the source bytes' digest, the artifact identity's
// content component.
func importedContentHash(in ancientgreek.ImportWriteRequest) string {
	sum := sha256.Sum256(in.SourceBytes)
	return "sha256:" + hex.EncodeToString(sum[:])
}
