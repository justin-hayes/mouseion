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

// fakeLookups records the batches it is given and answers a fixed receipt.
type fakeLookups struct {
	batches []domain.LookupBatch
	owner   string
	at      time.Time
	err     error
}

func (f *fakeLookups) RecordLookups(_ context.Context, owner, _ string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	f.owner = owner
	f.batches = append(f.batches, batch)
	f.at = at
	return domain.LookupReceipt{Accepted: len(batch.Lookups)}, f.err
}

func postLookups(h http.Handler, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodPost, KoreaderPrefix+"/lookups", strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

const lookupBody = `{"documents":[{"digest":"abc123","title":"Faust","authors":"Goethe"}],` +
	`"lookups":[{"digest":"abc123","word":"Gelehrte","selection":"Gelehrte","context_before":"b","context_after":"a","looked_up_at":1790000000}]}`

func TestKoreaderLookupsStoreTheBatchForTheDevicesOwner(t *testing.T) {
	store := &fakeLookups{}
	fixed := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	w := postLookups(NewKoreader(fakeDevices{}, store, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, testutil.NewManualClock(fixed).Func()), "good", lookupBody)

	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"accepted":1,"duplicates":0}`, w.Body.String())
	require.Len(t, store.batches, 1)
	assert.Equal(t, "owner", store.owner)
	assert.Equal(t, fixed, store.at)
	assert.Equal(t, domain.Lookup{Digest: "abc123", Word: "Gelehrte", Selection: "Gelehrte", ContextBefore: "b", ContextAfter: "a", LookedUpAt: time.Unix(1790000000, 0).UTC()}, store.batches[0].Lookups[0])
	assert.Equal(t, domain.PluginDocument{Digest: "abc123", Title: "Faust", Authors: "Goethe"}, store.batches[0].Documents[0])
}

func TestKoreaderLookupsRefuseWithoutAValidCredential(t *testing.T) {
	store := &fakeLookups{}

	w := postLookups(NewKoreader(fakeDevices{}, store, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "bad", lookupBody)

	assert.Equal(t, http.StatusUnauthorized, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderLookupsRefuseAMalformedBatch(t *testing.T) {
	cases := map[string]string{
		"not json":            `nope`,
		"empty body":          ``,
		"wrong type":          `{"lookups":[{"digest":"abc","word":5,"looked_up_at":1}]}`,
		"fractional time":     `{"lookups":[{"digest":"abc","word":"w","looked_up_at":1.5}]}`,
		"bad digest":          `{"lookups":[{"digest":"a b","word":"w","looked_up_at":1790000000}]}`,
		"missing digest":      `{"lookups":[{"word":"w","looked_up_at":1790000000}]}`,
		"blank word":          `{"lookups":[{"digest":"abc","word":"  ","looked_up_at":1790000000}]}`,
		"missing time":        `{"lookups":[{"digest":"abc","word":"w"}]}`,
		"far future time":     `{"lookups":[{"digest":"abc","word":"w","looked_up_at":9223372036854775807}]}`,
		"negative time":       `{"lookups":[{"digest":"abc","word":"w","looked_up_at":-5}]}`,
		"long word":           `{"lookups":[{"digest":"abc","word":"` + strings.Repeat("w", 257) + `","looked_up_at":1790000000}]}`,
		"long context":        `{"lookups":[{"digest":"abc","word":"w","context_after":"` + strings.Repeat("c", 2049) + `","looked_up_at":1790000000}]}`,
		"NUL in text":         `{"lookups":[{"digest":"abc","word":"w\u0000","looked_up_at":1790000000}]}`,
		"bad document digest": `{"documents":[{"digest":"no way","title":"t","authors":"a"}]}`,
		"long title":          `{"documents":[{"digest":"abc","title":"` + strings.Repeat("t", 1025) + `","authors":"a"}]}`,
		"too many lookups":    `{"lookups":[` + strings.TrimSuffix(strings.Repeat(`{"digest":"abc","word":"w","looked_up_at":1790000000},`, domain.MaxLookupsPerBatch+1), ",") + `]}`,
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			store := &fakeLookups{}

			w := postLookups(NewKoreader(fakeDevices{}, store, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", body)

			require.Equal(t, http.StatusBadRequest, w.Code)
			require.JSONEq(t, `{"code":2003,"message":"Invalid lookup batch."}`, w.Body.String())
			require.Empty(t, store.batches)
		})
	}
}

func TestKoreaderLookupsCapTheBody(t *testing.T) {
	store := &fakeLookups{}

	w := postLookups(NewKoreader(fakeDevices{}, store, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", `{"lookups":[],"pad":"`+strings.Repeat("x", maxLookupsBody)+`"}`)

	assert.Equal(t, http.StatusRequestEntityTooLarge, w.Code)
	assert.Empty(t, store.batches)
}

func TestKoreaderLookupsAnswer500WhenTheStoreFails(t *testing.T) {
	w := postLookups(NewKoreader(fakeDevices{}, &fakeLookups{err: errors.New("db down")}, &fakePageVisits{}, &fakeHighlights{}, &fakeReadSpans{}, &fakeBookStatuses{}, time.Now), "good", lookupBody)

	assert.Equal(t, http.StatusInternalServerError, w.Code, "the plugin keeps the batch and retries")
}
