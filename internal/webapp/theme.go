package webapp

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/justin-hayes/mouseion/internal/webauth"
)

// themeCookie holds the browser's Appearance choice. It belongs to the
// browser, not the account, so logging out leaves it in place.
const themeCookie = "mouseion_theme"

const themeCookieMaxAge = 365 * 24 * 60 * 60

// theme is the Appearance choice: system follows the operating system, light
// and dark override it through data-theme on <html>.
type theme string

const (
	themeSystem theme = "system"
	themeLight  theme = "light"
	themeDark   theme = "dark"
)

type themeContextKey struct{}

// parseTheme maps a submitted form value to a theme; ok is false for anything
// that is not system, light or dark.
func parseTheme(value string) (t theme, ok bool) {
	switch t = theme(value); t {
	case themeSystem, themeLight, themeDark:
		return t, true
	}
	return themeSystem, false
}

// themeFromRequest reads the cookie; a missing, empty or unknown value is system.
func themeFromRequest(r *http.Request) theme {
	c, err := r.Cookie(themeCookie)
	if err != nil {
		return themeSystem
	}
	if t, ok := parseTheme(c.Value); ok && t != themeSystem {
		return t
	}
	return themeSystem
}

// themeFromContext is the request's theme, system when none was resolved.
func themeFromContext(ctx context.Context) theme {
	if t, ok := ctx.Value(themeContextKey{}).(theme); ok {
		return t
	}
	return themeSystem
}

// dataTheme is the data-theme attribute value: empty (no attribute) for system.
func (t theme) dataTheme() string {
	if t == themeLight || t == themeDark {
		return string(t)
	}
	return ""
}

// themeAttributes is the data-theme attribute for <html>, none for system.
func themeAttributes(ctx context.Context) templ.Attributes {
	if value := themeFromContext(ctx).dataTheme(); value != "" {
		return templ.Attributes{"data-theme": value}
	}
	return nil
}

type returnPathContextKey struct{}

// returnPathFromContext is the path of the page being rendered, which the
// Appearance form sends back so the learner returns to it.
func returnPathFromContext(ctx context.Context) string {
	if path, ok := ctx.Value(returnPathContextKey{}).(string); ok {
		return webauth.SafeReturnPath(path)
	}
	return "/"
}

func themeLabel(t theme) string {
	switch t {
	case themeLight:
		return "Light"
	case themeDark:
		return "Dark"
	case themeSystem:
		return "System"
	}
	return "System"
}

// withTheme resolves the theme once per request for the shared layout.
func withTheme(r *http.Request) *http.Request {
	ctx := context.WithValue(r.Context(), themeContextKey{}, themeFromRequest(r))
	return r.WithContext(context.WithValue(ctx, returnPathContextKey{}, r.URL.RequestURI()))
}

// setAppearance stores the choice in the theme cookie and returns to the page
// the learner was on, or home when the return target is not a local path.
func (h *Handler) setAppearance(w http.ResponseWriter, r *http.Request) {
	if !h.checkCSRF(w, r) {
		return
	}
	choice, ok := parseTheme(r.FormValue("theme"))
	if !ok {
		http.Error(w, "invalid theme", http.StatusBadRequest)
		return
	}
	value, maxAge := string(choice), themeCookieMaxAge
	if choice == themeSystem {
		value, maxAge = "", -1
	}
	http.SetCookie(w, webauth.NewCookie(themeCookie, value, h.services.SecureCookies, maxAge))
	redirect(w, r, r.FormValue("return"))
}
