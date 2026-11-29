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
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type fakeProgress struct {
	pushes  []domain.KosyncPush
	owner   string
	device  string
	at      time.Time
	stored  domain.KosyncProgress
	hasData bool
	err     error
}

func (f *fakeProgress) RecordKosyncPush(_ context.Context, owner, device string, push domain.KosyncPush, at time.Time) error {
	if f.err != nil {
		return f.err
	}
	f.pushes, f.owner, f.device, f.at = append(f.pushes, push), owner, device, at
	return nil
}

func (f *fakeProgress) KosyncProgress(context.Context, string, string) (domain.KosyncProgress, error) {
	if f.err != nil {
		return domain.KosyncProgress{}, f.err
	}
	if !f.hasData {
		return domain.KosyncProgress{}, domain.ErrNotFound
	}
	return f.stored, nil
}

var pushClock = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func kosyncProgressRequest(h http.Handler, method, path, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), method, path, strings.NewReader(body))
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func newTestKosync(p *fakeProgress) http.Handler {
	return newKosync(fakeDevices{}, p, func() time.Time { return pushClock })
}

const goodPush = `{"document":"0123456789abcdef0123456789abcdef","progress":"/body/p[1].0","percentage":0.5,"device":"PocketBook","device_id":"A1B2"}`

func TestKosyncPushStoresAndAcknowledgesWithServerTime(t *testing.T) {
	p := &fakeProgress{}
	w := kosyncProgressRequest(newTestKosync(p), http.MethodPut, "/kosync/syncs/progress", "good",
		`{"document":"0123456789abcdef0123456789abcdef","progress":"/body/p[1].0","percentage":0.5,"device":"PocketBook","device_id":"A1B2","metadata":{"title":"Faust","authors":"Goethe","filename":"faust.epub"}}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"document":"0123456789abcdef0123456789abcdef","timestamp":1795856400}`, w.Body.String())
	require.Len(t, p.pushes, 1)
	assert.Equal(t, "owner", p.owner)
	assert.Equal(t, pushClock, p.at)
	assert.Equal(t, domain.KosyncPush{
		Document: "0123456789abcdef0123456789abcdef", Progress: "/body/p[1].0", Percentage: 0.5, Device: "PocketBook", DeviceID: "A1B2",
		Metadata: domain.KosyncMetadata{Title: "Faust", Authors: "Goethe", Filename: "faust.epub"},
	}, p.pushes[0])
}

