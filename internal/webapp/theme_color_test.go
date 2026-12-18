package webapp

import (
	"bytes"
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestThemeColorFollowsThePageTheme(t *testing.T) {
	t.Parallel()
	render := func(page func(context.Context, *bytes.Buffer) error, cookie string) string {
		request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
		if cookie != "" {
			//nolint:gosec // a test request cookie; attributes matter only on responses.
			request.AddCookie(&http.Cookie{Name: themeCookie, Value: cookie})
		}
		h := &Handler{services: Services{PublicAddress: mustParsePublicAddress(t, "")}}
		var out bytes.Buffer
		require.NoError(t, page(h.withTheme(request).Context(), &out))
		return out.String()
	}
	signedIn := &domain.User{Username: "justin"}
	pages := map[string]func(context.Context, *bytes.Buffer) error{
		"sign-in": func(ctx context.Context, out *bytes.Buffer) error {
			return LoginPage("csrf", "", "/", false).Render(ctx, out)
		},
		"signed-in": func(ctx context.Context, out *bytes.Buffer) error {
			return ShellLayout("T", signedIn, "csrf", NavigationReading).Render(ctx, out)
		},
	}
	for pageName, page := range pages {
		for _, tc := range []struct {
			name     string
			cookie   string
			wantTags []string
		}{
			{
				name:   "system",
				cookie: "",
				wantTags: []string{
					`<meta name="theme-color" media="(prefers-color-scheme: light)" content="#F5F6F3">`,
					`<meta name="theme-color" media="(prefers-color-scheme: dark)" content="#12181E">`,
				},
			},
			{
				name:     "light",
				cookie:   "light",
				wantTags: []string{`<meta name="theme-color" content="#F5F6F3">`},
			},
			{
				name:     "dark",
				cookie:   "dark",
				wantTags: []string{`<meta name="theme-color" content="#12181E">`},
			},
		} {
			t.Run(pageName+"/"+tc.name, func(t *testing.T) {
				t.Parallel()
				body := render(page, tc.cookie)
				assert.Equal(t, len(tc.wantTags), strings.Count(body, `<meta name="theme-color"`))
				for _, tag := range tc.wantTags {
					assert.Equal(t, 1, strings.Count(body, tag), "expected exactly one %s", tag)
				}
			})
		}
	}
}

func TestThemeColorConstantsMatchGroundTokens(t *testing.T) {
	t.Parallel()
	tokens, err := os.ReadFile("styles/tokens.css")
	require.NoError(t, err)
	light, dark := themeTokens(t, string(tokens))
	assert.Equal(t, themeColorLight, light["ground"], "theme-color light must match --ground in tokens.css")
	assert.Equal(t, themeColorDark, dark["ground"], "theme-color dark must match --ground in tokens.css")
}
