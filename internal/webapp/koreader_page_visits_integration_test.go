//go:build integration

package webapp

import (
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// postVisits sends a Page visit batch as the plugin does.
func (s *lookupsSetup) postVisits(t *testing.T, user, key, body string) (int, string) {
	t.Helper()
	response := kosyncRequest(t, s.h, http.MethodPost, "/koreader/v1/page-visits", user, key, body)
	return response.Code, strings.TrimSpace(response.Body.String())
}

func (s *lookupsSetup) visitsAsAlice(t *testing.T, body string) (int, string) {
	t.Helper()
	return s.postVisits(t, s.aliceUser, auth.DeviceKey(lookupsPassword), body)
}

func visitBatch(digest string, visits ...string) string {
	return `{"documents":[{"digest":"` + digest + `","title":"Faust","authors":"Goethe","language":"de","pages":300}],"visits":[` + strings.Join(visits, ",") + `]}`
}

func visit(digest string, page, start, duration int) string {
	return `{"digest":"` + digest + `","page":` + itoa(page) + `,"total_pages":300,"start":` + itoa(start) + `,"duration":` + itoa(duration) + `}`
}

func itoa(n int) string { return strconv.Itoa(n) }

func TestKoreaderPageVisitContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	paths, err := filepath.Glob(filepath.Join("..", "..", "koreader", "contract", "page_visits", "*.json"))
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
				status, body := s.visitsAsAlice(t, string(earlier))
				require.Equal(t, http.StatusOK, status, body)
			}

			status, body := s.visitsAsAlice(t, string(fixture.Request))

			assert.Equal(t, fixture.Status, status, body)
			assert.JSONEq(t, string(fixture.Answer), body)
		})
	}
}

func TestKoreaderBackfillFixtureReplayedTwiceCountsEachVisitOnce(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("..", "..", "koreader", "contract", "page_visits", "backfill.json"))
	require.NoError(t, err)
	var fixture lookupContractCase
	require.NoError(t, json.Unmarshal(raw, &fixture))
	s := newLookupsSetup(t)

	status, body := s.visitsAsAlice(t, string(fixture.Request))
	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accepted":3,"duplicates":0}`, body)
	status, body = s.visitsAsAlice(t, string(fixture.Request))

	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accepted":0,"duplicates":3}`, body)
	var stored, documents int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits`).Scan(&stored))
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM statistics_documents`).Scan(&documents))
	assert.Equal(t, 3, stored)
	assert.Equal(t, 2, documents)
}

func TestKoreaderPageVisitsNeedADeviceCredential(t *testing.T) {
	s := newLookupsSetup(t)
	body := visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30))

	for name, key := range map[string]string{"wrong key": auth.DeviceKey("wrong"), "no credential": ""} {
		user := s.aliceUser
		if key == "" {
			user = ""
		}
		t.Run(name, func(t *testing.T) {
			status, answer := s.postVisits(t, user, key, body)
			require.Equal(t, http.StatusUnauthorized, status)
			require.JSONEq(t, kosyncUnauthorized, answer)
		})
	}
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestKoreaderPageVisitsRefuseABatchWithABadVisitAndStoreNothing(t *testing.T) {
	s := newLookupsSetup(t)

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30), visit(lookupsDigest, 1, 1790000100, 0)))

	assert.Equal(t, http.StatusBadRequest, status)
	assert.JSONEq(t, `{"code":2003,"message":"Invalid page visit batch."}`, body)
	var visits, documents int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits`).Scan(&visits))
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM statistics_documents`).Scan(&documents))
	assert.Zero(t, visits+documents)
}

func TestKoreaderPageVisitsAreIdempotent(t *testing.T) {
	s := newLookupsSetup(t)
	batch := visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30), visit(lookupsDigest, 2, 1790000030, 30))

	status, body := s.visitsAsAlice(t, batch)
	require.Equal(t, http.StatusOK, status, body)
	status, body = s.visitsAsAlice(t, batch)

	require.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"accepted":0,"duplicates":2}`, body)
	var stored, statistics int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits`).Scan(&stored))
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM statistics_documents`).Scan(&statistics))
	assert.Equal(t, 2, stored)
	assert.Equal(t, 1, statistics, "the same title and authors is one statistics document")
}

func TestPageVisitsRegisterTheDocumentAsUnlinkedWithoutStoringItsTitle(t *testing.T) {
	s := newLookupsSetup(t)

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30)))
	require.Equal(t, http.StatusOK, status, body)

	var title string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT title FROM kosync_documents WHERE owner_id=$1 AND document_digest=$2`, s.alice.ID, lookupsDigest).Scan(&title))
	assert.Empty(t, title, "the statistics title is read from the statistics documents, so a later batch can supersede it")
	assert.Contains(t, s.devicesPage(t, s.aliceCookies), "Faust")
}

