package webapp

import (
	"bytes"
	"context"
	"encoding/json"
	"image/png"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type webManifest struct {
	Name            string `json:"name"`
	ShortName       string `json:"short_name"`
	ID              string `json:"id"`
	StartURL        string `json:"start_url"`
	Scope           string `json:"scope"`
	Display         string `json:"display"`
	ThemeColor      string `json:"theme_color"`
	BackgroundColor string `json:"background_color"`
	Icons           []struct {
		Src     string `json:"src"`
		Sizes   string `json:"sizes"`
		Type    string `json:"type"`
		Purpose string `json:"purpose"`
	} `json:"icons"`
	Shortcuts []struct {
		Name  string `json:"name"`
		URL   string `json:"url"`
		Icons []struct {
			Src   string `json:"src"`
			Sizes string `json:"sizes"`
			Type  string `json:"type"`
		} `json:"icons"`
	} `json:"shortcuts"`
}

func fetchStatic(t *testing.T, path string) *httptest.ResponseRecorder {
	t.Helper()
	request := httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil)
	response := httptest.NewRecorder()
	StaticHandler().ServeHTTP(response, request)
	return response
}

func fetchManifest(t *testing.T) webManifest {
	t.Helper()
	response := fetchStatic(t, "/static/manifest.webmanifest")
	require.Equal(t, http.StatusOK, response.Code)
	require.Equal(t, "application/manifest+json", response.Header().Get("Content-Type"))
	var manifest webManifest
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &manifest))
	return manifest
}

func TestManifestIsServedWithoutSessionAsInstallableWebApp(t *testing.T) {
	t.Parallel()
	manifest := fetchManifest(t)

	assert.Equal(t, "Mouseion", manifest.Name)
	assert.Equal(t, "Mouseion", manifest.ShortName)
	assert.Equal(t, "/", manifest.ID)
	assert.Equal(t, "/", manifest.StartURL)
	assert.Equal(t, "/", manifest.Scope)
	assert.Equal(t, "standalone", manifest.Display)
	assert.Equal(t, "#F5F6F3", manifest.ThemeColor)
	assert.Equal(t, "#F5F6F3", manifest.BackgroundColor)

	require.Len(t, manifest.Icons, 2)
	sizes := make([]string, 0, len(manifest.Icons))
	for _, icon := range manifest.Icons {
		sizes = append(sizes, icon.Sizes)
		assert.Equal(t, "image/png", icon.Type, icon.Src)
		assert.True(t, strings.HasPrefix(icon.Src, "/static/"), icon.Src)
		if icon.Sizes == "512x512" {
			assert.Contains(t, strings.Fields(icon.Purpose), "any", "the 512px icon also serves as a regular icon")
			assert.Contains(t, strings.Fields(icon.Purpose), "maskable", "the 512px icon is the maskable one")
		}
		if icon.Sizes == "192x192" {
			assert.Contains(t, strings.Fields(icon.Purpose), "any", "the 192px icon serves as a regular icon")
		}
	}
	assert.ElementsMatch(t, []string{"192x192", "512x512"}, sizes)
}

func TestManifestOffersStudyShortcutWithinScope(t *testing.T) {
	t.Parallel()
	manifest := fetchManifest(t)

	require.Len(t, manifest.Shortcuts, 1)
	shortcut := manifest.Shortcuts[0]
	assert.Equal(t, "Study", shortcut.Name)
	assert.Equal(t, "/study", shortcut.URL)
	assert.True(t, strings.HasPrefix(shortcut.URL, manifest.Scope), "shortcut url %q is inside scope %q", shortcut.URL, manifest.Scope)

	manifestIcons := make(map[string]bool, len(manifest.Icons))
	for _, icon := range manifest.Icons {
		manifestIcons[icon.Src] = true
	}
	require.NotEmpty(t, shortcut.Icons)
	for _, icon := range shortcut.Icons {
		assert.True(t, manifestIcons[icon.Src], "shortcut icon %q is one of the manifest icons", icon.Src)
		response := fetchStatic(t, icon.Src)
		require.Equal(t, http.StatusOK, response.Code)
		assert.Equal(t, "image/png", response.Header().Get("Content-Type"))
	}
}

var (
	linkTagPattern   = regexp.MustCompile(`<link\b[^>]*>`)
	attributePattern = regexp.MustCompile(`([a-zA-Z-]+)="([^"]*)"`)
)

