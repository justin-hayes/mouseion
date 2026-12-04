package readingfeed

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/webauth"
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
	// Every language still has its own Current reading, but only the one across
	// them all is named "Currently reading".
	projection := domain.ReadingProjection{
		Books: []domain.BookReadingBucket{
			{BookID: "german", Bucket: domain.ReadingBucketStarted},
			{BookID: "italian", Bucket: domain.ReadingBucketStarted},
		},
		Current: []domain.CurrentReadingProjection{
			{Language: "de", BookID: "german"},
			{Language: "it", BookID: "italian"},
		},
		CurrentAcrossLanguages: &domain.CurrentReadingProjection{Language: "it", BookID: "italian"},
	}

	labels := readingFeedLabels(projection)
	require.Equal(t, "Currently reading", labels["italian"])
	require.Equal(t, "Started", labels["german"])
}

func TestReadingFeedLabelsNameNoCurrentReadingWithoutOne(t *testing.T) {
	projection := projectionWith(domain.ReadingBucketStarted)
	projection.Current = []domain.CurrentReadingProjection{{Language: "de", BookID: "book"}}

	require.Equal(t, "Started", readingFeedLabels(projection)["book"])
}

func TestLabelledFeedBooksSkipBooksAbsentFromTheProjection(t *testing.T) {
	books := []domain.ReadingFeedBook{{ID: "kept"}, {ID: "removed"}}

	labelled := labelledFeedBooks(books, map[string]string{"kept": "Started"})

	require.Len(t, labelled, 1)
	require.Equal(t, "kept", labelled[0].ID)
	require.Equal(t, "Started", labelled[0].Status)
}

type projectionFailureStore struct{}

func (projectionFailureStore) ListReadingFeedBooks(context.Context, string, int, int) ([]domain.ReadingFeedBook, error) {
	return []domain.ReadingFeedBook{{ID: "book"}}, nil
}

func (projectionFailureStore) ReadingProjection(context.Context, string) (domain.ReadingProjection, error) {
	return domain.ReadingProjection{}, errors.New("projection unavailable")
}

func (projectionFailureStore) GetCurrentLibraryFile(context.Context, string, string) (domain.ReadingFeedFile, error) {
	return domain.ReadingFeedFile{}, errors.New("unused")
}

func (projectionFailureStore) GetActiveBookCoverResource(context.Context, string, string) (domain.BookCoverResource, error) {
	return domain.BookCoverResource{}, errors.New("unused")
}

type allowingDevices struct{}

func (allowingDevices) AuthenticateDevice(context.Context, string, string) (auth.DeviceIdentity, error) {
	return auth.DeviceIdentity{OwnerID: "owner"}, nil
}

func TestRootAnswers500WhenTheProjectionFails(t *testing.T) {
	handler := webauth.RequireDevice(allowingDevices{}, newHandler(projectionFailureStore{}, nil, time.Now))
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, rootPath, nil)
	request.Header.Set("X-Auth-User", "device")
	request.Header.Set("X-Auth-Key", "key")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusInternalServerError, response.Code)
}
