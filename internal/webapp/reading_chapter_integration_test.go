//go:build integration

package webapp

import (
	"context"
	"net/http"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/storecontract"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/require"
)

const chapterOtherDigest = "fedcba9876543210fedcba9876543210"

// chapterSetup is a server with two learners, each with a Device and an
// analysed Book whose text has a titled first and last unit and an untitled
// middle one, with no unit for spine items 2 and 4.
// credential is a Device's kosync login.
type credential struct{ username, key string }

type chapterSetup struct {
	h                        http.Handler
	store                    *persistence.PostgresStore
	aliceCookies, bobCookies []*http.Cookie
	aliceCSRF                string
	alice, bob               domain.User
	aliceBook, bobBook       domain.Book
	aliceSource              domain.SourceMaterial
	aliceDevice, bobDevice   credential
}

// seedChapterBook acquires and analyses a Book from the text, as ingest and the
// analysis worker leave it.
func seedChapterBook(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, key string, text storecontract.BookTextSeed) (domain.Book, domain.SourceMaterial) {
	t.Helper()
	book, err := store.CreateBook(ctx, domain.Book{OwnerID: owner, Title: "Chapter " + key, MetadataProvenance: domain.MetadataProvenanceCatalogueSync, LanguageState: domain.LanguageChosen, LanguageTag: "de"})
	require.NoError(t, err)
	fullText, units := text.Extracted()
	source, err := store.PutSourceMaterialWithExtractedUnits(ctx, domain.SourceMaterial{OwnerID: owner, Language: "de", SourceIdentifier: "chapter-" + key, Title: book.Title, MediaType: "application/epub+zip", Content: []byte(key), FullText: fullText, DocumentDigest: text.DocumentDigest, DocumentDigestOrigin: domain.DocumentDigestOriginCatalogFile}, units)
	require.NoError(t, err)
	require.NoError(t, store.LinkSourceToBook(ctx, owner, book.ID, source.ID))
	require.NoError(t, store.SetBookDisposition(ctx, owner, book.ID, domain.BookDispositionToRead))
	require.NoError(t, store.PutArtifact(ctx, domain.NormalizedArtifact{ContentHash: source.ContentHash, Language: "de", SchemaVersion: "1", NormalizationProfile: "chapter", NormalizationVersion: "1", AnalyzerName: "chapter-fixture", AnalyzerVersion: "1"}, toSharedLemmas([]domain.LemmaOccurrence{{Language: "de", CanonicalLemma: "haus", UPOS: "NOUN", OccurrenceCount: 1}})))
	corpus, err := store.PutCorpus(ctx, owner, source.ID, source.ContentHash)
	require.NoError(t, err)
	var snapshotID, runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT current_snapshot_id::text FROM source_materials WHERE owner_id=$1 AND id=$2`, owner, source.ID).Scan(&snapshotID))
	require.NoError(t, store.Pool().QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at) VALUES($1,$2,$3,$4,'chapter-fixture','1',$5,'completed',now()) RETURNING id::text`, owner, source.ID, source.ContentRevisionID, snapshotID, key).Scan(&runID))
	_, err = store.Pool().Exec(ctx, `UPDATE corpora SET analysis_run_id=$1,status='complete',analyzable_token_count=1,distinct_lemma_count=1,sentence_count=1,normalized_token_count=1,empty_sentence_count=0,median_sentence_token_count=1,p90_sentence_token_count=1,long_sentence_count=0 WHERE owner_id=$2 AND id=$3`, runID, owner, corpus.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `UPDATE analysis_runs SET corpus_id=$1 WHERE owner_id=$2 AND id=$3`, corpus.ID, owner, runID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO book_current_analyses(owner_id,book_id,source_material_id,analysis_run_id) VALUES($1,$2,$3,$4)`, owner, book.ID, source.ID, runID)
	require.NoError(t, err)
	return book, source
}

func chapterTextSeed(digest string) storecontract.BookTextSeed {
	return storecontract.BookTextSeed{DocumentDigest: digest, Units: []storecontract.UnitSeed{
		{SpineIndex: 0, Title: "Vorwort"}, {SpineIndex: 2}, {SpineIndex: 4, Title: "Zweites Kapitel"},
	}}
}

func newChapterSetup(t *testing.T) *chapterSetup {
	t.Helper()
	t.Setenv("MOUSEION_SECRET", "chapter-integration-secret-0123456789")
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	databaseURL, _ := testutil.Postgres(t, ctx, persistence.Migrate)
	store, err := persistence.Open(ctx, databaseURL)
	require.NoError(t, err)
	testutil.Cleanup(t, "store", store.Close)

	s := &chapterSetup{store: store}
	s.alice = createAccount(t, ctx, store, "chapter-alice", "alice-password")
	s.bob = createAccount(t, ctx, store, "chapter-bob", "bob-password")
	s.aliceBook, s.aliceSource = seedChapterBook(t, ctx, store, s.alice.ID, "alice", chapterTextSeed(kosyncDocument))
	s.bobBook, _ = seedChapterBook(t, ctx, store, s.bob.ID, "bob", chapterTextSeed(kosyncDocument))
	devices := auth.NewDeviceService(store)
	issue := func(owner, name string) credential {
		issued, err := devices.IssueDevice(ctx, owner, name)
		require.NoError(t, err)
		return credential{issued.Device.Username, auth.DeviceKey(issued.Password)}
	}
	s.aliceDevice, s.bobDevice = issue(s.alice.ID, "Palma"), issue(s.bob.ID, "Bob's Kindle")

	authService := auth.New(store, time.Hour)
	deps := storeDependencies(store)
	deps.Devices = devices
	deps.CalibreLibraries = auth.NewCalibreService(store)
	web := New(Services{Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: deps, CatalogueSync: fixtures.NewCatalogueSync(fixtures.NewStore()), SessionLifetime: time.Hour})
	mux := http.NewServeMux()
	mux.Handle(webauth.KosyncPrefix+"/", webauth.NewKosync(devices, store))
	mux.Handle("/", web)
	s.h = mux
	s.aliceCookies, s.aliceCSRF = loginCookies(t, s.h, "chapter-alice", "alice-password")
	s.bobCookies, _ = loginCookies(t, s.h, "chapter-bob", "bob-password")
	return s
}

// pushAs sends the Device's progress for the digest through /kosync, as
// KOReader does. The report is recorded at the time of the push.
func (s *chapterSetup) pushAs(t *testing.T, device credential, digest, progress string) {
	t.Helper()
	body := `{"document":"` + digest + `","progress":"` + progress + `","percentage":0.43,"device":"Palma","device_id":"palma-1"}`
	response := kosyncRequest(t, s.h, http.MethodPut, "/kosync/syncs/progress", device.username, device.key, body)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
}

func (s *chapterSetup) alicePage(t *testing.T) string {
	t.Helper()
	return getAs(t, s.h, bookDetailURL(s.aliceBook.ID), s.aliceCookies).Body.String()
}

func TestBookDetailShowsTheChapterOfAKosyncPosition(t *testing.T) {
	s := newChapterSetup(t)

	// Each push is the Book's latest report, so the steps run in order.
	t.Run("no position shows no chapter", func(t *testing.T) {
		require.NotContains(t, s.alicePage(t), "data-reading-chapter")
	})
	t.Run("a titled unit shows its heading with the position and Device", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[5]/body/p[2]/text().0")
		require.Regexp(t, `<strong>43%</strong>\s*· in <span data-reading-chapter>Zweites Kapitel</span>\s*· from Palma`, s.alicePage(t))
	})
	t.Run("an untitled unit shows its place in the text", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[3]/body/p[1]")
		require.Contains(t, s.alicePage(t), "in <span data-reading-chapter>section 2 of 3</span>")
	})
	t.Run("a position outside the text still shows the position", func(t *testing.T) {
		s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[2]/body/p[1]")
		require.Contains(t, s.alicePage(t), "<strong>43%</strong>")
	})
	t.Run("a position outside the text shows no chapter", func(t *testing.T) {
		require.NotContains(t, s.alicePage(t), "data-reading-chapter")
	})
}

func TestTheChapterIsDerivedOnBookDetailOnly(t *testing.T) {
	s := newChapterSetup(t)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[5]/body/p[2]")

	require.Contains(t, s.alicePage(t), "Zweites Kapitel")
	books, err := s.store.ListMyBooksWithEvidence(t.Context(), s.alice.ID)
	require.NoError(t, err)
	require.Len(t, books, 1)
	require.NotNil(t, books[0].ReadingPosition)
	t.Run("the list reads load no anchor", func(t *testing.T) {
		require.Nil(t, books[0].ReadingPosition.Chapter)
	})
	t.Run("the list reads load no reason", func(t *testing.T) {
		require.Empty(t, books[0].ReadingPosition.ChapterRefusal)
	})
	t.Run("the plain detail read Study uses loads neither", func(t *testing.T) {
		detail, err := s.store.GetBookDetail(t.Context(), s.alice.ID, s.aliceBook.ID)
		require.NoError(t, err)
		require.NotNil(t, detail.ReadingPosition)
		require.Nil(t, detail.ReadingPosition.Chapter)
		require.Empty(t, detail.ReadingPosition.ChapterRefusal)
	})
}

func TestAConfirmedLinkToADifferentFileShowsNoChapter(t *testing.T) {
	s := newChapterSetup(t)
	s.pushAs(t, s.aliceDevice, chapterOtherDigest, "/body/DocFragment[1]/body/p[1]")
	form := url.Values{"csrf_token": {s.aliceCSRF}, "book_id": {s.aliceBook.ID}}
	require.Equal(t, http.StatusSeeOther, perform(t, s.h, http.MethodPost, "/devices/documents/"+chapterOtherDigest+"/link", form, s.aliceCookies).Code)

	page := s.alicePage(t)
	t.Run("the linked file's position still shows", func(t *testing.T) {
		require.Contains(t, page, "<strong>43%</strong>")
	})
	t.Run("another file's fragments are not this text's chapters", func(t *testing.T) {
		require.NotContains(t, page, "data-reading-chapter")
	})
}

func TestANewerManualEntryShowsNoChapter(t *testing.T) {
	s := newChapterSetup(t)
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[1]/body/p[1]")
	require.Contains(t, s.alicePage(t), "Vorwort")

	form := url.Values{"csrf_token": {s.aliceCSRF}, "return_to": {bookDetailURL(s.aliceBook.ID)}, "percent": {"10"}}
	require.Equal(t, http.StatusSeeOther, perform(t, s.h, http.MethodPost, readingPositionURL(s.aliceBook.ID), form, s.aliceCookies).Code)
	page := s.alicePage(t)
	t.Run("the position is the learner's own", func(t *testing.T) {
		require.Contains(t, page, "entered by you")
	})
	t.Run("it shows no chapter", func(t *testing.T) {
		require.NotContains(t, page, "data-reading-chapter")
	})
}

func TestReanalysisToANewSnapshotKeepsTheRightChapter(t *testing.T) {
	s := newChapterSetup(t)
	ctx := t.Context()
	s.pushAs(t, s.aliceDevice, kosyncDocument, "/body/DocFragment[5]/body/p[1]")
	require.Contains(t, s.alicePage(t), "Zweites Kapitel")

	// The same revision is extracted again, now with a retitled last unit, and
	// the Book's analysis is rebuilt on that snapshot.
	revised := chapterTextSeed(kosyncDocument)
	revised.Units[2].Title = "Kapitel Zwei"
	_, units := revised.Extracted()
	var snapshotID string
	require.NoError(t, s.store.Pool().QueryRow(ctx, `
INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version, structure_convention_set)
VALUES ($1, $2, $3, $4, 'reanalysis') RETURNING snapshot_id::text`, s.alice.ID, s.aliceSource.ID, s.aliceSource.ContentRevisionID, domain.ExtractedUnitsSchemaVersionV2).Scan(&snapshotID))
	for _, unit := range units.Units {
		_, insertErr := s.store.Pool().Exec(ctx, `
INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order, spine_index, title, title_source, text,
                                  start_offset, end_offset, package_path, manifest_id, source_href, resolved_href, media_type,
                                  properties, linear, navigation_labels, landmark_types)
VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, '', $12, '', '', 'application/xhtml+xml',
        '[]'::jsonb, true, '[]'::jsonb, '[]'::jsonb)`,
			s.alice.ID, s.aliceSource.ID, snapshotID, unit.ID, unit.Order, unit.SpineIndex, unit.Title, unit.TitleSource, unit.Text, unit.StartOffset, unit.EndOffset, unit.ManifestID)
		require.NoError(t, insertErr)
	}
	pool := s.store.Pool()
	_, err := pool.Exec(ctx, `UPDATE source_materials SET current_snapshot_id=$3 WHERE owner_id=$1 AND id=$2`, s.alice.ID, s.aliceSource.ID, snapshotID)
	require.NoError(t, err)
	var corpusID, runID string
	require.NoError(t, pool.QueryRow(ctx, `SELECT id::text FROM corpora WHERE owner_id=$1 AND source_material_id=$2`, s.alice.ID, s.aliceSource.ID).Scan(&corpusID))
	require.NoError(t, pool.QueryRow(ctx, `INSERT INTO analysis_runs(owner_id,source_material_id,content_revision_id,snapshot_id,analyzer_name,analyzer_version,config_identity,state,completed_at,corpus_id) VALUES($1,$2,$3,$4,'chapter-fixture','1','reanalysis','completed',now(),$5) RETURNING id::text`, s.alice.ID, s.aliceSource.ID, s.aliceSource.ContentRevisionID, snapshotID, corpusID).Scan(&runID))
	_, err = pool.Exec(ctx, `UPDATE corpora SET analysis_run_id=$1 WHERE owner_id=$2 AND id=$3`, runID, s.alice.ID, corpusID)
	require.NoError(t, err)
	_, err = pool.Exec(ctx, `UPDATE book_current_analyses SET analysis_run_id=$3 WHERE owner_id=$1 AND book_id=$2`, s.alice.ID, s.aliceBook.ID, runID)
	require.NoError(t, err)

	require.Contains(t, s.alicePage(t), "in <span data-reading-chapter>Kapitel Zwei</span>")
}

func TestAnotherLearnersDigestAnchorsNothingOnThisBook(t *testing.T) {
	s := newChapterSetup(t)
	// Both learners' Books carry the digest, and only Bob pushed.
	s.pushAs(t, s.bobDevice, kosyncDocument, "/body/DocFragment[5]/body/p[1]")

	alicePage := s.alicePage(t)
	t.Run("Alice has no position of her own", func(t *testing.T) {
		require.Contains(t, alicePage, "No position yet")
	})
	t.Run("Alice has no chapter", func(t *testing.T) {
		require.NotContains(t, alicePage, "data-reading-chapter")
	})
	t.Run("Bob has his own chapter", func(t *testing.T) {
		bobPage := getAs(t, s.h, bookDetailURL(s.bobBook.ID), s.bobCookies).Body.String()
		require.Contains(t, bobPage, "in <span data-reading-chapter>Zweites Kapitel</span>")
	})
}
