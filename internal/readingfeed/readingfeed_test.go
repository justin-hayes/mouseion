package readingfeed

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func projectionWith(bucket domain.ReadingBucket) domain.ReadingProjection {
	return domain.ReadingProjection{Books: []domain.BookReadingBucket{{BookID: "book", Bucket: bucket}}}
}

func TestReadingFeedLabelsNameEachBucket(t *testing.T) {
	for name, test := range map[string]struct {
		bucket domain.ReadingBucket
		want   string
	}{
		"Started": {domain.ReadingBucketStarted, "Started"},
		"On hold": {domain.ReadingBucketOnHold, "On hold"},
		"To Read": {domain.ReadingBucketToRead, "To Read"},
		"Read":    {domain.ReadingBucketRead, "Read"},
		"unknown": {"", ""},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, test.want, readingFeedLabels(projectionWith(test.bucket))["book"])
		})
	}
}

func TestReadingFeedLabelsNameTheCurrentReading(t *testing.T) {
	projection := projectionWith(domain.ReadingBucketStarted)
	projection.Current = []domain.CurrentReadingProjection{{Language: "de", BookID: "book"}}

	require.Equal(t, "Currently reading", readingFeedLabels(projection)["book"])
}
