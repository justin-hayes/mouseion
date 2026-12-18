package analysis

import (
	"encoding/json"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestDropDistributorSentencesDropsOverlappingSpansOnly(t *testing.T) {
	result := analyzer.Result{Sentences: []analyzer.Sentence{
		{Text: "preamble", Location: analyzer.SourceLocation{SourceDocumentID: "header", StartOffset: 0, EndOffset: 8}},
		{Text: "marker crossing", Location: analyzer.SourceLocation{SourceDocumentID: "header", StartOffset: 9, EndOffset: 25}},
		{Text: "book", Location: analyzer.SourceLocation{SourceDocumentID: "header", StartOffset: 26, EndOffset: 30}},
		{Text: "licence", Location: analyzer.SourceLocation{SourceDocumentID: "footer", StartOffset: 5, EndOffset: 15}},
		{Text: "after licence", Location: analyzer.SourceLocation{SourceDocumentID: "footer", StartOffset: 40, EndOffset: 50}},
		{Text: "other unit", Location: analyzer.SourceLocation{SourceDocumentID: "chapter", StartOffset: 0, EndOffset: 10}},
	}}
	dropDistributorSentences(&result, []epub.UnitTextRange{
		{UnitID: "header", StartOffset: 0, EndOffset: 24},
		{UnitID: "footer", StartOffset: 10, EndOffset: 40},
	})

	assert.Equal(t, []analyzer.Sentence{
		{Text: "book", Location: analyzer.SourceLocation{SourceDocumentID: "header", StartOffset: 26, EndOffset: 30}},
		{Text: "after licence", Location: analyzer.SourceLocation{SourceDocumentID: "footer", StartOffset: 40, EndOffset: 50}},
		{Text: "other unit", Location: analyzer.SourceLocation{SourceDocumentID: "chapter", StartOffset: 0, EndOffset: 10}},
	}, result.Sentences, "retained source locations are unchanged")
}

func TestSnapshotConfigIdentityForNamesEachSelectionRule(t *testing.T) {
	trimmed := epub.MainTextSelection{Distributor: epub.DistributorSelection{
		Recognised:    true,
		TrimmedRanges: []epub.UnitTextRange{{UnitID: "header", EndOffset: 10}},
	}}
	landmark := epub.MainTextSelection{Identified: true, LandmarkApplies: true}

	assert.Equal(t, snapshotConfigIdentity, snapshotConfigIdentityFor(epub.MainTextSelection{}))
	assert.Equal(t, snapshotConfigIdentity, snapshotConfigIdentityFor(epub.MainTextSelection{
		Distributor: epub.DistributorSelection{Recognised: true},
	}), "recognition without an exclusion is a no-op")
	assert.Equal(t, mainTextConfigIdentity, snapshotConfigIdentityFor(landmark))
	assert.Equal(t, distributorConfigIdentity, snapshotConfigIdentityFor(trimmed))
	both := trimmed
	both.Identified = true
	both.LandmarkApplies = true
	assert.Equal(t, mainTextDistributorConfigIdentity, snapshotConfigIdentityFor(both))
}

func TestSnapshotConfigIdentityForNamesConventionCompositions(t *testing.T) {
	convention := epub.MainTextSelection{
		Convention: epub.ConventionSelection{ExcludedUnitIDs: []string{"marked"}},
	}
	trimmed := epub.MainTextSelection{Distributor: epub.DistributorSelection{
		Recognised:    true,
		TrimmedRanges: []epub.UnitTextRange{{UnitID: "header", EndOffset: 10}},
	}}

	assert.Equal(t, conventionConfigIdentity, snapshotConfigIdentityFor(convention))
	assert.Equal(t, conventionConfigIdentity, snapshotConfigIdentityFor(epub.MainTextSelection{
		Convention:  convention.Convention,
		Distributor: epub.DistributorSelection{Recognised: true},
	}), "recognised Distributor text without an exclusion composes nothing")

	landmark := convention
	landmark.Identified = true
	landmark.LandmarkApplies = true
	assert.Equal(t, mainTextConventionConfigIdentity, snapshotConfigIdentityFor(landmark))

	conventionDistributor := convention
	conventionDistributor.Distributor = trimmed.Distributor
	assert.Equal(t, conventionDistributorConfigIdentity, snapshotConfigIdentityFor(conventionDistributor))

	all := conventionDistributor
	all.Identified = true
	all.LandmarkApplies = true
	assert.Equal(t, mainTextConventionDistributorConfigIdentity, snapshotConfigIdentityFor(all))
}

func TestScopeSnapshotUnitsHonoursTheRunIdentity(t *testing.T) {
	units := []snapshotUnit{{UnitID: "front"}, {UnitID: "book"}, {UnitID: "licence"}, {UnitID: "back"}}
	decision := epub.MainTextSelection{
		Identified:      true,
		BodyMatterStart: 1,
		BackMatterStart: 2,
		LandmarkApplies: true,
		SelectedUnitIDs: []string{"book"},
		Distributor: epub.DistributorSelection{
			Recognised:      true,
			ExcludedUnitIDs: []string{"back"},
			TrimmedRanges:   []epub.UnitTextRange{{UnitID: "book", EndOffset: 3}},
		},
	}

	selected, trims := scopeSnapshotUnits(units, decision, snapshotConfigIdentity)
	assert.Equal(t, units, selected)
	assert.Empty(t, trims)

	selected, trims = scopeSnapshotUnits(units, decision, mainTextConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Empty(t, trims)

	selected, trims = scopeSnapshotUnits(units, decision, distributorConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "front"}, {UnitID: "book"}, {UnitID: "licence"}}, selected)
	assert.Equal(t, decision.Distributor.TrimmedRanges, trims)

	selected, trims = scopeSnapshotUnits(units, decision, mainTextDistributorConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Equal(t, decision.Distributor.TrimmedRanges, trims)

	decision.Convention = epub.ConventionSelection{ExcludedUnitIDs: []string{"front"}}
	selected, trims = scopeSnapshotUnits(units, decision, conventionConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Empty(t, trims)
	selected, trims = scopeSnapshotUnits(units, decision, mainTextConventionConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Empty(t, trims)
	selected, trims = scopeSnapshotUnits(units, decision, conventionDistributorConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Equal(t, decision.Distributor.TrimmedRanges, trims)
	selected, trims = scopeSnapshotUnits(units, decision, mainTextConventionDistributorConfigIdentity)
	assert.Equal(t, []snapshotUnit{{UnitID: "book"}}, selected)
	assert.Equal(t, decision.Distributor.TrimmedRanges, trims)
}

func TestAnalysisHistoryDetailsRecordsConventionExclusionAndMatchedConvention(t *testing.T) {
	decision := epub.MainTextSelection{
		Identified:      true,
		Applies:         true,
		SelectedUnitIDs: []string{"book"},
		ExcludedUnitIDs: []string{"title", "contents"},
		Convention:      epub.ConventionSelection{ExcludedUnitIDs: []string{"title", "contents"}},
	}
	args := JobArgs{RunID: "run-1", ConfigIdentity: conventionConfigIdentity}
	details, err := analysisHistoryDetails(args, decision, domain.MatchedConvention{Identity: "reclam", Version: 2}, 3, 1)
	require.NoError(t, err)
	var got map[string]any
	require.NoError(t, json.Unmarshal(details, &got))
	assert.Equal(t, []any{"title", "contents"}, got["convention_excluded_unit_ids"])
	assert.Equal(t, "reclam/2", got["markup_convention"])
	assert.Equal(t, conventionConfigIdentity, got["selection_algorithm"])

	base, err := analysisHistoryDetails(JobArgs{RunID: "run-2"}, epub.MainTextSelection{}, domain.MatchedConvention{}, 2, 2)
	require.NoError(t, err)
	var baseDetails map[string]any
	require.NoError(t, json.Unmarshal(base, &baseDetails))
	assert.Empty(t, baseDetails["markup_convention"], "the base convention records no matched convention")
	assert.Nil(t, baseDetails["convention_excluded_unit_ids"])
}
