package analysis

import (
	"context"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// registrationStoreFake is a store that satisfies both registration
// interfaces without a database: the preparation stub plus the Greek import
// store and the generation reads.
type registrationStoreFake struct {
	*preparationStoreStub
	*fakeGreekImportStore
}

func (registrationStoreFake) ListUnitSentenceTexts(context.Context, string, string, string, string) ([]string, error) {
	return nil, nil
}

func (registrationStoreFake) StoreGeneratedLibraryFile(context.Context, domain.GeneratedLibraryFile) (domain.GeneratedLibraryFileWrite, error) {
	return domain.GeneratedLibraryFileWrite{}, nil
}

func (registrationStoreFake) LibraryFileReferenced(context.Context, string) (bool, error) {
	return false, nil
}

func (registrationStoreFake) RecordClassicalGenerationFailure(context.Context, int64, domain.BookPreparationCode) error {
	return nil
}

func TestAddClassicalPreparationWorkerRunsAJobOverAFakeStore(t *testing.T) {
	t.Parallel()
	target, data := preparationFixture(t)
	prep := &preparationStoreStub{target: target, sourceFound: true, source: storedPreparationSource(target, data)}
	greek := &fakeGreekImportStore{
		stored: domain.SourceMaterial{ID: "source-1", ContentRevisionID: "rev-1"},
		result: persistence.ImportedAnalysisResult{RunID: "run-1"},
	}

	worker := AddClassicalPreparationWorker(river.NewWorkers(), registrationStoreFake{prep, greek}, ClassicalPreparationConfig{})

	require.NoError(t, worker.Work(context.Background(), preparationJob(target)))
	assert.True(t, greek.writeCalled, "the import wrote through the registered store")
	assert.Equal(t, "run-1", prep.record.AnalysisRunID)
}

func TestAddClassicalGenerationWorkerRunsAJobOverAFakeStore(t *testing.T) {
	t.Parallel()
	target, _ := preparationFixture(t)
	target.Withdrawn = true
	prep := &preparationStoreStub{target: target}

	worker := AddClassicalGenerationWorker(river.NewWorkers(), registrationStoreFake{prep, &fakeGreekImportStore{}}, ClassicalPreparationConfig{}, libraryfile.NewDir(t.TempDir()))

	err := worker.Work(context.Background(), &river.Job[ClassicalGenerationArgs]{
		Args: ClassicalGenerationArgs{OwnerID: target.OwnerID, BookID: target.BookID},
	})
	require.ErrorIs(t, err, ErrWithdrawnClassicalDefinition)
}
