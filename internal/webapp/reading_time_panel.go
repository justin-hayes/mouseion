package webapp

import (
	"fmt"
	"log"
	"net/http"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// readingTimePanelDays is how many Reading days the Reading time panel shows,
// the last of them today's.
const readingTimePanelDays = 6

// readingTimeDayView is one column of the Reading time panel.
type readingTimeDayView struct {
	// Day is the Reading day, YYYY-MM-DD.
	Day string
	// Total is the Reading time recorded on the day; zero for a day without.
	Total time.Duration
	// Today marks the Reading day that is current.
	Today bool
	// Share is the day's Reading time as a percentage of the window's longest
	// day.
	Share float64
}

// readingTimePanelView is Reading's Reading time panel: the Current reading's
// language over the last six Reading days. Nil on the page means the panel is
// hidden.
type readingTimePanelView struct {
	// Days are the window's days, oldest first.
	Days []readingTimeDayView
	// Total is the window's Reading time and DaysRead the days with any.
	Total    time.Duration
	DaysRead int
}

// readingTimePanel reads the Reading time of the Current reading's language
// over the six Reading days ending with today's. It returns nil, so the panel
// is hidden, with no Current reading or one without a language, with no
// Reading time in the window, or when the read fails: a failed read is logged
// and never fails Reading.
func (h *Handler) readingTimePanel(r *http.Request, owner string, current *readingBookView, now time.Time) *readingTimePanelView {
	if h.services.Store.ReadingTime == nil || current == nil {
		return nil
	}
	language := strings.TrimSpace(current.ChosenLanguage)
	if language == "" {
		return nil
	}
	first := readingTimeWindowStart(now)
	recorded, err := h.services.Store.ReadingTime.LanguageReadingDays(r.Context(), owner, language, first, domain.NextStudyDayStart(now))
	if err != nil {
		log.Printf("mouseion: read the Reading time of language %s for Reading: %v", language, err)
		return nil
	}
	return newReadingTimePanel(recorded, now)
}

// readingTimeWindowStart is the instant the oldest Reading day of the window
// began.
func readingTimeWindowStart(now time.Time) time.Time {
	start := domain.StudyDayStart(now)
	return time.Date(start.Year(), start.Month(), start.Day()-(readingTimePanelDays-1), domain.StudyDayStartHour, 0, 0, 0, domain.StudyLocation())
}

// newReadingTimePanel lays the recorded days over the six-day window ending
// with now's Reading day. It is nil when the window has no Reading time, so the
// panel never draws zero bars. Recorded days outside the window are ignored.
func newReadingTimePanel(recorded []domain.ReadingDayTime, now time.Time) *readingTimePanelView {
	byDay := make(map[string]time.Duration, len(recorded))
	for _, day := range recorded {
		byDay[day.Day] += day.Total
	}
	today := domain.StudyDayStart(now)
	panel := &readingTimePanelView{}
	var longest time.Duration
	for offset := readingTimePanelDays - 1; offset >= 0; offset-- {
		day := time.Date(today.Year(), today.Month(), today.Day()-offset, 0, 0, 0, 0, time.UTC).Format(time.DateOnly)
		total := byDay[day]
		panel.Days = append(panel.Days, readingTimeDayView{Day: day, Total: total, Today: offset == 0})
		panel.Total += total
		longest = max(longest, total)
		if total > 0 {
			panel.DaysRead++
		}
	}
	if panel.Total <= 0 {
		return nil
	}
	for i := range panel.Days {
		panel.Days[i].Share = float64(panel.Days[i].Total) * 100 / float64(longest)
	}
	return panel
}

// daysText is "on N days", "on 1 day" for a single one.
func (p readingTimePanelView) daysText() string {
	if p.DaysRead == 1 {
		return "on 1 day"
	}
	return fmt.Sprintf("on %d days", p.DaysRead)
}

// dateLabel is the column's date, "28.11.".
func (d readingTimeDayView) dateLabel() string {
	parsed, err := time.Parse(time.DateOnly, d.Day)
	if err != nil {
		return d.Day
	}
	return parsed.Format("02.01.")
}

// spoken is the day's Reading time as the screen reader hears it.
func (d readingTimeDayView) spoken() string {
	text := "no reading"
	if d.Total > 0 {
		text = readingDuration(d.Total)
	}
	if d.Today {
		text += ", today"
	}
	return text
}

// barClass is the bar's colour class: today's, another day with Reading time,
// or the stub of a day without.
func (d readingTimeDayView) barClass() string {
	switch {
	case d.Total <= 0:
		return "reading-time__bar reading-time__bar--none"
	case d.Today:
		return "reading-time__bar reading-time__bar--today"
	default:
		return "reading-time__bar reading-time__bar--day"
	}
}

// barStyle is the bar's inline height, proportional to the day's minutes. A
// day without Reading time has the stub's fixed height instead.
func (d readingTimeDayView) barStyle() string {
	if d.Total <= 0 {
		return ""
	}
	return fmt.Sprintf("height:%.3f%%", d.Share)
}
