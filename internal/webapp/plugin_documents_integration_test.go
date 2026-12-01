//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// pluginDocumentBatch registers lookupsDigest with its title and authors and
// sends one Lookup for it, as the plugin does.
const pluginDocumentBatch = `{"documents":[{"digest":"` + lookupsDigest + `","title":"Faust","authors":"J. W. Goethe"}],` +
	`"lookups":[{"digest":"` + lookupsDigest + `","word":"Gelehrte","selection":"Gelehrten","looked_up_at":1790000000}]}`

func (s *lookupsSetup) devicesPage(t *testing.T, cookies []*http.Cookie) string {
	t.Helper()
	response := getAs(t, s.h, "/devices", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

func TestKoreaderBatchRegistersADocumentThatIsListedWithNoPosition(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)

	status, body := s.postAsAlice(t, pluginDocumentBatch)
	require.Equal(t, http.StatusOK, status, body)

	page := s.devicesPage(t, s.aliceCookies)
	t.Run("the owner sees the document with the plugin's metadata and no position", func(t *testing.T) {
		require.Contains(t, page, `data-unlinked-document="`+lookupsDigest+`"`)
		require.Contains(t, page, "Faust")
		require.Contains(t, page, "J. W. Goethe")
		require.Contains(t, page, "No position yet")
		require.NotContains(t, page, "Last pushed:")
	})
	t.Run("another learner's document stays theirs", func(t *testing.T) {
		bobPage := s.devicesPage(t, s.bobCookies)
		require.NotContains(t, bobPage, lookupsDigest)
		require.NotContains(t, bobPage, "Faust")
	})
}

func TestKoreaderBatchRegistrationKeepsWhatKosyncSent(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	push := `{"document":"` + lookupsDigest + `","progress":"/body/p","percentage":0.5,"device":"Palma","device_id":"palma-1"}`
	response := kosyncRequest(t, s.h, http.MethodPut, "/kosync/syncs/progress", s.aliceUser, auth.DeviceKey(lookupsPassword), push)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())

	status, body := s.postAsAlice(t, pluginDocumentBatch)
	require.Equal(t, http.StatusOK, status, body)

	page := s.devicesPage(t, s.aliceCookies)
	assert.Contains(t, page, "Faust", "the plugin fills the title kosync sent none of")
	assert.Contains(t, page, "50% from Palma", "the push's position stays")
	assert.NotContains(t, page, "No position yet")
}

func TestKoreaderKosyncGetAnswersEmptyForAPluginOnlyDocument(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	status, body := s.postAsAlice(t, pluginDocumentBatch)
	require.Equal(t, http.StatusOK, status, body)

	response := kosyncRequest(t, s.h, http.MethodGet, "/kosync/syncs/progress/"+lookupsDigest, s.aliceUser, auth.DeviceKey(lookupsPassword), "")

	assert.Equal(t, http.StatusOK, response.Code)
	assert.JSONEq(t, `{}`, response.Body.String())
}

func TestKoreaderBatchLinksADocumentOneBookCarriesAutomatically(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, "to_read"))
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest, domain.DocumentDigestOriginCatalogFile))

	status, body := s.postAsAlice(t, pluginDocumentBatch)
	require.Equal(t, http.StatusOK, status, body)

	assert.NotContains(t, s.devicesPage(t, s.aliceCookies), `data-unlinked-document="`+lookupsDigest+`"`)
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, "linked automatically")
	assert.Contains(t, detail, "<strong>Gelehrten</strong>")
	assert.Contains(t, detail, "No position yet", "nothing was pushed, so no position is invented")
}

func TestLinkingAPluginOnlyDocumentBringsItsLookupsOntoTheBook(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	status, body := s.postAsAlice(t, pluginDocumentBatch)
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, "to_read"))
	cookies, csrf := loginCookies(t, s.h, "lookups-alice", "alice-password")
	assert.NotContains(t, s.aliceDetail(t, ""), "Gelehrten")

	link := perform(t, s.h, http.MethodPost, "/devices/documents/"+lookupsDigest+"/link", url.Values{"csrf_token": {csrf}, "book_id": {s.aliceBook.ID}}, cookies)

	require.Equal(t, http.StatusSeeOther, link.Code, link.Body.String())
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, "linked by you")
	assert.Contains(t, detail, "<strong>Gelehrten</strong>")
	assert.Contains(t, detail, "No position yet")
	assert.NotContains(t, s.devicesPage(t, cookies), `data-unlinked-document="`+lookupsDigest+`"`)
}

func TestKoreaderBatchDocumentTitleFeedsTheBookSuggestion(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	batch := `{"documents":[{"digest":"` + lookupsDigest + `","title":"Alices Buch (German Edition)","authors":"A. Author"}],` +
		`"lookups":[{"digest":"` + lookupsDigest + `","word":"Haus","looked_up_at":1790000000}]}`

	status, body := s.postAsAlice(t, batch)
	require.Equal(t, http.StatusOK, status, body)

	page := s.devicesPage(t, s.aliceCookies)
	require.Contains(t, page, `data-unlinked-document="`+lookupsDigest+`"`)
	assert.Contains(t, page, "Looks like <strong>Alices Buch</strong>.")
	assert.Contains(t, page, `name="book_id" value="`+s.aliceBook.ID+`"`)
}
