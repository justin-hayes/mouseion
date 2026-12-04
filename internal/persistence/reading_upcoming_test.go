package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
)

func TestStudyReadingBooksTakesOnlyItsLanguage(t *testing.T) {
	projection := domain.ReadingProjection{
		Books: []domain.BookReadingBucket{
			{BookID: "de-started", Language: "de", Bucket: domain.ReadingBucketStarted},
			{BookID: "it-started", Language: "it", Bucket: domain.ReadingBucketStarted},
			{BookID: "de-read", Language: "de", Bucket: domain.ReadingBucketRead},
		},
		Current: []domain.CurrentReadingProjection{{Language: "it", BookID: "it-started"}},
	}

	started, current := studyReadingBooks(projection, "de")

	assert.Equal(t, []string{"de-started"}, started, "only the language's Started Books contribute")
	assert.Empty(t, current, "a Current reading in another language leaves this language's order unchanged")
}
