package webapp

import (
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

// readingTimeStub answers BookReadingTime with its time and error.
type readingTimeStub struct {
	time domain.BookReadingTime
	days domain.BookReadingDays
	err  error
	// daysErr fails only the Reading days; lastOffset and lastLimit are the
	// paging of the latest Reading days read.
	daysErr               error
	lastOffset, lastLimit int
	// languageDays answer LanguageReadingDays, which fails with languageErr and
	// records the language and window it was asked for.
	languageDays         []domain.ReadingDayTime
	languageErr          error
	lastLanguage         string
	lastSince, lastUntil time.Time
	languageReads        int
}

func (s *readingTimeStub) LanguageReadingDays(_ context.Context, _, language string, since, until time.Time) ([]domain.ReadingDayTime, error) {
	s.languageReads++
	s.lastLanguage, s.lastSince, s.lastUntil = language, since, until
	return s.languageDays, s.languageErr
}

func (s *readingTimeStub) BookReadingDays(_ context.Context, _, _ string, offset, limit int) (domain.BookReadingDays, error) {
	s.lastOffset, s.lastLimit = offset, limit
	return s.days, s.daysErr
}

func (s *readingTimeStub) BookReadingTime(context.Context, string, string) (domain.BookReadingTime, error) {
	return s.time, s.err
}

func TestReadingDurationIsHoursAndMinutes(t *testing.T) {
	t.Parallel()
	tests := []struct {
		d    time.Duration
		want string
	}{
		{0, "under 1 min"},
		{59 * time.Second, "under 1 min"},
		{time.Minute, "1 min"},
		{42*time.Minute + 59*time.Second, "42 min"},
		{time.Hour, "1 h"},
		{5*time.Hour + 12*time.Minute, "5 h 12 min"},
		{100*time.Hour + time.Minute, "100 h 1 min"},
	}
	for _, tt := range tests {
		t.Run(tt.want, func(t *testing.T) {
			require.Equal(t, tt.want, readingDuration(tt.d))
		})
	}
	t.Run("ISO duration", func(t *testing.T) {
		require.Equal(t, "PT1H2M3S", readingDurationISO(time.Hour+2*time.Minute+3*time.Second))
	})
}

func TestBookDetailShowsTheReadingTimeOnlyWhenThereAreVisits(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{time: domain.BookReadingTime{Total: 5*time.Hour + 12*time.Minute, Visits: 4}}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	shown := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, shown.Code)
	assert.Contains(t, shown.Body.String(), `id="book-detail-reading-time"`)
	assert.Contains(t, shown.Body.String(), "5 h 12 min")

	stub.time = domain.BookReadingTime{}
	hidden := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, hidden.Code)
	assert.NotContains(t, hidden.Body.String(), `id="book-detail-reading-time"`)
}

func TestBookDetailKeepsServingWhenTheReadingTimeCannotBeRead(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{err: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "The Reading time could not be loaded")
	assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the Book page is served")
}

func TestBookDetailListsTheReadingDaysAndPagesThem(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{
		time: domain.BookReadingTime{Total: 3 * time.Hour, Visits: 4},
		days: domain.BookReadingDays{Count: 12, Last: "2026-03-10", More: true, Days: []domain.ReadingDayTime{
			{Day: "2026-03-10", Total: 95 * time.Minute}, {Day: "2026-03-09", Total: 30 * time.Second},
		}},
	}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	first := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)
	require.Equal(t, http.StatusOK, first.Code)
	body := first.Body.String()
	assert.Contains(t, body, `on <span data-reading-days-count>12</span> days`, "the key figures count the days")
	assert.Contains(t, body, `<time data-reading-days-last datetime="2026-03-10">March 10, 2026</time>`)
	assert.Contains(t, body, "1 h 35 min")
	assert.Contains(t, body, "under 1 min")
	assert.Less(t, strings.Index(body, `datetime="2026-03-10">Mar 10, 2026<`), strings.Index(body, `datetime="2026-03-09">Mar 9, 2026<`), "newest first")
	assert.Contains(t, body, bookReadingDaysPageURL(fixtures.BookID, 2), "a next page link")
	assert.NotContains(t, body, ">Previous<", "no previous link on the first page")
	assert.Equal(t, 0, stub.lastOffset)
	assert.Equal(t, bookReadingDaysPageSize, stub.lastLimit)

	stub.days.More = false
	second := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?reading_days=2", nil, cookies)
	require.Equal(t, http.StatusOK, second.Code)
	assert.Equal(t, bookReadingDaysPageSize, stub.lastOffset)
	assert.Contains(t, second.Body.String(), bookReadingDaysPageURL(fixtures.BookID, 1), "a previous page link")
	assert.NotContains(t, second.Body.String(), ">Next<")

	stub.days.Days = nil
	past := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID)+"?reading_days=9", nil, cookies)
	assert.Contains(t, past.Body.String(), "There are no Reading days on this page")
}

func TestBookReadingDaysPageNumberIsBounded(t *testing.T) {
	t.Parallel()
	for name, tt := range map[string]struct {
		raw  string
		want int
	}{
		"empty":        {"", 1},
		"not a number": {"abc", 1},
		"negative":     {"-4", 1},
		"a page":       {"3", 3},
		"too large":    {"99999999999", maxBookReadingDaysPage},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, tt.want, bookReadingDaysPageNumber(tt.raw))
		})
	}
}

func TestBookDetailKeepsServingWhenTheReadingDaysCannotBeRead(t *testing.T) {
	t.Parallel()
	stub := &readingTimeStub{time: domain.BookReadingTime{Total: time.Hour, Visits: 1}, daysErr: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "The Reading days could not be loaded")
	assert.Contains(t, body, "1 h", "the Reading time still shows")
}
