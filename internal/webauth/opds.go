package webauth

import (
	"context"
	"errors"
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/auth"
)

// OPDSPrefix is where the Reading feed is mounted on the outer mux.
const OPDSPrefix = "/opds"

// RequireDeviceBasic authenticates HTTP Basic credentials as a Device: the
// username is the Device username and the password the Device password, whose
// MD5 hex is the key (ADR 0143). It exposes the owner and the Device in
// context. It never reads the session cookie, and every refusal is the same
// 401 with a Basic challenge whatever the cause, so KOReader asks again.
func RequireDeviceBasic(devices DeviceAuthenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		username, password, ok := r.BasicAuth()
		if !ok {
			challenge(w)
			return
		}
		identity, err := devices.AuthenticateDevice(r.Context(), username, auth.DeviceKey(password))
		switch {
		case errors.Is(err, auth.ErrInvalidDeviceCredential):
			challenge(w)
		case err != nil:
			log.Printf("opds: authenticate device: %v", err)
			http.Error(w, "internal server error", http.StatusInternalServerError)
		default:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), deviceKey{}, identity)))
		}
	})
}

func challenge(w http.ResponseWriter) {
	w.Header().Set("WWW-Authenticate", `Basic realm="Mouseion"`)
	w.Header().Set("Cache-Control", "no-store")
	http.Error(w, "unauthorized", http.StatusUnauthorized)
}

// NewOPDS returns the Reading feed behind Device Basic authentication. It is
// mounted outside the session-authenticated mux: it carries no CSRF token and
// no cookie. The feed handler reads the owner with DeviceFromContext.
func NewOPDS(devices DeviceAuthenticator, feed http.Handler) http.Handler {
	return RequireDeviceBasic(devices, feed)
}
