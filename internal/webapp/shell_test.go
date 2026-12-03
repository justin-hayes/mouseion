package webapp

import (
	"bytes"
	"context"
	"strings"
	"testing"

	"github.com/a-h/templ"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderShellLayout(t *testing.T, ctx context.Context, user *domain.User, options ...shellStyle) string {
	t.Helper()
	var output bytes.Buffer
	page := templ.WithChildren(ctx, templ.Raw(`<p id="page-body">Body</p>`))
	require.NoError(t, ShellLayout("Shell test", user, "csrf", NavigationReading, options...).Render(page, &output))
	return output.String()
}

func TestShellTabBarIsTheOnePrimaryNavigation(t *testing.T) {
	t.Parallel()
	html := renderShellLayout(t, context.Background(), &domain.User{Username: "learner"})
	assert.Equal(t, 1, strings.Count(html, `aria-label="Primary navigation"`), "one primary navigation landmark: %s", html)
	assert.Equal(t, 1, strings.Count(html, `<ul class="site-header__navigation">`))
	// Each section carries a decorative tab icon before its label.
	navigation := renderedPrimaryNavigation(t, html)
	assert.Equal(t, 4, strings.Count(navigation, `<svg class="site-nav__icon"`))
	assert.Equal(t, 4, strings.Count(navigation, `class="site-nav__icon" width="22" height="22" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="1.8" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true" focusable="false"`))
	for _, label := range []string{"Reading", "Corpus", "Catalog"} {
		assert.Contains(t, navigation, `<span class="site-nav__label">`+label+`</span>`)
	}
}

func TestShellFocusLayoutHasNoHeaderOrTabBar(t *testing.T) {
	t.Parallel()
	html := renderShellLayout(t, context.Background(), &domain.User{Username: "learner"}, shellStyleFocus)
	assert.Contains(t, html, `<body class="focus-shell">`)
	assert.Contains(t, html, `<p id="page-body">Body</p>`)
	assert.NotContains(t, html, `Primary navigation`)
	assert.NotContains(t, html, `site-header__navigation`)
}
