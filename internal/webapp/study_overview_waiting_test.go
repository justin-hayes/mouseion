package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyOverviewWaitingText(t *testing.T) {
	t.Parallel()
	acquiring := domain.StudyStatusAcquiring
	cases := map[string]struct {
		row  studyOverviewRow
		want string
	}{
		"several words":     {studyOverviewRow{Status: acquiring, Waiting: domain.StudyWaitingCounts{Words: 12}}, "12 more new words are ready"},
		"one word":          {studyOverviewRow{Status: acquiring, Waiting: domain.StudyWaitingCounts{Words: 1}}, "1 more new word is ready"},
		"words and idioms":  {studyOverviewRow{Status: acquiring, Waiting: domain.StudyWaitingCounts{Words: 2, Idioms: 1}}, "2 more new words and 1 more idiom are ready"},
		"only idioms":       {studyOverviewRow{Status: acquiring, Waiting: domain.StudyWaitingCounts{Idioms: 3}}, "3 more idioms are ready"},
		"none wait":         {studyOverviewRow{Status: acquiring}, ""},
		"Maintaining":       {studyOverviewRow{Status: domain.StudyStatusMaintaining, Waiting: domain.StudyWaitingCounts{Words: 5}}, ""},
		"Paused":            {studyOverviewRow{Status: domain.StudyStatusPaused, Waiting: domain.StudyWaitingCounts{Words: 5}}, ""},
		"a language unread": {studyOverviewRow{Status: acquiring, Waiting: domain.StudyWaitingCounts{}}, ""},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, studyOverviewWaitingText(tc.row))
		})
	}
}

func TestStudyOverviewCardShowsTheWaitingLineOnlyWhenWordsWait(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Waiting: domain.StudyWaitingCounts{Words: 4}},
		{Language: "it", Label: "Italian", Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
		{Language: "fr", Label: "French", Available: true, Status: domain.StudyStatusMaintaining, Group: domain.StudyPriorityActive, Waiting: domain.StudyWaitingCounts{Words: 9}},
	})

	assert.Contains(t, page, `<dd class="study-overview__waiting">4 more new words are ready</dd>`)
	assert.Equal(t, 1, strings.Count(page, "study-overview__waiting"), "only the Acquiring card with waiting words shows the line")
}

// offerableCountFailure is the fixture store with only the waiting-word count
// failing, so the rest of the overview still serves.
type offerableCountFailure struct {
	*fixtures.Store
}

func (offerableCountFailure) CountOfferableStudyMaterial(context.Context, string, string, bool) (domain.StudyWaitingCounts, error) {
	return domain.StudyWaitingCounts{}, errors.New("count unavailable")
}

func TestStudyOverviewKeepsServingWhenTheWaitingCountFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 100))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = offerableCountFailure{Store: store}
	})

	response := getAs(t, h, "/study", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.NotContains(t, response.Body.String(), "study-overview__waiting")
	assert.Contains(t, response.Body.String(), "batches left", "the rest of the card stays")
}

func TestStudyOverviewShowsTheWaitingCountOfTheFixtureLanguage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 100))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/study", cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Regexp(t, `study-overview__waiting">\d+ more new words are ready</dd>`, response.Body.String())
}
