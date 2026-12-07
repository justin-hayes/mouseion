package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// panelNow is Monday 7 December 2026, 14:00 Berlin: its Reading day is the 7th,
// and the window runs from the 2nd.
var panelNow = time.Date(2026, time.December, 7, 14, 0, 0, 0, domain.StudyLocation())

func panelDays(minutes map[string]int) []domain.ReadingDayTime {
	var days []domain.ReadingDayTime
	for _, day := range []string{"2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07"} {
		if m, ok := minutes[day]; ok {
			days = append(days, domain.ReadingDayTime{Day: day, Total: time.Duration(m) * time.Minute})
		}
	}
	return days
}

func renderReadingTimePanel(t *testing.T, view readingTimePanelView) string {
	t.Helper()
	var out bytes.Buffer
	require.NoError(t, ReadingTimePanel(view).Render(context.Background(), &out))
	return out.String()
}

func TestNewReadingTimePanelLaysRecordedDaysOverSixDays(t *testing.T) {
	t.Parallel()
	panel := newReadingTimePanel(panelDays(map[string]int{"2026-12-03": 10, "2026-12-05": 5, "2026-12-07": 13}), panelNow)

	require.NotNil(t, panel)
	assert.Equal(t, 28*time.Minute, panel.Total, "the total is the recorded time, never estimated")
	assert.Equal(t, 3, panel.DaysRead)
	require.Len(t, panel.Days, readingTimePanelDays)
	days := make([]string, 0, len(panel.Days))
	for _, day := range panel.Days {
		days = append(days, day.Day)
	}
	assert.Equal(t, []string{"2026-12-02", "2026-12-03", "2026-12-04", "2026-12-05", "2026-12-06", "2026-12-07"}, days, "oldest first, ending with today's Reading day")
	assert.True(t, panel.Days[5].Today)
	assert.False(t, panel.Days[4].Today)
	assert.InDelta(t, 100, panel.Days[5].Share, 0.001)
	assert.InDelta(t, 100*10.0/13, panel.Days[1].Share, 0.001, "heights are proportional to the longest day")
	assert.Zero(t, panel.Days[0].Share, "a day without Reading time has no height")
}

func TestNewReadingTimePanelHasNothingWithoutReadingTime(t *testing.T) {
	t.Parallel()
	assert.Nil(t, newReadingTimePanel(nil, panelNow))
	assert.Nil(t, newReadingTimePanel([]domain.ReadingDayTime{{Day: "2026-11-01", Total: time.Hour}}, panelNow), "a day outside the window does not count")
}

func TestReadingTimeWindowFollowsTheReadingDay(t *testing.T) {
	t.Parallel()
	// 02:00 Berlin on the 8th still belongs to the Reading day of the 7th.
	night := time.Date(2026, time.December, 8, 2, 0, 0, 0, domain.StudyLocation())
	panel := newReadingTimePanel(panelDays(map[string]int{"2026-12-07": 4}), night)
	require.NotNil(t, panel)
	assert.Equal(t, "2026-12-07", panel.Days[5].Day)
	assert.True(t, panel.Days[5].Today)
	assert.Equal(t, time.Date(2026, time.December, 2, 5, 0, 0, 0, domain.StudyLocation()), readingTimeWindowStart(night))
}

func TestReadingTimePanelRendersTheFigureAndATextEquivalent(t *testing.T) {
	t.Parallel()
	html := renderReadingTimePanel(t, *newReadingTimePanel(panelDays(map[string]int{"2026-12-03": 10, "2026-12-05": 5, "2026-12-07": 13}), panelNow))

	assert.Contains(t, html, `<h2 id="reading-time-heading" class="reading-time__heading">Reading time</h2>`)
	assert.Contains(t, html, ">KOReader<")
	assert.Contains(t, html, `datetime="PT0H28M0S">28 min</time>`)
	assert.Contains(t, html, "on 3 days")
	assert.Equal(t, readingTimePanelDays, strings.Count(html, "data-reading-time-day"))
	assert.Contains(t, html, `<time class="reading-time__date" datetime="2026-12-03">03.12.</time> <span class="reading-time__spoken">10 min</span>`)
	assert.Contains(t, html, `datetime="2026-12-04">04.12.</time> <span class="reading-time__spoken">no reading</span>`)
	assert.NotContains(t, html, `role="img"`)
	assert.Equal(t, readingTimePanelDays, strings.Count(html, `class="reading-time__track" aria-hidden="true"`), "every bar is hidden from assistive technology")
	assert.Contains(t, html, "reading-time__bar--today", "today's bar")
	assert.Equal(t, 2, strings.Count(html, "reading-time__bar--day"), "other days with Reading time")
	assert.Equal(t, 3, strings.Count(html, "reading-time__bar--none"), "the stub of a day without")
	assert.Contains(t, html, `style="height:76.923%;"`)
}

func TestReadingTimePanelSaysOneDayInTheSingular(t *testing.T) {
	t.Parallel()
	html := renderReadingTimePanel(t, *newReadingTimePanel(panelDays(map[string]int{"2026-12-06": 90}), panelNow))

	assert.Contains(t, html, "on 1 day<")
	assert.Contains(t, html, "1 h 30 min")
	assert.NotContains(t, html, "reading-time__bar--today", "today has no Reading time")
}

