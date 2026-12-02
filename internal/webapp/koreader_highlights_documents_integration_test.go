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

// highlightsWithDocument is a batch carrying the document the plugin describes.
func highlightsWithDocument(title, authors string, upserts ...string) string {
	body := highlightsBody(upserts...)
	return `{"documents":[{"digest":"` + lookupsDigest + `","title":"` + title + `","authors":"` + authors + `"}],` + body[1:]
}

func TestKoreaderHighlightsRegisterTheirDocumentAsUnlinkedWithNoPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)

	status, body := s.highlightsAsAlice(t, highlightsWithDocument("Faust", "J. W. Goethe", highlightJSON("k", "Erster Absatz", "", 1)))

	require.Equal(t, http.StatusOK, status, body)
	page := getAs(t, s.h, "/devices", s.aliceCookies).Body.String()
	assert.Contains(t, page, "Unlinked documents")
	_, row, found := strings.Cut(page, `data-unlinked-document="`+lookupsDigest+`"`)
	require.True(t, found, "the document is listed")
	assert.Contains(t, row, "Faust")
	assert.Contains(t, row, "J. W. Goethe")
	assert.Contains(t, row, "No position yet")
}

func TestKoreaderHighlightsRegisterADocumentWithoutAnyHighlight(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)

	status, body := s.highlightsAsAlice(t, highlightsWithDocument("Nur Titel", ""))

	require.Equal(t, http.StatusOK, status, body)
	assert.Contains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), "Nur Titel")
}

func TestKoreaderHighlightsLinkTheirDocumentAutomaticallyOnRegistration(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryDigest(t)

	status, body := s.highlightsAsAlice(t, highlightsWithDocument("Faust", "", highlightJSON("k", "Erster Absatz", "", 1)))

	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), "Unlinked documents")
	assert.Contains(t, s.aliceDetail(t, ""), "Erster Absatz")
}

func TestAConfirmedLinkBringsTheHighlightsOntoBookDetail(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	status, body := s.highlightsAsAlice(t, highlightsWithDocument("Faust", "", highlightJSON("k", "Erster Absatz", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, s.aliceDetail(t, ""), "Erster Absatz")
	cookies, csrf := loginCookies(t, s.h, "lookups-alice", "alice-password")

	response := perform(t, s.h, http.MethodPost, "/devices/documents/"+lookupsDigest+"/link",
		url.Values{"book_id": {s.aliceBook.ID}, "csrf_token": {csrf}}, cookies)

	require.Equal(t, http.StatusSeeOther, response.Code, response.Body.String())
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `id="book-detail-highlights"`)
	assert.Contains(t, detail, "Erster Absatz")
	assert.NotContains(t, getAs(t, s.h, "/devices", s.aliceCookies).Body.String(), `data-unlinked-document="`+lookupsDigest+`"`, "the document is no longer unlinked")
}

func TestHighlightDocumentsAreTheOwnersOwn(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	status, body := s.highlightsAsAlice(t, highlightsWithDocument("Faust", "", highlightJSON("k", "Erster Absatz", "", 1)))
	require.Equal(t, http.StatusOK, status, body)

	bobPage := getAs(t, s.h, "/devices", s.bobCookies).Body.String()

	assert.NotContains(t, bobPage, "Unlinked documents")
	assert.NotContains(t, bobPage, "Faust")
	cookies, csrf := loginCookies(t, s.h, "lookups-bob", "bob-password")
	response := perform(t, s.h, http.MethodPost, "/devices/documents/"+lookupsDigest+"/link",
		url.Values{"book_id": {s.bobBook.ID}, "csrf_token": {csrf}}, cookies)
	assert.Equal(t, http.StatusNotFound, response.Code, "another learner cannot link Alice's document")
}

// carryDigest makes Alice's Book carry the digest without any push, so
// a registration is the first the server hears of the document.
func (s *lookupsSetup) carryDigest(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest, domain.DocumentDigestOriginCatalogFile))
}
