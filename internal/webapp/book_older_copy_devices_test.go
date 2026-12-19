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
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

type bookOlderCopyDevicesStub struct {
	devices []domain.OlderCopyDevice
	err     error
}

func (s *bookOlderCopyDevicesStub) BookOlderCopyDevices(context.Context, string, string) ([]domain.OlderCopyDevice, error) {
	return s.devices, s.err
}

func TestLoadBookOlderCopyDevicesWithoutAStoreShowsNothing(t *testing.T) {
	t.Parallel()
	h := &Handler{}

	view := h.loadBookOlderCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookOlderCopyDevicesView{}, view)
}

func TestLoadBookOlderCopyDevicesFailureIsShownInPlace(t *testing.T) {
	t.Parallel()
	h := &Handler{services: Services{Store: StoreDependencies{
		OlderCopyDevices: &bookOlderCopyDevicesStub{err: errors.New("database down")},
	}}}

	view := h.loadBookOlderCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.True(t, view.Failed)
}

func TestLoadBookOlderCopyDevicesMapsTheDeviceRows(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	h := &Handler{services: Services{Store: StoreDependencies{
		OlderCopyDevices: &bookOlderCopyDevicesStub{devices: []domain.OlderCopyDevice{
			{DeviceID: "palma", DeviceName: "Palma", LastReportAt: at, UnplacedReadSpans: 2},
		}},
	}}}

	view := h.loadBookOlderCopyDevices(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil), "owner", "book")

	require.Equal(t, bookOlderCopyDevicesView{Devices: []bookOlderCopyDeviceLine{
		{DeviceID: "palma", DeviceName: "Palma", LastReportAt: at, UnplacedReadSpans: 2},
	}}, view)
}

func TestBookProgressNamesDevicesReadingAnOlderCopy(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	view := bookDetailView{
		Now: at,
		OlderCopyDevices: bookOlderCopyDevicesView{Devices: []bookOlderCopyDeviceLine{
			{DeviceID: "palma", DeviceName: "Palma", LastReportAt: at, UnplacedReadSpans: 2},
			{DeviceID: "kobo", DeviceName: "Kobo", LastReportAt: at.Add(-time.Hour), UnplacedReadSpans: 1},
			{DeviceID: "tablet", DeviceName: "Tablet", LastReportAt: at.Add(-2 * time.Hour), UnplacedReadSpans: 0},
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
	t.Run("names Palma with two reading stretches", func(t *testing.T) {
		require.Contains(t, html, `Palma is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (2 reading stretches).`)
	})
	t.Run("uses the singular reading stretch for one", func(t *testing.T) {
		require.Contains(t, html, `Kobo is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting (1 reading stretch).`)
	})
	t.Run("leaves the parenthesis out for zero", func(t *testing.T) {
		require.Contains(t, html, `Tablet is reading an older copy of this Book. Its reading since <time datetime="2026-02-01">February 1, 2026</time> isn't counting.`)
		require.NotContains(t, html, "(0 reading stretches)")
	})
	t.Run("shows the shared instructions and guide link", func(t *testing.T) {
		require.Contains(t, html, `Download the Book again from the Reading feed; in KOReader, reset the book if it keeps reading the old copy.`)
		require.Contains(t, html, `<a class="button--quiet" href="/devices#preparing-epubs">How to replace a book</a>`)
	})
	t.Run("sits above the existing Read span explanation", func(t *testing.T) {
		notice := strings.Index(html, `id="book-detail-old-copy-devices"`)
		spans := strings.Index(html, `id="book-detail-read-spans"`)
		require.True(t, notice >= 0 && spans > notice)
		require.Contains(t, html, `3 reading stretches couldn&#39;t be placed: another file (3)`)
	})
}

func TestBookProgressShowsTheOlderCopyNoticeAlone(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	view := bookDetailView{
		Now: at,
		OlderCopyDevices: bookOlderCopyDevicesView{Devices: []bookOlderCopyDeviceLine{
			{DeviceID: "palma", DeviceName: "Palma", LastReportAt: at},
		}},
	}
	var output bytes.Buffer
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))
	html := output.String()

	require.Contains(t, html, `id="book-detail-reading-share"`)
	require.Contains(t, html, `id="book-detail-old-copy-devices"`)
	require.Contains(t, html, `Palma is reading an older copy of this Book.`)
	require.Contains(t, html, `isn't counting.`)
}

func TestBookProgressShowsNoOlderCopyNoticeWithoutRows(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)

	t.Run("shows no notice when the Device read has no rows", func(t *testing.T) {
		view := bookDetailView{
			Now:       now,
			ReadSpans: bookReadSpansView{Total: 2, Counts: []bookReadSpanReasonCount{{Label: "another file", Count: 2}}},
		}
		var output bytes.Buffer
		require.NoError(t, BookProgress(view).Render(context.Background(), &output))
		html := output.String()

		require.Contains(t, html, `id="book-detail-read-spans"`)
		require.NotContains(t, html, `id="book-detail-old-copy-devices"`)
		require.NotContains(t, html, `/devices#preparing-epubs`)
	})

	t.Run("renders nothing for an empty view", func(t *testing.T) {
		var output bytes.Buffer
		require.NoError(t, BookProgress(bookDetailView{Now: now}).Render(context.Background(), &output))
		require.Empty(t, strings.TrimSpace(output.String()))
	})
}

func TestBookProgressShowsAnOlderCopyReadFailureInPlace(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	view := bookDetailView{OlderCopyDevices: bookOlderCopyDevicesView{Failed: true}}
	require.NoError(t, BookProgress(view).Render(context.Background(), &output))

	t.Run("says the older copies could not be checked", func(t *testing.T) {
		require.Contains(t, output.String(), `Older copies on your Devices could not be checked.`)
		require.Contains(t, output.String(), `id="book-detail-old-copy-devices" role="alert"`)
	})
	t.Run("tells the learner to reload the page", func(t *testing.T) {
		require.Contains(t, output.String(), `Older copies on your Devices could not be checked. The rest of this Book is unaffected; reload the page to try again.`)
	})
}

func TestBookProgressWrapsALongUnbrokenDeviceName(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, time.February, 1, 14, 0, 0, 0, time.UTC)
	longName := strings.Repeat("K", 60)
	view := bookDetailView{
		Now: at,
		OlderCopyDevices: bookOlderCopyDevicesView{Devices: []bookOlderCopyDeviceLine{
			{DeviceID: "long", DeviceName: longName, LastReportAt: at},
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
	t.Run("the served stylesheet gives the quiet guide link a 44px target", func(t *testing.T) {
		response := fetchStatic(t, "/static/app.css")
		require.Equal(t, http.StatusOK, response.Code)
		require.Regexp(t, `(?s)a\.button--outline, a\.button--quiet[^{]*\{[^}]*min-height:\s*44px;`, response.Body.String())
	})
}

func TestBookDetailKeepsServingWhenOlderCopyDevicesCannotBeRead(t *testing.T) {
	t.Parallel()
	stub := &bookOlderCopyDevicesStub{err: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.OlderCopyDevices = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	require.Contains(t, body, "Older copies on your Devices could not be checked.")
	require.Contains(t, body, `id="book-detail-analysis"`, "the rest of the Book page is served")
}
