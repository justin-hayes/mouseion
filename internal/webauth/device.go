package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/auth"
)

type deviceKey struct{}

// DeviceAuthenticator verifies a Device credential; *auth.DeviceService is one.
type DeviceAuthenticator interface {
	AuthenticateDevice(ctx context.Context, username, key string) (auth.DeviceIdentity, error)
}

// DeviceFromContext returns the owner and Device RequireDevice verified.
func DeviceFromContext(ctx context.Context) (auth.DeviceIdentity, bool) {
	d, ok := ctx.Value(deviceKey{}).(auth.DeviceIdentity)
	return d, ok
}

// The kosync error envelope: exactly a code and a message.
type deviceError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
}

var (
	errUnauthorized = deviceError{Code: 2001, Message: "Unauthorized"}
	errUnknown      = deviceError{Code: 2000, Message: "Unknown server error."}
)

func writeDeviceJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("kosync: write response: %v", err)
	}
}

// RequireDevice authenticates KOReader's x-auth-user and x-auth-key headers and
// exposes the owner and the Device in context. It never reads or sets the
// session cookie, and every refusal is the same JSON 401 whatever the cause.
func RequireDevice(devices DeviceAuthenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := devices.AuthenticateDevice(r.Context(), r.Header.Get("X-Auth-User"), r.Header.Get("X-Auth-Key"))
		switch {
		case errors.Is(err, auth.ErrInvalidDeviceCredential):
			writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		case err != nil:
			writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		default:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, identity)))
		}
	})
}
