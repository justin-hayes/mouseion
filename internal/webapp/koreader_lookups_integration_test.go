//go:build integration

package webapp

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const lookupsDigest = "0123456789abcdef0123456789abcdef"

// lookupsSetup is a server with two learners, each with a Device and a Book. The
// outer mux mounts the plugin surface beside the web app, as cmd/server does.
type lookupsSetup struct {
	h                        http.Handler
	store                    *persistence.PostgresStore
	alice, bob               domain.User
	aliceBook, bobBook       domain.Book
	aliceRevision            string
	aliceDevice, bobDevice   string
	aliceUser, bobUser       string
	aliceCookies, bobCookies []*http.Cookie
}

const lookupsPassword = "device-password"

func newLookupsSetup(t *testing.T) *lookupsSetup {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL, persistence.WithObjectStore(testutil.Garage(t, ctx).Store(t)))
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	s := &lookupsSetup{store: store, aliceUser: "palma-alice", bobUser: "palma-bob"}
	s.alice = createAccount(t, ctx, store, "lookups-alice", "alice-password")
	s.bob = createAccount(t, ctx, store, "lookups-bob", "bob-password")
	lemmas := []domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}}
	var aliceSource domain.SourceMaterial
	s.aliceBook, aliceSource, _ = seedMigrationAnalyzedBook(t, ctx, store, s.alice.ID, "lookups-alice", "Alices Buch", lemmas)
	s.aliceRevision = aliceSource.ContentRevisionID
	s.bobBook, _, _ = seedMigrationAnalyzedBook(t, ctx, store, s.bob.ID, "lookups-bob", "Bobs Buch", lemmas)
	hash := auth.DeviceKeyHash(auth.DeviceKey(lookupsPassword))
	alice, err := store.CreateDevice(ctx, s.alice.ID, "Palma", s.aliceUser, hash)
	require.NoError(t, err)
	s.aliceDevice = alice.ID
	bob, err := store.CreateDevice(ctx, s.bob.ID, "Kobo", s.bobUser, hash)
	require.NoError(t, err)
	s.bobDevice = bob.ID

	authService := auth.New(store, time.Hour, time.Now)
	devices := auth.NewDeviceService(store, time.Now)
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store, time.Now)
	web := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: deps, SessionLifetime: time.Hour})
	mux := http.NewServeMux()
	mux.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store, time.Now))
	mux.Handle(webauth.KoreaderPrefix+"/", webauth.NewKoreader(devices, store, store, store, store, store, time.Now))
	mux.Handle("/", web)
	s.h = mux
	s.aliceCookies, _ = loginCookies(t, s.h, "lookups-alice", "alice-password")
	s.bobCookies, _ = loginCookies(t, s.h, "lookups-bob", "bob-password")
	return s
}

// post sends a batch as the plugin does.
func (s *lookupsSetup) post(t *testing.T, user, key, body string) (int, string) {
	t.Helper()
	response := kosyncRequest(t, s.h, http.MethodPost, "/koreader/v1/lookups", user, key, body)
	return response.Code, strings.TrimSpace(response.Body.String())
}

func (s *lookupsSetup) postAsAlice(t *testing.T, body string) (int, string) {
	t.Helper()
	return s.post(t, s.aliceUser, auth.DeviceKey(lookupsPassword), body)
}

// carryAndPush makes Alice's Book carry the digest and pushes lookupsDigest, so it
// is linked to the Book automatically.
func (s *lookupsSetup) carryAndPush(t *testing.T) {
	t.Helper()
	require.NoError(t, s.store.FillContentRevisionDocumentDigest(t.Context(), s.alice.ID, s.aliceRevision, lookupsDigest, domain.DocumentDigestOriginCatalogFile))
	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.5, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))
}

func (s *lookupsSetup) aliceDetail(t *testing.T, query string) string {
	t.Helper()
	response := getAs(t, s.h, bookDetailURL(s.aliceBook.ID)+query, s.aliceCookies)
	require.Equal(t, http.StatusOK, response.Code)
	return response.Body.String()
}

type lookupContractCase struct {
	Setup   []json.RawMessage `json:"setup"`
	Request json.RawMessage   `json:"request"`
	Status  int               `json:"status"`
	Answer  json.RawMessage   `json:"answer"`
}

