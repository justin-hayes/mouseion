//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *unlinkedSetup) documentLinks(t *testing.T) int {
	t.Helper()
	var links int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM document_links WHERE owner_id=$1`, s.alice.ID).Scan(&links))
	return links
}

func TestUnlinkedDocumentSuggestsTheBookWithTheSameTitle(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "ALICES BUCH (German Edition)"})
	s.push(t, unlinkedUntitledDigest, 0.07, domain.KosyncMetadata{})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, "Looks like <strong>Alices Buch</strong>.")
	assert.Contains(t, page, `name="book_id" value="`+s.aliceBook.ID+`"`)
	assert.Equal(t, 1, strings.Count(page, "data-suggestion"), "only the matching document gets a suggestion")
	assert.Zero(t, s.documentLinks(t), "listing links nothing")

	response := perform(t, s.h, http.MethodPost, "/devices/documents/"+unlinkedTitledDigest+"/link",
		url.Values{"csrf_token": {s.aliceCSRF}, "book_id": {s.aliceBook.ID}}, s.aliceCookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, 1, s.documentLinks(t))
}

func TestUnlinkedDocumentWithSeveralTitleMatchesGetsNoSuggestion(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	seedMigrationAnalyzedBook(t, t.Context(), s.store, s.alice.ID, "unlinked-alice-twin", "Alices Buch: Zweite Auflage", lemmas)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Alices Buch"})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	require.Contains(t, page, "Unlinked documents")
	assert.NotContains(t, page, "data-suggestion")
	assert.NotContains(t, page, "Looks like")
	assert.Zero(t, s.documentLinks(t))
}

func TestUnlinkedDocumentWithoutTitleOrMatchGetsNoSuggestion(t *testing.T) {
	t.Parallel()
	s := newUnlinkedSetup(t)
	s.push(t, unlinkedTitledDigest, 0.42, domain.KosyncMetadata{Title: "Bobs Buch"})
	s.push(t, unlinkedUntitledDigest, 0.07, domain.KosyncMetadata{})

	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	require.Contains(t, page, "Unlinked documents")
	assert.NotContains(t, page, "data-suggestion", "another learner's Book is never suggested")
}
