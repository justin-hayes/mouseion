package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ErrClassicalConversionChanged reports that the published source or analysis
// changed between the evidence comparison and the conversion write. Nothing is
// rewritten; the next startup retries against the new evidence.
var ErrClassicalConversionChanged = errors.New("persistence: classical conversion evidence changed")

// ConvertLegacyClassicalSource rewrites one pre-upgrade Book's source material
// from the whole work file to its Reading unit's own text. It keeps the source
// row and its historical revisions, adds the unit as a new content revision and
// snapshot, sets the source identifier to the permanent Reading-unit key, and,
// when a published run exists, re-points that run at the new evidence. A
// matching published analysis also records the prepared-definition row without
// creating another run.
//
// "Discarding the whole-file content" means the source's current content is the
// unit: every current read resolves the new revision. Historical revisions stay
// immutable because a frozen current-reading snapshot or completed Reading can
// still name them as evidence.
//
// A differing-evidence conversion, an unpublished source with no analysis run,
// and a withdrawn Reading unit all complete the same source-identity rewrite
// without a prepared-definition record. The Book is no longer legacy: a
// differing or unpublished Book keeps its ordinary preparation or Analysis
// update offer, and a withdrawn Book behaves like any other withdrawn
// definition.
func (s *PostgresStore) ConvertLegacyClassicalSource(ctx context.Context, conversion domain.ClassicalSourceConversion) (bool, error) {
	if err := validateClassicalSourceConversion(conversion); err != nil {
		return false, err
	}
	converted := false
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		converted, err = s.convertLegacyClassicalSourceTx(ctx, tx, conversion)
		return err
	})
	if err != nil {
		return false, err
	}
	return converted, nil
}

// convertLegacyClassicalSourceTx holds every read and write in one transaction.
// A retry that finds the source already keyed by the Reading unit changes
// nothing.
func (s *PostgresStore) convertLegacyClassicalSourceTx(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) (bool, error) {
	identifier, revisionID, snapshotID, err := lockConvertedSource(ctx, tx, conversion)
	if err != nil {
		return false, err
	}
	if identifier == conversion.ReadingUnitKey {
		return false, nil
	}
	if revisionID != conversion.ExpectedContentRevisionID || snapshotID != conversion.ExpectedSnapshotID {
		return false, ErrClassicalConversionChanged
	}
	if err := verifyPublishedConversionRunIfPresent(ctx, tx, conversion); err != nil {
		return false, err
	}
	newRevisionID, err := s.writeConversionRevision(ctx, tx, conversion)
	if err != nil {
		return false, err
	}
	if _, err := tx.Exec(ctx, `UPDATE source_materials
		SET source_identifier = $3, current_content_revision_id = $4
		WHERE owner_id = $1 AND id = $2`,
		conversion.OwnerID, conversion.SourceMaterialID, conversion.ReadingUnitKey, newRevisionID); err != nil {
		return false, fmt.Errorf("rewrite converted source identity: %w", err)
	}
	newSnapshotID, err := writeConversionSnapshot(ctx, tx, conversion, newRevisionID)
	if err != nil {
		return false, err
	}
	if err := repointConvertedAnalysisRun(ctx, tx, conversion, newRevisionID, newSnapshotID); err != nil {
		return false, err
	}
	if !conversionRecordsPreparedDefinition(conversion) {
		return true, nil
	}
	if err := recordConvertedPreparedDefinition(ctx, tx, conversion); err != nil {
		return false, err
	}
	return true, nil
}

// verifyPublishedConversionRunIfPresent refuses changed evidence only when a
// published run must be re-pointed. A source with no published analysis has no
// run to verify.
func verifyPublishedConversionRunIfPresent(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) error {
	if conversion.AnalysisRunID == "" {
		return nil
	}
	return verifyPublishedConversionRun(ctx, tx, conversion)
}

