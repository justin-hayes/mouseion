package webauth

import (
	"context"
	"errors"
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

// fakeHighlights records the batches it is given and answers a fixed receipt.
type fakeHighlights struct {
	batches []domain.HighlightBatch
	owner   string
	at      time.Time
	err     error
}

func (f *fakeHighlights) RecordHighlights(_ context.Context, owner, _ string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error) {
	f.owner = owner
	f.batches = append(f.batches, batch)
	f.at = at
	return domain.HighlightReceipt{Upserted: len(batch.Upserts)}, f.err
}

func postHighlights(h http.Handler, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/highlights", strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const highlightUpsert = `{"digest":"abc123","key":"2026-11-01 10:00:00","created_at":"2026-11-01T10:00:00+01:00","updated_at":"2026-11-01T10:05:00+01:00",` +
	`"pos0":"/body/DocFragment[3]/body/p[1]/text().0","pos1":"/body/DocFragment[3]/body/p[1]/text().9","text":"ein Satz","text_edited":true,` +
	`"note":"n","chapter":"Kapitel","drawer":"lighten","color":"yellow"}`

const highlightBody = `{"documents":[{"digest":"abc123","title":"Faust","authors":"Goethe"}],"upserts":[` + highlightUpsert + `],"deletes":[]}`

func TestKoreaderHighlightsStoreTheBatchForTheDevicesOwner(t *testing.T) {
	store := &fakeHighlights{}
	fixed := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	w := postHighlights(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, store, &fakeReadSpans{}, &fakeBookStatuses{}, testutil.NewManualClock(fixed).Func()), "good", highlightBody)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"upserted":1,"deleted":0}`, w.Body.String())
	require.Len(t, store.batches, 1)
	assert.Equal(t, "owner", store.owner)
	assert.Equal(t, fixed, store.at)
	created := time.Date(2026, 11, 1, 9, 0, 0, 0, time.UTC)
	assert.Equal(t, domain.Highlight{
		Digest: "abc123", Key: "2026-11-01 10:00:00", CreatedAt: created, UpdatedAt: created.Add(5 * time.Minute),
		Pos0: "/body/DocFragment[3]/body/p[1]/text().0", Pos1: "/body/DocFragment[3]/body/p[1]/text().9",
		Text: "ein Satz", TextEdited: true, Note: "n", Chapter: "Kapitel", Drawer: "lighten", Color: "yellow",
	}, store.batches[0].Upserts[0])
	assert.Equal(t, domain.PluginDocument{Digest: "abc123", Title: "Faust", Authors: "Goethe"}, store.batches[0].Documents[0])
}

func TestKoreaderHighlightsRefuseWithoutAValidCredential(t *testing.T) {
	store := &fakeHighlights{}

	w := postHighlights(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, store, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "bad", highlightBody)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderHighlightsRefuseAMalformedBatch(t *testing.T) {
	upsert := func(field, value string) string {
		return strings.Replace(highlightUpsert, field, value, 1)
	}
	cases := map[string]string{
		"not json":         `nope`,
		"empty body":       ``,
		"wrong type":       `{"upserts":[{"digest":"abc","key":5}]}`,
		"bad digest":       `{"upserts":[` + upsert(`"digest":"abc123"`, `"digest":"a b"`) + `]}`,
		"missing key":      `{"upserts":[` + upsert(`"key":"2026-11-01 10:00:00"`, `"key":""`) + `]}`,
		"bad created time": `{"upserts":[` + upsert(`"created_at":"2026-11-01T10:00:00+01:00"`, `"created_at":"yesterday"`) + `]}`,
		"missing range":    `{"upserts":[` + upsert(`"pos1":"/body/DocFragment[3]/body/p[1]/text().9"`, `"pos1":""`) + `]}`,
		"long text":        `{"upserts":[` + upsert(`"text":"ein Satz"`, `"text":"`+strings.Repeat("t", domain.MaxHighlightText+1)+`"`) + `]}`,
		"NUL in note":      `{"upserts":[` + upsert(`"note":"n"`, `"note":"n\u0000"`) + `]}`,
		"bad delete":       `{"deletes":[{"digest":"abc","key":""}]}`,
		"bad document":     `{"documents":[{"digest":"no way","title":"t","authors":"a"}]}`,
		"too many upserts": `{"upserts":[` + strings.TrimSuffix(strings.Repeat(highlightUpsert+",", domain.MaxHighlightChanges+1), ",") + `]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeHighlights{}

			w := postHighlights(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, store, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", body)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"code":2003,"message":"Invalid highlight batch."}`, w.Body.String())
			require.Empty(t, store.batches)
		})
	}
}

func TestKoreaderHighlightsCapTheBody(t *testing.T) {
	store := &fakeHighlights{}

	w := postHighlights(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, store, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", `{"upserts":[],"pad":"`+strings.Repeat("x", maxHighlightsBody)+`"}`)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderHighlightsAnswer500WhenTheStoreFails(t *testing.T) {
	w := postHighlights(NewKoreader(fakeDevices{}, &fakeLookups{}, &fakePageVisits{}, &fakeHighlights{err: errors.New("db down")}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", highlightBody)

	assert.Equal(t, http.StatusInternalServerError, w.Code, "the plugin keeps the batch and retries")
}