func TestKoreaderLookupContractFixturesReplayAsThePluginSendsThem(t *testing.T) {
	t.Parallel()
	paths, err := filepath.Glob(filepath.Join("..", "..", "koreader", "contract", "*.json"))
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
				status, body := s.postAsAlice(t, string(earlier))
				require.Equal(t, http.StatusOK, status, body)
			}

			status, body := s.postAsAlice(t, string(fixture.Request))

			assert.Equal(t, fixture.Status, status, body)
			assert.JSONEq(t, string(fixture.Answer), body)
		})
	}
}

func TestKoreaderLookupsNeedADeviceCredential(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	body := `{"lookups":[{"digest":"` + lookupsDigest + `","word":"Haus","looked_up_at":1790000000}]}`

	for name, key := range map[string]string{"wrong key": auth.DeviceKey("wrong"), "no credential": ""} {
		user := s.aliceUser
		if key == "" {
			user = ""
		}
		status, answer := s.post(t, user, key, body)
		assert.Equal(t, http.StatusUnauthorized, status, name)
		assert.JSONEq(t, kosyncUnauthorized, answer, name)
	}
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM lookups`).Scan(&stored))
	assert.Zero(t, stored)
}

func TestKoreaderLookupsAppearOnBookDetailThroughAnAutomaticLink(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	assert.NotContains(t, s.aliceDetail(t, ""), "Lookups", "a Book with none shows no section")
	// Lookups for a digest no Book is linked to yet are kept.
	status, body := s.postAsAlice(t, `{"lookups":[
		{"digest":"`+lookupsDigest+`","word":"Gelehrte","selection":"Gelehrten","context_before":"Habe nun, ach!","context_after":"und bin so klug","looked_up_at":1790000000},
		{"digest":"`+lookupsDigest+`","word":"Bemühn","context_before":"mit heißem","context_after":"Da steh ich nun","looked_up_at":1790000060}]}`)
	require.Equal(t, http.StatusOK, status, body)
	assert.NotContains(t, s.aliceDetail(t, ""), "Lookups", "unlinked Lookups belong to no Book")

	s.carryAndPush(t)

	detail := s.aliceDetail(t, "")
	assert.Contains(t, detail, `id="book-detail-lookups"`)
	assert.Contains(t, detail, "Habe nun, ach! <mark>Gelehrten</mark> und bin so klug")
	assert.Contains(t, detail, "data-lookup-word>Gelehrte<", "the card is headed by the word looked up")
	assert.Contains(t, detail, "mit heißem <mark>Bemühn</mark> Da steh ich nun")
	assert.Contains(t, detail, "data-lookup-word>Bemühn<")
	assert.Contains(t, detail, "Palma")
	assert.Contains(t, detail, `<time datetime="2026-09-21T14:14:20Z" title="September 21, 2026, 16:14">Sep 21, 2026</time>`,
		"the instant in UTC, shown as the Europe/Berlin date with the local time on hover")
	assert.Less(t, strings.Index(detail, "Bemühn"), strings.Index(detail, "Gelehrten"), "newest first")
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "Gelehrten")
}

func TestKoreaderLookupsAreEscapedOnBookDetail(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.postAsAlice(t, `{"lookups":[{"digest":"`+lookupsDigest+`","word":"x","selection":"<script>alert(1)</script>","context_before":"<b>","looked_up_at":1790000000}]}`)
	require.Equal(t, http.StatusOK, status, body)

	detail := s.aliceDetail(t, "")

	assert.NotContains(t, detail, "<script>alert(1)</script>")
	assert.Contains(t, detail, "&lt;script&gt;alert(1)&lt;/script&gt;")
}

func TestKoreaderLookupsOfARevokedDeviceAreKept(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	status, body := s.postAsAlice(t, `{"lookups":[{"digest":"`+lookupsDigest+`","word":"Haus","looked_up_at":1790000000}]}`)
	require.Equal(t, http.StatusOK, status, body)
	_, err := s.store.Pool().Exec(t.Context(), `UPDATE devices SET revoked_at = now() WHERE id = $1`, s.aliceDevice)
	require.NoError(t, err)

	status, _ = s.postAsAlice(t, `{"lookups":[]}`)
	assert.Equal(t, http.StatusUnauthorized, status, "a revoked Device can no longer send")
	detail := s.aliceDetail(t, "")

	assert.Contains(t, detail, "<mark>Haus</mark>")
	assert.Contains(t, detail, "Palma")
}

func TestKoreaderLookupsAreTheOwnersOwn(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	lookup := `{"lookups":[{"digest":"` + lookupsDigest + `","word":"Haus","selection":"Haus","looked_up_at":1790000000}]}`
	status, body := s.postAsAlice(t, lookup)
	require.Equal(t, http.StatusOK, status, body)

	status, body = s.post(t, s.bobUser, auth.DeviceKey(lookupsPassword), lookup)

	assert.Equal(t, http.StatusOK, status)
	assert.JSONEq(t, `{"accepted":1,"duplicates":0}`, body, "another learner's identical Lookup is not a duplicate")
	assert.Equal(t, 1, strings.Count(s.aliceDetail(t, ""), "<mark>Haus</mark>"))
	assert.NotContains(t, getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String(), "book-detail-lookups", "Bob's Book has no link, so it lists none")
}

func TestBookDetailPagesTheLookups(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.carryAndPush(t)
	var lookups []string
	for i := range bookLookupsPageSize + 3 {
		// A distinct selection each, so each is its own occurrence.
		lookups = append(lookups, fmt.Sprintf(`{"digest":%q,"word":"w%02d","selection":"w%02d","looked_up_at":%d}`, lookupsDigest, i, i, 1790000000+i))
	}
	status, body := s.postAsAlice(t, `{"lookups":[`+strings.Join(lookups, ",")+`]}`)
	require.Equal(t, http.StatusOK, status, body)

	first := s.aliceDetail(t, "")
	assert.Contains(t, first, "<mark>w22</mark>")
	assert.NotContains(t, first, "<mark>w02</mark>")
	assert.Contains(t, first, "?lookups=2#book-detail-lookups")
	assert.NotContains(t, first, ">Previous<")

	second := s.aliceDetail(t, "?lookups=2")
	assert.Contains(t, second, "<mark>w02</mark>")
	assert.Contains(t, second, "<mark>w00</mark>")
	assert.NotContains(t, second, "<mark>w22</mark>")
	assert.Contains(t, second, ">Previous<")
	assert.NotContains(t, second, ">Next<")
}

// pushUnlinked pushes lookupsDigest from Alice's Device with no Book carrying
// it, so the digest is an Unlinked document.
func (s *lookupsSetup) pushUnlinked(t *testing.T) {
	t.Helper()
	push := domain.KosyncPush{Document: lookupsDigest, Progress: "p", Percentage: 0.5, Device: "Palma", DeviceID: "palma-1"}
	require.NoError(t, s.store.RecordKosyncPush(t.Context(), s.alice.ID, s.aliceDevice, push, time.Now()))
}

func TestKoreaderLookupsOfADismissedDocumentAreDroppedAndAccepted(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	require.NoError(t, s.store.DismissUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, time.Now()))

	status, body := s.postAsAlice(t, `{"lookups":[
		{"digest":"`+lookupsDigest+`","word":"a","looked_up_at":1790000000},
		{"digest":"`+lookupsDigest+`","word":"b","looked_up_at":1790000060}]}`)

	require.Equal(t, http.StatusOK, status, body)
	assert.JSONEq(t, `{"accepted":2,"duplicates":0}`, body, "the plugin is told they were taken, so it does not resend")
	var stored int
	require.NoError(t, s.store.Pool().QueryRow(t.Context(), `SELECT count(*) FROM lookups WHERE owner_id=$1`, s.alice.ID).Scan(&stored))
	assert.Zero(t, stored)
}

func TestUnlinkingAConfirmedLinkHidesTheLookupsAndRelinkingRestoresThem(t *testing.T) {
	t.Parallel()
	s := newLookupsSetup(t)
	s.pushUnlinked(t)
	status, body := s.postAsAlice(t, `{"lookups":[{"digest":"`+lookupsDigest+`","word":"Gelehrte","selection":"Gelehrten","looked_up_at":1790000000}]}`)
	require.Equal(t, http.StatusOK, status, body)
	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "Gelehrten")

	require.NoError(t, s.store.UnlinkDocument(t.Context(), s.alice.ID, s.aliceBook.ID, lookupsDigest))
	assert.NotContains(t, s.aliceDetail(t, ""), "Gelehrten", "the Book no longer shows them")

	require.NoError(t, s.store.LinkUnlinkedDocument(t.Context(), s.alice.ID, lookupsDigest, s.aliceBook.ID))
	assert.Contains(t, s.aliceDetail(t, ""), "Gelehrten", "unlinking moved no data")
}