// repointConvertedAnalysisRun makes a published run name the converted
// evidence even when the publication differs, because every current-analysis
// read joins the source's current revision and snapshot to it. The run's corpus
// and learner evidence stay untouched. A source with no published analysis has
// no run to re-point.
func repointConvertedAnalysisRun(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion, revisionID, snapshotID string) error {
	if conversion.AnalysisRunID == "" {
		return nil
	}
	if err := tx.QueryRow(ctx, `UPDATE analysis_runs
		SET content_revision_id = $3, snapshot_id = $4, updated_at = now()
		WHERE owner_id = $1 AND id = $2
		RETURNING id::text`, conversion.OwnerID, conversion.AnalysisRunID, revisionID, snapshotID).Scan(new(string)); err != nil {
		return fmt.Errorf("re-point converted analysis run: %w", err)
	}
	return nil
}

// conversionRecordsPreparedDefinition reports whether the converted Book is
// prepared under its definition. A differing publication, a withdrawn unit and
// a source with no published analysis all keep that record absent, so the
// ordinary update or preparation offer stands.
func conversionRecordsPreparedDefinition(conversion domain.ClassicalSourceConversion) bool {
	return conversion.AnalysisRunID != "" && !conversion.EvidenceDiffers && !conversion.Withdrawn
}

// lockConvertedSource reads the source's current identity under a row lock.
func lockConvertedSource(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) (identifier, revisionID, snapshotID string, err error) {
	var revision, snapshot pgtype.Text
	err = tx.QueryRow(ctx, `
		SELECT source_identifier, current_content_revision_id::text, current_snapshot_id::text
		FROM source_materials
		WHERE owner_id = $1 AND id = $2
		FOR UPDATE`, conversion.OwnerID, conversion.SourceMaterialID).Scan(&identifier, &revision, &snapshot)
	if err != nil {
		return "", "", "", fmt.Errorf("lock classical conversion source: %w", err)
	}
	return identifier, revision.String, snapshot.String, nil
}

// verifyPublishedConversionRun confirms the run still publishes this Book's
// current source before its evidence is re-pointed.
func verifyPublishedConversionRun(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) error {
	var runID string
	err := tx.QueryRow(ctx, `
		SELECT analysis_run_id::text
		FROM book_current_analyses
		WHERE owner_id = $1 AND book_id = $2 AND source_material_id = $3
		FOR UPDATE`, conversion.OwnerID, conversion.BookID, conversion.SourceMaterialID).Scan(&runID)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrClassicalConversionChanged
	}
	if err != nil {
		return fmt.Errorf("lock converted published analysis: %w", err)
	}
	if runID != conversion.AnalysisRunID {
		return ErrClassicalConversionChanged
	}
	var state string
	if err := tx.QueryRow(ctx, `SELECT state FROM analysis_runs WHERE owner_id = $1 AND id = $2 FOR UPDATE`,
		conversion.OwnerID, conversion.AnalysisRunID).Scan(&state); err != nil {
		return fmt.Errorf("lock converted analysis run: %w", err)
	}
	lifecycle, err := domain.ParseJobLifecycleState(state)
	if err != nil {
		return fmt.Errorf("verify published conversion run: %w", err)
	}
	if lifecycle != domain.JobLifecycleCompleted {
		return ErrClassicalConversionChanged
	}
	return nil
}

