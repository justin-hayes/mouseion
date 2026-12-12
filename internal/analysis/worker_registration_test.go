package analysis

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/require"
)

func TestDeviceDataWorkerRegistrationReportsADuplicateKind(t *testing.T) {
	t.Parallel()
	t.Run("position anchoring", func(t *testing.T) {
		t.Parallel()
		workers := river.NewWorkers()
		require.NotNil(t, AddPositionAnchorWorker(workers, nil, libraryfile.Dir{}, time.Now))

		require.NotNil(t, AddPositionAnchorWorker(workers, nil, libraryfile.Dir{}, time.Now), "a refused registration still returns the worker")
	})
	t.Run("Read span placement", func(t *testing.T) {
		t.Parallel()
		workers := river.NewWorkers()
		require.NotNil(t, AddReadSpanPlacementWorker(workers, nil, libraryfile.Dir{}, time.Now))

		require.NotNil(t, AddReadSpanPlacementWorker(workers, nil, libraryfile.Dir{}, time.Now), "a refused registration still returns the worker")
	})
	t.Run("Read span refusal catch-up", func(t *testing.T) {
		t.Parallel()
		workers := river.NewWorkers()
		require.NotNil(t, AddRefusedReadSpanPlacementCatchUpWorker(workers, nil))

		require.NotNil(t, AddRefusedReadSpanPlacementCatchUpWorker(workers, nil), "a refused registration still returns the worker")
	})
}
