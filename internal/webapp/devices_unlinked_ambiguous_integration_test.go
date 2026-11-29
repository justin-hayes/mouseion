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
const ambiguousRemedy = "reset this book&#39;s settings in KOReader (Book information → Reset settings) and open it again"

// carry makes the Book's current content revision carry the digest.
func (s *unlinkedSetup) carry(t *testing.T, owner string, source domain.SourceMaterial, digest string) {
	t.Helper()
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), owner, source.ContentRevisionID, digest))
}

func (s *unlinkedSetup) resolve(t *testing.T, bookID, csrf string, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"book_id": {bookID}}
	if csrf != "" {
		form.Set("csrf_token", csrf)
	}
	return perform(t, s.h, http.MethodPost, "/devices/documents/"+unlinkedTitledDigest+"/resolve", form, cookies)
}

func TestAmbiguousDocumentListsAndResolvesToAChosenCandidate(t *testing.T) {
	s := newUnlinkedSetup(t)
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	second, secondSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-2", "Alices Zweites Buch", lemmas)
	third, _, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-3", "Alices Drittes Buch", lemmas)
	first, aliceSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-1", "Alices Erstes Buch", lemmas)
	bobCarrier, bobSource, _ := seedMigrationAnalyzedBook(t, t.Context(), s.store, s.bob.ID, "unlinked-bob-2", "Bobs Zweites Buch", lemmas)
	s.carry(t, s.alice.ID, aliceSource, unlinkedTitledDigest)
	s.carry(t, s.alice.ID, secondSource, unlinkedTitledDigest)
	s.carry(t, s.bob.ID, bobSource, unlinkedTitledDigest)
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

	assert.Equal(t, http.StatusForbidden, s.resolve(t, second.ID, "", s.aliceCookies).Code, "no CSRF token")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, third.ID, s.aliceCSRF, s.aliceCookies).Code, "not a candidate")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, bobCarrier.ID, s.aliceCSRF, s.aliceCookies).Code, "another learner's Book carrying the digest")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, s.bobBook.ID, s.aliceCSRF, s.aliceCookies).Code, "another learner's Book")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, second.ID, s.bobCSRF, s.bobCookies).Code, "another learner's digest")
	assert.Equal(t, http.StatusNotFound, s.linkTitled(t, third.ID, s.aliceCSRF, s.aliceCookies).Code, "the Unlinked link refuses an ambiguous digest")
	assert.Equal(t, http.StatusNotFound, s.linkTitled(t, first.ID, s.aliceCSRF, s.aliceCookies).Code, "even a candidate")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(second.ID), s.aliceCookies).Body.String(), "<strong>42%</strong>", "no report while ambiguous")
	noBook := s.resolve(t, "", s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, noBook.Code)
	assert.Contains(t, getAs(t, s.h, noBook.Header().Get("Location"), s.aliceCookies).Body.String(), documentNoBookChosen)
	assert.Contains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), ambiguousRemedy, "refusals link nothing")

	response := s.resolve(t, second.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	page = getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, page, documentLinkedNotice)
	assert.NotContains(t, page, "This document matches several of your Books")
	detail := getAs(t, s.h, bookDetailURL(second.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, "<strong>42%</strong>")
	var how string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT how FROM document_links WHERE owner_id=$1 AND document_digest=$2`, s.alice.ID, unlinkedTitledDigest).Scan(&how))
	assert.Equal(t, "confirmed", how)

	again := s.resolve(t, first.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, again.Code)
	assert.Contains(t, getAs(t, s.h, again.Header().Get("Location"), s.aliceCookies).Body.String(), documentAlreadyLinked)
}
