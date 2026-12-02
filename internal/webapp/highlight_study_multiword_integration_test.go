//go:build integration

package webapp

import (
	"net/url"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestAHighlightOverAMultiwordTokenStudiesItsWrittenFormOnce reads the study
// link of Highlights over "Er geht zum Haus." in which zum is expanded to zu +
// dem, which share its span. The Highlight over zum covers the token once: its
// written form is the target surface and its words are the emphasised range.
func TestAHighlightOverAMultiwordTokenStudiesItsWrittenFormOnce(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	fixture := analyzeZumBook(t, s, "resolution", zumMultiword)
	setup := &resolutionSetup{lookupsSetup: s, book: fixture.book, source: fixture.source, runID: fixture.runID}
	setup.resolvedHighlights(t,
		highlightJSON("alone", "zum", "", 1),
		highlightJSON("after", "zum Haus", "", 1),
		highlightJSON("before", "geht zum", "", 1),
		highlightJSON("plain", "Er geht", "", 1))
	detail := setup.detail(t)

	study := func(t *testing.T, text string) url.Values {
		t.Helper()
		href := studyHref(detail, text)
		require.NotEmpty(t, href, text)
		link, err := url.Parse(href)
		require.NoError(t, err)
		return link.Query()
	}
	for _, tc := range []struct {
		name, text, target, through, surface string
	}{
		{"a Highlight over zum alone covers its last word and shows the written form", "zum", "2", "3", "zum"},
		{"a Highlight from zum onwards shows the written form", "zum Haus", "2", "4", "zum"},
		{"a Highlight ending at zum runs through its last word", "geht zum", "1", "3", "geht"},
		{"a Highlight outside any Multiword token is unchanged", "Er geht", "0", "1", "Er"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			query := study(t, tc.text)
			assert.Equal(t, tc.target, query.Get("target"))
			assert.Equal(t, tc.through, query.Get("through"))
			assert.Equal(t, tc.surface, query.Get("target_surface"))
		})
	}
}
