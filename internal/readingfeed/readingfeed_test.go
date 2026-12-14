package readingfeed

import (
	"context"
	"encoding/xml"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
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
	// One Current reading across languages is named "Currently reading"; every
	// other Started Book keeps its bucket label.
	projection := domain.ReadingProjection{
		Books: []domain.BookReadingBucket{
			{BookID: "german", Bucket: domain.ReadingBucketStarted},
			{BookID: "italian", Bucket: domain.ReadingBucketStarted},
		},
		CurrentAcrossLanguages: &domain.CurrentReadingProjection{Language: "it", BookID: "italian"},
	}

	labels := readingFeedLabels(projection)
	require.Equal(t, "Currently reading", labels["italian"])
	require.Equal(t, "Started", labels["german"])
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

type emptyFeedStore struct{}

func (emptyFeedStore) ListReadingFeedBooks(context.Context, string, int, int) ([]domain.ReadingFeedBook, error) {
	return nil, nil
}

func (emptyFeedStore) ReadingProjection(context.Context, string) (domain.ReadingProjection, error) {
	return domain.ReadingProjection{}, nil
}

func (emptyFeedStore) GetCurrentLibraryFile(context.Context, string, string) (domain.ReadingFeedFile, error) {
	return domain.ReadingFeedFile{}, errors.New("unused")
}

func (emptyFeedStore) GetActiveBookCoverResource(context.Context, string, string) (domain.BookCoverResource, error) {
	return domain.BookCoverResource{}, errors.New("unused")
}

// TestRootStampsAnEmptyFeedWithTheInjectedClock checks that the feed's updated
// timestamp for a page with no Books is the constructor's clock, not the wall
// clock.
func TestRootStampsAnEmptyFeedWithTheInjectedClock(t *testing.T) {
	fixed := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	handler := webauth.RequireDevice(allowingDevices{}, New(emptyFeedStore{}, nil, testutil.NewManualClock(fixed).Func()))
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, rootPath, nil)
	request.Header.Set("X-Auth-User", "device")
	request.Header.Set("X-Auth-Key", "key")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusOK, response.Code)
	var feed struct {
		Updated string `xml:"updated"`
	}
	require.NoError(t, xml.Unmarshal(response.Body.Bytes(), &feed))
	require.Equal(t, "2026-08-24T00:00:00Z", feed.Updated)
}

func TestRootAnswers500WhenTheProjectionFails(t *testing.T) {
	fixed := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	handler := webauth.RequireDevice(allowingDevices{}, New(projectionFailureStore{}, nil, testutil.NewManualClock(fixed).Func()))
	request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, rootPath, nil)
	request.Header.Set("X-Auth-User", "device")
	request.Header.Set("X-Auth-Key", "key")
	response := httptest.NewRecorder()

	handler.ServeHTTP(response, request)

	require.Equal(t, http.StatusInternalServerError, response.Code)
}
