package webauth

import (
	"io"
	"net/http"
)

// KosyncPrefix is where the kosync protocol is mounted on the outer mux.
const KosyncPrefix = "/kosync"

const maxKosyncBody = 1 << 20

// NewKosync returns the KOReader progress-sync server for Device credentials.
// It is mounted outside the session-authenticated mux: it carries no CSRF
// token and no cookie, only KOReader's own headers. A missing or different
// Accept header is served, not refused (ADR 0143).
func NewKosync(devices DeviceAuthenticator) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /users/auth", RequireDevice(devices, http.HandlerFunc(kosyncAuth)))
	mux.HandleFunc("POST /users/create", kosyncRegister)
	return http.StripPrefix(KosyncPrefix, mux)
}

func kosyncAuth(w http.ResponseWriter, _ *http.Request) {
	writeDeviceJSON(w, http.StatusOK, map[string]string{"authorized": "OK"})
}

// kosyncRegister refuses every registration: a Device is added in the web app.
func kosyncRegister(w http.ResponseWriter, r *http.Request) {
	r.Body = http.MaxBytesReader(w, r.Body, maxKosyncBody)
	if _, err := io.Copy(io.Discard, r.Body); err != nil {
		writeDeviceJSON(w, http.StatusRequestEntityTooLarge, deviceError{Code: 2000, Message: "Request body too large."})
		return
	}
	writeDeviceJSON(w, http.StatusPaymentRequired, deviceError{Code: 2005, Message: "User registration is disabled."})
}
