package webauth

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakePageVisits struct {
	batches []domain.PageVisitBatch
	owner   string
	at      time.Time
	err     error
}

func (f *fakePageVisits) RecordPageVisits(_ context.Context, owner, _ string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error) {
	f.owner = owner
	f.batches = append(f.batches, batch)
	f.at = at
	return domain.PageVisitReceipt{Accepted: len(batch.Visits)}, f.err
}

func postPageVisits(h http.Handler, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/page-visits", strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const pageVisitBody = `{"documents":[{"digest":"abc123","title":"Faust","authors":"Goethe","language":"de","pages":300}],` +
	`"visits":[{"digest":"abc123","page":3,"total_pages":300,"start":1790000000,"duration":42}]}`

func TestKoreaderPageVisitsStoreTheBatchForTheDevicesOwner(t *testing.T) {
	store := &fakePageVisits{}
	fixed := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	w := postPageVisits(NewKoreader(fakeDevices{}, &fakeLookups{}, store, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, testutil.NewManualClock(fixed).Func()), "good", pageVisitBody)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"accepted":1,"duplicates":0}`, w.Body.String())
	require.Len(t, store.batches, 1)
	assert.Equal(t, "owner", store.owner)
	assert.Equal(t, fixed, store.at)
	assert.Equal(t, domain.PageVisit{Digest: "abc123", Page: 3, TotalPages: 300, Start: time.Unix(1790000000, 0).UTC(), Duration: 42}, store.batches[0].Visits[0])
	assert.Equal(t, domain.PageVisitDocument{Digest: "abc123", Title: "Faust", Authors: "Goethe", Language: "de", Pages: 300}, store.batches[0].Documents[0])
}

func TestKoreaderPageVisitsRefuseWithoutAValidCredential(t *testing.T) {
	store := &fakePageVisits{}

	w := postPageVisits(NewKoreader(fakeDevices{}, &fakeLookups{}, store, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "bad", pageVisitBody)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderPageVisitsRefuseAMalformedBatch(t *testing.T) {
	cases := map[string]string{
		"not json":        `nope`,
		"empty body":      ``,
		"wrong type":      `{"visits":[{"digest":"abc","page":"1","total_pages":10,"start":1,"duration":5}]}`,
		"fractional time": `{"visits":[{"digest":"abc","page":1,"total_pages":10,"start":1.5,"duration":5}]}`,
		"page zero":       `{"visits":[{"digest":"abc","page":0,"total_pages":10,"start":1790000000,"duration":5}]}`,
		"page past count": `{"visits":[{"digest":"abc","page":11,"total_pages":10,"start":1790000000,"duration":5}]}`,
		"zero duration":   `{"visits":[{"digest":"abc","page":1,"total_pages":10,"start":1790000000,"duration":0}]}`,
		"long duration":   `{"visits":[{"digest":"abc","page":1,"total_pages":10,"start":1790000000,"duration":86401}]}`,
		"bad digest":      `{"visits":[{"digest":"a b","page":1,"total_pages":10,"start":1790000000,"duration":5}]}`,
		"missing start":   `{"visits":[{"digest":"abc","page":1,"total_pages":10,"duration":5}]}`,
		"far future":      `{"visits":[{"digest":"abc","page":1,"total_pages":10,"start":9223372036854775807,"duration":5}]}`,
		"bad document":    `{"documents":[{"digest":"no way","title":"t","authors":"a"}]}`,
		"long title":      `{"documents":[{"digest":"abc","title":"` + strings.Repeat("t", 1025) + `","authors":"a"}]}`,
		"too many visits": `{"visits":[` + strings.TrimSuffix(strings.Repeat(`{"digest":"abc","page":1,"total_pages":10,"start":1790000000,"duration":5},`, domain.MaxPageVisitsPerBatch+1), ",") + `]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakePageVisits{}

			w := postPageVisits(NewKoreader(fakeDevices{}, &fakeLookups{}, store, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", body)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"code":2003,"message":"Invalid page visit batch."}`, w.Body.String())
			require.Empty(t, store.batches)
		})
	}
}

func TestKoreaderPageVisitsCapTheBody(t *testing.T) {
	store := &fakePageVisits{}

	w := postPageVisits(NewKoreader(fakeDevices{}, &fakeLookups{}, store, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", `{"visits":[],"pad":"`+strings.Repeat("x", maxPageVisitsBody)+`"}`)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderPageVisitsAnswerAStoreFailureWithoutDetail(t *testing.T) {
	w := postPageVisits(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{err: assert.AnError}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", pageVisitBody)

	assert.Equal(t, http.StatusInternalServerError, w.Code)
	assert.NotContains(t, w.Body.String(), assert.AnError.Error())
}
