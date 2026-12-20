package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"

	"github.com/justin-hayes/mouseion/internal/auth"
)

// CalibrePrefix is where the Calibre push surface is mounted on the outer mux.
const CalibrePrefix = "/calibre/v1"

// CalibrePluginVersion is the plugin version this server expects.
const CalibrePluginVersion = "0.3.0"

type calibreKey struct{}

// CalibreAuthenticator verifies a Calibre library credential;
// *auth.CalibreService is one.
type CalibreAuthenticator interface {
	AuthenticateCalibreLibrary(ctx context.Context, username, key string) (auth.CalibreIdentity, error)
}

// CalibreFromContext returns the owner and Calibre library RequireCalibre verified.
func CalibreFromContext(ctx context.Context) (auth.CalibreIdentity, bool) {
	c, ok := ctx.Value(calibreKey{}).(auth.CalibreIdentity)
	return c, ok
}

type calibreError struct {
	Error string `json:"error"`
}

func writeCalibreJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if err := json.NewEncoder(w).Encode(body); err != nil {
		log.Printf("calibre: write response: %v", err)
	}
}

// RequireCalibre authenticates the plugin's X-Auth-User and X-Auth-Key headers
// (the Calibre library's password itself, checked against Calibre libraries
// only) and exposes
// the owner and the Calibre library in context. It never reads or sets the
// session cookie, and every refusal is the same JSON 401 whatever the cause.
func RequireCalibre(libraries CalibreAuthenticator, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := libraries.AuthenticateCalibreLibrary(r.Context(), r.Header.Get("X-Auth-User"), r.Header.Get("X-Auth-Key"))
		switch {
		case errors.Is(err, auth.ErrInvalidCalibreCredential):
			writeCalibreJSON(w, http.StatusUnauthorized, calibreError{Error: "unauthorized"})
		case err != nil:
			writeCalibreJSON(w, http.StatusInternalServerError, calibreError{Error: "server error"})
		default:
			next.ServeHTTP(w, r.WithContext(context.WithValue(r.Context(), calibreKey{}, identity)))
		}
	})
}

// NewCalibre returns the Calibre push surface: GET /version, POST /books
// served by push, and POST /books/check served by check, both behind the same
// credential (a nil handler leaves its route unmounted). It is mounted outside
// the session-authenticated mux: it carries no CSRF token and no cookie, only
// the plugin's credential headers (ADR 0144).
func NewCalibre(libraries CalibreAuthenticator, push, check http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /version", RequireCalibre(libraries, http.HandlerFunc(calibreVersion)))
	if push != nil {
		mux.Handle("POST /books", RequireCalibre(libraries, push))
	}
	if check != nil {
		mux.Handle("POST /books/check", RequireCalibre(libraries, check))
	}
	return http.StripPrefix(CalibrePrefix, mux)
}

func calibreVersion(w http.ResponseWriter, _ *http.Request) {
	writeCalibreJSON(w, http.StatusOK, map[string]string{"plugin_version": CalibrePluginVersion})
}
