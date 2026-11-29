package webauth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/auth"
)

// keyedDevices accepts one Device whose key is the MD5 hex of "secret", so a
// test passes only when the middleware hashes the Basic password.
type keyedDevices struct{ err error }

func (k keyedDevices) AuthenticateDevice(_ context.Context, username, key string) (auth.DeviceIdentity, error) {
	if k.err != nil {
		return auth.DeviceIdentity{}, k.err
	}
	if username != "palma-k3f9" || key != auth.DeviceKey("secret") {
		return auth.DeviceIdentity{}, auth.ErrInvalidDeviceCredential
	}
	return auth.DeviceIdentity{OwnerID: "owner"}, nil
}

func opdsGet(h http.Handler, user, password string, basic bool) *httptest.ResponseRecorder {
	r := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/opds", nil)
	if basic {
		r.SetBasicAuth(user, password)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

func opdsHandler(t *testing.T, devices DeviceAuthenticator) http.Handler {
	t.Helper()
	return RequireDeviceBasic(devices, http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if d, ok := DeviceFromContext(r.Context()); !ok || d.OwnerID != "owner" {
			t.Errorf("device in context = %+v, %v", d, ok)
		}
		w.WriteHeader(http.StatusNoContent)
	}))
}

func TestOPDSAcceptsTheDevicePasswordAsBasicCredentials(t *testing.T) {
	if w := opdsGet(opdsHandler(t, keyedDevices{}), "palma-k3f9", "secret", true); w.Code != http.StatusNoContent {
		t.Fatalf("status = %d", w.Code)
	}
}

func TestOPDSRefusesEveryFailureWithABasicChallenge(t *testing.T) {
	h := opdsHandler(t, keyedDevices{})
	cases := map[string]*httptest.ResponseRecorder{
		"no header":      opdsGet(h, "", "", false),
		"wrong password": opdsGet(h, "palma-k3f9", "wrong", true),
		"wrong user":     opdsGet(h, "other", "secret", true),
	}
	for name, w := range cases {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, http.StatusUnauthorized, w.Code)
			require.Equal(t, `Basic realm="Mouseion"`, w.Header().Get("WWW-Authenticate"))
		})
	}
}

func TestOPDSReportsAnAuthenticatorFailureAsServerError(t *testing.T) {
	h := opdsHandler(t, keyedDevices{err: errors.New("database down")})
	if w := opdsGet(h, "palma-k3f9", "secret", true); w.Code != http.StatusInternalServerError || w.Header().Get("WWW-Authenticate") != "" {
		t.Fatalf("status = %d", w.Code)
	}
}
