package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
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

	assert.Contains(t, html, `id="book-detail-old-copy-devices"`)
	assert.Contains(t, html, `data-old-copy-devices`)
	assert.Contains(t, html, `Palma is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (2 Read spans).`)
	assert.Contains(t, html, `Kobo is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (1 Read span).`)
	assert.Contains(t, html, `Download the Book again from the Reading feed`)
	assert.Contains(t, html, `in KOReader reset the book`)
	assert.Contains(t, html, `href="/devices#preparing-epubs"`)
	assert.Contains(t, html, `data-read-spans-unplaced`, "the existing Read span explanation stays")
	assert.Contains(t, html, `3 reading stretches couldn&#39;t be placed: another file (3)`)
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

	assert.Contains(t, html, `id="book-detail-old-copy-devices"`)
	assert.Contains(t, html, `Palma is reading an older copy of this Book.`)
	assert.Contains(t, html, `(0 Read spans).`)
}

func TestBookProgressShowsAnOldCopyReadFailureInPlace(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	view := bookDetailView{OldCopyDevices: bookOldCopyDevicesView{Failed: true}}
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))

	assert.Contains(t, output.String(), `id="book-detail-old-copy-devices" role="alert"`)
}
