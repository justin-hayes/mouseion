package webapp

import (
	"net/http"
	"os"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The stylesheets read the four env(safe-area-inset-*) values through custom
// properties on :root, so a browser test can emulate an inset by setting them
// and standalone-mode chrome clears the status bar and the home indicator.
func TestStandaloneChromePadsForTopAndBottomSafeAreaInsets(t *testing.T) {
	t.Parallel()
	file := func(contents []byte, err error) string {
		t.Helper()
		require.NoError(t, err)
		return string(contents)
	}

	mouseion := file(os.ReadFile("styles/mouseion.css"))
	for _, definition := range []string{
		"--safe-top: env(safe-area-inset-top, 0px);",
		"--safe-bottom: env(safe-area-inset-bottom, 0px);",
		"--safe-left: env(safe-area-inset-left, 0px);",
		"--safe-right: env(safe-area-inset-right, 0px);",
	} {
		assert.Contains(t, mouseion, definition)
	}
	assert.Contains(t, mouseion, "padding: max(var(--mouseion-space-2), var(--safe-top)) max(var(--mouseion-page-gutter), var(--safe-right)) var(--mouseion-space-2) max(var(--mouseion-page-gutter), var(--safe-left));", "the wide site header clears the status bar")
	assert.Contains(t, mouseion, "top: max(var(--mouseion-space-2), var(--safe-top));", "the skip link clears the status bar")
	assert.Contains(t, mouseion, "left: max(var(--mouseion-space-2), var(--safe-left));", "the skip link clears the notch")
	assert.Contains(t, mouseion, "max(var(--mouseion-space-8), var(--safe-bottom))", "wide main clears the home indicator")
	assert.Contains(t, mouseion, "max(var(--mouseion-space-7), var(--safe-bottom))", "compact main clears the home indicator")
	assert.Contains(t, mouseion, "scroll-padding-bottom: var(--safe-bottom);", "the root keeps focused controls clear of the home indicator")

	shell := file(os.ReadFile("styles/shell.css"))
	assert.Contains(t, shell, "padding: max(var(--space-1), var(--safe-top)) max(var(--space-3), var(--safe-right)) var(--space-1) max(var(--space-3), var(--safe-left));", "the compact site header clears the status bar")
	assert.Contains(t, shell, "padding: 0 var(--safe-right) var(--safe-bottom) var(--safe-left);", "the tab bar clears the home indicator")
	assert.Contains(t, shell, "calc(var(--shell-tab-bar-height) + 1px + var(--safe-bottom) + var(--space-6))", "main clears the tab bar and home indicator")

	study := file(os.ReadFile("styles/study.css"))
	assert.Contains(t, study, "max(var(--space-2), var(--safe-top)) max(var(--space-8), var(--safe-right))", "the wide focus header clears the status bar")
	assert.Contains(t, study, "max(var(--space-3), var(--safe-top)) max(var(--space-4), var(--safe-right))", "the compact focus header clears the status bar")
	assert.Contains(t, study, "calc(6.5rem + var(--safe-bottom))", "the Study session clears the home indicator")
	assert.Contains(t, study, "calc(var(--space-4) + var(--safe-bottom))", "the Study grade bar clears the home indicator")

	login := file(os.ReadFile("styles/login.css"))
	assert.Contains(t, login, "padding-top: max(clamp(var(--space-6), 5vw, 3.5rem), var(--safe-top));", "the wide sign-in brand clears the status bar")
	assert.Contains(t, login, "padding-bottom: max(clamp(var(--space-6), 5vw, 3.5rem), var(--safe-bottom));", "the wide sign-in brand clears the home indicator")
	assert.Contains(t, login, "padding: max(var(--space-4), var(--safe-top)) max(var(--space-6), var(--safe-right)) var(--space-4) max(var(--space-6), var(--safe-left));", "the compact sign-in brand clears the status bar")

	activity := file(os.ReadFile("styles/activity.css"))
	assert.Contains(t, activity, "bottom: max(var(--space-8), var(--safe-bottom));", "the wide ready notice clears the home indicator")
	assert.Contains(t, activity, "bottom: max(var(--space-4), var(--safe-bottom));", "the compact ready notice clears the home indicator")

	devices := file(os.ReadFile("styles/devices.css"))
	assert.Contains(t, devices, "max-height: calc(100dvh - 2 * var(--space-6) - var(--safe-top) - var(--safe-bottom));", "the modal credential dialog stays between the status bar and home indicator")

	for name, css := range map[string]string{"shell.css": shell, "study.css": study, "activity.css": activity, "devices.css": devices} {
		assert.NotContains(t, css, "env(safe-area-inset-bottom", "%s reads the bottom inset through --safe-bottom", name)
	}

	bundle := fetchStatic(t, "/static/app.css")
	require.Equal(t, http.StatusOK, bundle.Code)
	served := bundle.Body.String()
	for _, want := range []string{
		"--safe-top: env(safe-area-inset-top, 0px);",
		"--safe-bottom: env(safe-area-inset-bottom, 0px);",
		"padding: 0 var(--safe-right) var(--safe-bottom) var(--safe-left);",
		"bottom: max(var(--space-4), var(--safe-bottom));",
	} {
		assert.Contains(t, served, want, "the served stylesheet keeps %q", want)
	}
}
