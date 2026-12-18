package webauth

import "net/http"

// NewCookie builds every app cookie. The Secure flag follows whether the
// public address from MOUSEION_PUBLIC_URL is https:// (ADR 0201 §5), so the
// policy is decided here rather than at each call site.
func NewCookie(name, value string, publicAddress PublicAddress, maxAge int) *http.Cookie {
	//nolint:gosec // Secure is set only for an https public URL; plain HTTP is supported (ADR 0201 §5).
	return &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: publicAddress.HTTPS(), SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}
