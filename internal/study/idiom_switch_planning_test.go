package study

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestRefreshActiveOnlyRefreshesAnIdiomWhileItsSwitchIsOn holds the planner's
// refresh gate: an Idiom keeps its material while its language's switch is off,
// because no replacement could be prepared then, while a word is always
// refreshed.
func TestRefreshActiveOnlyRefreshesAnIdiomWhileItsSwitchIsOn(t *testing.T) {
	t.Parallel()
	idiom := domain.IdiomItem("de", "mit dem haus")
	word := domain.WordItem("de", "haus", "NOUN", "")
	off := &IdiomAvoidance{Index: &fakeIdiomIndex{}, Enabled: func(string) bool { return false }}

	t.Run("a word is refreshed with no switch and with one either way", func(t *testing.T) {
		t.Parallel()
		require.True(t, (&Service{}).refreshActive(word))
		require.True(t, (&Service{idioms: switchOn(&fakeIdiomIndex{})}).refreshActive(word))
		require.True(t, (&Service{idioms: off}).refreshActive(word))
	})
	t.Run("an Idiom is refreshed only while its switch is on", func(t *testing.T) {
		t.Parallel()
		require.False(t, (&Service{}).refreshActive(idiom), "no switch")
		require.False(t, (&Service{idioms: off}).refreshActive(idiom), "the language's switch is off")
		require.True(t, (&Service{idioms: switchOn(&fakeIdiomIndex{})}).refreshActive(idiom))
	})
}

// TestReintroductionDueOnlyReservesAnIdiomsReplacementWhileItsSwitchIsOn holds
// the planner's reintroduction gate: with the switch off an Idiom waiting for
// new material is not prepared again, whether its material is gone or still
// pending; a word is.
func TestReintroductionDueOnlyReservesAnIdiomsReplacementWhileItsSwitchIsOn(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 10, 9, 0, 0, 0, time.UTC)
	idiom := domain.StudyProgress{StudyItem: domain.IdiomItem("de", "mit dem haus")}
	word := domain.StudyProgress{StudyItem: domain.WordItem("de", "haus", "NOUN", "")}
	pending := domain.StudyMaterial{State: domain.StudyMaterialPending}
	cases := map[string]struct {
		material domain.StudyMaterial
		has      bool
	}{
		"no current material":      {},
		"a pending replacement":    {material: pending, has: true},
		"a ready earlier card":     {material: domain.StudyMaterial{State: domain.StudyMaterialReady}, has: true},
		"an unpreparable omission": {material: domain.StudyMaterial{State: domain.StudyMaterialUnpreparable}, has: true},
	}
	off := &Service{idioms: &IdiomAvoidance{Index: &fakeIdiomIndex{}, Enabled: func(string) bool { return false }}}
	on := &Service{idioms: switchOn(&fakeIdiomIndex{})}
	none := &Service{}

	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.False(t, off.reintroductionDue(idiom, tc.material, tc.has, now), "the switch is off")
			require.False(t, none.reintroductionDue(idiom, tc.material, tc.has, now), "no switch is set")
		})
	}
	t.Run("the switch on follows the material's state", func(t *testing.T) {
		t.Parallel()
		require.True(t, on.reintroductionDue(idiom, domain.StudyMaterial{}, false, now), "no material is prepared")
		require.True(t, on.reintroductionDue(idiom, pending, true, now), "a pending replacement still has its job")
		require.False(t, on.reintroductionDue(idiom, domain.StudyMaterial{State: domain.StudyMaterialReady}, true, now), "a ready card needs no reintroduction")
	})
	t.Run("a word is reintroduced with no switch", func(t *testing.T) {
		t.Parallel()
		require.True(t, none.reintroductionDue(word, domain.StudyMaterial{}, false, now))
		require.True(t, none.reintroductionDue(word, pending, true, now))
	})
}
