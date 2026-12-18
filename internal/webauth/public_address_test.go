package webauth

import (
	"crypto/tls"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestParsePublicAddressValidatesAndReportsHTTPS(t *testing.T) {
	tests := []struct {
		name      string
		value     string
		wantHTTPS bool
		wantErr   string
	}{
		{name: "unset", value: "", wantHTTPS: false},
		{name: "whitespace only", value: "   ", wantHTTPS: false},
		{name: "https", value: "https://mouseion.example.ts.net", wantHTTPS: true},
		{name: "http", value: "http://mouseion.example.ts.net", wantHTTPS: false},
		{name: "https with trailing slash", value: "https://mouseion.example.ts.net/", wantHTTPS: true},
		{name: "surrounding whitespace", value: "  https://mouseion.example.ts.net  ", wantHTTPS: true},
		{name: "relative URL", value: "mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "scheme-relative URL", value: "//mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "missing host", value: "https://", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "opaque URL", value: "https:mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "unsupported scheme", value: "ftp://mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "path", value: "https://mouseion.example.ts.net/kosync", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "directory path", value: "https://mouseion.example.ts.net/app/", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "query", value: "https://mouseion.example.ts.net?x=1", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "empty query", value: "https://mouseion.example.ts.net?", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "fragment", value: "https://mouseion.example.ts.net#top", wantErr: "MOUSEION_PUBLIC_URL"},
		{name: "credentials", value: "https://user:pass@mouseion.example.ts.net", wantErr: "MOUSEION_PUBLIC_URL"}, //nolint:gosec // rejected test input, not a credential.
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.value)
			if tt.wantErr != "" {
				require.ErrorContains(t, err, tt.wantErr)
				return
			}
			require.NoError(t, err)
			assert.Equal(t, tt.wantHTTPS, address.HTTPS())
		})
	}
}

func TestPublicAddressBuildsAbsoluteAddressForPath(t *testing.T) {
	tests := []struct {
		name        string
		configured  string
		requestTLS  bool
		requestHost string
		headers     map[string]string
		path        string
		want        string
	}{
		{
			name: "unset uses the request host and http", configured: "", requestHost: "other.example",
			path: "/kosync", want: "http://other.example/kosync",
		},
		{
			name: "unset uses the request TLS scheme", configured: "", requestTLS: true, requestHost: "other.example",
			path: "/opds", want: "https://other.example/opds",
		},
		{
			name: "unset empty path has no trailing slash", configured: "", requestHost: "other.example:8080",
			path: "", want: "http://other.example:8080",
		},
		{
			name: "https uses the configured origin over a plain request", configured: "https://mouseion.example.ts.net",
			requestHost: "other.example", path: "/kosync", want: "https://mouseion.example.ts.net/kosync",
		},
		{
			name: "https ignores the request host and TLS", configured: "https://mouseion.example.ts.net",
			requestTLS: true, requestHost: "other.example", path: "/opds", want: "https://mouseion.example.ts.net/opds",
		},
		{
			name: "https empty path has no trailing slash", configured: "https://mouseion.example.ts.net",
			requestHost: "other.example", path: "", want: "https://mouseion.example.ts.net",
		},
		{
			name: "https trailing slash does not double the path", configured: "https://mouseion.example.ts.net/",
			requestHost: "other.example", path: "/kosync", want: "https://mouseion.example.ts.net/kosync",
		},
		{
			name: "http uses the request host and http", configured: "http://mouseion.example.ts.net",
			requestHost: "other.example", path: "/kosync", want: "http://other.example/kosync",
		},
		{
			name: "http over TLS uses the request https scheme", configured: "http://mouseion.example.ts.net",
			requestTLS: true, requestHost: "other.example", path: "/opds", want: "https://other.example/opds",
		},
		{
			name: "https ignores X-Forwarded headers", configured: "https://mouseion.example.ts.net",
			requestHost: "other.example", headers: map[string]string{"X-Forwarded-Host": "spoofed.example", "X-Forwarded-Proto": "http"},
			path: "/kosync", want: "https://mouseion.example.ts.net/kosync",
		},
		{
			name: "unset ignores X-Forwarded headers", configured: "", requestHost: "other.example",
			headers: map[string]string{"X-Forwarded-Host": "spoofed.example", "X-Forwarded-Proto": "https"},
			path:    "/kosync", want: "http://other.example/kosync",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			address, err := ParsePublicAddress(tt.configured)
			require.NoError(t, err)
			request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "http://placeholder/", http.NoBody)
			request.Host = tt.requestHost
			if tt.requestTLS {
				request.TLS = &tls.ConnectionState{}
			}
			for name, value := range tt.headers {
				request.Header.Set(name, value)
			}
			assert.Equal(t, tt.want, address.Address(request, tt.path))
		})
	}
}
