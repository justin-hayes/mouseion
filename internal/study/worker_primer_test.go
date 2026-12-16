package study

import (
	"context"
	"testing"

	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A worker with no dependencies reports a configuration failure rather than
// panicking. The Primer worker is the exception: it is a no-op, so even a nil
// job completes.
func TestMaterialWorkersRequireConfiguration(t *testing.T) {
	t.Parallel()
	require.Error(t, (&MaterialWorker{}).Work(context.Background(), nil))
	require.NoError(t, (&PrimerMaterialWorker{}).Work(context.Background(), nil))
}

// The retired Primer preparation kind stays registered as a no-op until #4150
// removes it: a job still queued completes without touching a store, enricher,
// provider or the database.
func TestPrimerMaterialWorkerCompletesAQueuedJobWithoutWriting(t *testing.T) {
	t.Parallel()
	job := &river.Job[PreparePrimerMaterialArgs]{
		Args: PreparePrimerMaterialArgs{OwnerID: "owner", MaterialID: "m1"},
	}
	require.NoError(t, (&PrimerMaterialWorker{}).Work(context.Background(), job))
	assert.Equal(t, "study_prepare_primer_material", job.Args.Kind())
}
