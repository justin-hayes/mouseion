package webauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
)

type fakeDevices struct{ err error }

func (f fakeDevices) AuthenticateDevice(_ context.Context, username, key string) (auth.DeviceIdentity, error) {
	if f.err != nil {
		return auth.DeviceIdentity{}, f.err
	}
	if username != "palma-k3f9" || key != "good" {
		return auth.DeviceIdentity{}, auth.ErrInvalidDeviceCredential
	}
	return auth.DeviceIdentity{OwnerID: "owner"}, nil
}

func kosyncGet(h http.Handler, user, key string) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/kosync/users/auth", nil)
	r.Header.Set("X-Auth-User", user)
	r.Header.Set("X-Auth-Key", key)
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func TestKosyncAuthAnswersTheReferenceServersBodies(t *testing.T) {
	h := NewKosync(fakeDevices{}, &fakeProgress{}, time.Now)
	if w := kosyncGet(h, "palma-k3f9", "good"); w.Code != http.StatusOK || w.Body.String() != `{"authorized":"OK"}`+"\n" {
		t.Fatalf("good = %d %q", w.Code, w.Body.String())
	}
	w := kosyncGet(h, "palma-k3f9", "bad")
	if w.Code != http.StatusUnauthorized || w.Body.String() != `{"code":2001,"message":"Unauthorized"}`+"\n" || w.Header().Get("Content-Type") != "application/json" {
		t.Fatalf("bad = %d %q %q", w.Code, w.Body.String(), w.Header().Get("Content-Type"))
	}
}

func TestKosyncAuthStoreFailureIsNot401(t *testing.T) {
	w := kosyncGet(NewKosync(fakeDevices{err: errors.New("db down")}, &fakeProgress{}, time.Now), "u", "k")
	if w.Code != http.StatusInternalServerError {
		t.Fatalf("code = %d, want 500 so KOReader retries rather than treating it as a refusal", w.Code)
	}
}

func TestRequireDeviceExposesIdentityAndIgnoresTheSessionCookie(t *testing.T) {
	var got auth.DeviceIdentity
	h := RequireDevice(fakeDevices{}, http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got, _ = DeviceFromContext(r.Context())
	}))
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/", nil)
	r.AddCookie(NewCookie(CookieName, "anything", PublicAddress{}, 60))
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	if w.Code != http.StatusUnauthorized || got.OwnerID != "" {
		t.Fatalf("cookie alone: code %d identity %+v", w.Code, got)
	}
	r.Header.Set("X-Auth-User", "palma-k3f9")
	r.Header.Set("X-Auth-Key", "good")
	h.ServeHTTP(httptest.NewRecorder(), r)
	if got.OwnerID != "owner" {
		t.Fatalf("identity = %+v", got)
	}
}
