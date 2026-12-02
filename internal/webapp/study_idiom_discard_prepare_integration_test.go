//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Planning after a discard prepares nothing more for a Discarded Idiom, as for
// a Discarded word (#3001).
func TestStudyPreparesNothingForADiscardedIdiom(t *testing.T) {
	t.Parallel()
	s, _ := idiomTodayHarness(t)
	s.preparedIdiom()
	require.Equal(t, http.StatusSeeOther, s.post("/study/batches/take", url.Values{"language": {"de"}}).Code)
	card := s.showIdiomCard()
	require.Equal(t, http.StatusSeeOther, s.post("/study/discards", s.discardForm(card)).Code)
	before := len(s.lemmasByReservation())

	require.NoError(t, s.planner.EnqueueStudyPreparation(s.ctx, s.owner.ID, "de"))
	testutil.Eventually(t, 60*time.Second, "planning to settle", func() (bool, string) { return s.settled() })

	assert.Len(t, s.lemmasByReservation(), before, "no material is prepared for the Discarded Idiom")
	_, inStudy := s.progressOfIdiom()
	assert.False(t, inStudy)
}
