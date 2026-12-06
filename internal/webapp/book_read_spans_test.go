package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

type bookReadSpansStub struct {
	spans domain.BookReadSpans
	err   error
}

func (s *bookReadSpansStub) BookReadSpans(context.Context, string, string) (domain.BookReadSpans, error) {
	return s.spans, s.err
}

func TestLoadBookReadSpansWithoutAStoreShowsNothing(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	view := h.loadBookReadSpans(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookReadSpansView{}, view)
}

func TestLoadBookReadSpansFailureIsShownInPlace(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{
		ReadSpans: &bookReadSpansStub{err: errors.New("database down")},
	}}}

	view := h.loadBookReadSpans(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.True(t, view.Failed)
}

func TestLoadBookReadSpansSkipsEmptyCountsAndNamesUnknownReasons(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{
		ReadSpans: &bookReadSpansStub{spans: domain.BookReadSpans{Unplaced: []domain.ReadSpanUnplacedCount{
			{Reason: "mystery", Count: 1},
			{Reason: domain.ReadSpanTooCoarse, Count: 0},
			{Reason: domain.ReadSpanClassicalFile, Count: 1},
		}}},
	}}}

	view := h.loadBookReadSpans(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, 2, view.Total)
	require.Equal(t, []bookReadSpanReasonCount{{Label: "mystery", Count: 1}, {Label: "classical file", Count: 1}}, view.Counts)
}
