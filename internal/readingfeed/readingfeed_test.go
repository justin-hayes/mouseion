package readingfeed

import (
	"context"
	"encoding/xml"
	"errors"
	"fmt"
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

// fileRouteStore serves one Book's current file and fails where told.
type fileRouteStore struct {
	fileErr  error
	coverErr error
}

func (fileRouteStore) ListReadingFeedBooks(context.Context, string, int, int) ([]domain.ReadingFeedBook, error) {
	return nil, nil
}

func (fileRouteStore) ReadingProjection(context.Context, string) (domain.ReadingProjection, error) {
	return domain.ReadingProjection{}, nil
}

func (s fileRouteStore) GetCurrentLibraryFile(context.Context, string, string) (domain.ReadingFeedFile, error) {
	if s.fileErr != nil {
		return domain.ReadingFeedFile{}, s.fileErr
	}
	return domain.ReadingFeedFile{SHA256: "sha", Title: "Book", Author: "Author"}, nil
}

func (s fileRouteStore) GetActiveBookCoverResource(context.Context, string, string) (domain.BookCoverResource, error) {
	return domain.BookCoverResource{}, s.coverErr
}

type failingFiles struct{ err error }

func (f failingFiles) Read(context.Context, string) ([]byte, error) { return nil, f.err }

func TestFailedObjectReadsReturn503(t *testing.T) {
	fixed := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	objectFailure := fmt.Errorf("%w: cover store down", domain.ErrObjectRead)
	handler := webauth.RequireDevice(allowingDevices{}, New(fileRouteStore{coverErr: objectFailure}, failingFiles{err: errors.New("object store down")}, testutil.NewManualClock(fixed).Func()))

	for _, path := range []string{"/opds/books/book/file", "/opds/books/book/cover"} {
		t.Run(path, func(t *testing.T) {
			request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, path, nil)
			request.Header.Set("X-Auth-User", "device")
			request.Header.Set("X-Auth-Key", "key")
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			require.Equal(t, http.StatusServiceUnavailable, response.Code)
		})
	}
}

// A database or internal failure while loading the feed file row or cover is
// not an object-store read outage: it keeps answering 500.
func TestRouteInternalErrorsReturn500(t *testing.T) {
	fixed := time.Date(2026, 8, 24, 0, 0, 0, 0, time.UTC)
	databaseDown := errors.New("database down")
	tests := map[string]struct {
		store fileRouteStore
		path  string
	}{
		"file row query":  {store: fileRouteStore{fileErr: databaseDown}, path: "/opds/books/book/file"},
		"cover row query": {store: fileRouteStore{coverErr: databaseDown}, path: "/opds/books/book/cover"},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			handler := webauth.RequireDevice(allowingDevices{}, New(tc.store, failingFiles{err: fmt.Errorf("%w: object store down", domain.ErrObjectRead)}, testutil.NewManualClock(fixed).Func()))
			request := httptest.NewRequestWithContext(context.Background(), http.MethodGet, tc.path, nil)
			request.Header.Set("X-Auth-User", "device")
			request.Header.Set("X-Auth-Key", "key")
			response := httptest.NewRecorder()

			handler.ServeHTTP(response, request)

			require.Equal(t, http.StatusInternalServerError, response.Code)
		})
	}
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
