package webauth

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeBookStatuses struct {
	batches []domain.BookStatusBatch
	owner   string
	seen    map[string]bool
	at      time.Time
	err     error
}

func (f *fakeBookStatuses) RecordBookStatuses(_ context.Context, owner, _ string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error) {
	f.owner = owner
	f.batches = append(f.batches, batch)
	f.at = at
	if f.seen == nil {
		f.seen = map[string]bool{}
	}
	var receipt domain.BookStatusReceipt
	for _, report := range batch.Statuses {
		key := report.Digest + "\x00" + string(report.Status) + "\x00" + report.StatusDate + "\x00" + strconv.FormatInt(report.ObservedAt.Unix(), 10)
		if f.seen[key] {
			receipt.Duplicates++
		} else {
			f.seen[key] = true
			receipt.Accepted++
		}
	}
	return receipt, f.err
}

func postBookStatuses(h http.Handler, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/book-statuses", strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func newBookStatusHandler(store BookStatusStore, now func() time.Time) http.Handler {
	return NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, store, now)
}

// bookStatusContractCase is one shared Book status fixture. Setup batches are
// posted before the request, so a fixture can pin duplicates.
type bookStatusContractCase struct {
	Setup   []json.RawMessage `json:"setup"`
	Request json.RawMessage   `json:"request"`
	Status  int               `json:"status"`
	Answer  json.RawMessage   `json:"answer"`
}

func loadBookStatusContractCase(t *testing.T, name string) bookStatusContractCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "book_statuses", name+".json")) //nolint:gosec // a repository fixture.
	require.NoError(t, err)
	var fixture bookStatusContractCase
	require.NoError(t, json.Unmarshal(raw, &fixture))
	return fixture
}

func TestKoreaderBookStatusesStoreTheBatchForTheDevicesOwner(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "single")
	store := &fakeBookStatuses{}
	fixed := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	w := postBookStatuses(newBookStatusHandler(store, testutil.NewManualClock(fixed).Func()), "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("stores the batch for the Device's owner", func(t *testing.T) {
		require.Len(t, store.batches, 1)
		require.Equal(t, "owner", store.owner)
		require.Equal(t, fixed, store.at)
		require.Len(t, store.batches[0].Statuses, 1)
	})
	t.Run("stores each report as sent", func(t *testing.T) {
		require.Equal(t, domain.BookStatusReport{
			Digest:     "0123456789abcdef0123456789abcdef",
			Status:     domain.BookStatusComplete,
			StatusDate: "2026-09-20",
			ObservedAt: time.Unix(1790000000, 0).UTC(),
		}, store.batches[0].Statuses[0])
		require.Equal(t, domain.BookStatusDocument{
			Digest: "0123456789abcdef0123456789abcdef", Title: "Faust", Authors: "Johann Wolfgang von Goethe",
		}, store.batches[0].Documents[0])
	})
}

func TestKoreaderBookStatusesPostTheMultiDocumentContractFixture(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "multi_document")
	store := &fakeBookStatuses{}

	w := postBookStatuses(newBookStatusHandler(store, time.Now), "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, fixture.Status, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("stores the batch it sent", func(t *testing.T) {
		require.Len(t, store.batches, 1)
		require.Len(t, store.batches[0].Documents, 2)
		require.Len(t, store.batches[0].Statuses, 3)
	})
}

func TestKoreaderBookStatusesPostTheBackfillContractFixture(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "backfill")
	store := &fakeBookStatuses{}

	w := postBookStatuses(newBookStatusHandler(store, time.Now), "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, fixture.Status, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("stores the backfill flag", func(t *testing.T) {
		require.True(t, store.batches[0].Statuses[0].Backfill)
	})
}

func TestKoreaderBookStatusesPostTheDuplicateContractFixture(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "duplicate")
	store := &fakeBookStatuses{}
	h := newBookStatusHandler(store, time.Now)
	for _, earlier := range fixture.Setup {
		w := postBookStatuses(h, "good", string(earlier))
		require.Equal(t, http.StatusOK, w.Code, w.Body.String())
	}

	w := postBookStatuses(h, "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, fixture.Status, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("reaches the store with the fixture's reports", func(t *testing.T) {
		require.Len(t, store.batches, 2)
	})
}