func linkByRel(t *testing.T, html, rel string) map[string]string {
	t.Helper()
	for _, tag := range linkTagPattern.FindAllString(html, -1) {
		attributes := make(map[string]string)
		for _, match := range attributePattern.FindAllStringSubmatch(tag, -1) {
			attributes[match[1]] = match[2]
		}
		if attributes["rel"] == rel {
			return attributes
		}
	}
	t.Fatalf("page has no <link rel=%q>: %s", rel, html)
	return nil
}

func TestSharedLayoutLinksManifestAndIconsOnSignInAndSignedInPages(t *testing.T) {
	t.Parallel()
	var login, signedIn bytes.Buffer
	require.NoError(t, LoginPage("csrf", "", "/reading", false).Render(context.Background(), &login))
	require.NoError(t, ShellLayout("Reading", &domain.User{Username: "learner"}, "csrf", NavigationReading).Render(context.Background(), &signedIn))

	pages := []struct {
		name string
		html string
	}{
		{name: "sign-in", html: login.String()},
		{name: "signed-in", html: signedIn.String()},
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			assert.Equal(t, "/static/manifest.webmanifest", linkByRel(t, page.html, "manifest")["href"])
			icon := linkByRel(t, page.html, "icon")
			assert.NotEmpty(t, icon["href"])
			assert.Equal(t, "image/png", icon["type"])
			appleTouchIcon := linkByRel(t, page.html, "apple-touch-icon")
			assert.NotEmpty(t, appleTouchIcon["href"])
		})
	}
}

func TestSharedLayoutDeclaresIOSHomeScreenWebAppOnSignInAndSignedInPages(t *testing.T) {
	t.Parallel()
	var login, signedIn bytes.Buffer
	require.NoError(t, LoginPage("csrf", "", "/reading", false).Render(context.Background(), &login))
	require.NoError(t, ShellLayout("Reading", &domain.User{Username: "learner"}, "csrf", NavigationReading).Render(context.Background(), &signedIn))

	pages := []struct {
		name string
		html string
	}{
		{name: "sign-in", html: login.String()},
		{name: "signed-in", html: signedIn.String()},
	}
	for _, page := range pages {
		t.Run(page.name, func(t *testing.T) {
			for _, tag := range []string{
				`<meta name="apple-mobile-web-app-capable" content="yes">`,
				`<meta name="apple-mobile-web-app-title" content="Mouseion">`,
				`<meta name="apple-mobile-web-app-status-bar-style" content="default">`,
			} {
				assert.Equal(t, 1, strings.Count(page.html, tag), "expected exactly one %s", tag)
			}
		})
	}
}

type iconClaim struct {
	path   string
	sizes  string
	source string
}

func TestManifestAndLayoutIconsAreServedWithoutSessionAtTheirDeclaredSizes(t *testing.T) {
	t.Parallel()
	manifest := fetchManifest(t)
	var login bytes.Buffer
	require.NoError(t, LoginPage("csrf", "", "/reading", false).Render(context.Background(), &login))

	claims := make([]iconClaim, 0, len(manifest.Icons)+2)
	for _, icon := range manifest.Icons {
		claims = append(claims, iconClaim{path: icon.Src, sizes: icon.Sizes, source: "manifest"})
	}
	for _, rel := range []string{"icon", "apple-touch-icon"} {
		link := linkByRel(t, login.String(), rel)
		require.NotEmpty(t, link["href"], rel)
		require.NotEmpty(t, link["sizes"], "%s link declares its size", rel)
		claims = append(claims, iconClaim{path: link["href"], sizes: link["sizes"], source: rel})
	}

	for _, claim := range claims {
		t.Run(claim.source+" "+claim.path, func(t *testing.T) {
			width, height, ok := parseIconSizes(claim.sizes)
			require.True(t, ok, "declared sizes %q for %s", claim.sizes, claim.path)

			response := fetchStatic(t, claim.path)
			require.Equal(t, http.StatusOK, response.Code)
			assert.Equal(t, "image/png", response.Header().Get("Content-Type"))
			config, err := png.DecodeConfig(bytes.NewReader(response.Body.Bytes()))
			require.NoError(t, err, "decode PNG at %s", claim.path)
			assert.Equal(t, width, config.Width, "width of %s", claim.path)
			assert.Equal(t, height, config.Height, "height of %s", claim.path)
		})
	}
}

func parseIconSizes(sizes string) (int, int, bool) {
	widthText, heightText, found := strings.Cut(sizes, "x")
	if !found {
		return 0, 0, false
	}
	width, err := strconv.Atoi(widthText)
	if err != nil {
		return 0, 0, false
	}
	height, err := strconv.Atoi(heightText)
	if err != nil {
		return 0, 0, false
	}
	return width, height, width > 0 && height > 0
}
