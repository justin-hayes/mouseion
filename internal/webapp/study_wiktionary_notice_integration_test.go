//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/dictionary"
	"github.com/stretchr/testify/require"
)

// TestStudyWiktionaryNoticeFollowsTheIdiomSwitch holds that the notice follows
// the language, not the card, on both the Today page and the session: these
// harnesses seed only words, so the card is never an Idiom. It is shown while
// the switch is on and absent, with no empty Sources section, while it is off
// and no Idiom is held (acceptance cases 1 and 2).
func TestStudyWiktionaryNoticeFollowsTheIdiomSwitch(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name       string
		switchOn   bool
		wantNotice bool
	}{
		{"shown while the Idiom switch is on", true, true},
		{"absent while the switch is off and no Idiom is held", false, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{
				capabilities: readyGerman(),
				idioms:       germanIdiomAvoidance(t, newFakeIdiomLookup(), tc.switchOn),
			})
			want := 0
			if tc.wantNotice {
				want = 1
			}

			s.prepared()
			s.take()
			require.False(t, s.currentCard().IsIdiom(), "the harness seeds words only")
			session := s.page()
			t.Run("the session shows the card in the focus layout", func(t *testing.T) {
				require.NotContains(t, session, "Primary navigation")
			})
			t.Run("the session notice count follows the rule", func(t *testing.T) {
				require.Equal(t, want, strings.Count(session, dictionary.AttributionNotice))
			})
			t.Run("the session Sources section appears only with a notice", func(t *testing.T) {
				if tc.wantNotice {
					require.Contains(t, session, `id="study-source-notices-heading"`)
					return
				}
				require.NotContains(t, session, `id="study-source-notices-heading"`, "no empty Sources section")
			})

			s.gradeAll()
			today := s.page()
			t.Run("the idle Today page has the Today layout", func(t *testing.T) {
				require.Contains(t, today, "Primary navigation")
			})
			t.Run("the Today page notice count follows the rule", func(t *testing.T) {
				require.Equal(t, want, strings.Count(today, dictionary.AttributionNotice))
			})
			t.Run("the Today page Sources section appears only with a notice", func(t *testing.T) {
				if tc.wantNotice {
					require.Contains(t, today, `id="study-source-notices-heading"`)
					return
				}
				require.NotContains(t, today, `id="study-source-notices-heading"`, "no empty Sources section")
			})
		})
	}
}

// TestStudyKeepsTheWiktionaryNoticeForAnIdiomHeldAfterTheSwitchIsOff holds that
// an Idiom already in study remains reviewable once the operator turns the
// switch off, and its card still shows a Wiktionary headword, so the notice
// stays (acceptance case 3). A discarded Idiom no longer shows one, so the
// notice goes with it.
func TestStudyKeepsTheWiktionaryNoticeForAnIdiomHeldAfterTheSwitchIsOff(t *testing.T) {
	t.Parallel()
	s, on := idiomTodayHarness(t)
	s.idiomsDueNextDay()
	idiom := s.idiomItem()

	on.Store(false)
	page := s.page()
	t.Run("the Wiktionary notice is shown once", func(t *testing.T) {
		require.Equal(t, 1, strings.Count(page, dictionary.AttributionNotice))
	})
	t.Run("the Sources section is shown", func(t *testing.T) {
		require.Contains(t, page, `id="study-source-notices-heading"`)
	})

	t.Run("a discarded Idiom drops the notice", func(t *testing.T) {
		require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(idiom)).Code)
		require.True(t, s.progressByID(idiom.ID).Held, "a graded Idiom keeps its held progress")
		page := s.page()
		require.Zero(t, strings.Count(page, dictionary.AttributionNotice))
		require.NotContains(t, page, `id="study-source-notices-heading"`, "no empty Sources section")
	})
}
