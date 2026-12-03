//go:build integration

package webapp

import (
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// highlightJSON is an upsert as the plugin sends it.
func highlightJSON(key, text, note string, fragment int) string {
	return fmt.Sprintf(`{"digest":%q,"key":%q,"created_at":"2026-11-01T10:00:00+01:00","updated_at":"2026-11-01T10:00:00+01:00",`+
		`"pos0":"/body/DocFragment[%d]/body/p[1]/text().0","pos1":"/body/DocFragment[%d]/body/p[1]/text().9","text":%q,"text_edited":false,"note":%q,"chapter":"Nacht","drawer":"lighten","color":"yellow"}`,
		lookupsDigest, key, fragment, fragment, text, note)
}

func highlightsBody(upserts ...string) string {
	return `{"upserts":[` + strings.Join(upserts, ",") + `]}`
}

func (s *lookupsSetup) highlights(t *testing.T, user, key, body string) (int, string) {
	t.Helper()
	response := kosyncRequest(t, s.h, http.MethodPost, "/koreader/v1/highlights", user, key, body)
	return response.Code, strings.TrimSpace(response.Body.String())
}

func (s *lookupsSetup) highlightsAsAlice(t *testing.T, body string) (int, string) {
	t.Helper()
	return s.highlights(t, s.aliceUser, auth.DeviceKey(lookupsPassword), body)
}

// replayContractFixtures posts each fixture of the contract subdirectory as the
// plugin sends it, through send, and checks the status and the answer it holds.
func replayContractFixtures(t *testing.T, subdirectory string, send func(*lookupsSetup, *testing.T, string) (int, string)) {
	t.Helper()
	paths, err := filepath.Glob(filepath.Join("..", "..", "koreader", "contract", subdirectory, "*.json"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, path := range paths {
		t.Run(strings.TrimSuffix(filepath.Base(path), ".json"), func(t *testing.T) {
			raw, err := os.ReadFile(path) //nolint:gosec // a repository fixture.
			require.NoError(t, err)
			var fixture lookupContractCase
			require.NoError(t, json.Unmarshal(raw, &fixture))
			s := newLookupsSetup(t)
			for _, earlier := range fixture.Setup {
				status, body := send(s, t, string(earlier))
				require.Equal(t, http.StatusOK, status, body)
			}

			status, body := send(s, t, string(fixture.Request))

			assert.Equal(t, fixture.Status, status, body)
			assert.JSONEq(t, string(fixture.Answer), body)
		})
	}
}

func TestKoreaderHighlightContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	t.Parallel()
	replayContractFixtures(t, "highlights", (*lookupsSetup).highlightsAsAlice)
}

func TestKoreaderHighlightsNeedADeviceCredential(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	body := highlightsBody(highlightJSON("k", "text", "", 1))

	for _, tt := range []struct{ name, user, key string }{
		{"wrong key", s.aliceUser, auth.DeviceKey("wrong")},
		{"no credential", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			status, answer := s.highlights(t, tt.user, tt.key, body)

			require.Equal(t, http.StatusUnauthorized, status)
			require.JSONEq(t, kosyncUnauthorized, answer)
		})
	}
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestKoreaderHighlightsRefuseAMalformedBatchAndStoreNothing(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)

	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "text", "", 1), `{"digest":"bad digest","key":"k2"}`))

	assert.Equal(t, http.StatusBadRequest, status, body)
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestKoreaderHighlightsAppearOnBookDetailThroughAnAutomaticLink(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	assert.NotContains(t, s.aliceDetail(t, ""), "Highlights", "a Book with none shows no section")
	// Highlights for a digest no Book is linked to yet are kept.
	status, body := s.highlightsAsAlice(t, highlightsBody(
		highlightJSON("b", "Zweiter Absatz", "meine Notiz", 4),
		highlightJSON("a", "Erster Absatz", "", 2)))
	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"upserted":2,"deleted":0}`, body)
	assert.NotContains(t, s.aliceDetail(t, ""), "Highlights", "unlinked Highlights belong to no Book")

	s.carryAndPush(t)

	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `id="book-detail-highlights"`)
	assert.Contains(t, detail, "Erster Absatz")
	assert.Contains(t, detail, "Note: meine Notiz")
	assert.Contains(t, detail, "Nacht")
	assert.Contains(t, detail, "Palma")
	assert.Contains(t, detail, `<time datetime="2026-11-01T09:00:00Z" title="November 1, 2026, 10:00">Nov 1, 2026</time>`,
		"the instant in UTC, shown as the Europe/Berlin date with the local time on hover")
	assert.Less(t, strings.Index(detail, "Erster Absatz"), strings.Index(detail, "Zweiter Absatz"), "reading order")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "Erster Absatz")
}

func TestKoreaderHighlightsAreIdempotentAndAnUpsertReplaces(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	first := highlightsBody(highlightJSON("k", "Alter Text", "", 1))
	for range 2 {
		status, body := s.highlightsAsAlice(t, first)
		require.Equal(t, http.StatusOK, status, body)
	}
	assert.Equal(t, 1, strings.Count(s.aliceDetail(t, ""), "Alter Text"), "a resend stores nothing twice")

	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Neuer Text", "ergänzt", 1)))
	require.Equal(t, http.StatusOK, status, body)

	detail := s.aliceDetail(t, "")
	assert.NotContains(t, detail, "Alter Text")
	assert.Contains(t, detail, "Neuer Text")
	assert.Contains(t, detail, "Note: ergänzt")
}

func TestKoreaderEditedHighlightsAppearOnBookDetailOnce(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"extend", "note_edit", "text_edit"} {
		t.Run(name, func(t *testing.T) {
			raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "highlights", name+".json")) //nolint:gosec // a repository fixture.
			require.NoError(t, err)
			var fixture struct {
				Setup   []json.RawMessage `json:"setup"`
				Request json.RawMessage   `json:"request"`
			}
			require.NoError(t, json.Unmarshal(raw, &fixture))
			var request struct {
				Upserts []struct {
					Text string `json:"text"`
					Note string `json:"note"`
				} `json:"upserts"`
			}
			require.NoError(t, json.Unmarshal(fixture.Request, &request))
			s := newLookupsSetup(t)
			s.carryAndPush(t)
			for _, earlier := range fixture.Setup {
				status, body := s.highlightsAsAlice(t, string(earlier))
				require.Equal(t, http.StatusOK, status, body)
			}
			require.Equal(t, 1, strings.Count(s.aliceDetail(t, ""), "Note: "), "the earlier Highlight is listed")

			status, body := s.highlightsAsAlice(t, string(fixture.Request))
			require.Equal(t, http.StatusOK, status, body)

			detail := s.aliceDetail(t, "")
			edited := request.Upserts[0]
			assert.Equal(t, 1, strings.Count(detail, "Note: "), "no second Highlight")
			assert.Equal(t, 1, strings.Count(detail, "Note: "+edited.Note+"<"), "the edited note")
			assert.Equal(t, 1, strings.Count(detail, edited.Text), "the edited text")
		})
	}
}

func TestKoreaderHighlightsAreEscapedOnBookDetail(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "<script>alert(1)</script>", "<b>", 1)))
	require.Equal(t, http.StatusOK, status, body)

	detail := s.aliceDetail(t, "")

	assert.NotContains(t, detail, "<script>alert(1)</script>")
	assert.Contains(t, detail, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestKoreaderHighlightsOfARevokedDeviceAreKept(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Bleibt", "", 1)))
	require.Equal(t, http.StatusOK, status, body)
	_, err := s.store.Pool().Exec(t.Context(), `UPDATE devices SET revoked_at = now() WHERE id = $1`, s.aliceDevice)
	require.NoError(t, err)

	status, _ = s.highlightsAsAlice(t, `{"upserts":[]}`)
	assert.Equal(t, http.StatusUnauthorized, status, "a revoked Device can no longer send")
	detail := s.aliceDetail(t, "")

	assert.Contains(t, detail, "Bleibt")
	assert.Contains(t, detail, "Palma")
}

func TestKoreaderHighlightsAreTheOwnersOwn(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Alices Satz", "", 1)))
	require.Equal(t, http.StatusOK, status, body)

	status, body = s.highlights(t, s.bobUser, auth.DeviceKey(lookupsPassword), highlightsBody(highlightJSON("k", "Bobs Satz", "", 1)))

	assert.Equal(t, http.StatusOK, status, body)
	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, "Alices Satz", "another learner's Highlight with the same key replaced nothing")
	assert.NotContains(t, detail, "Bobs Satz")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "book-detail-highlights", "Bob's Book has no link, so it lists none")
}

func TestKoreaderHighlightsOfADismissedDocumentAreDroppedAndAccepted(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	require.NoError(t, s.store.DismissUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, time.Now()))

	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Verworfen", "", 1)))

	assert.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"upserted":1,"deleted":0}`, body)
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestUnlinkingAConfirmedLinkHidesTheHighlightsAndRelinkingRestoresThem(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	status, body := s.highlightsAsAlice(t, highlightsBody(highlightJSON("k", "Erster Absatz", "", 1), highlightJSON("j", "Zweiter Absatz", "", 2)))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "Erster Absatz")
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.aliceBook.ID, lookupsDigest))
	detail := s.aliceDetail(t, "")
	assert.NotContains(t, detail, "Erster Absatz", "the Book no longer shows them")
	assert.NotContains(t, detail, "book-detail-highlights")
	var afterUnlink int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&afterUnlink))
	assert.Equal(t, stored, afterUnlink, "unlinking deleted nothing")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	relinked := s.aliceDetail(t, "")
	assert.Contains(t, relinked, "Erster Absatz", "unlinking moved no data")
	assert.Contains(t, relinked, "Zweiter Absatz")
	var afterRelink int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&afterRelink))
	assert.Equal(t, stored, afterRelink, "relinking brought back the same rows")
}

