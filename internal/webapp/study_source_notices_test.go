package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

// TestStudyHoldsIdioms pins the flag the page credits Wiktionary from: an Idiom
// the learner still holds keeps the page crediting it even after the operator
// turned the switch off, while an Idiom held by a report does not.
func TestStudyHoldsIdioms(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name     string
		progress []domain.StudyProgress
		want     bool
	}{
		{"no progress", nil, false},
		{"a word only", []domain.StudyProgress{{StudyItem: domain.WordItem("de", "haus", "NOUN", "")}}, false},
		{"an Idiom still held", []domain.StudyProgress{{StudyItem: domain.IdiomItem("de", "ins gras beissen")}}, true},
		{"an Idiom held by a report", []domain.StudyProgress{{
			StudyItem: domain.IdiomItem("de", "ins gras beissen"), Held: true,
		}}, false},
		{"an Idiom beside a word", []domain.StudyProgress{
			{StudyItem: domain.WordItem("de", "haus", "NOUN", "")},
			{StudyItem: domain.IdiomItem("de", "ins gras beissen")},
		}, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyHoldsIdioms(tc.progress))
		})
	}
}

// The Sources section is rendered from the notices: it appears with a notice
// and is absent, not empty, without one, on the session layout and the Today
// layout alike (they share one page).
func TestStudyPageShowsASourcesSectionOnlyWithANotice(t *testing.T) {
	t.Parallel()

	t.Run("a page with a notice credits it once", func(t *testing.T) {
		t.Parallel()
		view := studySessionCardView()
		view.SourceNotices = []string{dictionary.AttributionNotice}
		page := renderStudyPage(t, view)
		require.Equal(t, 1, strings.Count(page, dictionary.AttributionNotice))
		require.Contains(t, page, `id="study-source-notices-heading"`)
	})

	t.Run("a page with no notice has no empty Sources section", func(t *testing.T) {
		t.Parallel()
		page := renderStudyPage(t, studySessionCardView())
		require.NotContains(t, page, `id="study-source-notices-heading"`)
		require.NotContains(t, page, dictionary.AttributionNotice)
	})
}

// TestPageSourceNoticesCreditsWiktionaryForAnIdiomLanguage pins the notice
// rule: pageSourceNotices credits Wiktionary whenever the page shows
// Wiktionary-derived data, an Idiom the learner holds or the language's Idiom
// switch. A modern-language page with neither credits nothing.
func TestPageSourceNoticesCreditsWiktionaryForAnIdiomLanguage(t *testing.T) {
	t.Parallel()
	formsView := studySessionCardView()
	formsView.Card.Forms = "das Haus, die Häuser"
	for _, tc := range []struct {
		name string
		view studyPageView
		h    *Handler
		want int
	}{
		{name: "a held Idiom keeps the credit", view: studyPageView{Language: "de", IdiomsInStudy: true}, want: 1},
		{
			name: "the Idiom switch alone credits it",
			view: studyPageView{Language: "de"},
			h:    &Handler{services: Services{Study: idiomSwitch{on: map[string]bool{"de": true}}}},
			want: 1,
		},
		{name: "neither credits nothing", view: studyPageView{Language: "de"}, want: 0},
		{
			name: "a card's forms line credits it",
			view: formsView,
			want: 1,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			h := tc.h
			if h == nil {
				h = &Handler{services: Services{Store: StoreDependencies{Study: fixtures.NewStore()}}}
			} else {
				h.services.Store.Study = fixtures.NewStore()
			}
			require.Equal(t, tc.want, strings.Count(strings.Join(h.pageSourceNotices(t.Context(), h.services.Store.Study, fixtures.OwnerID, tc.view), "\n"), dictionary.AttributionNotice))
		})
	}
}

// idiomSwitch is a Study service whose only live method is the language's
// Idiom switch; the embedded interface panics on anything else.
type idiomSwitch struct {
	Study
	on map[string]bool
}

func (s idiomSwitch) IdiomsActive(language string) bool { return s.on[language] }
