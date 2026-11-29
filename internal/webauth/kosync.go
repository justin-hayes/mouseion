package webauth

import (
	"net/http"
	"time"
)

// KosyncPrefix is where the kosync protocol is mounted on the outer mux.
const KosyncPrefix = "/kosync"

// NewKosync returns the KOReader progress-sync server for Device credentials.
// It is mounted outside the session-authenticated mux: it carries no CSRF
// token and no cookie, only KOReader's own headers. A missing or different
// Accept header is served, not refused (ADR 0143).
func NewKosync(devices DeviceAuthenticator, progress KosyncProgressStore, options ...KosyncOption) http.Handler {
	return newKosync(devices, progress, time.Now, options...)
}

// KosyncOption configures the kosync surface.
type KosyncOption func(*kosyncProgress)

// WithLookupResolver queues the resolution of a document's Lookups after a push
// of its progress, which links a Book that carries the digest.
func WithLookupResolver(resolver LookupResolver) KosyncOption {
	return func(k *kosyncProgress) { k.resolver = resolver }
}

func newKosync(devices DeviceAuthenticator, progress KosyncProgressStore, now func() time.Time, options ...KosyncOption) http.Handler {
	k := kosyncProgress{store: progress, now: now}
	for _, option := range options {
		option(&k)
	}
	mux := http.NewServeMux()
	mux.Handle("GET /users/auth", RequireDevice(devices, http.HandlerFunc(kosyncAuth)))
	mux.HandleFunc("POST /users/create", kosyncRegister)
	mux.Handle("PUT /syncs/progress", RequireDevice(devices, http.HandlerFunc(k.putProgress)))
	mux.Handle("GET /syncs/progress/{document}", RequireDevice(devices, http.HandlerFunc(k.getProgress)))
	return http.StripPrefix(KosyncPrefix, mux)
}

func kosyncAuth(w http.ResponseWriter, _ *http.Request) {
	writeDeviceJSON(w, http.StatusOK, map[string]string{"authorized": "OK"})
}

// kosyncRegister refuses every registration without reading the body: a
// Device is added in the web app.
func kosyncRegister(w http.ResponseWriter, _ *http.Request) {
	writeDeviceJSON(w, http.StatusPaymentRequired, deviceError{Code: 2005, Message: "User registration is disabled."})
}