// writeConversionRevision puts the unit-text bytes in the bucket before the
// transaction commits and reuses or inserts the content revision that
// references them, making it the source's current revision.
func (s *PostgresStore) writeConversionRevision(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) (string, error) {
	content := []byte(conversion.UnitText)
	objectKey, err := s.putSourceContent(ctx, content)
	if err != nil {
		return "", fmt.Errorf("write converted content revision: %w", err)
	}
	sum := sha256.Sum256(content)
	digest := "sha256:" + hex.EncodeToString(sum[:])
	q := sqlcgen.New(tx)
	revisionID, err := q.GetSourceContentRevisionByDigest(ctx, sqlcgen.GetSourceContentRevisionByDigestParams{
		OwnerID: conversion.OwnerID, SourceMaterialID: conversion.SourceMaterialID, ContentDigest: digest,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		revisionID, err = q.InsertSourceContentRevision(ctx, sqlcgen.InsertSourceContentRevisionParams{
			OwnerID: conversion.OwnerID, SourceMaterialID: conversion.SourceMaterialID,
			DigestVersion: 1, ContentDigest: digest, ContentObjectKey: nullableTextArg(objectKey), FullText: conversion.UnitText,
		})
	}
	if err != nil {
		return "", fmt.Errorf("write converted content revision: %w", err)
	}
	if err := q.SetCurrentContentRevision(ctx, sqlcgen.SetCurrentContentRevisionParams{
		OwnerID: conversion.OwnerID, ID: conversion.SourceMaterialID, CurrentContentRevisionID: uuidArg(revisionID),
	}); err != nil {
		return "", fmt.Errorf("set converted content revision: %w", err)
	}
	return revisionID, nil
}

// writeConversionSnapshot writes the single-unit snapshot that carries the
// converted revision and makes it current.
func writeConversionSnapshot(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion, revisionID string) (string, error) {
	q := sqlcgen.New(tx)
	var existing string
	err := tx.QueryRow(ctx, `
		SELECT snapshot_id::text
		FROM source_material_unit_snapshots
		WHERE owner_id = $1 AND source_material_id = $2 AND content_revision_id = $3 AND schema_version = 1`,
		conversion.OwnerID, conversion.SourceMaterialID, revisionID).Scan(&existing)
	switch {
	case err == nil:
	case errors.Is(err, pgx.ErrNoRows):
		existing, err = q.InsertSourceMaterialUnitSnapshot(ctx, sqlcgen.InsertSourceMaterialUnitSnapshotParams{
			OwnerID: conversion.OwnerID, SourceMaterialID: conversion.SourceMaterialID,
			ContentRevisionID: revisionID, SchemaVersion: domain.ExtractedUnitsSchemaVersionV1,
			StructureConventionSet: pgtype.Text{},
		})
		if err != nil {
			return "", fmt.Errorf("write converted source snapshot: %w", err)
		}
		if err := insertConvertedUnit(ctx, tx, conversion, existing); err != nil {
			return "", err
		}
	default:
		return "", fmt.Errorf("find converted source snapshot: %w", err)
	}
	if err := q.SetCurrentSnapshot(ctx, sqlcgen.SetCurrentSnapshotParams{
		OwnerID: conversion.OwnerID, ID: conversion.SourceMaterialID, CurrentSnapshotID: uuidArg(existing),
	}); err != nil {
		return "", fmt.Errorf("set converted source snapshot: %w", err)
	}
	return existing, nil
}

// insertConvertedUnit writes the one unit the converted snapshot carries.
func insertConvertedUnit(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion, snapshotID string) error {
	length := int64(len([]rune(conversion.UnitText)))
	properties := []byte("[]")
	navigationLabels := []byte("[]")
	landmarkTypes := []byte("[]")
	err := sqlcgen.New(tx).InsertSourceMaterialUnit(ctx, sqlcgen.InsertSourceMaterialUnitParams{
		OwnerID: conversion.OwnerID, SourceMaterialID: conversion.SourceMaterialID, SnapshotID: snapshotID,
		UnitID: conversion.UnitID, UnitOrder: 0, SpineIndex: 0,
		Title: conversion.UnitTitle, TitleSource: domain.UnitTitleManifestID,
		Text: conversion.UnitText, StartOffset: 0, EndOffset: length,
		PackagePath: conversion.SourceFileName, ManifestID: conversion.ReadingUnitKey,
		SourceHref: conversion.SourceFileName, ResolvedHref: conversion.SourceFileName,
		MediaType: domain.ImportedSourceMediaType, Properties: properties, Linear: true,
		NavigationLabels: navigationLabels, LandmarkTypes: landmarkTypes,
	})
	if err != nil {
		return fmt.Errorf("write converted source unit: %w", err)
	}
	return nil
}

// recordConvertedPreparedDefinition makes the Book prepared under the current
// definition revision without a new analysis run.
func recordConvertedPreparedDefinition(ctx context.Context, tx pgx.Tx, conversion domain.ClassicalSourceConversion) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO classical_prepared_definitions(
			owner_id, book_id, reading_unit_key, definition_revision,
			source_file_sha256, interpretation_version, analysis_run_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (owner_id, book_id) DO UPDATE SET
			reading_unit_key = EXCLUDED.reading_unit_key,
			definition_revision = EXCLUDED.definition_revision,
			source_file_sha256 = EXCLUDED.source_file_sha256,
			interpretation_version = EXCLUDED.interpretation_version,
			analysis_run_id = EXCLUDED.analysis_run_id,
			prepared_at = now()`,
		conversion.OwnerID, conversion.BookID, conversion.ReadingUnitKey, conversion.DefinitionRevision,
		conversion.SourceFileSHA256, conversion.InterpretationVersion, conversion.AnalysisRunID)
	if err != nil {
		return fmt.Errorf("record converted prepared definition: %w", err)
	}
	return nil
}

// validateClassicalSourceConversion refuses an incomplete conversion before the
// transaction starts.
func validateClassicalSourceConversion(conversion domain.ClassicalSourceConversion) error {
	switch {
	case conversion.OwnerID == "":
		return errors.New("persistence: classical conversion owner is required")
	case conversion.BookID == "":
		return errors.New("persistence: classical conversion Book is required")
	case conversion.SourceMaterialID == "":
		return errors.New("persistence: classical conversion source is required")
	case conversion.ReadingUnitKey == "":
		return errors.New("persistence: classical conversion Reading unit is required")
	case conversion.UnitID == "":
		return errors.New("persistence: classical conversion unit is required")
	case conversion.UnitText == "":
		return errors.New("persistence: classical conversion text is required")
	case conversion.DefinitionRevision <= 0:
		return errors.New("persistence: classical conversion revision must be positive")
	case len(conversion.SourceFileSHA256) != 64:
		return errors.New("persistence: classical conversion source SHA-256 is invalid")
	case conversion.InterpretationVersion == "":
		return errors.New("persistence: classical conversion interpretation version is required")
	case conversion.ExpectedContentRevisionID == "" || conversion.ExpectedSnapshotID == "":
		return errors.New("persistence: classical conversion expected evidence is required")
	}
	return nil
}

// ListPublishedClassicalSentences returns the sentence text and citations a
// published run stores for one corpus, in sentence order.
func (s *PostgresStore) ListPublishedClassicalSentences(ctx context.Context, ownerID, analysisRunID, corpusID string) ([]domain.ClassicalPublishedSentence, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sentence_text, citations
		FROM corpus_sentences
		WHERE owner_id = $1 AND analysis_run_id = $2 AND corpus_id = $3
		ORDER BY sentence_ordinal`, ownerID, analysisRunID, corpusID)
	if err != nil {
		return nil, fmt.Errorf("load published conversion sentences: %w", err)
	}
	defer rows.Close()
	sentences := []domain.ClassicalPublishedSentence{}
	for rows.Next() {
		var sentence domain.ClassicalPublishedSentence
		if err := rows.Scan(&sentence.Text, &sentence.Citations); err != nil {
			return nil, fmt.Errorf("read published conversion sentence: %w", err)
		}
		sentences = append(sentences, sentence)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read published conversion sentences: %w", err)
	}
	return sentences, nil
}

