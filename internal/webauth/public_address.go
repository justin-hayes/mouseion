package webauth

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
)

// PublicURLEnvVar names the environment variable that sets Mouseion's public
// address (ADR 0201 §4).
const PublicURLEnvVar = "MOUSEION_PUBLIC_URL"

// PublicAddress is the address Mouseion is reached at, built once at startup
// from MOUSEION_PUBLIC_URL. Its zero value is the unset mode: HTTPS hardening
// does not apply and addresses fall back to the request.
type PublicAddress struct {
	scheme string
	host   string
}

// ParsePublicAddress reads MOUSEION_PUBLIC_URL. An empty value is the unset
// fallback mode. Anything set must be an absolute http or https URL with a
// host and no path, query or fragment (a trailing slash is allowed).
func ParsePublicAddress(raw string) (PublicAddress, error) {
	value := strings.TrimSpace(raw)
	if value == "" {
		return PublicAddress{}, nil
	}
	u, err := url.Parse(value)
	if err != nil {
		return PublicAddress{}, fmt.Errorf("%s is not a valid URL: %w", PublicURLEnvVar, err)
	}
	scheme := strings.ToLower(u.Scheme)
	if scheme != "http" && scheme != "https" {
		return PublicAddress{}, fmt.Errorf("%s must be an absolute http or https URL, got %q", PublicURLEnvVar, raw)
	}
	if u.Opaque != "" || u.Host == "" {
		return PublicAddress{}, fmt.Errorf("%s must include a host, got %q", PublicURLEnvVar, raw)
	}
	if u.User != nil {
		return PublicAddress{}, fmt.Errorf("%s must not include credentials, got %q", PublicURLEnvVar, raw)
	}
	if u.Path != "" && u.Path != "/" {
		return PublicAddress{}, fmt.Errorf("%s must not include a path, query or fragment, got %q", PublicURLEnvVar, raw)
	}
	if u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return PublicAddress{}, fmt.Errorf("%s must not include a path, query or fragment, got %q", PublicURLEnvVar, raw)
	}
	return PublicAddress{scheme: scheme, host: u.Host}, nil
}

// HTTPS reports whether HTTPS hardening applies, which it does when the
// public URL is https://.
func (p PublicAddress) HTTPS() bool { return p.scheme == "https" }

// Address is the absolute address for path. When the public URL is https:// it
// uses that origin; when it is unset or http://, and on the zero value, it
// falls back to the request's host and scheme (ADR 0201 §4).
func (p PublicAddress) Address(r *http.Request, path string) string {
	scheme, host := "http", r.Host
	if r.TLS != nil {
		scheme = "https"
	}
	if p.HTTPS() {
		scheme, host = "https", p.host
	}
	return (&url.URL{Scheme: scheme, Host: host, Path: path}).String()
}