func TestBookDetailPagesTheHighlights(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	var upserts []string
	for i := range bookHighlightsPageSize + 3 {
		upserts = append(upserts, highlightJSON(fmt.Sprintf("k%02d", i), fmt.Sprintf("Satz%02d", i), "", i+1))
	}
	status, body := s.highlightsAsAlice(t, highlightsBody(upserts...))
	require.Equal(t, http.StatusOK, status, body)

	first := s.aliceDetail(t, "")
	assert.Contains(t, first, "Satz00")
	assert.NotContains(t, first, "Satz22")
	assert.Contains(t, first, "?highlights=2#book-detail-highlights")
	assert.NotContains(t, first, ">Previous<")

	second := s.aliceDetail(t, "?highlights=2")
	assert.Contains(t, second, "Satz22")
	assert.NotContains(t, second, "Satz00")
	assert.Contains(t, second, ">Previous<")
	assert.NotContains(t, second, ">Next<")
}

func TestKoreaderBackfilledHighlightsAreStoredOnceHoweverOftenTheyAreReplayed(t *testing.T) {
	t.Parallel()
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "highlights", "backfill.json"))
	require.NoError(t, err)
	var fixture lookupContractCase
	require.NoError(t, json.Unmarshal(raw, &fixture))
	s := newLookupsSetup(t)

	for range 2 {
		status, body := s.highlightsAsAlice(t, string(fixture.Request))
		require.Equal(t, http.StatusOK, status, body)
		assert.JSONEq(t, string(fixture.Answer), body)
	}

	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM highlights`).Scan(&stored))
	assert.Equal(t, 3, stored, "the replay of the backfill leaves the same rows")
}
