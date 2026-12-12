package persistence

import (
	"context"
	"math"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestClassicalPreparationStatusResolution(t *testing.T) {
	t.Parallel()
	unit := &domain.BookReadingUnit{ReadingUnitKey: "greek-1", Revision: 2}
	tests := []struct {
		name string
		unit *domain.BookReadingUnit
		row  classicalPreparationRow
		want func(*testing.T, *domain.ClassicalPreparationStatus)
	}{
		{name: "no Reading unit", unit: nil, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			assert.Nil(t, status)
		}},
		{name: "prepared", unit: unit, row: classicalPreparationRow{prepared: true, jobState: "completed"}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			assert.Nil(t, status)
		}},
		{name: "queued current revision", unit: unit, row: classicalPreparationRow{jobState: "available", jobRevision: 2}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			require.NotNil(t, status)
			assert.Equal(t, domain.ClassicalPreparationQueued, status.State)
		}},
		{name: "queued older revision is stale", unit: unit, row: classicalPreparationRow{jobState: "available", jobRevision: 1}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			assert.Nil(t, status)
		}},
		{name: "running current revision", unit: unit, row: classicalPreparationRow{jobState: "running", jobRevision: 2}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			require.NotNil(t, status)
			assert.Equal(t, domain.ClassicalPreparationRunning, status.State)
		}},
		{name: "failure current revision", unit: unit, row: classicalPreparationRow{jobState: "discarded", jobRevision: 2, stage: "source", code: string(ancientgreek.CodePinMismatch), failureRevision: 2}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			require.NotNil(t, status)
			assert.Equal(t, domain.BookPreparationStageSource, status.Stage)
			assert.Equal(t, domain.BookPreparationCodeSourcePinMismatch, status.Code)
			assert.True(t, status.Failed())
		}},
		{name: "failure cleared by newer revision", unit: unit, row: classicalPreparationRow{jobState: "discarded", jobRevision: 1, stage: "source", code: string(ancientgreek.CodePinMismatch), failureRevision: 1}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			require.NotNil(t, status)
			assert.True(t, status.Cleared)
			assert.Empty(t, status.Stage)
			assert.False(t, status.Failed())
		}},
		{name: "discarded job without a failure row has no state", unit: unit, row: classicalPreparationRow{jobState: "discarded", jobRevision: 2}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			assert.Nil(t, status)
		}},
		{name: "withdrawn", unit: &domain.BookReadingUnit{ReadingUnitKey: "greek-1", Revision: 2, Withdrawn: true}, row: classicalPreparationRow{}, want: func(t *testing.T, status *domain.ClassicalPreparationStatus) {
			t.Helper()
			require.NotNil(t, status)
			assert.True(t, status.Withdrawn)
			assert.Equal(t, domain.BookPreparationStageWithdrawn, status.Stage)
			assert.Equal(t, domain.BookPreparationCodeClassicalWithdrawn, status.Code)
		}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			tt.want(t, classicalPreparationStatus(tt.unit, tt.row))
		})
	}
}

// TestClassicalPreparationCodesMatchDomainTable locks the codes the producing
// packages record to the domain's one code-to-stage table. The codes exist
// once, in domain; this test fails if the mapping between them and the stages
// persistence and the job surfaces expect drifts.
func TestClassicalPreparationCodesMatchDomainTable(t *testing.T) {
	t.Parallel()
	cases := map[domain.BookPreparationCode]domain.BookPreparationStage{
		ancientgreek.CodeSourceDownloadFailed:                domain.BookPreparationStageFetch,
		ancientgreek.CodePinMismatch:                         domain.BookPreparationStageSource,
		ancientgreek.CodeOversize:                            domain.BookPreparationStageSource,
		ancientgreek.CodeSourceLayerUnknown:                  domain.BookPreparationStageSource,
		ancientgreek.CodeUnknownSourceFormat:                 domain.BookPreparationStageSource,
		ancientgreek.CodeAdapterRefused:                      domain.BookPreparationStageSource,
		domain.BookPreparationCodeClassicalWithdrawn:         domain.BookPreparationStageWithdrawn,
		domain.BookPreparationCodeClassicalCatalogLegacyRows: domain.BookPreparationStageCatalog,
		domain.BookPreparationCodeClassicalFailed:            domain.BookPreparationStageImport,
	}
	for code, want := range cases {
		t.Run(string(code), func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, want, domain.ClassicalPreparationStageForCode(code), code)
		})
	}
}

