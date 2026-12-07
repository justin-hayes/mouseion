package webapp

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"net/http"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func renderReadingToday(t *testing.T, view *readingStudyTodayView) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, ReadingTodayAside(view, nil).Render(context.Background(), &out))
	return out.String()
}

func TestReadingStudyTodayStates(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		summary *studyNextSummary // nil: no work left
		state   string
		figure  string
		label   string
		status  string
		href    string
	}{
		"reviews due": {
			summary: &studyNextSummary{Language: "de", Label: "German", Due: 4, BatchesLeft: 2},
			state:   "reviews-due", figure: "4", label: "reviews due", href: "/de/study?run=1",
			status: "Reviews are waiting.",
		},
		"one review due is singular": {
			summary: &studyNextSummary{Language: "de", Label: "German", Due: 1},
			state:   "reviews-due", figure: "1", label: "review due", href: "/de/study?run=1",
			status: "Reviews are waiting.",
		},
		"reviews done with new words waiting": {
			summary: &studyNextSummary{Language: "de", Label: "German", BatchesLeft: 3},
			state:   "new-words", figure: "3", label: "batches left", href: "/de/study?run=1",
			status: "Reviews are done for today. New words are waiting.",
		},
		"a batch taken but not yet introduced": {
			summary: &studyNextSummary{Language: "it", Label: "Italian"},
			state:   "continue", href: "/it/study?run=1",
			status: "Reviews are done for today. A batch of new words is waiting",
		},
		"nothing left today": {
			state:  "done",
			status: fmt.Sprintf("Nothing is left to study today. The next Study day starts at %d:00.", domain.StudyDayStartHour),
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			var summary studyNextSummary
			if tc.summary != nil {
				summary = *tc.summary
			}
			view := readingStudyTodayOf(summary, tc.summary != nil)
			require.NotNil(t, view)
			page := renderReadingToday(t, view)

			assert.Contains(t, page, `aria-label="Today"`)
			assert.Contains(t, page, `data-state="`+tc.state+`"`)
			assert.Contains(t, page, tc.status)
			if tc.figure == "" {
				assert.NotContains(t, page, "study-today__figure")
			} else {
				assert.Contains(t, page, `<span class="study-today__count">`+tc.figure+`</span>`)
				assert.Contains(t, page, tc.label)
			}
			if tc.href == "" {
				assert.NotContains(t, page, "Start studying", "nothing left offers no action")
			} else {
				assert.Contains(t, page, `href="`+tc.href+`"`)
				assert.Contains(t, page, "Start studying")
			}
		})
	}
}

func TestReadingStudyTodayUnavailableLinksToTheOverview(t *testing.T) {
	t.Parallel()
	page := renderReadingToday(t, &readingStudyTodayView{State: readingStudyUnavailable})

	assert.Contains(t, page, "Study counts are unavailable right now.")
	assert.Contains(t, page, `href="/study"`)
	assert.Contains(t, page, "Start studying")
	assert.NotContains(t, page, "done for today")
	assert.NotContains(t, page, "Nothing is left")
}

func TestReadingTodayAsideRendersOnlyWithAPanel(t *testing.T) {
	t.Parallel()
	assert.Empty(t, renderReadingToday(t, nil))
}

func TestNextSummaryReadsTheBatchesOfTheNextLanguageOnly(t *testing.T) {
	t.Parallel()
	acquiring := func(language string) domain.StudyPriorityLanguage {
		return domain.StudyPriorityLanguage{Language: language, Name: language, Served: true, Status: domain.StudyStatusAcquiring}
	}
	plan := studyRunPlan{
		Ordered:  []domain.StudyPriorityLanguage{acquiring("it"), acquiring("de")},
		Due:      map[string]int{"it": 0, "de": 5},
		WorkLeft: map[string]bool{"it": false, "de": true},
	}
	var read []string
	summary, ok, err := plan.nextSummary(func(language string, status domain.StudyStatus) (int, error) {
		read = append(read, language)
		assert.Equal(t, domain.StudyStatusAcquiring, status)
		return 2, nil
	})
	require.NoError(t, err)
	require.True(t, ok)
	assert.Equal(t, "de", summary.Language)
	assert.Equal(t, 5, summary.Due)
	assert.Equal(t, 2, summary.BatchesLeft)
	assert.Equal(t, []string{"de"}, read)

	_, _, err = plan.nextSummary(func(string, domain.StudyStatus) (int, error) { return 0, errors.New("boom") })
	require.Error(t, err)
}

func TestStudyRunPlanHasAcquiringOrMaintaining(t *testing.T) {
	t.Parallel()
	paused := domain.StudyPriorityLanguage{Language: "fr", Served: true, Status: domain.StudyStatusPaused}
	unserved := domain.StudyPriorityLanguage{Language: "xx", Status: domain.StudyStatusAcquiring}
	maintaining := domain.StudyPriorityLanguage{Language: "de", Served: true, Status: domain.StudyStatusMaintaining}

	t.Run("an empty plan has none", func(t *testing.T) {
		t.Parallel()
		require.False(t, studyRunPlan{}.hasAcquiringOrMaintaining())
	})
	t.Run("Paused and unserved languages never count", func(t *testing.T) {
		t.Parallel()
		require.False(t, studyRunPlan{Ordered: []domain.StudyPriorityLanguage{paused, unserved}}.hasAcquiringOrMaintaining())
	})
	t.Run("a Maintaining language counts", func(t *testing.T) {
		t.Parallel()
		require.True(t, studyRunPlan{Ordered: []domain.StudyPriorityLanguage{paused, maintaining}}.hasAcquiringOrMaintaining())
	})
}

// prioritiesFailure is a Study store whose language priorities cannot be read.
type prioritiesFailure struct {
	StudyStore
}

func (prioritiesFailure) StudyLanguagePriorities(context.Context, string) (map[string]int, error) {
	return nil, errors.New("priorities unavailable")
}

func TestReadingServesWithTheStudyTodayDegraded(t *testing.T) {
	t.Parallel()
	t.Run("unavailable due counts say so and link to the overview", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = dueCountFailure{StudyStore: services.Store.Study}
		})
		response := getAs(t, h, "/reading", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		assert.Contains(t, page, `data-state="unavailable"`)
		assert.Contains(t, page, "Study counts are unavailable right now.")
		assert.Contains(t, page, `href="/study"`)
		assert.NotContains(t, page, "Reviews are done for today")
		assert.NotContains(t, page, "Nothing is left to study today")
	})
	t.Run("a plan read failure hides the panel and Reading keeps serving", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := readingFixtureSessionWith(t, func(services *Services) {
			services.Store.Study = prioritiesFailure{StudyStore: services.Store.Study}
		})
		response := getAs(t, h, "/reading", cookies)
		require.Equal(t, http.StatusOK, response.Code)
		assert.NotContains(t, response.Body.String(), `id="study-today"`)
		assert.Contains(t, response.Body.String(), "Reading")
	})
}
