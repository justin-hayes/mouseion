package analysis

import (
	"context"
	"errors"
	"testing"

	"github.com/jackc/pgx/v5"
	"github.com/justin-hayes/mouseion/internal/ancientgreek"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/stretchr/testify/require"
)

type fakeGreekImportStore struct {
	publicationStore                    // the fake never publishes an imported run
	corpusWriteStore                    // the fake never writes a corpus
	classicalGenerationEligibilityStore // the fake never queues a device file
	putErr, writeErr                    error
	stored                              domain.SourceMaterial
	result                              persistence.ImportedAnalysisResult

	putBookID   string
	putSource   domain.SourceMaterial
	gotWrite    persistence.ImportedAnalysisWrite
	writeCalled bool
	gotSteps    persistence.ImportedAnalysisSteps
}

func (f *fakeGreekImportStore) PutImportedSourceMaterial(_ context.Context, v domain.SourceMaterial, _ domain.ExtractedUnits, bookID string) (domain.SourceMaterial, error) {
	f.putSource, f.putBookID = v, bookID
	return f.stored, f.putErr
}

func (f *fakeGreekImportStore) WriteImportedAnalysis(_ context.Context, in persistence.ImportedAnalysisWrite, steps persistence.ImportedAnalysisSteps) (persistence.ImportedAnalysisResult, error) {
	f.writeCalled, f.gotWrite, f.gotSteps = true, in, steps
	return f.result, f.writeErr
}

func (f *fakeGreekImportStore) CarryDecisionsOntoIdenticalTokensTx(context.Context, pgx.Tx, string, string, string, string, int64) error {
	return nil
}

func (f *fakeGreekImportStore) LockStudyPlannerTriggerTx(context.Context, pgx.Tx, string, string) error {
	return nil
}

func (f *fakeGreekImportStore) WaitingStudyJobTx(context.Context, pgx.Tx, string, []string, string, string) (bool, error) {
	return false, nil
}

func greekImportRequest() ancientgreek.ImportWriteRequest {
	return ancientgreek.ImportWriteRequest{
		OwnerID: "owner-1", BookID: "book-1",
		Definition:  domain.ReadingUnitDefinition{Key: "unit-key", Language: "grc", WorkTitle: "Anabasis"},
		SourceBytes: []byte("src"), FullText: "text", UnitID: "u1",
		SyntaxState: ancientgreek.SyntaxStateNativeAGDT, NativeTagScheme: "agdt",
		AnalyzerName: "oga", AnalyzerVersion: "2", ConfigIdentity: "cfg",
	}
}

func TestGreekImportWriterPassesTheImportToTheStore(t *testing.T) {
	t.Parallel()
	store := &fakeGreekImportStore{
		stored: domain.SourceMaterial{ID: "source-1", ContentRevisionID: "rev-1"},
		result: persistence.ImportedAnalysisResult{RunID: "run-1"},
	}

	got, err := NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(context.Background(), greekImportRequest())

	require.NoError(t, err)
	require.Equal(t, ancientgreek.ImportWriteResult{RunID: "run-1"}, got)
	require.Equal(t, "book-1", store.putBookID)
	require.Equal(t, "unit-key", store.putSource.SourceIdentifier)
	require.Equal(t, persistence.ImportedAnalysisWrite{
		OwnerID: "owner-1", BookID: "book-1", SourceMaterialID: "source-1", ContentRevisionID: "rev-1", ReadingUnitKey: "unit-key",
		AnalyzerName: "oga", AnalyzerVersion: "2", ConfigIdentity: "cfg",
		SyntaxState: "native_agdt", NativeTagScheme: "agdt",
	}, store.gotWrite)
	require.NotNil(t, store.gotSteps.WriteCorpus)
	require.NotNil(t, store.gotSteps.Publish)
}

func TestGreekImportWriterReportsAReimport(t *testing.T) {
	t.Parallel()
	store := &fakeGreekImportStore{result: persistence.ImportedAnalysisResult{RunID: "run-1", Reimported: true}}

	got, err := NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(context.Background(), greekImportRequest())

	require.NoError(t, err)
	require.Equal(t, ancientgreek.ImportWriteResult{RunID: "run-1", Reimported: true}, got)
}

func TestGreekImportWriterStopsWhenTheSourceWriteFails(t *testing.T) {
	t.Parallel()
	boom := errors.New("put failed")
	store := &fakeGreekImportStore{putErr: boom}

	_, err := NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(context.Background(), greekImportRequest())

	require.ErrorIs(t, err, boom)
	require.ErrorContains(t, err, "store imported source material")
	require.False(t, store.writeCalled, "no analysis is written after a failed source write")
}

func TestGreekImportWriterPropagatesStoreWriteErrors(t *testing.T) {
	t.Parallel()
	boom := persistence.ErrImportedBookNotFound
	store := &fakeGreekImportStore{writeErr: boom}

	got, err := NewGreekImportWriter(store, fixedTriggerClock).WriteImportedAnalysis(context.Background(), greekImportRequest())

	require.ErrorIs(t, err, boom)
	require.Equal(t, ancientgreek.ImportWriteResult{}, got)
}

func TestGreekImportWriterRequiresAStore(t *testing.T) {
	t.Parallel()
	_, err := NewGreekImportWriter(nil, fixedTriggerClock).WriteImportedAnalysis(context.Background(), greekImportRequest())
	require.Error(t, err)

	var nilWriter *GreekImportWriter
	_, err = nilWriter.WriteImportedAnalysis(context.Background(), greekImportRequest())
	require.Error(t, err)
}