func TestValidatePreparationFailure(t *testing.T) {
	t.Parallel()
	valid := domain.ClassicalPreparationFailureRecord{
		OwnerID: "owner", BookID: "book", ReadingUnitKey: "greek-1", DefinitionRevision: 1,
		Stage: domain.BookPreparationStageSource, Code: ancientgreek.CodePinMismatch,
	}
	require.NoError(t, validatePreparationFailure(valid))
	for name, mutate := range map[string]func(*domain.ClassicalPreparationFailureRecord){
		"owner":    func(r *domain.ClassicalPreparationFailureRecord) { r.OwnerID = "" },
		"book":     func(r *domain.ClassicalPreparationFailureRecord) { r.BookID = "" },
		"unit":     func(r *domain.ClassicalPreparationFailureRecord) { r.ReadingUnitKey = "" },
		"revision": func(r *domain.ClassicalPreparationFailureRecord) { r.DefinitionRevision = 0 },
		"stage":    func(r *domain.ClassicalPreparationFailureRecord) { r.Stage = domain.BookPreparationStageNone },
		"code":     func(r *domain.ClassicalPreparationFailureRecord) { r.Code = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			record := valid
			mutate(&record)
			assert.Error(t, validatePreparationFailure(record))
		})
	}
}

func TestPutClassicalPreparationFailureRejectsOutOfRangeRevision(t *testing.T) {
	t.Parallel()
	store := &PostgresStore{}
	err := store.PutClassicalPreparationFailure(context.Background(), domain.ClassicalPreparationFailureRecord{
		OwnerID: "owner", BookID: "book", ReadingUnitKey: "greek-1",
		DefinitionRevision: math.MaxInt32 + 1,
		Stage:              domain.BookPreparationStageSource,
		Code:               domain.BookPreparationCodeSourcePinMismatch,
	})
	require.Error(t, err, "a revision the database integer cannot hold is refused before the write")
}

func TestValidateEPUBAcquisitionFailure(t *testing.T) {
	t.Parallel()
	valid := domain.EPUBAcquisitionFailureRecord{
		OwnerID: "owner", BookID: "book",
		Stage: domain.BookPreparationStageFetch, Code: domain.BookPreparationCodeSourceDownloadFailed,
	}
	require.NoError(t, validateEPUBAcquisitionFailure(valid))
	for name, mutate := range map[string]func(*domain.EPUBAcquisitionFailureRecord){
		"owner":         func(r *domain.EPUBAcquisitionFailureRecord) { r.OwnerID = "" },
		"book":          func(r *domain.EPUBAcquisitionFailureRecord) { r.BookID = "" },
		"stage":         func(r *domain.EPUBAcquisitionFailureRecord) { r.Stage = domain.BookPreparationStageNone },
		"invalid stage": func(r *domain.EPUBAcquisitionFailureRecord) { r.Stage = domain.BookPreparationStageAnalysis },
		"code":          func(r *domain.EPUBAcquisitionFailureRecord) { r.Code = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			record := valid
			mutate(&record)
			assert.Error(t, validateEPUBAcquisitionFailure(record))
		})
	}
	t.Run("an unresolved entry-stage failure has no catalog identity", func(t *testing.T) {
		entry := valid
		entry.Stage = domain.BookPreparationStageEntry
		entry.Code = domain.BookPreparationCodeCatalogEntryMissing
		require.NoError(t, validateEPUBAcquisitionFailure(entry))
	})
}

func TestValidatePreparedDefinition(t *testing.T) {
	t.Parallel()
	valid := domain.ClassicalPreparedDefinition{
		OwnerID: "owner", BookID: "book", ReadingUnitKey: "greek-1", DefinitionRevision: 1,
		SourceFileSHA256: strings.Repeat("a", 64), InterpretationVersion: "oga-agdt-upos/5", AnalysisRunID: "run",
	}
	require.NoError(t, validatePreparedDefinition(valid))
	for name, mutate := range map[string]func(*domain.ClassicalPreparedDefinition){
		"owner":          func(r *domain.ClassicalPreparedDefinition) { r.OwnerID = "" },
		"book":           func(r *domain.ClassicalPreparedDefinition) { r.BookID = "" },
		"unit":           func(r *domain.ClassicalPreparedDefinition) { r.ReadingUnitKey = "" },
		"revision":       func(r *domain.ClassicalPreparedDefinition) { r.DefinitionRevision = 0 },
		"sha":            func(r *domain.ClassicalPreparedDefinition) { r.SourceFileSHA256 = "short" },
		"interpretation": func(r *domain.ClassicalPreparedDefinition) { r.InterpretationVersion = "" },
		"analysis run":   func(r *domain.ClassicalPreparedDefinition) { r.AnalysisRunID = "" },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			record := valid
			mutate(&record)
			assert.Error(t, validatePreparedDefinition(record))
		})
	}
}
