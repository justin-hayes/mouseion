package persistence

import (
	"context"
	"errors"
	"testing"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const anchorUnitTestDigest = "0123456789abcdef0123456789abcdef"

func testPositionAnchoring(locators PositionAnchoringLocators) *positionAnchoring {
	return &positionAnchoring{
		owner:     "owner",
		current:   sqlcgen.GetBookCurrentAnalysisForLookupsRow{AnalysisRunID: "run", CorpusID: "corpus"},
		generated: map[string]bool{},
		spine: spineMapping{
			digest: anchorUnitTestDigest,
			sha256: "sha",
			slices: map[int]domain.LibraryFileTextRange{
				0: {SpineIndex: 0, StartOffset: 0, EndOffset: 5},
			},
		},
		text: domain.ChapterText{
			Analysed:        true,
			DocumentDigests: []string{anchorUnitTestDigest},
			Units:           []domain.ExtractedUnit{{ID: "unit", SpineIndex: 0}},
		},
		units:         map[string]unitAnchorText{"unit": {text: "abcdefghij"}},
		locators:      locators,
		generatedFile: generatedFileCache{sha256: "sha", reader: locators.ReadLibraryFile},
	}
}

func classicalAnchorReport(progress string) sqlcgen.ListBookReportsToAnchorRow {
	return sqlcgen.ListBookReportsToAnchorRow{ID: 1, DocumentDigest: anchorUnitTestDigest, Progress: progress}
}

func TestPositionAnchoringKeepsAClassicalReportAtUnitPrecisionWhenItCannotSlice(t *testing.T) {
	t.Parallel()
	locators := PositionAnchoringLocators{
		PlaceClassical: func([]byte, uint64, string, string, int64, []domain.SentenceSpan) (domain.PositionPlace, error) {
			return domain.PositionPlace{}, nil
		},
		ReadLibraryFile: func(context.Context, string) ([]byte, error) { return []byte("epub"), nil },
	}
	cases := []struct {
		name         string
		progress     string
		mutate       func(*positionAnchoring)
		wantAnchored bool
	}{
		{"the analysis is not one unit", "", func(a *positionAnchoring) { a.text.Units = nil }, false},
		{"the report names no spine file", "42", func(*positionAnchoring) {}, true},
		{"the spine file holds no unit text", "/body/DocFragment[2]/body/p[1]/text().0", func(*positionAnchoring) {}, true},
		{"the stored range lies outside the unit text", "/body/DocFragment[1]/body/p[1]/text().0", func(a *positionAnchoring) {
			a.spine.slices[0] = domain.LibraryFileTextRange{SpineIndex: 0, StartOffset: 0, EndOffset: 100}
		}, true},
		{"no classical locator", "/body/DocFragment[1]/body/p[1]/text().0", func(a *positionAnchoring) { a.locators.PlaceClassical = nil }, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			anchoring := testPositionAnchoring(locators)
			tc.mutate(anchoring)

			anchor, anchored, err := anchoring.anchorClassical(t.Context(), classicalAnchorReport(tc.progress))

			require.NoError(t, err)
			require.Equal(t, tc.wantAnchored, anchored)
			if !tc.wantAnchored {
				return
			}
			require.Equal(t, string(domain.PositionPrecisionUnit), anchor.Precision)
			require.Equal(t, "unit", anchor.Unit)
			require.False(t, anchor.UnitOffset.Valid, "no character was placed")
		})
	}
}

func TestPositionAnchoringReportsAClassicalFileReadFailure(t *testing.T) {
	t.Parallel()
	anchoring := testPositionAnchoring(PositionAnchoringLocators{
		PlaceClassical: func([]byte, uint64, string, string, int64, []domain.SentenceSpan) (domain.PositionPlace, error) {
			return domain.PositionPlace{}, nil
		},
		ReadLibraryFile: func(context.Context, string) ([]byte, error) { return nil, errors.New("disk on fire") },
	})

	_, anchored, err := anchoring.anchorClassical(t.Context(), classicalAnchorReport("/body/DocFragment[1]/body/p[1]/text().0"))

	require.False(t, anchored)
	require.ErrorContains(t, err, "read generated Library file sha")
	require.ErrorContains(t, err, "disk on fire")
}

func TestPositionAnchoringUsesAClassicalPlacement(t *testing.T) {
	t.Parallel()
	anchoring := testPositionAnchoring(PositionAnchoringLocators{
		PlaceClassical: func(_ []byte, spine uint64, _, sliceText string, sliceStart int64, _ []domain.SentenceSpan) (domain.PositionPlace, error) {
			require.Equal(t, uint64(0), spine)
			require.Equal(t, "abcde", sliceText)
			require.Zero(t, sliceStart)
			return domain.PositionPlace{Precision: domain.PositionPrecisionExact, Offset: 2, Ordinal: 4}, nil
		},
		ReadLibraryFile: func(context.Context, string) ([]byte, error) { return []byte("epub"), nil },
	})

	anchor, anchored, err := anchoring.anchorClassical(t.Context(), classicalAnchorReport("/body/DocFragment[1]/body/p[1]/text().2"))

	require.NoError(t, err)
	require.True(t, anchored)
	require.Equal(t, string(domain.PositionPrecisionExact), anchor.Precision)
	require.Equal(t, int64(2), anchor.UnitOffset.Int64)
	require.Equal(t, int64(4), anchor.SentenceOrdinal.Int64)
}

func TestPositionAnchoringReportsALocatorFailureForANonClassicalReport(t *testing.T) {
	t.Parallel()
	anchoring := testPositionAnchoring(PositionAnchoringLocators{
		Place: func([]byte, uint64, string, int, domain.MatchedConvention, string, []domain.SentenceSpan) (domain.PositionPlace, error) {
			return domain.PositionPlace{}, errors.New("cannot locate")
		},
	})
	anchoring.spine = spineMapping{}

	_, anchored, err := anchoring.anchor(context.Background(), classicalAnchorReport("/body/DocFragment[1]/body/p[1]/text().0"))

	require.False(t, anchored)
	require.ErrorContains(t, err, "locate position")
	require.ErrorContains(t, err, "cannot locate")
}

func TestPositionAnchoringPassesTheSnapshotsMatchedConvention(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name string
		row  sqlcgen.GetBookPositionAnchorSourceRow
		want domain.MatchedConvention
	}{
		{"a base snapshot", sqlcgen.GetBookPositionAnchorSourceRow{SchemaVersion: 2}, domain.MatchedConvention{}},
		{"a recorded producer convention", sqlcgen.GetBookPositionAnchorSourceRow{SchemaVersion: 2, MatchedConventionIdentity: "reclam", MatchedConventionVersion: 1}, domain.MatchedConvention{Identity: "reclam", Version: 1}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			var got domain.MatchedConvention
			anchoring := testPositionAnchoring(PositionAnchoringLocators{
				Place: func(_ []byte, _ uint64, _ string, _ int, matched domain.MatchedConvention, _ string, _ []domain.SentenceSpan) (domain.PositionPlace, error) {
					got = matched
					return domain.PositionPlace{}, nil
				},
			})
			anchoring.source = tc.row
			anchoring.spine = spineMapping{}

			_, anchored, err := anchoring.anchor(context.Background(), classicalAnchorReport("/body/DocFragment[1]/body/p[1]/text().0"))

			require.NoError(t, err)
			require.True(t, anchored)
			require.Equal(t, tc.want, got)
		})
	}
}
