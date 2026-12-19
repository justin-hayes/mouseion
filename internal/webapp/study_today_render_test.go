package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// Today no longer shows Boosts (spec #3274): no Boost list, progress or Remove
// control, and no Waiting line, whatever the language's Study status.
func TestStudyTodayShowsNoBoostsWhateverTheStudyStatus(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Status: status})
			require.NotContains(t, page, `id="study-boosts"`)
			require.NotContains(t, page, `data-study-boost`)
			require.NotContains(t, page, "Waiting:")
			require.NotContains(t, page, "Boost removed.")
			require.NotContains(t, page, "Learn these words", "the batch offer is retired")
		})
	}
}

// New words a day moved off Today to the language's Study details page: no
// Today state renders the form.
func TestStudyTodayDoesNotShowTheNewWordsPerDayForm(t *testing.T) {
	t.Parallel()
	for _, status := range domain.StudyStatuses() {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{
				Language: "de", LanguageLabel: "German", Available: true,
				Status: status,
			})
			require.NotContains(t, page, `action="/study/new-words-per-day"`)
			require.NotContains(t, page, `name="new_words_per_day"`)
			require.NotContains(t, page, `id="study-new-words-per-day-heading"`)
		})
	}
}

// The session header and the idle Today page carry tomorrow's forecast line
// without the retired No new words today control or its Undo (ADR 0204 §2).
func TestStudySessionHeaderShowsForecastWithoutNoNewWordsToday(t *testing.T) {
	t.Parallel()
	session := studySessionCardView()
	session.Remaining = 1
	session.Forecast = 2
	cases := map[string]studyPageView{
		"session": session,
		"idle Today": {
			Language: "de", LanguageLabel: "German", Available: true,
			Status: domain.StudyStatusAcquiring, Forecast: 2,
		},
	}
	for name, view := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, view)
			require.Contains(t, page, `id="study-forecast"`)
			require.Contains(t, page, "About 2 reviews tomorrow")
			require.NotContains(t, page, "No new words today")
		})
	}
}
