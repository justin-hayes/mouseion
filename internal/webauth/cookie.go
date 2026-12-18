package webauth

import "net/http"

// CookieName maps an app cookie's base name to the name in effect for this
// public address. Under https:// it carries the __Host- prefix, pinning the
// cookie to this host and path / (ADR 0201 §5); unset or http:// keeps the
// base name.
func (p PublicAddress) CookieName(base string) string {
	if p.HTTPS() {
		return "__Host-" + base
	}
	return base
}

// NewCookie builds every app cookie from its active name. The Secure flag
// follows whether the public address from MOUSEION_PUBLIC_URL is https://
// (ADR 0201 §5), so the policy is decided here rather than at each call site.
func NewCookie(name, value string, publicAddress PublicAddress, maxAge int) *http.Cookie {
	//nolint:gosec // Secure is set only for an https public URL; plain HTTP is supported (ADR 0201 §5).
	return &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: publicAddress.HTTPS(), SameSite: http.SameSiteLaxMode, MaxAge: maxAge}
}