func TestReadingTimeAppearsOnBookDetailThroughAnAutomaticLink(t *testing.T) {
	s := newLookupsSetup(t)
	assert.NotContains(t, s.aliceDetail(t, ""), "Reading time", "a Book with none shows no section")
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 3600), visit(lookupsDigest, 2, 1790004000, 1500)))
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, s.aliceDetail(t, ""), "Reading time", "unlinked visits belong to no Book")

	s.carryAndPush(t)

	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `id="book-detail-reading-time"`)
	assert.Contains(t, detail, "1 h 25 min")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "book-detail-reading-time")
}

func TestReadingTimeAppearsThroughAConfirmedLinkAndLeavesWithIt(t *testing.T) {
	s := newLookupsSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	s.pushUnlinked(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "10 min")

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.aliceBook.ID, lookupsDigest))
	assert.NotContains(t, s.aliceDetail(t, ""), "book-detail-reading-time")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "10 min", "unlinking moved no data")
}

func TestReadingTimeSumsABooksTwoLinkedDigests(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	other := "fedcba9876543210fedcba9876543210"
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest))
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)
	_, err := s.store.Pool().Exec(t.Context(), `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1,$2,$3,'confirmed')`, s.alice.ID, other, s.aliceBook.ID)
	require.NoError(t, err)
	status, body = s.visitsAsAlice(t, visitBatch(other, visit(other, 1, 1790000000, 1200)))
	require.Equal(t, http.StatusOK, status, body)

	assert.Contains(t, s.aliceDetail(t, ""), "30 min")
}

func TestPageVisitsOfADismissedDocumentAreDroppedAndAccepted(t *testing.T) {
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	require.NoError(t, s.store.DismissUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, time.Now()))

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30), visit(lookupsDigest, 2, 1790000030, 30)))

	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accepted":2,"duplicates":0}`, body)
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits WHERE owner_id=$1`, s.alice.ID).Scan(&stored))
	assert.Zero(t, stored)
}

func TestPageVisitsAreTheOwnersOwn(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	batch := visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600))
	status, body := s.visitsAsAlice(t, batch)
	require.Equal(t, http.StatusOK, status, body)

	status, body = s.postVisits(t, s.bobUser, auth.DeviceKey(lookupsPassword), batch)

	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"accepted":1,"duplicates":0}`, body, "another learner's identical visit is not a duplicate")
	assert.Contains(t, s.aliceDetail(t, ""), "10 min")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "book-detail-reading-time", "Bob's Book has no link")
}

func TestPageVisitsOfARevokedDeviceAreKept(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)
	_, err := s.store.Pool().Exec(t.Context(), `UPDATE devices SET revoked_at = now() WHERE id = $1`, s.aliceDevice)
	require.NoError(t, err)

	status, _ = s.visitsAsAlice(t, `{"visits":[]}`)

	assert.Equal(t, http.StatusUnauthorized, status, "a revoked Device can no longer send")
	assert.Contains(t, s.aliceDetail(t, ""), "10 min")
}

