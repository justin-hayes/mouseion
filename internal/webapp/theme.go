package webapp

import (
	"context"
	"net/http"
	"net/url"

	"github.com/a-h/templ"

	"github.com/justin-hayes/mouseion/internal/webauth"
)

// themeCookie is the base name of the browser's Appearance choice; the active
// name comes from PublicAddress.CookieName, which adds __Host- under https://.
// It belongs to the browser, not the account, so logging out leaves it in
// place.
const themeCookie = "mouseion_theme"

const themeCookieMaxAge = 365 * 24 * 60 * 60

// themeColorLight and themeColorDark are the browser status bar colours for
// each theme; they must match --ground in styles/tokens.css.
const (
	themeColorLight = "#F5F6F3"
	themeColorDark  = "#12181E"
)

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

// themeFromRequest reads the active cookie; a missing, empty or unknown value
// is system.
func (h *Handler) themeFromRequest(r *http.Request) theme {
	c, err := r.Cookie(h.services.PublicAddress.CookieName(themeCookie))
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

// appearanceReturnPath is the page the Appearance form was submitted from: the
// path and query of a same-origin Referer, or home. Browsers send it on a
// same-origin form POST without JavaScript, and it carries any URL HTMX pushed
// after the page loaded. Reading it from the request, not a hidden field, keeps
// the page from echoing its own URL (which can name another owner's records).
func appearanceReturnPath(r *http.Request) string {
	referer, err := url.Parse(r.Referer())
	if err != nil || referer.Host != r.Host {
		return "/"
	}
	return webauth.SafeReturnPath(referer.RequestURI())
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
func (h *Handler) withTheme(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), themeContextKey{}, h.themeFromRequest(r)))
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
	http.SetCookie(w, webauth.NewCookie(h.services.PublicAddress.CookieName(themeCookie), value, h.services.PublicAddress, maxAge))
	redirect(w, r, appearanceReturnPath(r))
}
