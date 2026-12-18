package analysis

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore/objectstoretest"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// registrationStoreFake satisfies the preparation registration interface
// without a database.
type registrationStoreFake struct {
	*preparationStoreStub
	*fakeGreekImportStore
}

// withdrawnGenerationStore embeds the generation interface so any call beyond
// the target load panics instead of passing silently.
type withdrawnGenerationStore struct {
	ClassicalGenerationStore
	target domain.ClassicalPreparationTarget
}

func (s withdrawnGenerationStore) LoadClassicalPreparationTarget(context.Context, string, string) (domain.ClassicalPreparationTarget, error) {
	return s.target, nil
}

func TestAddClassicalPreparationWorkerRunsAJobOverAFakeStore(t *testing.T) {
	t.Parallel()
	target, data := preparationFixture(t)
	prep := &preparationStoreStub{target: target, sourceFound: true, source: storedPreparationSource(target, data)}
	greek := &fakeGreekImportStore{
		stored: domain.SourceMaterial{ID: "source-1", ContentRevisionID: "rev-1"},
		result: persistence.ImportedAnalysisResult{RunID: "run-1"},
	}

	worker := AddClassicalPreparationWorker(river.NewWorkers(), registrationStoreFake{prep, greek}, ClassicalPreparationConfig{}, time.Now)

	require.NoError(t, worker.Work(context.Background(), preparationJob(target)))
	assert.True(t, greek.writeCalled, "the import wrote through the registered store")
	assert.Equal(t, "run-1", prep.record.AnalysisRunID)
}

func TestAddClassicalGenerationWorkerRunsAJobOverAFakeStore(t *testing.T) {
	t.Parallel()
	target, _ := preparationFixture(t)
	target.Withdrawn = true

	worker := AddClassicalGenerationWorker(river.NewWorkers(), withdrawnGenerationStore{target: target}, ClassicalPreparationConfig{}, libraryfile.NewStore(objectstoretest.NewFake(time.Now)))

	err := worker.Work(context.Background(), &river.Job[ClassicalGenerationArgs]{
		Args: ClassicalGenerationArgs{OwnerID: target.OwnerID, BookID: target.BookID},
	})
	require.ErrorIs(t, err, domain.ErrWithdrawnClassicalDefinition)
}
