package persistence

import (
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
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