func TestKoreaderBookStatusesRefuseWithoutAValidCredential(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "single")
	store := &fakeBookStatuses{}

	w := postBookStatuses(newBookStatusHandler(store, time.Now), "bad", string(fixture.Request))

	t.Run("refuses the batch", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
	})
	t.Run("stores nothing", func(t *testing.T) {
		require.Empty(t, store.batches)
	})
}

func TestKoreaderBookStatusesRefuseAMalformedBatch(t *testing.T) {
	fixture := loadBookStatusContractCase(t, "malformed")
	future := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	cases := map[string]string{
		"not json":                `nope`,
		"empty body":              ``,
		"wrong type":              `{"statuses":[{"digest":"abc","status":"complete","status_date":"2026-09-20","observed_at":"1"}]}`,
		"fractional time":         `{"statuses":[{"digest":"abc","status":"complete","status_date":"2026-09-20","observed_at":1.5}]}`,
		"bad status":              `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status":"finished","status_date":"2026-09-20","observed_at":1790000000}]}`,
		"bad date":                `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status":"complete","status_date":"2026-9-20","observed_at":1790000000}]}`,
		"missing status":          `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status_date":"2026-09-20","observed_at":1790000000}]}`,
		"bad digest":              `{"statuses":[{"digest":"a b","status":"complete","status_date":"2026-09-20","observed_at":1790000000}]}`,
		"missing digest":          `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"status":"complete","status_date":"2026-09-20","observed_at":1790000000}]}`,
		"missing observed time":   `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status":"complete","status_date":"2026-09-20"}]}`,
		"future observed time":    `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status":"complete","status_date":"2026-09-20","observed_at":` + future + `}]}`,
		"report without document": `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"def","status":"complete","status_date":"2026-09-20","observed_at":1790000000}]}`,
		"bad document":            `{"documents":[{"digest":"no way","title":"t","authors":"a"}]}`,
		"long title":              `{"documents":[{"digest":"abc","title":"` + strings.Repeat("t", 1025) + `","authors":"a"}]}`,
		"long authors":            `{"documents":[{"digest":"abc","title":"t","authors":"` + strings.Repeat("a", 1025) + `"}]}`,
		"too many statuses":       `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[` + strings.TrimSuffix(strings.Repeat(`{"digest":"abc","status":"complete","status_date":"2026-09-20","observed_at":1790000000},`, domain.MaxBookStatusesPerBatch+1), ",") + `]}`,
		"contract fixture":        string(fixture.Request),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeBookStatuses{}

			w := postBookStatuses(newBookStatusHandler(store, time.Now), "good", body)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"code":2003,"message":"Invalid book status batch."}`, w.Body.String())
			require.Empty(t, store.batches)
		})
	}
}

func TestKoreaderBookStatusesAcceptAnObservedTimeWithinTolerance(t *testing.T) {
	observed := time.Now().Add(time.Minute).Unix()
	body := fmt.Sprintf(`{"documents":[{"digest":"abc","title":"t","authors":"a"}],"statuses":[{"digest":"abc","status":"complete","status_date":"2026-09-20","observed_at":%d}]}`, observed)

	w := postBookStatuses(newBookStatusHandler(&fakeBookStatuses{}, time.Now), "good", body)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestKoreaderBookStatusesCapTheBody(t *testing.T) {
	store := &fakeBookStatuses{}

	w := postBookStatuses(newBookStatusHandler(store, time.Now), "good", `{"statuses":[],"pad":"`+strings.Repeat("x", maxBookStatusesBody)+`"}`)

	t.Run("refuses the body", func(t *testing.T) {
		require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	})
	t.Run("stores nothing", func(t *testing.T) {
		require.Empty(t, store.batches)
	})
}

func TestKoreaderBookStatusesAnswerAStoreFailureWithoutDetail(t *testing.T) {
	w := postBookStatuses(newBookStatusHandler(&fakeBookStatuses{err: assert.AnError}, time.Now), "good", string(loadBookStatusContractCase(t, "single").Request))

	t.Run("answers with a server error", func(t *testing.T) {
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
	t.Run("does not leak the store's error", func(t *testing.T) {
		require.NotContains(t, w.Body.String(), assert.AnError.Error())
	})
}
