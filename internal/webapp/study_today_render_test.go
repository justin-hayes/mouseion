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
			page := renderStudyPage(t, studyPageView{Language: "de", LanguageLabel: "German", Available: true, Finished: true, Status: status})
			require.NotContains(t, page, `id="study-boosts"`)
			require.NotContains(t, page, `data-study-boost`)
			require.NotContains(t, page, "Waiting:")
			require.NotContains(t, page, "Boost removed.")
			require.NotContains(t, page, "Learn these words", "the batch offer is retired")
		})
	}
}

// Today's New words a day setting is a plain form in Today's details, shown in
// every Study status, that changes the next plan and today's unseen new words.
func TestStudyTodayDetailsShowTheNewWordsPerDayForm(t *testing.T) {
	t.Parallel()
	for _, status := range domain.StudyStatuses() {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			page := renderStudyPage(t, studyPageView{
				Language: "de", LanguageLabel: "German", Available: true, Finished: true,
				Status: status, NewWordsPerDay: 20,
			})
			require.Contains(t, page, `action="/study/new-words-per-day"`)
			require.Contains(t, page, `name="new_words_per_day"`)
			require.Contains(t, page, `id="study-new-words-per-day-heading"`)
			require.Contains(t, page, "New words a day")
			require.Contains(t, page, `<option value="20" selected>20</option>`)
			require.Contains(t, page, "Changes the next plan and the new words you have not seen yet today.")
			require.Contains(t, page, `action="/study/new-words-per-day"`)
		})
	}
}

// The session header carries No new words today or its undo beside tomorrow's
// forecast line, in both states, as plain forms.
func TestStudySessionHeaderShowsNoNewWordsTodayAndForecast(t *testing.T) {
	t.Parallel()
	for _, noNewWords := range []bool{false, true} {
		name := "off"
		action := "/study/no-new-words-today"
		button := "No new words today"
		if noNewWords {
			name = "on"
			action = "/study/no-new-words-today/undo"
			button = "Undo No new words today"
		}
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			view := studySessionCardView()
			view.Remaining = 1
			view.NoNewWordsToday = noNewWords
			view.Forecast = 2
			page := renderStudyPage(t, view)
			require.Contains(t, page, `id="study-forecast"`)
			require.Contains(t, page, "About 2 reviews tomorrow")
			require.Contains(t, page, `action="`+action+`"`)
			require.Contains(t, page, button)
			require.Contains(t, page, `name="language" value="de"`)
		})
	}
}