func TestReadingTodayAsideHoldsEitherPanelAlone(t *testing.T) {
	t.Parallel()
	var out bytes.Buffer
	panel := newReadingTimePanel(panelDays(map[string]int{"2026-12-07": 3}), panelNow)
	require.NoError(t, ReadingTodayAside(nil, panel).Render(context.Background(), &out))
	assert.Contains(t, out.String(), `<aside class="reading-today" aria-label="Today">`)
	assert.Contains(t, out.String(), `id="reading-time"`)
	assert.NotContains(t, out.String(), `id="study-today"`)

	out.Reset()
	require.NoError(t, ReadingTodayAside(&readingStudyTodayView{State: readingStudyDone}, panel).Render(context.Background(), &out))
	assert.Less(t, strings.Index(out.String(), `id="study-today"`), strings.Index(out.String(), `id="reading-time"`), "Reading time sits below Study today")

	out.Reset()
	require.NoError(t, ReadingTodayAside(nil, nil).Render(context.Background(), &out))
	assert.Empty(t, out.String(), "with neither panel no aside renders")
}

// readingTimePage fetches Reading with a Reading time stub and the fixed clock.
func readingTimePage(t *testing.T, stub *readingTimeStub, withoutStudy bool) (string, int) {
	t.Helper()
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.ReadingTime = stub
		s.Clock = func() time.Time { return panelNow }
		if withoutStudy {
			s.Store.Study = nil
		}
	})
	response := performReadingRequest(t, h, http.MethodGet, readingPath(), nil, cookies)
	return response.Body.String(), response.Code
}

func TestReadingShowsTheReadingTimeOfTheCurrentReadingsLanguage(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{languageDays: panelDays(map[string]int{"2026-12-05": 20, "2026-12-07": 8})}

	body, code := readingTimePage(t, stub, false)

	require.Equal(t, http.StatusOK, code)
	assert.Contains(t, body, `id="reading-time"`)
	assert.Contains(t, body, "28 min")
	assert.Contains(t, body, "on 2 days")
	assert.Equal(t, "de", stub.lastLanguage, "the fixture's Current reading is German")
	assert.Equal(t, time.Date(2026, time.December, 2, 5, 0, 0, 0, domain.StudyLocation()).UTC(), stub.lastSince.UTC())
	assert.Equal(t, time.Date(2026, time.December, 8, 5, 0, 0, 0, domain.StudyLocation()).UTC(), stub.lastUntil.UTC())
	_, aside, found := strings.Cut(body, `aria-label="Today"`)
	require.True(t, found)
	assert.Less(t, strings.Index(aside, `id="study-today"`), strings.Index(aside, `id="reading-time"`), "inside the Today aside, below Study today")
}

func TestReadingTimeAloneFillsTheTodayAside(t *testing.T) {
	t.Parallel()
	body, code := readingTimePage(t, &readingTimeStub{languageDays: panelDays(map[string]int{"2026-12-07": 8})}, true)

	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, `id="study-today"`)
	assert.Contains(t, body, `<aside class="reading-today" aria-label="Today">`)
	assert.Contains(t, body, `id="reading-time"`)
}

func TestReadingHasNoReadingTimePanelWithoutReadingTime(t *testing.T) {
	t.Parallel()
	body, code := readingTimePage(t, &readingTimeStub{}, true)

	require.Equal(t, http.StatusOK, code)
	assert.NotContains(t, body, "Reading time")
	assert.NotContains(t, body, "reading-time")
	assert.NotContains(t, body, `aria-label="Today"`, "with neither panel no aside renders")
}

func TestReadingKeepsServingWhenTheReadingTimeCannotBeRead(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{languageErr: errors.New("database down")}

	body, code := readingTimePage(t, stub, false)

	require.Equal(t, http.StatusOK, code)
	assert.Equal(t, 1, stub.languageReads)
	assert.NotContains(t, body, `id="reading-time"`)
	assert.Contains(t, body, `id="study-today"`, "the rest of Reading is served")
}

func TestReadingTimeIgnoresTheLanguageFilter(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{languageDays: panelDays(map[string]int{"2026-12-07": 8})}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) {
		s.Store.ReadingTime = stub
		s.Clock = func() time.Time { return panelNow }
	})

	response := performReadingRequest(t, h, http.MethodGet, readingPath()+"?language=it", nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	assert.Contains(t, response.Body.String(), `id="reading-time"`)
	assert.Equal(t, "de", stub.lastLanguage, "the panel follows the Current reading, not the filter")
}

func TestReadingTimePanelNeedsACurrentReadingWithALanguage(t *testing.T) {
	t.Parallel()
	german := &readingBookView{ChosenLanguage: "de"}
	unchosen := &readingBookView{LanguageMissing: true}
	withStore := &Handler{services: Services{Store: StoreDependencies{ReadingTime: &readingTimeStub{languageDays: panelDays(map[string]int{"2026-12-07": 8})}}}}
	for name, tt := range map[string]struct {
		h       *Handler
		current *readingBookView
		shown   bool
	}{
		"no Current reading": {withStore, nil, false},
		"no language":        {withStore, unchosen, false},
		"no store":           {&Handler{}, german, false},
		"a language":         {withStore, german, true},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			request, err := http.NewRequestWithContext(t.Context(), http.MethodGet, "/reading", nil)
			require.NoError(t, err)
			assert.Equal(t, tt.shown, tt.h.readingTimePanel(request, fixtures.OwnerID, tt.current, panelNow) != nil)
		})
	}
}
