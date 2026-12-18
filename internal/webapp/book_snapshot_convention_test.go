package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type bookSnapshotConventionStub struct {
	convention domain.SnapshotConvention
	err        error
	owner      string
	sourceID   string
}

func (s *bookSnapshotConventionStub) CurrentSnapshotConvention(_ context.Context, owner, sourceID string) (domain.SnapshotConvention, error) {
	s.owner, s.sourceID = owner, sourceID
	return s.convention, s.err
}

func snapshotConventionDetail() *domain.MyBook {
	return &domain.MyBook{
		Book:     domain.Book{ID: "book"},
		Acquired: &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "source"}},
	}
}

func TestLoadBookSnapshotConventionLeavesTheBookWithoutAStoreOrSource(t *testing.T) {
	t.Parallel()
	t.Run("no store", func(t *testing.T) {
		t.Parallel()
		h := &Handler{}
		detail := snapshotConventionDetail()
		h.loadBookSnapshotConvention(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", detail)
		assert.Nil(t, detail.SnapshotConvention)
	})
	t.Run("no acquired source", func(t *testing.T) {
		t.Parallel()
		stub := &bookSnapshotConventionStub{convention: domain.SnapshotConvention{SchemaVersion: domain.ExtractedUnitsSchemaVersionV2}}
		h := &Handler{services: Services{Store: StoreDependencies{SnapshotConvention: stub}}}
		detail := &domain.MyBook{Book: domain.Book{ID: "book"}}
		h.loadBookSnapshotConvention(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", detail)
		assert.Nil(t, detail.SnapshotConvention)
		assert.Empty(t, stub.owner, "no store read for a metadata-only Book")
	})
}

func TestLoadBookSnapshotConventionTreatsANoSnapshotReadAsNoRow(t *testing.T) {
	t.Parallel()
	stub := &bookSnapshotConventionStub{err: domain.ErrExtractedUnitsUnavailable}
	h := &Handler{services: Services{Store: StoreDependencies{SnapshotConvention: stub}}}
	detail := snapshotConventionDetail()

	h.loadBookSnapshotConvention(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", detail)

	assert.Nil(t, detail.SnapshotConvention)
}

func TestLoadBookSnapshotConventionLogsAndOmitsAFailedRead(t *testing.T) {
	t.Parallel()
	stub := &bookSnapshotConventionStub{err: errors.New("database down")}
	h := &Handler{services: Services{Store: StoreDependencies{SnapshotConvention: stub}}}
	detail := snapshotConventionDetail()

	h.loadBookSnapshotConvention(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", detail)

	assert.Nil(t, detail.SnapshotConvention)
}

func TestLoadBookSnapshotConventionKeepsTheSchemaVersionAndMatchedConvention(t *testing.T) {
	t.Parallel()
	want := domain.SnapshotConvention{
		SchemaVersion:     domain.ExtractedUnitsSchemaVersionV2,
		MatchedConvention: domain.MatchedConvention{Identity: "reclam", Version: 1},
	}
	stub := &bookSnapshotConventionStub{convention: want}
	h := &Handler{services: Services{Store: StoreDependencies{SnapshotConvention: stub}}}
	detail := snapshotConventionDetail()

	h.loadBookSnapshotConvention(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", detail)

	require.NotNil(t, detail.SnapshotConvention)
	assert.Equal(t, want, *detail.SnapshotConvention)
	assert.Equal(t, "owner", stub.owner)
	assert.Equal(t, "source", stub.sourceID)
}
