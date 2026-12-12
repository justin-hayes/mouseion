package persistence

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

func validClassicalSourceConversion() domain.ClassicalSourceConversion {
	return domain.ClassicalSourceConversion{
		OwnerID:                   "owner",
		BookID:                    "book",
		SourceMaterialID:          "source",
		ReadingUnitKey:            "xenophon-anabasis-1",
		UnitID:                    "classical-unit-v1:xenophon-anabasis-1",
		UnitText:                  "λέγει",
		SourceFileName:            "anabasis.conllu",
		DefinitionRevision:        1,
		SourceFileSHA256:          "c51bba2df6e80e2eb8dd2543d00cf6d6e6b8c65cc9ed03c7d27176fed063eb61",
		InterpretationVersion:     "oga-agdt-upos/5",
		AnalysisRunID:             "run",
		ExpectedContentRevisionID: "revision",
		ExpectedSnapshotID:        "snapshot",
	}
}

func TestValidateClassicalSourceConversion(t *testing.T) {
	t.Run("complete conversion", func(t *testing.T) {
		require.NoError(t, validateClassicalSourceConversion(validClassicalSourceConversion()))
	})

	t.Run("source-only conversion has no analysis run", func(t *testing.T) {
		conversion := validClassicalSourceConversion()
		conversion.AnalysisRunID = ""
		require.NoError(t, validateClassicalSourceConversion(conversion))
	})

	t.Run("withdrawn conversion needs no analysis run", func(t *testing.T) {
		conversion := validClassicalSourceConversion()
		conversion.AnalysisRunID = ""
		conversion.Withdrawn = true
		require.NoError(t, validateClassicalSourceConversion(conversion))
	})

	tests := []struct {
		name    string
		mutate  func(*domain.ClassicalSourceConversion)
		message string
	}{
		{"owner", func(c *domain.ClassicalSourceConversion) { c.OwnerID = "" }, "owner is required"},
		{"Book", func(c *domain.ClassicalSourceConversion) { c.BookID = "" }, "Book is required"},
		{"source", func(c *domain.ClassicalSourceConversion) { c.SourceMaterialID = "" }, "source is required"},
		{"Reading unit", func(c *domain.ClassicalSourceConversion) { c.ReadingUnitKey = "" }, "Reading unit is required"},
		{"unit", func(c *domain.ClassicalSourceConversion) { c.UnitID = "" }, "unit is required"},
		{"text", func(c *domain.ClassicalSourceConversion) { c.UnitText = "" }, "text is required"},
		{"revision", func(c *domain.ClassicalSourceConversion) { c.DefinitionRevision = 0 }, "revision must be positive"},
		{"source SHA-256", func(c *domain.ClassicalSourceConversion) { c.SourceFileSHA256 = "short" }, "SHA-256 is invalid"},
		{"interpretation", func(c *domain.ClassicalSourceConversion) { c.InterpretationVersion = "" }, "interpretation version is required"},
		{"expected revision", func(c *domain.ClassicalSourceConversion) { c.ExpectedContentRevisionID = "" }, "expected evidence is required"},
		{"expected snapshot", func(c *domain.ClassicalSourceConversion) { c.ExpectedSnapshotID = "" }, "expected evidence is required"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			conversion := validClassicalSourceConversion()
			tt.mutate(&conversion)
			require.ErrorContains(t, validateClassicalSourceConversion(conversion), tt.message)
		})
	}
}

// conversionVerifyTx answers verifyPublishedConversionRun's two row locks: the
// published run and its run state.
type conversionVerifyTx struct {
	pgx.Tx
	runID string
	state string
	calls int
}

func (tx *conversionVerifyTx) QueryRow(context.Context, string, ...any) pgx.Row {
	tx.calls++
	if tx.calls == 1 {
		return stringScanRow{tx.runID}
	}
	return stringScanRow{tx.state}
}

// stringScanRow fills one string destination.
type stringScanRow struct{ value string }

func (r stringScanRow) Scan(dest ...any) error {
	target, ok := dest[0].(*string)
	if !ok {
		return errors.New("unexpected scan destination")
	}
	*target = r.value
	return nil
}

// TestVerifyPublishedConversionRunRejectsAnUnknownRunState pins #3805 at this
// read: a state the schema's check constraint cannot explain is reported with
// its value, not folded into the generic conflict.
func TestVerifyPublishedConversionRunRejectsAnUnknownRunState(t *testing.T) {
	t.Parallel()
	conversion := validClassicalSourceConversion()
	tx := &conversionVerifyTx{runID: conversion.AnalysisRunID, state: "interrupted"}

	err := verifyPublishedConversionRun(t.Context(), tx, conversion)
	require.Error(t, err)
	require.NotErrorIs(t, err, ErrClassicalConversionChanged)
	require.Contains(t, err.Error(), `"interrupted"`)
}
