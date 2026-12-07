package webapp

import (
	"context"
	"errors"
	"net/http"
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
			assert.Equal(t, tc.want, studyOverviewWaitingText(tc.row))
		})
	}
}

func TestStudyOverviewCardShowsTheWaitingLineOnlyWhenWordsWait(t *testing.T) {
	t.Parallel()
	page := renderStudyOverview(t, []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive, Waiting: domain.StudyWaitingCounts{Words: 4}},
		{Language: "it", Label: "Italian", Available: true, BatchesLeft: 1, Status: domain.StudyStatusAcquiring, Group: domain.StudyPriorityActive},
		{Language: "fr", Label: "French", Available: true, Status: domain.StudyStatusMaintaining, Group: domain.StudyPriorityActive, Waiting: domain.StudyWaitingCounts{Words: 9}},
	}, true)

	assert.Contains(t, page, `<dd class="study-overview__waiting">4 more new words are ready</dd>`)
	assert.Equal(t, 1, countOf(page, "study-overview__waiting"), "only the Acquiring card with waiting words shows the line")
}

func countOf(page, needle string) int {
	count := 0
	for i := 0; i+len(needle) <= len(page); i++ {
		if page[i:i+len(needle)] == needle {
			count++
		}
	}
	return count
}

func TestStudyWaitingBeyondToday(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		offerable   domain.StudyWaitingCounts
		batchesLeft int
		want        domain.StudyWaitingCounts
	}{
		"batches left take ten words each":  {domain.StudyWaitingCounts{Words: 35}, 3, domain.StudyWaitingCounts{Words: 5}},
		"fewer words than the batches take": {domain.StudyWaitingCounts{Words: 12}, 3, domain.StudyWaitingCounts{}},
		"no batch left leaves all waiting":  {domain.StudyWaitingCounts{Words: 7, Idioms: 2}, 0, domain.StudyWaitingCounts{Words: 7, Idioms: 2}},
		"idioms follow the words":           {domain.StudyWaitingCounts{Words: 8, Idioms: 6}, 1, domain.StudyWaitingCounts{Idioms: 4}},
		"never below zero":                  {domain.StudyWaitingCounts{Words: 1, Idioms: 1}, 5, domain.StudyWaitingCounts{}},
		"a negative batch count is none":    {domain.StudyWaitingCounts{Words: 3}, -1, domain.StudyWaitingCounts{Words: 3}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, domain.StudyWaitingBeyondToday(tc.offerable, tc.batchesLeft))
		})
	}
}

// offerableCountFailure is a Study store whose waiting-word count fails.
type offerableCountFailure struct {
	StudyStore
}

func (offerableCountFailure) CountOfferableStudyMaterial(context.Context, string, string, bool) (domain.StudyWaitingCounts, error) {
	return domain.StudyWaitingCounts{}, errors.New("count unavailable")
}

func TestStudyOverviewKeepsServingWhenTheWaitingCountFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedReadyStudyMaterial(fixtures.OwnerID, "de", 100))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = offerableCountFailure{StudyStore: services.Store.Study}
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