func TestKosyncPushRefusesBadFieldsWithTheReferenceBodies(t *testing.T) {
	const (
		invalid  = `{"code":2003,"message":"Invalid request"}`
		missing  = `{"code":2004,"message":"Field 'document' not provided."}`
		servable = `{"code":2007,"message":"Field 'document' contains characters the read route cannot serve."}`
	)
	cases := map[string]struct{ body, want string }{
		"no document":             {`{"progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, missing},
		"empty document":          {`{"document":"","progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, missing},
		"document with a colon":   {`{"document":"a:b","progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, missing},
		"document not a string":   {`{"document":7,"progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, missing},
		"unservable document":     {`{"document":"a-b","progress":"p","percentage":0.5,"device":"d","device_id":"i"}`, servable},
		"no progress":             {`{"document":"abc","percentage":0.5,"device":"d","device_id":"i"}`, invalid},
		"progress not a string":   {`{"document":"abc","progress":1,"percentage":0.5,"device":"d","device_id":"i"}`, invalid},
		"no percentage":           {`{"document":"abc","progress":"p","device":"d","device_id":"i"}`, invalid},
		"percentage out of range": {`{"document":"abc","progress":"p","percentage":2,"device":"d","device_id":"i"}`, invalid},
		"percentage not numeric":  {`{"document":"abc","progress":"p","percentage":"half","device":"d","device_id":"i"}`, invalid},
		"no device":               {`{"document":"abc","progress":"p","percentage":0.5,"device_id":"i"}`, invalid},
		"no device_id":            {`{"document":"abc","progress":"p","percentage":0.5,"device":"d"}`, invalid},
		"metadata not an object":  {`{"document":"abc","progress":"p","percentage":0.5,"device":"d","device_id":"i","metadata":"x"}`, invalid},
		"metadata title a number": {`{"document":"abc","progress":"p","percentage":0.5,"device":"d","device_id":"i","metadata":{"title":3}}`, invalid},
		"not JSON":                {`nope`, invalid},
		"too large":               {`{"document":"abc","progress":"` + strings.Repeat("x", 20<<10) + `"}`, invalid},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			p := &fakeProgress{}
			w := kosyncProgressRequest(newTestKosync(p), http.MethodPut, "/kosync/syncs/progress", "good", c.body)
			assert.Equal(t, http.StatusForbidden, w.Code)
			assert.JSONEq(t, c.want, w.Body.String())
			assert.Empty(t, p.pushes)
		})
	}
}

func TestKosyncPushAcceptsANumericStringPercentageAsTheReferenceDoes(t *testing.T) {
	p := &fakeProgress{}
	w := kosyncProgressRequest(newTestKosync(p), http.MethodPut, "/kosync/syncs/progress", "good",
		`{"document":"abc","progress":"p","percentage":"0.25","device":"d","device_id":"i"}`)
	require.Equal(t, http.StatusOK, w.Code)
	assert.InDelta(t, 0.25, p.pushes[0].Percentage, 1e-9)
}

func TestKosyncProgressNeedsADeviceCredential(t *testing.T) {
	p := &fakeProgress{hasData: true}
	h := newTestKosync(p)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/kosync/syncs/progress", goodPush},
		{http.MethodGet, "/kosync/syncs/progress/abc", ""},
	} {
		w := kosyncProgressRequest(h, c.method, c.path, "bad", c.body)
		assert.Equal(t, http.StatusUnauthorized, w.Code, c.method)
		assert.JSONEq(t, `{"code":2001,"message":"Unauthorized"}`, w.Body.String())
	}
	assert.Empty(t, p.pushes)
}

func TestKosyncPullAnswersWhatWasPushedOrAnEmptyObject(t *testing.T) {
	p := &fakeProgress{}
	h := newTestKosync(p)
	w := kosyncProgressRequest(h, http.MethodGet, "/kosync/syncs/progress/0123456789abcdef0123456789abcdef", "good", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "{}\n", w.Body.String())

	p.hasData = true
	p.stored = domain.KosyncProgress{Document: "0123456789abcdef0123456789abcdef", Progress: "/body/p[1].0", Percentage: 0.5, Device: "PocketBook", DeviceID: "A1B2", PushedAt: pushClock}
	w = kosyncProgressRequest(h, http.MethodGet, "/kosync/syncs/progress/0123456789abcdef0123456789abcdef", "good", "")
	assert.Equal(t, http.StatusOK, w.Code)
	assert.JSONEq(t, `{"document":"0123456789abcdef0123456789abcdef","percentage":0.5,"progress":"/body/p[1].0","device":"PocketBook","device_id":"A1B2","timestamp":1795856400}`, w.Body.String())
	assert.Equal(t, "no-store", w.Header().Get("Cache-Control"))
}

func TestKosyncPullOfAnUnservableDocumentIsRefusedLikeTheReference(t *testing.T) {
	p := &fakeProgress{hasData: true, stored: domain.KosyncProgress{Document: "x"}}
	w := kosyncProgressRequest(newTestKosync(p), http.MethodGet, "/kosync/syncs/progress/a-b", "good", "")
	assert.Equal(t, http.StatusForbidden, w.Code)
	assert.JSONEq(t, `{"code":2004,"message":"Field 'document' not provided."}`, w.Body.String())
}

func TestKosyncProgressStoreFailureIsA500(t *testing.T) {
	p := &fakeProgress{err: errors.New("db down")}
	h := newTestKosync(p)
	for _, c := range []struct{ method, path, body string }{
		{http.MethodPut, "/kosync/syncs/progress", goodPush},
		{http.MethodGet, "/kosync/syncs/progress/abc", ""},
	} {
		w := kosyncProgressRequest(h, c.method, c.path, "good", c.body)
		assert.Equal(t, http.StatusInternalServerError, w.Code, c.method)
		assert.JSONEq(t, `{"code":2000,"message":"Unknown server error."}`, w.Body.String())
	}
}

func TestKosyncPushQueuesTheResolutionOfItsDocumentsLookups(t *testing.T) {
	resolver := &fakeResolver{}
	h := newKosync(fakeDevices{}, &fakeProgress{}, func() time.Time { return pushClock }, WithLookupResolver(resolver))

	w := kosyncProgressRequest(h, http.MethodPut, "/kosync/syncs/progress", "good", goodPush)

	require.Equal(t, http.StatusOK, w.Code)
	assert.Equal(t, "owner", resolver.owner)
	assert.Equal(t, [][]string{{"0123456789abcdef0123456789abcdef"}}, resolver.digests)
}

func TestKosyncPushSucceedsWhenQueueingTheResolutionFails(t *testing.T) {
	h := newKosync(fakeDevices{}, &fakeProgress{}, func() time.Time { return pushClock }, WithLookupResolver(&fakeResolver{err: errors.New("queue down")}))

	w := kosyncProgressRequest(h, http.MethodPut, "/kosync/syncs/progress", "good", goodPush)

	assert.Equal(t, http.StatusOK, w.Code)
}