func TestPageVisitsLinkTheDocumentAutomatically(t *testing.T) {
	s := newLookupsSetup(t)
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest))

	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 1800)))
	require.Equal(t, http.StatusOK, status, body)

	assert.Contains(t, s.aliceDetail(t, ""), "30 min", "the digest the Book carries linked on the batch's own document")
	var how string
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT how FROM document_links WHERE owner_id=$1 AND document_digest=$2`, s.alice.ID, lookupsDigest).Scan(&how))
	assert.Equal(t, "automatic", how)
}

func TestAStatisticsOnlyDocumentIsListedAsUnlinked(t *testing.T) {
	s := newLookupsSetup(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30)))
	require.Equal(t, http.StatusOK, status, body)

	devices := getAs(t, s.h, "/devices", s.aliceCookies)

	require.Equal(t, http.StatusOK, devices.Code)
	assert.Contains(t, devices.Body.String(), "Faust")
	assert.Contains(t, devices.Body.String(), "No position yet")
}

func TestReadingTimeAppearsForAPreviouslyReadBook(t *testing.T) {
	s := newLookupsSetup(t)
	require.NoError(t, s.store.MarkBookPreviouslyRead(t.Context(), s.alice.ID, s.aliceBook.ID))
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest))
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 7200)))
	require.Equal(t, http.StatusOK, status, body)

	assert.Contains(t, s.aliceDetail(t, ""), "2 h")
}

func TestReadingDaysAreListedAndPagedOnBookDetail(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	visits := make([]string, 0, 12)
	for day := range 12 {
		visits = append(visits, visit(lookupsDigest, day+1, 1790000000+day*86400, 600))
	}
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visits...))
	require.Equal(t, http.StatusOK, status, body)

	first := s.aliceDetail(t, "")
	assert.Contains(t, first, `<strong data-reading-days-count>12</strong>`)
	assert.Equal(t, bookReadingDaysPageSize, strings.Count(first, "data-reading-day>"))
	assert.Contains(t, first, "Next")

	second := s.aliceDetail(t, "?reading_days=2")
	assert.Equal(t, 2, strings.Count(second, "data-reading-day>"))
	assert.Contains(t, second, "Previous")
	assert.NotContains(t, second, ">Next<")
}

func TestAStatisticsTitleFeedsTheBookSuggestionAndLinkingBringsItsReadingTime(t *testing.T) {
	s := newLookupsSetup(t)
	require.NoError(t, s.store.MarkBookPreviouslyRead(t.Context(), s.alice.ID, s.aliceBook.ID))
	batch := `{"documents":[{"digest":"` + lookupsDigest + `","title":"Alices Buch (German Edition)","authors":"A. Author","language":"de","pages":300}],"visits":[` +
		visit(lookupsDigest, 1, 1790000000, 5400) + `]}`
	status, body := s.visitsAsAlice(t, batch)
	require.Equal(t, http.StatusOK, status, body)

	page := s.devicesPage(t, s.aliceCookies)
	require.Contains(t, page, `data-unlinked-document="`+lookupsDigest+`"`)
	assert.Contains(t, page, "No position yet")
	assert.Contains(t, page, "Looks like <strong>Alices Buch</strong>.")
	assert.NotContains(t, s.devicesPage(t, s.bobCookies), lookupsDigest, "another learner sees nothing")
	assert.NotContains(t, s.aliceDetail(t, ""), "book-detail-reading-time", "unlinked visits belong to no Book")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))

	assert.Contains(t, s.aliceDetail(t, ""), "1 h 30 min")
}

func (s *lookupsSetup) storedVisits(t *testing.T) int {
	t.Helper()
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits WHERE owner_id=$1`, s.alice.ID).Scan(&stored))
	return stored
}

func TestUnlinkingAConfirmedLinkKeepsItsVisitsUnderTheDigest(t *testing.T) {
	s := newLookupsSetup(t)
	require.NoError(t, s.store.SetBookDisposition(t.Context(), s.alice.ID, s.aliceBook.ID, domain.BookDispositionToRead))
	s.pushUnlinked(t)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)
	require.Contains(t, s.aliceDetail(t, ""), "10 min")

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.aliceBook.ID, lookupsDigest))

	assert.NotContains(t, s.aliceDetail(t, ""), "book-detail-reading-time")
	assert.Equal(t, 1, s.storedVisits(t), "the visits stay under the digest")
	status, body = s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 2, 1790000700, 60)))
	require.Equal(t, http.StatusOK, status, body)
	assert.Equal(t, 2, s.storedVisits(t), "an unlinked, undismissed digest still stores new visits")
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "11 min", "both visits count again once the digest is linked")
}

func TestDismissingADigestKeepsTheVisitsStoredBeforeIt(t *testing.T) {
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)

	require.NoError(t, s.store.DismissUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, time.Now()))

	assert.Equal(t, 1, s.storedVisits(t))
}

func TestReadingTimeSurvivesRemovingTheBookFromReading(t *testing.T) {
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 600)))
	require.Equal(t, http.StatusOK, status, body)

	require.NoError(t, s.store.RemoveBookFromMyBooks(t.Context(), s.alice.ID, s.aliceBook.ID))

	assert.Equal(t, 1, s.storedVisits(t))
	got, err := s.store.BookReadingTime(t.Context(), s.alice.ID, s.aliceBook.ID)
	require.NoError(t, err)
	assert.Equal(t, 10*time.Minute, got.Total)
}

func TestPageVisitsOfADismissedDocumentKeepNoNewStatisticsDocument(t *testing.T) {
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	status, body := s.visitsAsAlice(t, visitBatch(lookupsDigest, visit(lookupsDigest, 1, 1790000000, 30)))
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.DismissUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, time.Now()))

	status, body = s.visitsAsAlice(t, strings.Replace(visitBatch(lookupsDigest, visit(lookupsDigest, 2, 1790000100, 30)), "Faust", "Hamlet", 1))

	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accepted":1,"duplicates":0}`, body)
	var stored, documents int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM page_visits`).Scan(&stored))
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM statistics_documents`).Scan(&documents))
	assert.Equal(t, 1, stored, "the dropped visit is not stored")
	assert.Equal(t, 1, documents, "the dismissed digest keeps what it had and gains nothing")
}
