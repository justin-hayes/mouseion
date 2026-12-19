package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

type bookOldCopyDevicesStub struct {
	devices domain.BookOldCopyDevices
	err     error
}

func (s *bookOldCopyDevicesStub) BookOldCopyDevices(context.Context, string, string) (domain.BookOldCopyDevices, error) {
	return s.devices, s.err
}

func TestLoadBookOldCopyDevicesWithoutAStoreShowsNothing(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	view := h.loadBookOldCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookOldCopyDevicesView{}, view)
}

func TestLoadBookOldCopyDevicesFailureIsShownInPlace(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{
		OldCopyDevices: &bookOldCopyDevicesStub{err: errors.New("database down")},
	}}}

	view := h.loadBookOldCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.True(t, view.Failed)
}

func TestLoadBookOldCopyDevicesMapsTheDeviceRows(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	h := &Handler{services: Services{Store: StoreDependencies{
		OldCopyDevices: &bookOldCopyDevicesStub{devices: domain.BookOldCopyDevices{Devices: []domain.BookOldCopyDevice{
			{Name: "Palma", LastReportAt: at, AnotherFileReadSpans: 2},
		}}},
	}}}

	view := h.loadBookOldCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookOldCopyDevicesView{Devices: []bookOldCopyDeviceLine{
		{Name: "Palma", LastReportAt: at, ReadSpans: 2},
	}}, view)
}

func TestBookProgressNamesDevicesReadingAnOlderCopy(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	view := bookDetailView{
		Now: at,
		OldCopyDevices: bookOldCopyDevicesView{Devices: []bookOldCopyDeviceLine{
			{Name: "Palma", LastReportAt: at, ReadSpans: 2},
			{Name: "Kobo", LastReportAt: at.Add(-time.Hour), ReadSpans: 1},
		}},
		ReadSpans: bookReadSpansView{Total: 3, Counts: []bookReadSpanReasonCount{{Label: "another file", Count: 3}}},
	}
	var output bytes.Buffer
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))
	html := output.String()

	t.Run("shows the old-copy notice", func(t *testing.T) {
		require.Contains(t, html, `id="book-detail-old-copy-devices"`)
		require.Contains(t, html, `data-old-copy-devices`)
	})
	t.Run("names Palma with its Read span count", func(t *testing.T) {
		require.Contains(t, html, `Palma is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (2 Read spans).`)
	})
	t.Run("names Kobo with the singular Read span count", func(t *testing.T) {
		require.Contains(t, html, `Kobo is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (1 Read span).`)
	})
	t.Run("shows the shared instructions and guide link", func(t *testing.T) {
		require.Contains(t, html, `Download the Book again from the Reading feed`)
		require.Contains(t, html, `in KOReader reset the book`)
		require.Contains(t, html, `href="/devices#preparing-epubs"`)
	})
	t.Run("keeps the existing Read span explanation", func(t *testing.T) {
		require.Contains(t, html, `data-read-spans-unplaced`)
		require.Contains(t, html, `3 reading stretches couldn&#39;t be placed: another file (3)`)
	})
}

func TestBookProgressShowsTheOldCopyNoticeAlone(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	view := bookDetailView{
		Now: at,
		OldCopyDevices: bookOldCopyDevicesView{Devices: []bookOldCopyDeviceLine{
			{Name: "Palma", LastReportAt: at},
		}},
	}
	var output bytes.Buffer
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))
	html := output.String()

	t.Run("shows the notice", func(t *testing.T) {
		require.Contains(t, html, `id="book-detail-old-copy-devices"`)
	})
	t.Run("names Palma with no Read spans", func(t *testing.T) {
		require.Contains(t, html, `Palma is reading an older copy of this Book.`)
		require.Contains(t, html, `(0 Read spans).`)
	})
}

func TestBookProgressWrapsALongUnbrokenDeviceName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	longName := strings.Repeat("K", 60)
	view := bookDetailView{
		Now: at,
		OldCopyDevices: bookOldCopyDevicesView{Devices: []bookOldCopyDeviceLine{
			{Name: longName, LastReportAt: at},
		}},
	}
	var output bytes.Buffer
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))

	t.Run("renders the full unbroken Device name", func(t *testing.T) {
		require.Contains(t, output.String(), longName+` is reading an older copy of this Book.`)
	})
	t.Run("the served stylesheet wraps the notice paragraphs", func(t *testing.T) {
		response := fetchStatic(t, "/static/app.css")
		require.Equal(t, http.StatusOK, response.Code)
		require.Regexp(t, `(?s)\.book-progress__old-copy p \{[^}]*overflow-wrap:\s*anywhere;`, response.Body.String())
	})
}

func TestBookProgressShowsAnOldCopyReadFailureInPlace(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	view := bookDetailView{OldCopyDevices: bookOldCopyDevicesView{Failed: true}}
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))

	require.Contains(t, output.String(), `id="book-detail-old-copy-devices" role="alert"`)
}
