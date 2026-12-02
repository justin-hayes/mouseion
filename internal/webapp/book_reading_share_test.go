package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

type bookReadingShareStub struct {
	share domain.BookReadingShare
	err   error
}

func (s *bookReadingShareStub) BookReadingShare(context.Context, string, string) (domain.BookReadingShare, error) {
	return s.share, s.err
}

func TestLoadBookReadingShareWithoutAStoreShowsNothing(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	view := h.loadBookReadingShare(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookReadingShareView{}, view)
}

func TestLoadBookReadingShareFailureIsShownInPlace(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{
		ReadingShare: &bookReadingShareStub{err: errors.New("database down")},
	}}}

	view := h.loadBookReadingShare(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.True(t, view.Failed)
}

func TestLoadBookReadingShareKeepsTheUnitsAndTotal(t *testing.T) {
	t.Parallel()
	readAt := time.Date(2026, time.March, 2, 10, 0, 0, 0, time.UTC)
	h := &Handler{services: Services{Store: StoreDependencies{
		ReadingShare: &bookReadingShareStub{share: domain.BookReadingShare{
			Total: 50,
			Units: []domain.BookReadingShareUnit{
				{UnitID: "one", Title: "Kapitel Eins", Share: 75, LastRead: readAt},
				{UnitID: "two", Title: "Kapitel Zwei"},
			},
		}},
	}}}

	view := h.loadBookReadingShare(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, 50, view.Total)
	require.Equal(t, []bookReadingShareUnit{
		{Title: "Kapitel Eins", Share: 75, LastRead: readAt},
		{Title: "Kapitel Zwei"},
	}, view.Units)
}
