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

type fakeReadSpans struct {
	batches []domain.ReadSpanBatch
	owner   string
	at      time.Time
	err     error
}

func (f *fakeReadSpans) RecordReadSpans(_ context.Context, owner, _ string, batch domain.ReadSpanBatch, at time.Time) (domain.ReadSpanReceipt, error) {
	f.owner = owner
	f.batches = append(f.batches, batch)
	f.at = at
	return domain.ReadSpanReceipt{Accepted: len(batch.Spans)}, f.err
}

func postReadSpans(h http.Handler, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/read-spans", strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func newReadSpanHandler(store ReadSpanStore, now func() time.Time) http.Handler {
	return NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{}, store, &fakeBookStatuses{}, now)
}

// readSpanContractCase is one shared Read span fixture. Setup batches are
// posted before the request, so a fixture can pin duplicates.
type readSpanContractCase struct {
	Setup   []json.RawMessage `json:"setup"`
	Request json.RawMessage   `json:"request"`
	Status  int               `json:"status"`
	Answer  json.RawMessage   `json:"answer"`
}

func loadReadSpanContractCase(t *testing.T, name string) readSpanContractCase {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "read_spans", name+".json")) //nolint:gosec // a repository fixture.
	require.NoError(t, err)
	var fixture readSpanContractCase
	require.NoError(t, json.Unmarshal(raw, &fixture))
	return fixture
}

func TestKoreaderReadSpansStoreTheBatchForTheDevicesOwner(t *testing.T) {
	fixture := loadReadSpanContractCase(t, "live")
	store := &fakeReadSpans{}
	fixed := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	w := postReadSpans(newReadSpanHandler(store, testutil.NewManualClock(fixed).Func()), "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, http.StatusOK, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("stores the batch for the Device's owner", func(t *testing.T) {
		require.Len(t, store.batches, 1)
		require.Equal(t, "owner", store.owner)
		require.Equal(t, fixed, store.at)
		require.Len(t, store.batches[0].Spans, 3)
	})
	t.Run("stores each span as sent", func(t *testing.T) {
		require.Equal(t, domain.ReadSpan{
			Digest:        "0123456789abcdef0123456789abcdef",
			StartXPointer: "/body/DocFragment[1]/body/p[1]/text().0",
			EndXPointer:   "/body/DocFragment[1]/body/p[1]/text().120",
			Start:         time.Unix(1790000000, 0).UTC(),
			Duration:      45,
		}, store.batches[0].Spans[0])
		require.Equal(t, domain.ReadSpanDocument{
			Digest: "0123456789abcdef0123456789abcdef", Title: "Faust", Authors: "Johann Wolfgang von Goethe",
		}, store.batches[0].Documents[0])
	})
}

func TestKoreaderReadSpansPostTheMultiDocumentContractFixture(t *testing.T) {
	fixture := loadReadSpanContractCase(t, "several_titles")
	store := &fakeReadSpans{}

	w := postReadSpans(newReadSpanHandler(store, time.Now), "good", string(fixture.Request))

	t.Run("answers as the fixture says", func(t *testing.T) {
		require.Equal(t, fixture.Status, w.Code)
		require.JSONEq(t, string(fixture.Answer), w.Body.String())
	})
	t.Run("stores the batch it sent", func(t *testing.T) {
		require.Len(t, store.batches, 1)
		require.Len(t, store.batches[0].Documents, 2)
		require.Len(t, store.batches[0].Spans, 3)
	})
}

func TestKoreaderReadSpansRefuseWithoutAValidCredential(t *testing.T) {
	fixture := loadReadSpanContractCase(t, "live")
	store := &fakeReadSpans{}

	w := postReadSpans(newReadSpanHandler(store, time.Now), "bad", string(fixture.Request))

	t.Run("refuses the batch", func(t *testing.T) {
		require.Equal(t, http.StatusUnauthorized, w.Code)
		require.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
	})
	t.Run("stores nothing", func(t *testing.T) {
		require.Empty(t, store.batches)
	})
}

func TestKoreaderReadSpansRefuseAMalformedBatch(t *testing.T) {
	fixture := loadReadSpanContractCase(t, "malformed")
	future := strconv.FormatInt(time.Now().Add(time.Hour).Unix(), 10)
	cases := map[string]string{
		"not json":              `nope`,
		"empty body":            ``,
		"wrong type":            `{"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":"1","duration":5}]}`,
		"fractional time":       `{"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1.5,"duration":5}]}`,
		"zero duration":         `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":0}]}`,
		"long duration":         `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":121}]}`,
		"bad digest":            `{"spans":[{"digest":"a b","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":5}]}`,
		"missing start":         `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","duration":5}]}`,
		"future start":          `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":` + future + `,"duration":5}]}`,
		"missing fragment":      `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/p[1]/text().0","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":5}]}`,
		"unbalanced bracket":    `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]/body/p[1","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":5}]}`,
		"span without document": `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"def","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":5}]}`,
		"bad document":          `{"documents":[{"digest":"no way","title":"t","authors":"a"}]}`,
		"long title":            `{"documents":[{"digest":"abc","title":"` + strings.Repeat("t", 1025) + `","authors":"a"}]}`,
		"too many spans":        `{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[` + strings.TrimSuffix(strings.Repeat(`{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":1790000000,"duration":5},`, domain.MaxReadSpansPerBatch+1), ",") + `]}`,
		"contract fixture":      string(fixture.Request),
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeReadSpans{}

			w := postReadSpans(newReadSpanHandler(store, time.Now), "good", body)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"code":2003,"message":"Invalid read span batch."}`, w.Body.String())
			require.Empty(t, store.batches)
		})
	}
}

func TestKoreaderReadSpansAcceptAStartWithinTolerance(t *testing.T) {
	start := time.Now().Add(time.Minute).Unix()
	body := fmt.Sprintf(`{"documents":[{"digest":"abc","title":"t","authors":"a"}],"spans":[{"digest":"abc","start_xpointer":"/body/DocFragment[1]","end_xpointer":"/body/DocFragment[1]","start":%d,"duration":5}]}`, start)

	w := postReadSpans(newReadSpanHandler(&fakeReadSpans{}, time.Now), "good", body)

	assert.Equal(t, http.StatusOK, w.Code)
}

func TestKoreaderReadSpansCapTheBody(t *testing.T) {
	store := &fakeReadSpans{}

	w := postReadSpans(newReadSpanHandler(store, time.Now), "good", `{"spans":[],"pad":"`+strings.Repeat("x", maxReadSpansBody)+`"}`)

	t.Run("refuses the body", func(t *testing.T) {
		require.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	})
	t.Run("stores nothing", func(t *testing.T) {
		require.Empty(t, store.batches)
	})
}

func TestKoreaderReadSpansAnswerAStoreFailureWithoutDetail(t *testing.T) {
	w := postReadSpans(newReadSpanHandler(&fakeReadSpans{err: assert.AnError}, time.Now), "good", string(loadReadSpanContractCase(t, "live").Request))

	t.Run("answers with a server error", func(t *testing.T) {
		require.Equal(t, http.StatusInternalServerError, w.Code)
	})
	t.Run("does not leak the store's error", func(t *testing.T) {
		require.NotContains(t, w.Body.String(), assert.AnError.Error())
	})
}
