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

// ambiguousRemedy is the spec's remedy as the page serves it, apostrophe escaped.
const ambiguousRemedy = "reset this book&#39;s settings in KOReader (long-press the book file, choose Reset, and keep document settings ticked) and open it again"

// carry makes the Book's current content revision carry the digest.
func (s *unlinkedSetup) carry(t *testing.T, owner string, source domain.SourceMaterial) {
	t.Helper()
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), owner, source.ContentRevisionID, unlinkedTitledDigest, domain.DocumentDigestOriginCatalogFile))
}

func (s *unlinkedSetup) resolve(t *testing.T, bookID, csrf string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"book_id": {bookID}, "documents": {documentsTabAmbiguous}}
	if csrf != "" {
		form.Set("csrf_token", csrf)
	}
	return perform(t, s.h, http.MethodPost, "/devices/documents/"+unlinkedTitledDigest+"/resolve", form, cookies)
}

func TestAmbiguousDocumentListsAndResolvesToAChosenCandidate(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	second, secondSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-2", "Alices Zweites Buch", lemmas)
	third, _, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-3", "Alices Drittes Buch", lemmas)
	first, aliceSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-1", "Alices Erstes Buch", lemmas)
	bobCarrier, bobSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.bob.ID, "unlinked-bob-2", "Bobs Zweites Buch", lemmas)
	s.carry(t, s.alice.ID, aliceSource)
	s.carry(t, s.alice.ID, secondSource)
	s.carry(t, s.bob.ID, bobSource)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Eine Geschichte"})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, "This document matches several of your Books")
	assert.Contains(t, page, ambiguousRemedy)
	assert.Contains(t, page, "Alices Erstes Buch")
	assert.Contains(t, page, "Alices Zweites Buch")
	assert.NotContains(t, page, "Bobs Zweites Buch")
	assert.NotContains(t, page, `value="`+third.ID+`"`, "a Book that does not carry the digest is no candidate")
	assert.NotContains(t, page, `id="unlinked-documents"`, "an ambiguous document is not listed as Unlinked")
	assert.NotContains(t, getAs(t, s.h, "/devices", s.bobCookies).Body.String(), "Eine Geschichte", "another learner's push is not listed")

	refusals := []struct {
		name   string
		status int
		post   func() *httptest.ResponseRecorder
	}{
		{"no CSRF token", http.StatusForbidden, func() *httptest.ResponseRecorder { return s.resolve(t, second.ID, "", s.aliceCookies) }},
		{"not a candidate", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.resolve(t, third.ID, s.aliceCSRF, s.aliceCookies) }},
		{"another learner's Book carrying the digest", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.resolve(t, bobCarrier.ID, s.aliceCSRF, s.aliceCookies) }},
		{"another learner's Book", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.resolve(t, s.bobBook.ID, s.aliceCSRF, s.aliceCookies) }},
		{"another learner's digest", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.resolve(t, second.ID, s.bobCSRF, s.bobCookies) }},
		{"the Unlinked link refuses an ambiguous digest", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.linkTitled(t, third.ID, s.aliceCSRF, s.aliceCookies) }},
		{"the Unlinked link refuses even a candidate", http.StatusNotFound, func() *httptest.ResponseRecorder { return s.linkTitled(t, first.ID, s.aliceCSRF, s.aliceCookies) }},
	}
	for _, refusal := range refusals {
		t.Run("refuses "+refusal.name, func(t *testing.T) {
			require.Equal(t, refusal.status, refusal.post().Code)
		})
	}
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(second.ID), s.aliceCookies).Body.String(), `data-reading-position="42">42%<`, "no report while ambiguous")
	noBook := s.resolve(t, "", s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, noBook.Code)
	assert.Equal(t, "/devices?documents=several&error=no-book", noBook.Header().Get("Location"))
	assert.Contains(t, getAs(t, s.h, noBook.Header().Get("Location"), s.aliceCookies).Body.String(), documentNoBookChosen)
	assert.Contains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), ambiguousRemedy, "refusals link nothing")

	response := s.resolve(t, second.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Equal(t, "/devices?documents=several&notice=linked", response.Header().Get("Location"))
	page = getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, page, documentLinkedNotice)
	assert.NotContains(t, page, "This document matches several of your Books")
	detail := getAs(t, s.h, bookDetailURL(second.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, `data-reading-position="42">42%<`)
	var how string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT how FROM document_links WHERE owner_id=$1 AND document_digest=$2`, s.alice.ID, unlinkedTitledDigest).Scan(&how))
	assert.Equal(t, "confirmed", how)

	again := s.resolve(t, first.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Contains(t, getAs(t, s.h, again.Header().Get("Location"), s.aliceCookies).Body.String(), documentAlreadyLinked)
}

// TestDismissingAnAmbiguousDocumentHidesIt dismisses an ambiguous digest from its
// row: it leaves the page, and the learner's other digests stay.
func TestDismissingAnAmbiguousDocumentHidesIt(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	_, firstSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "ambiguous-dismiss-1", "Alices Erstes Buch", lemmas)
	_, secondSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "ambiguous-dismiss-2", "Alices Zweites Buch", lemmas)
	s.carry(t, s.alice.ID, firstSource)
	s.carry(t, s.alice.ID, secondSource)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Eine Geschichte"})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	require.Contains(t, page, `data-ambiguous-document="`+unlinkedTitledDigest+`"`)
	assert.Contains(t, page, "/devices/documents/"+unlinkedTitledDigest+"/dismiss", "the ambiguous row has a Dismiss")
	assert.Contains(t, page, "This cannot be undone")

	dismiss := func(csrf string, cookies []*http.Cookie) *httptest.ResponseRecorder {
		form := url.Values{"documents": {documentsTabAmbiguous}}
		if csrf != "" {
			form.Set("csrf_token", csrf)
		}
		return perform(t, s.h, http.MethodPost, "/devices/documents/"+unlinkedTitledDigest+"/dismiss", form, cookies)
	}
	t.Run("refuses no CSRF token", func(t *testing.T) {
		require.Equal(t, http.StatusForbidden, dismiss("", s.aliceCookies).Code)
	})
	t.Run("refuses another learner's digest", func(t *testing.T) {
		require.Equal(t, http.StatusNotFound, dismiss(s.bobCSRF, s.bobCookies).Code)
	})
	require.Contains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), `data-ambiguous-document=`, "refusals dismiss nothing")

	response := dismiss(s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	assert.Equal(t, "/devices?documents=several&notice="+documentDismissedNoticeKey, response.Header().Get("Location"))
	page = getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, page, documentDismissedNotice)
	assert.NotContains(t, page, `data-ambiguous-document=`)
	assert.Equal(t, http.StatusNotFound, dismiss(s.aliceCSRF, s.aliceCookies).Code, "dismissed once")
}
