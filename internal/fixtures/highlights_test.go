package fixtures

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestFixtureHighlightStudyMarksPunctuation pins the fixture sentence's study
// link: a span covering only the final full stop still names that word, marked
// as punctuation.
func TestFixtureHighlightStudyMarksPunctuation(t *testing.T) {
	t.Parallel()
	study := fixtureHighlightStudy(domain.HighlightResolution{
		Resolved: true, Unit: "fixture-concordance-unit", Sentences: []int64{0},
		Span: domain.LookupSpan{Start: 22, End: 23},
	})
	require.NotNil(t, study)
	require.Equal(t, int64(5), study.Target)
	require.Equal(t, int64(5), study.Through)
	require.Equal(t, ".", study.Surface)
}
