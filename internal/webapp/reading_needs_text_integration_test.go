//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

const needsTextDigest = "aaaa1111aaaa1111aaaa1111aaaa1111"

// previouslyReadBook is the owner's Book read outside Mouseion. With a digest
// it is also acquired, with its content revision but no analysis; without one
// it is a title alone, with no text at all.
func (s *chapterSetup) previouslyReadBook(t *testing.T, owner, key, digest string) domain.Book {
	t.Helper()
	ctx := t.Context()
	book, err := s.store.CreateBook(ctx, domain.Book{OwnerID: owner, Title: "Read " + key, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	if digest != "" {
		text := chapterTextSeed(digest)
		fullText, units := text.Extracted()
		source, putErr := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner, Language: "de", SourceIdentifier: "read-" + key, Title: book.Title, MediaType: "application/epub+zip", Content: []byte(key), FullText: fullText, DocumentDigest: digest, DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile}, units)
		require.NoError(t, putErr)
		require.NoError(t, s.store.LinkSourceToBook(ctx, owner, book.ID, source.ID))
	}
	require.NoError(t, s.store.MarkBookPreviouslyRead(ctx, owner, book.ID))
	return book
}

func (s *chapterSetup) linkAsAlice(t *testing.T, digest string, book domain.Book) {
	t.Helper()
	form := url.Values{"csrf_token": {s.aliceCSRF}, "book_id": {book.ID}}
	require.Equal(t, http.StatusSeeOther, perform(t, s.h, http.MethodPost, "/devices/documents/"+digest+"/link", form, s.aliceCookies).Code)
}

func (s *chapterSetup) pageOf(t *testing.T, book domain.Book, cookies []*http.Cookie) string {
	t.Helper()
	response := getAs(t, s.h, bookDetailURL(book.ID), cookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

// TestAPreviouslyReadBookWithADevicePositionAndNoTextShowsNoNeedsTextHint pins
// the retirement of the special hint: Book detail reports a Book without text
// through its ordinary analysis status, not by asking the learner to move it to
// To Read (ADR 0153).
func TestAPreviouslyReadBookWithADevicePositionAndNoTextShowsNoNeedsTextHint(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	book := s.previouslyReadBook(t, s.alice.ID, "alice", "")
	bobBook := s.previouslyReadBook(t, s.bob.ID, "bob", "")
	s.pushAs(t, s.aliceDevice, needsTextDigest, "/body/DocFragment[2]/body/p[1]")
	s.linkAsAlice(t, needsTextDigest, book)
	// Bob pushes the very same digest, and his Book carries no link to it.
	s.pushAs(t, s.bobDevice, needsTextDigest, "/body/DocFragment[2]/body/p[1]")

	page := s.pageOf(t, book, s.aliceCookies)
	t.Run("the position shows", func(t *testing.T) {
		require.Contains(t, page, `data-reading-position="43">43%<`)
	})
	t.Run("the retired hint is gone", func(t *testing.T) {
		require.NotContains(t, page, "data-needs-book-text")
		require.NotContains(t, page, "add it to To Read.")
	})
	t.Run("there is no chapter", func(t *testing.T) {
		require.NotContains(t, page, "data-reading-chapter")
	})

	// These run while Alice's position-bearing report is still her Book's latest.
	t.Run("another learner's Book says nothing with the same digest pushed", func(t *testing.T) {
		require.NotContains(t, s.pageOf(t, bobBook, s.bobCookies), "data-needs-book-text")
	})
	t.Run("another learner cannot read Alice's Book", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, getAs(t, s.h, bookDetailURL(book.ID), s.bobCookies).Code)
	})
}

// TestAPreviouslyReadBookWithoutTextShowsItsOrdinaryAnalysisStatus replaces the
// retired hint with the Book's ordinary status. A failed acquisition presents
// only on a To Read Book, so a Read Book's stale failure needs no action on
// Book detail, as it needs none in Reading.
func TestAPreviouslyReadBookWithoutTextShowsItsOrdinaryAnalysisStatus(t *testing.T) {
	t.Parallel()
	s := newChapterSetup(t)
	book := s.previouslyReadBook(t, s.alice.ID, "needs-action", "")
	require.NoError(t, s.store.RecordEPUBAcquisitionFailure(t.Context(), domain.EPUBAcquisitionFailureRecord{
		OwnerID: s.alice.ID,
		BookID:  book.ID,
		Stage:   domain.BookPreparationStageEntry,
		Code:    domain.BookPreparationCodeCatalogEntryMissing,
	}))

	page := s.pageOf(t, book, s.aliceCookies)

	require.NotContains(t, page, "data-needs-action", "Book detail agrees with Reading's state group")
	require.Contains(t, page, `<span class="library-book__evidence">Finished `, "the ordinary status replaces the hint")
	require.NotContains(t, page, "data-needs-book-text")
}
