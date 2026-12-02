//go:build integration

package webapp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordSeveralTitles stores the statistics of the "several titles" contract
// fixture for Alice, as the plugin's batch would, and returns its digest.
func (s *unlinkedSetup) recordSeveralTitles(t *testing.T) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "page_visits", "several_titles.json"))
	require.NoError(t, err)
	type document struct {
		Digest   string `json:"digest"`
		Title    string `json:"title"`
		Authors  string `json:"authors"`
		Language string `json:"language"`
		Pages    int    `json:"pages"`
	}
	var fixture struct {
		Request struct {
			Documents []document `json:"documents"`
		} `json:"request"`
	}
	require.NoError(t, json.Unmarshal(raw, &fixture))
	require.Greater(t, len(fixture.Request.Documents), 1)
	var documents []domain.PageVisitDocument
	for _, d := range fixture.Request.Documents {
		documents = append(documents, domain.PageVisitDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors, Language: d.Language, Pages: d.Pages})
	}
	_, err = s.store.RecordPageVisits(t.Context(), s.alice.ID, s.aliceDevice, domain.PageVisitBatch{Documents: documents}, time.Now().Add(-time.Hour))
	require.NoError(t, err)
	return documents[0].Digest
}

func TestDigestUnderSeveralTitlesIsAmbiguousAndResolvedToAnyReadingBook(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	digest := s.recordSeveralTitles(t)
	require.Equal(t, unlinkedTitledDigest, digest)

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, `data-ambiguous-document="`+digest+`"`)
	assert.Contains(t, page, "This document matches several of your Books")
	assert.Contains(t, page, ambiguousRemedy)
	for _, title := range []string{"Faust", "Romeo und Julia", "Hamlet"} {
		assert.Contains(t, page, "<li>"+title+"</li>")
	}
	assert.NotContains(t, page, `id="unlinked-documents"`, "it is not listed as Unlinked")
	assert.Contains(t, page, `<option value="`+s.aliceBook.ID+`">`, "any Book in Reading can be chosen")
	assert.NotContains(t, page, s.bobBook.ID)
	assert.NotContains(t, getAs(t, s.h, "/devices", s.bobCookies).Body.String(), "Romeo und Julia")

	assert.Equal(t, http.StatusNotFound, s.linkTitled(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies).Code, "the Unlinked link refuses it")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, s.bobBook.ID, s.aliceCSRF, s.aliceCookies).Code, "another learner's Book")
	assert.Equal(t, http.StatusNotFound, s.resolve(t, s.aliceBook.ID, s.bobCSRF, s.bobCookies).Code, "another learner's digest")
	assert.Equal(t, http.StatusForbidden, s.resolve(t, s.aliceBook.ID, "", s.aliceCookies).Code, "no CSRF token")

	response := s.resolve(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	page = getAs(t, s.h, response.Header().Get("Location"), s.aliceCookies).Body.String()
	assert.Contains(t, page, documentLinkedNotice)
	assert.NotContains(t, page, `data-ambiguous-document="`+digest+`"`)
	var how string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT how FROM document_links WHERE owner_id=$1 AND document_digest=$2`, s.alice.ID, digest).Scan(&how))
	assert.Equal(t, "confirmed", how)
}

func TestTitlesDifferingOnlyInCaseOrEditionAreNotAmbiguous(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	_, err := s.store.RecordPageVisits(t.Context(), s.alice.ID, s.aliceDevice, domain.PageVisitBatch{Documents: []domain.PageVisitDocument{
		{Digest: unlinkedTitledDigest, Title: "Alices Buch"},
		{Digest: unlinkedTitledDigest, Title: "ALICES BUCH (German Edition)"},
	}}, time.Now().Add(-time.Hour))
	require.NoError(t, err)

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.NotContains(t, page, "data-ambiguous-document")
	assert.Contains(t, page, `id="unlinked-documents"`)
}

func TestAlreadyLinkedDigestStaysLinkedWhenStatisticsReportAnotherTitle(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Alices Buch"})
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, unlinkedTitledDigest, s.aliceBook.ID))

	s.recordSeveralTitles(t)

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.NotContains(t, page, "data-ambiguous-document")
	assert.NotContains(t, page, `id="unlinked-documents"`)
	var linked int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM document_links WHERE owner_id=$1 AND document_digest=$2 AND book_id=$3`, s.alice.ID, unlinkedTitledDigest, s.aliceBook.ID).Scan(&linked))
	assert.Equal(t, 1, linked)
}

func TestResolvingAnAmbiguousDigestGivesItsStoredVisitsAStatisticsPosition(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	digest := s.recordSeveralTitles(t)
	start := time.Now().Add(-time.Hour)
	_, err := s.store.RecordPageVisits(t.Context(), s.alice.ID, s.aliceDevice, domain.PageVisitBatch{Visits: []domain.PageVisit{
		{Digest: digest, Page: 150, TotalPages: 300, Start: start, Duration: 60},
	}}, start)
	require.NoError(t, err)
	require.NotContains(t, getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String(), "statistics,")

	response := s.resolve(t, s.aliceBook.ID, s.aliceCSRF, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())

	detail := getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
	assert.Contains(t, detail, `data-reading-position="50"`)
	assert.Contains(t, detail, " statistics,")
}
