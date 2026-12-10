package study

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// IdiomCandidates is empty while the language's switch is off, so no new Idiom
// is offered then; an Idiom already in study is reviewed regardless (ADR 0137
// §4). The store is nil: the switch is read before any candidate is.
func TestIdiomCandidatesAreEmptyWhileTheSwitchIsOff(t *testing.T) {
	t.Parallel()
	service := (&Service{}).WithIdioms(&IdiomAvoidance{Index: &fakeIdiomIndex{}, Enabled: func(string) bool { return false }})
	candidates, err := service.IdiomCandidates(t.Context(), "owner", "de")
	require.NoError(t, err)
	require.Empty(t, candidates)
}
