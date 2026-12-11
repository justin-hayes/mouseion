package persistence

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyReadingBooksTakesOnlyItsLanguage(t *testing.T) {
	lastRead := time.Date(2026, 11, 20, 9, 0, 0, 0, time.UTC)
	projection := domain.ReadingProjection{
		Books: []domain.BookReadingBucket{
			{BookID: "de-started", Language: "de", Bucket: domain.ReadingBucketStarted, LastRead: &lastRead},
			{BookID: "it-started", Language: "it", Bucket: domain.ReadingBucketStarted},
			{BookID: "de-read", Language: "de", Bucket: domain.ReadingBucketRead},
		},
		CurrentAcrossLanguages: &domain.CurrentReadingProjection{Language: "it", BookID: "it-started"},
	}

	started, current := studyReadingBooks(projection, "de")

	assert.Equal(t, []studyStartedBook{{BookID: "de-started", LastRead: &lastRead}}, started,
		"only the language's Started Books contribute, with the Last read that breaks a tier-3 tie")
	assert.Empty(t, current, "a Current reading in another language leaves this language's order unchanged")
}

func TestStudyReadingBooksTakesTheCurrentReadingInItsLanguage(t *testing.T) {
	projection := domain.ReadingProjection{
		Books: []domain.BookReadingBucket{
			{BookID: "de-current", Language: "de", Bucket: domain.ReadingBucketStarted},
			{BookID: "de-other", Language: "de", Bucket: domain.ReadingBucketStarted},
		},
		CurrentAcrossLanguages: &domain.CurrentReadingProjection{Language: "de", BookID: "de-current"},
	}

	_, current := studyReadingBooks(projection, "de")

	assert.Equal(t, "de-current", current, "the one Current reading orders its own language")
}

// The upcoming read decodes each distinct stored morphology value once, and a
// value the analyzer's string map cannot represent contributes no features
// rather than failing the whole read.
func TestUpcomingMorphologyDecodesEachStoredValueOnce(t *testing.T) {
	t.Parallel()
	newMorphology := func() *upcomingMorphology {
		return &upcomingMorphology{decoded: map[string]map[string]string{}}
	}

	t.Run("a stored feature set is decoded once and reused", func(t *testing.T) {
		t.Parallel()
		morphology := newMorphology()
		first := morphology.of(`{"Case":"Nom","Number":"Sing"}`)
		require.Len(t, first, 2)
		assert.Equal(t, "Nom", first["Case"])
		assert.Equal(t, "Sing", first["Number"])

		second := morphology.of(`{"Case":"Nom","Number":"Sing"}`)
		require.Len(t, morphology.decoded, 1, "the second read is served from the cache")
		assert.Equal(t, "Nom", second["Case"])
	})

	t.Run("no stored features give none", func(t *testing.T) {
		t.Parallel()
		morphology := newMorphology()
		assert.Empty(t, morphology.of(""))
		assert.Empty(t, morphology.of("{}"))
	})

	t.Run("a value the string map cannot represent gives no features", func(t *testing.T) {
		t.Parallel()
		assert.Empty(t, newMorphology().of(`{"Case":`))
	})
}
