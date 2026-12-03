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

func renderShellLayout(t *testing.T, ctx context.Context, user *domain.User, options ...shellOption) string {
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
	assert.NotContains(t, html, `site-header__back`, "a top-level page has no back link")
	assert.NotContains(t, html, `site-header--subpage`)
}

func TestShellSubPageLeadsWithABackLinkToItsParent(t *testing.T) {
	t.Parallel()
	html := renderShellLayout(t, context.Background(), &domain.User{Username: "learner"}, shellStyleActivity, shellParent{Href: "/de/reading", Label: "Reading"})
	assert.Contains(t, html, `class="page-container site-header site-header--subpage"`)
	assert.Contains(t, html, `<body class="activity-shell">`, "the style still applies beside the parent")
	navigation := renderedPrimaryNavigation(t, html)
	back := strings.Index(navigation, `<a class="site-header__back" href="/de/reading" aria-label="Back to Reading">`)
	brand := strings.Index(navigation, `class="site-header__brand"`)
	require.GreaterOrEqual(t, back, 0, "back link missing: %s", navigation)
	assert.Less(t, back, brand, "the back link comes first in document and keyboard order")
	assert.Contains(t, navigation[back:brand], `aria-hidden="true"`, "the arrow is decorative")
	assert.Contains(t, navigation[back:brand], `Reading</a>`, "the visible label is part of the accessible name")
}

func TestShellParentReadingFollowsTheLastStudyLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.WithValue(context.Background(), shellViewContextKey{}, germanShellView())
	assert.Equal(t, shellParent{Href: "/de/reading", Label: "Reading"}, shellParentReading(ctx))
	assert.Equal(t, shellParent{Href: "/reading", Label: "Reading"}, shellParentReading(context.Background()))
}

func TestShellWithoutALearnerHasNoBackLinkOrTabs(t *testing.T) {
	t.Parallel()
	html := renderShellLayout(t, context.Background(), nil, shellParent{Href: "/reading", Label: "Reading"})
	assert.NotContains(t, html, `site-header__back`)
	assert.NotContains(t, html, `site-header--subpage`)
	assert.NotContains(t, html, `site-header__navigation`)
}

func TestShellFocusLayoutHasNoHeaderOrTabBar(t *testing.T) {
	t.Parallel()
	html := renderShellLayout(t, context.Background(), &domain.User{Username: "learner"}, shellStyleFocus, shellParent{Href: "/study", Label: "Study"})
	assert.Contains(t, html, `<body class="focus-shell">`)
	assert.Contains(t, html, `<p id="page-body">Body</p>`)
	assert.NotContains(t, html, `Primary navigation`)
	assert.NotContains(t, html, `site-header__navigation`)
	assert.NotContains(t, html, `site-header__back`)
}

func TestShellOptionsPickTheFirstStyleAndParent(t *testing.T) {
	t.Parallel()
	// Both kinds are options; the marker method only seals the interface.
	for _, option := range []shellOption{shellStyleReading, shellParent{Href: "/a", Label: "A"}} {
		option.isShellOption()
	}
	assert.Equal(t, shellStyleDefault, selectedShellStyle(nil))
	assert.Equal(t, shellStyleCorpus, selectedShellStyle([]shellOption{shellParent{Href: "/x", Label: "X"}, shellStyleCorpus, shellStyleFocus}))
	_, ok := selectedShellParent([]shellOption{shellStyleCorpus})
	assert.False(t, ok)
	_, ok = selectedShellParent([]shellOption{shellParent{Label: "No address"}})
	assert.False(t, ok, "a parent without an address is no back link")
	parent, ok := selectedShellParent([]shellOption{shellStyleReading, shellParent{Href: "/a", Label: "A"}, shellParent{Href: "/b", Label: "B"}})
	assert.True(t, ok)
	assert.Equal(t, shellParent{Href: "/a", Label: "A"}, parent)
}