// ListPublishedClassicalTokens returns the token evidence a published run
// stores for one corpus, in sentence then token order.
func (s *PostgresStore) ListPublishedClassicalTokens(ctx context.Context, ownerID, analysisRunID, corpusID string) ([]domain.ClassicalPublishedToken, error) {
	rows, err := s.pool.Query(ctx, `
		SELECT sentence_ordinal, token_ordinal, surface, raw_lemma, canonical_lemma,
		       upos, headword, lexical_discriminator
		FROM corpus_tokens
		WHERE owner_id = $1 AND analysis_run_id = $2 AND corpus_id = $3
		ORDER BY sentence_ordinal, token_ordinal`, ownerID, analysisRunID, corpusID)
	if err != nil {
		return nil, fmt.Errorf("load published conversion tokens: %w", err)
	}
	defer rows.Close()
	tokens := []domain.ClassicalPublishedToken{}
	for rows.Next() {
		var token domain.ClassicalPublishedToken
		if err := rows.Scan(&token.SentenceOrdinal, &token.Ordinal, &token.Surface, &token.RawLemma,
			&token.CanonicalLemma, &token.UPOS, &token.Headword, &token.LexicalDiscriminator); err != nil {
			return nil, fmt.Errorf("read published conversion token: %w", err)
		}
		tokens = append(tokens, token)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("read published conversion tokens: %w", err)
	}
	return tokens, nil
}
