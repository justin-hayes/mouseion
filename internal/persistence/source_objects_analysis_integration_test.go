//go:build integration

package persistence_test

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/analysis"
	"github.com/justin-hayes/mouseion/internal/libraryfile"
	"github.com/justin-hayes/mouseion/internal/objectstore"
	"github.com/riverqueue/river"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestSourcePlacementJobsReportAMissingObject proves that position anchoring
// and Read span placement fetch the source revision from the bucket and fail
// with the object-store error instead of placing from empty bytes.
func TestSourcePlacementJobsReportAMissingObject(t *testing.T) {
	t.Parallel()
	t.Run("position anchoring", func(t *testing.T) {
		f := newAnchorFixture(t)
		f.push(t, anchorStop, f.at)
		var key string
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT r.content_object_key
  FROM source_materials s
  JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.revision_id = s.current_content_revision_id
 WHERE s.owner_id = $1 AND s.book_id = $2`, f.owner, f.book).Scan(&key))
		require.NotEmpty(t, key)
		require.NoError(t, f.h.objects.Delete(f.h.ctx, key))

		worker := analysis.NewPositionAnchorWorker(f.h.store, libraryfile.NewStore(f.h.objects), f.clock.Func())
		err := worker.Work(f.h.ctx, &river.Job[analysis.PositionAnchorArgs]{Args: analysis.PositionAnchorArgs{OwnerID: f.owner, BookID: f.book}})
		require.Error(t, err)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
		assert.Zero(t, f.anchors(t, f.owner, f.book))
	})
	t.Run("Read span placement", func(t *testing.T) {
		f := newReadSpanFixture(t)
		f.store(t, f.span(readSpanDigest, "/body/DocFragment[2]/body/p[1]/text()[1].0", "/body/DocFragment[2]/body/p[1]/text()[1].4", 0))
		var key string
		require.NoError(t, f.h.store.Pool().QueryRow(f.h.ctx, `
SELECT r.content_object_key
  FROM source_materials s
  JOIN source_content_revisions r ON r.owner_id = s.owner_id AND r.revision_id = s.current_content_revision_id
 WHERE s.owner_id = $1 AND s.book_id = $2`, f.owner, f.book).Scan(&key))
		require.NotEmpty(t, key)
		require.NoError(t, f.h.objects.Delete(f.h.ctx, key))

		worker := analysis.NewReadSpanPlacementWorker(f.h.store, libraryfile.NewStore(f.h.objects), placementTriggerClock)
		err := worker.Work(f.h.ctx, &river.Job[analysis.ReadSpanPlacementArgs]{Args: analysis.ReadSpanPlacementArgs{OwnerID: f.owner, BookID: f.book}})
		require.Error(t, err)
		require.ErrorIs(t, err, objectstore.ErrNotFound)
	})
}
