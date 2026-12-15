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
// every Study status, that says it changes the next plan.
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
			require.Contains(t, page, "Changes the next daily plan; today's plan keeps its cards.")
			require.Contains(t, page, `action="/study/new-words-per-day"`)
		})
	}
}
