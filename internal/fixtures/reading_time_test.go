package fixtures

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestSeedReadingTimeFillsTheSixDayWindowOfTheCurrentReadingsLanguage(t *testing.T) {
	t.Parallel()
	store := NewStore()
	now := time.Date(2026, time.December, 7, 14, 0, 0, 0, domain.StudyLocation())

	store.SeedReadingTime(OwnerID, now)

	first := time.Date(2026, time.December, 2, 5, 0, 0, 0, domain.StudyLocation())
	days, err := store.LanguageReadingDays(t.Context(), OwnerID, "de", first, domain.NextStudyDayStart(now))
	require.NoError(t, err)
	assert.Equal(t, []domain.ReadingDayTime{
		{Day: "2026-12-03", Total: 5 * time.Minute},
		{Day: "2026-12-05", Total: 10 * time.Minute},
		{Day: "2026-12-07", Total: 12 * time.Minute},
	}, days)
	italian, err := store.LanguageReadingDays(t.Context(), OwnerID, "it", first, domain.NextStudyDayStart(now))
	require.NoError(t, err)
	assert.Empty(t, italian, "another language's Books are left out")
	for _, report := range store.positionReports {
		assert.NotEqual(t, domain.PositionSourceStatistics, report.source, "the visits' derived positions are dropped")
	}
}
