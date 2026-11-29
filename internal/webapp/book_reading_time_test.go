package webapp

import (
	"context"
	"errors"
	"net/http"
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
	err  error
}

func (s *readingTimeStub) BookReadingTime(context.Context, string, string) (domain.BookReadingTime, error) {
	return s.time, s.err
}

func TestReadingDurationIsHoursAndMinutes(t *testing.T) {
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
		assert.Equal(t, tt.want, readingDuration(tt.d))
	}
	assert.Equal(t, "PT1H2M3S", readingDurationISO(time.Hour+2*time.Minute+3*time.Second))
}

func TestBookDetailShowsTheReadingTimeOnlyWhenThereAreVisits(t *testing.T) {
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
	stub := &readingTimeStub{err: errors.New("database down")}
	h, cookies, _, _ := readingFixtureSessionWith(t, func(s *Services) { s.Store.ReadingTime = stub })

	response := performReadingRequest(t, h, http.MethodGet, bookDetailURL(fixtures.BookID), nil, cookies)

	require.Equal(t, http.StatusOK, response.Code)
	body := response.Body.String()
	assert.Contains(t, body, "The Reading time could not be loaded")
	assert.Contains(t, body, `id="book-detail-analysis"`, "the rest of the Book page is served")
}
