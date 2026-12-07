//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unlink posts the Unlink form of the document linked to the Book.
func (s *unlinkedSetup) unlink(t *testing.T, bookID, csrf, returnTo string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"documents": {documentsTabLinked}}
	if csrf != "" {
		form.Set("csrf_token", csrf)
	}
	if returnTo != "" {
		form.Set("return_to", returnTo)
	}
	return perform(t, s.h, http.MethodPost, unlinkDocumentURL(bookID, unlinkedTitledDigest), form, cookies)
}

// confirmTitled pushes the titled document and links it to Alice's Book.
func (s *unlinkedSetup) confirmTitled(t *testing.T) {
	t.Helper()
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Eine Geschichte"})
	require.Equal(t, http.StatusSeeOther, s.linkTitled(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies).Code)
}

func TestUnlinkFromBookDetailRemovesItsPositionsAndListsTheDocumentAgain(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.confirmTitled(t)
	detail := getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, `id="book-detail-documents"`)
	assert.Contains(t, detail, "Unlink")
	assert.Contains(t, detail, unlinkDocumentURL(s.aliceBook.ID, unlinkedTitledDigest))

	response := perform(t, s.h, http.MethodPost, unlinkDocumentURL(s.aliceBook.ID, unlinkedTitledDigest),
		url.Values{"csrf_token": {s.aliceCSRF}, "return_to": {bookDetailURL(s.aliceBook.ID)}}, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), bookDetailURL(s.aliceBook.ID)+"?message=")
	after := getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, after, documentUnlinkedNotice)
	assert.NotContains(t, after, `id="book-detail-documents"`)
	assert.Contains(t, after, "No position yet", "the only report was the unlinked digest's")
	assert.NotContains(t, after, "from Kobo")

	devices := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, devices, "Eine Geschichte", "the digest is an Unlinked document again")
	assert.NotContains(t, devices, "Linked documents")
}

func TestUnlinkFromDevicesRemovesTheLinkAndReturnsToDevices(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.confirmTitled(t)
	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, "Linked documents")
	assert.Contains(t, page, `data-confirmed-link="`+unlinkedTitledDigest+`"`)
	assert.Contains(t, page, "Alices Buch")
	assert.Contains(t, page, unlinkDocumentURL(s.aliceBook.ID, unlinkedTitledDigest))

	response := s.unlink(t, s.aliceBook.ID, s.aliceCSRF, "", s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/devices?documents=linked&notice=unlinked", response.Header().Get("Location"))
	after := getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, after, documentUnlinkedNotice)
	assert.NotContains(t, after, "Linked documents")
	assert.Contains(t, after, "You have not confirmed any document links yet.", "the tab stays, now empty")
	unlinked := getAs(t, s.h, "/devices?documents=unlinked", s.aliceCookies).Body.String()
	assert.Contains(t, unlinked, "Eine Geschichte", "the digest is listed under Not linked again")
	detail := getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, "No position yet")
}

func TestUnlinkReturnToIsNotAnOpenRedirect(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.confirmTitled(t)
	response := s.unlink(t, s.aliceBook.ID, s.aliceCSRF, "https://evil.example/", s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/devices?documents=linked&notice=unlinked", response.Header().Get("Location"))
}

func TestUnlinkRefusesAnAutomaticLink(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	book, source, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-auto", "Automatisches Buch", lemmas)
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, source.ContentRevisionID, unlinkedTitledDigest, domain.DocumentDigestOriginCatalogFile))
	s.push(t, unlinkedTitledDigest, 0.5, domain.KosyncMetadata{})
	detail := getAs(t, s.h, bookDetailURL(book.ID), s.aliceCookies).Body.String()
	require.Contains(t, detail, `id="book-detail-documents"`, "the push linked the digest automatically")
	assert.NotContains(t, detail, unlinkDocumentURL(book.ID, unlinkedTitledDigest), "an automatic link has no Unlink button")
	assert.NotContains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), "Linked documents")

	assert.Equal(t, http.StatusNotFound, s.unlink(t, book.ID, s.aliceCSRF, "", s.aliceCookies).Code)
	after := getAs(t, s.h, bookDetailURL(book.ID), s.aliceCookies).Body.String()
	assert.Contains(t, after, `id="book-detail-documents"`)
	assert.Contains(t, after, `data-reading-position="50">50%<`)
}

func TestUnlinkRefusesAnotherOwnersLinkAndMissingCSRF(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.confirmTitled(t)
	assert.Equal(t, http.StatusNotFound, s.unlink(t, s.aliceBook.ID, s.bobCSRF, "", s.bobCookies).Code)
	assert.Equal(t, http.StatusForbidden, s.unlink(t, s.aliceBook.ID, "", "", s.aliceCookies).Code)
	detail := getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, `id="book-detail-documents"`)
	assert.Contains(t, detail, `data-reading-position="42">42%<`)
}
