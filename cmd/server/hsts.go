package main

import (
	"net/http"

	"github.com/justin-hayes/mouseion/internal/webauth"
)

const (
	strictTransportSecurityHeader = "Strict-Transport-Security"
	// strictTransportSecurityValue is ADR 0201 §5: one year, with no
	// includeSubDomains and no preload.
	strictTransportSecurityValue = "max-age=31536000"
)

// withStrictTransportSecurity adds the HSTS header to every response when the
// public URL is https:// and returns next unchanged otherwise. The header is
// set before next serves so error responses carry it too.
func withStrictTransportSecurity(publicAddress webauth.PublicAddress, next http.Handler) http.Handler {
	if !publicAddress.HTTPS() {
		return next
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set(strictTransportSecurityHeader, strictTransportSecurityValue)
		next.ServeHTTP(w, r)
	})
}
