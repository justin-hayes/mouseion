//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"path/filepath"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/download"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pushedBookWithFailedFile pushes a Book from Calibre, as the push handler
// records it, marks it previously read when asked, and records the failed
// preparation of its pending Library file.
func (f acquisitionHandlerFixture) pushedBookWithFailedFile(t *testing.T, previouslyRead bool) string {
	t.Helper()
	ctx := context.Background()
	library, err := f.store.CreateCalibreLibrary(ctx, f.owner.ID, "Shelf", "shelf-k3f9", "keyhash")
	require.NoError(t, err)
	content := testutil.ZipEPUBDirectory(t, filepath.Join("..", "epub", "testfixtures", "epub3-main-text"))
	digest := domain.EPUBContentDigest(content)
	pushed, err := f.store.PushCalibreBook(ctx, domain.CalibrePushBook{
		OwnerID: f.owner.ID, CalibreLibraryID: library.ID, CalibreUUID: "11111111-2222-3333-4444-555555555555",
		Title: "Pushed Book", Author: "Author", Language: "de",
		File: domain.LibraryFile{SHA256: strings.TrimPrefix(digest, "sha256:"), DocumentDigest: download.PartialMD5Of(content), Size: int64(len(content))},
	})
	require.NoError(t, err)
	if previouslyRead {
		require.NoError(t, f.store.MarkBookPreviouslyRead(ctx, f.owner.ID, pushed.BookID))
	}
	require.NoError(t, f.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: f.owner.ID, BookID: pushed.BookID,
		Stage: domain.BookPreparationStageImport, Code: domain.BookPreparationCodeEPUBImportFailed,
	}))
	return pushed.BookID
}

func TestAPushedBooksPreparationFailureIsShownWithRetryInReadingAndBookDetail(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name           string
		previouslyRead bool
		current        bool
		reading        string
	}{
		{name: "To Read", reading: "/reading?disposition=to_read"},
		{name: "Current reading", current: true, reading: "/reading?disposition=to_read"},
		{name: "Read", previouslyRead: true, reading: "/reading?history=read"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			fixture := newAcquisitionHandlerFixture(t)
			ctx := context.Background()
			bookID := fixture.pushedBookWithFailedFile(t, tt.previouslyRead)
			if tt.current {
				_, err := fixture.pool.Exec(ctx, `INSERT INTO primary_goals(owner_id,language,book_id) VALUES($1,'de',$2)`, fixture.owner.ID, bookID)
				require.NoError(t, err)
				seedProjectionCurrent(t, ctx, fixture.store, fixture.owner.ID, bookID)
			}
			retryAction := `action="/reading/books/` + bookID + `/reanalyze"`

			for _, path := range []string{tt.reading, bookDetailURL(bookID)} {
				page := perform(t, fixture.handler, http.MethodGet, path, nil, fixture.cookies)
				require.Equal(t, http.StatusOK, page.Code, page.Body.String())
				body := page.Body.String()
				assert.Contains(t, body, epubAcquisitionImportFailedLabel, "%s shows the failure", path)
				assert.Contains(t, body, retryAction, "%s offers Retry", path)
			}

			retried := perform(t, fixture.handler, http.MethodPost, "/reading/books/"+bookID+"/reanalyze", url.Values{
				"csrf_token": {fixture.csrf},
			}, fixture.cookies)
			require.Equal(t, http.StatusSeeOther, retried.Code, retried.Body.String())
			assert.Contains(t, retried.Header().Get("Location"), url.QueryEscape(epubPreparationConfirmation))
			assert.Equal(t, 1, fixture.acquisitionJobCount(t), "Retry resubmits the preparation from the kept file")
			book, err := fixture.store.GetBookDetail(ctx, fixture.owner.ID, bookID)
			require.NoError(t, err)
			assert.Equal(t, tt.current, book.IsCurrentReading, "Retry keeps the Current reading in place")
		})
	}
}

func TestABookWithoutAPendingLibraryFileKeepsHidingAStaleFailureWhenNotToRead(t *testing.T) {
	t.Parallel()
	fixture := newAcquisitionHandlerFixture(t)
	ctx := context.Background()
	book := fixture.createToReadBook(t, "Catalog Book")
	require.NoError(t, fixture.store.RecordEPUBAcquisitionFailure(ctx, domain.EPUBAcquisitionFailureRecord{
		OwnerID: fixture.owner.ID, BookID: book.ID,
		Stage: domain.BookPreparationStageImport, Code: domain.BookPreparationCodeEPUBImportFailed,
	}))
	require.NoError(t, fixture.store.MarkBookPreviouslyRead(ctx, fixture.owner.ID, book.ID))

	page := perform(t, fixture.handler, http.MethodGet, bookDetailURL(book.ID), nil, fixture.cookies)

	require.Equal(t, http.StatusOK, page.Code, page.Body.String())
	assert.NotContains(t, page.Body.String(), epubAcquisitionImportFailedLabel, "a stale failure stays hidden")
	assert.Zero(t, fixture.acquisitionJobCount(t))
}
