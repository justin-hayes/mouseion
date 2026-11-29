//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	needsTextDigest  = "aaaa1111aaaa1111aaaa1111aaaa1111"
	noAnalysisDigest = "bbbb2222bbbb2222bbbb2222bbbb2222"
	needsTextHint    = "Needs the Book's text: add it to To Read"
)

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
		source, putErr := s.store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner, Language: "de", SourceIdentifier: "read-" + key, Title: book.Title, MediaType: "application/epub+zip", Content: []byte(key), FullText: fullText, DocumentDigest: digest}, units)
		require.NoError(t, putErr)
		require.NoError(t, s.store.LinkSourceToBook(ctx, owner, book.ID, source.ID))
	}
	require.NoError(t, s.store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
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

func TestAPreviouslyReadBookWithADevicePositionAndNoTextNeedsItsText(t *testing.T) {
	s := newChapterSetup(t)
	book := s.previouslyReadBook(t, s.alice.ID, "alice", "")
	s.pushAs(t, s.aliceDevice, needsTextDigest, "/body/DocFragment[2]/body/p[1]")
	s.linkAsAlice(t, needsTextDigest, book)

	page := s.pageOf(t, book, s.aliceCookies)
	assert.Contains(t, page, "<strong>43%</strong>")
	assert.Contains(t, page, needsTextHint)
	assert.NotContains(t, page, "data-reading-chapter")

	t.Run("a newer manual entry has no hint", func(t *testing.T) {
		form := url.Values{"csrf_token": {s.aliceCSRF}, "return_to": {bookDetailURL(book.ID)}, "percent": {"10"}}
		require.Equal(t, http.StatusSeeOther, perform(t, s.h, http.MethodPost, readingPositionURL(book.ID), form, s.aliceCookies).Code)
		page := s.pageOf(t, book, s.aliceCookies)
		assert.Contains(t, page, "entered by you")
		assert.NotContains(t, page, needsTextHint)
	})

	t.Run("another learner's Books say nothing", func(t *testing.T) {
		bobBook := s.previouslyReadBook(t, s.bob.ID, "bob", "")
		assert.NotContains(t, s.pageOf(t, bobBook, s.bobCookies), needsTextHint, "Bob has no position of his own")
		assert.NotContains(t, s.pageOf(t, s.bobBook, s.bobCookies), needsTextHint)
	})
}

func TestTheNeedsTextHintIsOnlyForABookWithNoText(t *testing.T) {
	s := newChapterSetup(t)

	t.Run("a Previously read Book with text but no analysis has a different reason", func(t *testing.T) {
		book := s.previouslyReadBook(t, s.alice.ID, "unanalysed", noAnalysisDigest)
		s.pushAs(t, s.aliceDevice, noAnalysisDigest, "/body/DocFragment[1]/body/p[1]")
		page := s.pageOf(t, book, s.aliceCookies)
		assert.Contains(t, page, "<strong>43%</strong>")
		assert.NotContains(t, page, needsTextHint)
		assert.NotContains(t, page, "data-reading-chapter")
	})

	t.Run("an analysed Book that is not Previously read has no hint", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[2]/body/p[1]")
		page := s.alicePage(t)
		assert.Contains(t, page, "<strong>43%</strong>")
		assert.NotContains(t, page, needsTextHint)
	})
}
