//go:build integration

package webapp

import (
	"context"
	"fmt"
	"html"
	"net/http"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/persistence"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/justin-hayes/mouseion/internal/webauth"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seededWordList is an analyzed German Book used to drive the word list's
// upcoming filter through the HTTP handler.
type seededWordList struct {
	book             domain.Book
	source           domain.SourceMaterial
	corpus           domain.Corpus
	runID, unitID    string
	deviceID, digest string
	linked           bool
}

// seedWordList creates an analyzed German Book whose corpus holds the words in
// reading order, one gate-passing sentence per entry, and builds its Browse
// projection. The Book is To Read until started.
func seedWordList(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner, suffix, title string, words ...testutil.CorpusWord) *seededWordList {
	t.Helper()
	book, source, corpus := seedAnalyzedBookIn(t, ctx, store, "de", owner, suffix, title, nil)
	unitID := domain.EPUBUnitID(0, suffix)
	var runID string
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner, book.ID).Scan(&runID))
	ordinal, offset := int64(0), int64(0)
	for _, word := range words {
		ordinal, offset = testutil.SeedCorpusSentence(t, ctx, store.Pool(), owner, corpus.ID, "de", runID, unitID, ordinal, offset, testutil.CorpusSentence("de", word))
	}
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(ctx, tx, owner, book.ID, source.ID, runID, corpus.ID, "de"))
	require.NoError(t, tx.Commit(ctx))
	return &seededWordList{book: book, source: source, corpus: corpus, runID: runID, unitID: unitID}
}

// ensureDevice creates the Book's linked Device and digest on first use.
func (s *seededWordList) ensureDevice(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner string) {
	t.Helper()
	if s.deviceID != "" {
		return
	}
	digest := strings.ReplaceAll(uuid.NewString(), "-", "")
	device, err := store.CreateDevice(ctx, owner, "Upcoming Device", "upcoming-"+digest[:12]+"-"+uuid.NewString()[:8], "keyhash")
	require.NoError(t, err)
	s.deviceID, s.digest = device.ID, digest
}

// recordStatus records one Device Book status for the Book.
func (s *seededWordList) recordStatus(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner string, status domain.BookStatus) time.Time {
	t.Helper()
	s.ensureDevice(t, ctx, store, owner)
	observed := time.Now().UTC()
	receipt, err := store.RecordBookStatuses(ctx, owner, s.deviceID, domain.BookStatusBatch{
		Documents: []domain.BookStatusDocument{{Digest: s.digest, Title: s.book.Title, Authors: "Fixture"}},
		Statuses: []domain.BookStatusReport{{
			Digest: s.digest, Status: status, StatusDate: observed.Format(time.DateOnly), ObservedAt: observed,
		}},
	}, observed)
	require.NoError(t, err)
	require.Equal(t, 1, receipt.Accepted)
	if !s.linked {
		require.NoError(t, store.LinkUnlinkedDocument(ctx, owner, s.digest, s.book.ID))
		s.linked = true
	}
	return observed
}

// start records the Device facts that make the Book Started and give it a
// linked digest for Reading position reports.
func (s *seededWordList) start(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner string) {
	t.Helper()
	observed := s.recordStatus(t, ctx, store, owner, domain.BookStatusReading)
	_, err := store.RecordPageVisits(ctx, owner, s.deviceID, domain.PageVisitBatch{
		Documents: []domain.PageVisitDocument{{Digest: s.digest, Title: s.book.Title, Authors: "Fixture"}},
		Visits:    []domain.PageVisit{{Digest: s.digest, Page: 1, TotalPages: 100, Start: observed.Add(time.Hour), Duration: 600}},
	}, observed)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `DELETE FROM reading_position_reports WHERE owner_id=$1 AND book_id=$2 AND source='statistics'`, owner, s.book.ID)
	require.NoError(t, err)
}

func (s *seededWordList) anchorAt(t *testing.T, ctx context.Context, store *persistence.PostgresStore, owner string, sentence int64, recordedAt time.Time) {
	t.Helper()
	var unitStart, sentenceStart int64
	var unitID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT u.start_offset, cs.start_offset, cs.unit_id
  FROM corpus_sentences cs
  JOIN source_material_units u ON u.owner_id=cs.owner_id AND u.source_material_id=$2
   AND u.snapshot_id=(SELECT snapshot_id FROM analysis_runs WHERE owner_id=$1 AND id=$4)
   AND u.unit_id=cs.unit_id
 WHERE cs.owner_id=$1 AND cs.analysis_run_id=$4 AND cs.corpus_id=$3 AND cs.sentence_ordinal=$5`,
		owner, s.source.ID, s.corpus.ID, s.runID, sentence).Scan(&unitStart, &sentenceStart, &unitID))
	_ = unitStart
	var reportID int64
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO reading_position_reports(owner_id,book_id,source,fraction,recorded_at,device_id,document_digest,progress)
VALUES($1,$2,'progress_sync',0.4,$3,$4,$5,'/body/DocFragment[2]/body/p[1]/text()[1].0')
RETURNING id`, owner, s.book.ID, recordedAt, s.deviceID, s.digest).Scan(&reportID))
	_, err := store.Pool().Exec(ctx, `
INSERT INTO reading_position_anchors(report_id,owner_id,analysis_run_id,corpus_id,unit_id,unit_offset,sentence_ordinal,precision,resolved_at)
VALUES($1,$2,$3,$4,$5,$6,$7,'exact',now())`,
		reportID, owner, s.runID, s.corpus.ID, unitID, sentenceStart, sentence)
	require.NoError(t, err)
}

func newUpcomingWebapp(t *testing.T, store *persistence.PostgresStore, username string) (*Handler, []*http.Cookie) {
	t.Helper()
	authService := auth.New(store, time.Hour, time.Now)
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, false, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, username, username+"-password")
	return h, cookies
}

func createUpcomingAccount(t *testing.T, ctx context.Context, store *persistence.PostgresStore, username string) domain.User {
	t.Helper()
	return createAccount(t, ctx, store, username, username+"-password")
}

func TestBookWordsUpcomingFilterOrdersAndMarksRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-order")
	book := seedWordList(t, ctx, store, owner.ID, "upcoming-order", "Upcoming order",
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	h, cookies := newUpcomingWebapp(t, store, "upcoming-order")
	detail := bookDetailURL(book.book.ID)

	defaultPage := perform(t, h, http.MethodGet, detail, nil, cookies)
	require.Equal(t, http.StatusOK, defaultPage.Code)
	defaultBody := defaultPage.Body.String()
	assert.Contains(t, defaultBody, `name="upcoming"`, "a Started Book with a completed analysis offers the Coming up checkbox")
	assert.NotContains(t, defaultBody, `data-upcoming`, "filter off shows no coming up mark")
	betaRow := wordRow(defaultBody, "beta")
	assert.NotEmpty(t, betaRow)
	// Default Browse order: beta has two Book occurrences, alphabetically first
	// among the singletons.
	assert.Less(t, strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "beta", ""))), strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "alpha", ""))))
	assert.Less(t, strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "alpha", ""))), strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "zeta", ""))))

	page := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, body, "3 words in this Book · coming up")
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, body)
	assert.Contains(t, body, `autofocus`, "the filtered results heading is focused")
	assert.Contains(t, body, "from_upcoming=1", "the Concordance origin carries Coming up")
	// Upcoming count first (beta 2), then earliest first occurrence, which puts
	// zeta before alpha despite alpha's earlier lemma order and equal count.
	betaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "beta", "")))
	zetaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "zeta", "")))
	alphaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "alpha", "")))
	require.NotEqual(t, -1, betaAt)
	require.NotEqual(t, -1, zetaAt)
	require.NotEqual(t, -1, alphaAt)
	assert.Less(t, betaAt, zetaAt)
	assert.Less(t, zetaAt, alphaAt)
	assert.Contains(t, wordRow(body, "beta"), `<small data-upcoming>coming up 2×</small>`)
	assert.Contains(t, wordRow(body, "zeta"), `<small data-upcoming>coming up 1×</small>`)
	assert.Contains(t, wordRow(body, "alpha"), `<small data-upcoming>coming up 1×</small>`)

	prefixed := perform(t, h, http.MethodGet, detail+"?upcoming=1&q=z", nil, cookies)
	require.Equal(t, http.StatusOK, prefixed.Code)
	assert.Contains(t, prefixed.Body.String(), "1 word in this Book · coming up · starting with “z”")
	assert.Contains(t, wordRow(prefixed.Body.String(), "zeta"), "data-upcoming")
	assert.Empty(t, wordRow(prefixed.Body.String(), "alpha"))
}

func TestBookWordsUpcomingEligibilityAndMalformedLinks(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-eligibility")
	h, cookies := newUpcomingWebapp(t, store, "upcoming-eligibility")

	started := seedWordList(t, ctx, store, owner.ID, "upcoming-started", "Upcoming started", testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"})
	started.start(t, ctx, store, owner.ID)
	startedDetail := bookDetailURL(started.book.ID)
	startedPage := perform(t, h, http.MethodGet, startedDetail, nil, cookies)
	require.Equal(t, http.StatusOK, startedPage.Code)
	assert.Contains(t, startedPage.Body.String(), `name="upcoming"`)
	assert.Contains(t, startedPage.Body.String(), "Coming up")

	for _, raw := range []string{"", "0", "true", " 1", "1 ", "01"} {
		response := perform(t, h, http.MethodGet, startedDetail+"?"+url.Values{"upcoming": {raw}}.Encode(), nil, cookies)
		assert.Equal(t, http.StatusBadRequest, response.Code, raw)
		assert.Contains(t, response.Body.String(), "The Coming up view is not available", raw)
		assert.Contains(t, response.Body.String(), `href="/books/`+started.book.ID+`">Show all words</a>`, raw)
		assert.NotContains(t, response.Body.String(), `id="vocabulary-browse-results"`, raw)
	}

	toRead := seedWordList(t, ctx, store, owner.ID, "upcoming-toread", "Upcoming to read", testutil.CorpusWord{Lemma: "lesen", UPOS: "NOUN"})
	onHold := seedWordList(t, ctx, store, owner.ID, "upcoming-onhold", "Upcoming on hold", testutil.CorpusWord{Lemma: "gehen", UPOS: "NOUN"})
	onHold.recordStatus(t, ctx, store, owner.ID, domain.BookStatusAbandoned)
	read := seedWordList(t, ctx, store, owner.ID, "upcoming-read", "Upcoming read", testutil.CorpusWord{Lemma: "stehen", UPOS: "NOUN"})
	read.recordStatus(t, ctx, store, owner.ID, domain.BookStatusComplete)
	noAnalysis := seedWordList(t, ctx, store, owner.ID, "upcoming-noanalysis", "Upcoming no analysis", testutil.CorpusWord{Lemma: "schreiben", UPOS: "NOUN"})
	noAnalysis.start(t, ctx, store, owner.ID)
	_, err := store.Pool().Exec(ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, noAnalysis.book.ID)
	require.NoError(t, err)

	for name, book := range map[string]*seededWordList{
		"To Read": toRead, "On hold": onHold, "Read": read, "no analysis": noAnalysis,
	} {
		t.Run(name, func(t *testing.T) {
			detail := bookDetailURL(book.book.ID)
			page := perform(t, h, http.MethodGet, detail, nil, cookies)
			require.Equal(t, http.StatusOK, page.Code)
			assert.NotContains(t, page.Body.String(), `name="upcoming"`, "an ineligible Book renders no Coming up checkbox")
			if name != "no analysis" {
				assert.Contains(t, page.Body.String(), `id="vocabulary-prefix"`, "the ordinary word-list filter remains")
			}
			filtered := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
			assert.Equal(t, http.StatusBadRequest, filtered.Code, name)
			assert.Contains(t, filtered.Body.String(), "The Coming up view is not available", name)
			assert.Contains(t, filtered.Body.String(), `href="/books/`+book.book.ID+`">Show all words</a>`, name)
			assert.NotContains(t, filtered.Body.String(), `id="vocabulary-browse-results"`, name)
		})
	}
}

func TestBookWordsUpcomingStatesEmptyStateAndWithheldPrecedence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-states")
	h, cookies := newUpcomingWebapp(t, store, "upcoming-states")

	book := seedWordList(t, ctx, store, owner.ID, "upcoming-states", "Upcoming states",
		testutil.CorpusWord{Lemma: "mature", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "study", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "fresh", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "discarded", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	seedStudyWord(t, ctx, store, owner.ID, "mature", true)
	seedStudyWord(t, ctx, store, owner.ID, "study", false)
	var discardID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'de', 'discarded', 'NOUN', now()) RETURNING id::text`, owner.ID).Scan(&discardID))
	detail := bookDetailURL(book.book.ID)

	for _, tc := range []struct {
		state string
		lemma string
		label string
	}{
		{"mature", "mature", "Mature"},
		{"in-study", "study", "In study"},
		{"not-introduced", "fresh", "Not yet introduced"},
		{"discarded", "discarded", "Discarded"},
	} {
		response := perform(t, h, http.MethodGet, detail+"?upcoming=1&state="+tc.state, nil, cookies)
		require.Equal(t, http.StatusOK, response.Code, tc.state)
		body := response.Body.String()
		assert.Contains(t, body, "1 word in this Book · coming up · "+tc.label, tc.state)
		assert.NotEmpty(t, wordRow(body, tc.lemma), tc.state)
		for _, other := range []string{"mature", "study", "fresh", "discarded"} {
			if other != tc.lemma {
				assert.Empty(t, wordRow(body, other), "%s filtered %s", tc.state, other)
			}
		}
		if tc.state == "discarded" {
			assert.Contains(t, body, `action="/study/discards/`+discardID+`/restore"`, "Restore stays available on a discarded upcoming word")
			assert.Contains(t, wordRow(body, "discarded"), "<small data-upcoming>coming up 1×</small>")
			restore := perform(t, h, http.MethodPost, "/study/discards/"+discardID+"/restore", url.Values{
				"csrf_token": {hiddenToken(t, body)}, "language": {"de"}, "return_to": {detail},
			}, cookies)
			require.Equal(t, http.StatusSeeOther, restore.Code, restore.Body.String())
			restored := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
			require.Equal(t, http.StatusOK, restored.Code)
			assert.Contains(t, wordRow(restored.Body.String(), "discarded"), "Not yet introduced")
			assert.NotContains(t, restored.Body.String(), "/study/discards/"+discardID+"/restore")
		}
	}

	combined := perform(t, h, http.MethodGet, detail+"?upcoming=1&state=in-study&q=st", nil, cookies)
	require.Equal(t, http.StatusOK, combined.Code)
	assert.Contains(t, combined.Body.String(), "1 word in this Book · coming up · In study · starting with “st”")
	assert.NotEmpty(t, wordRow(combined.Body.String(), "study"))

	none := perform(t, h, http.MethodGet, detail+"?upcoming=1&q=zzz", nil, cookies)
	require.Equal(t, http.StatusOK, none.Code)
	assert.Contains(t, none.Body.String(), "No words coming up in this Book match these filters.")
	assert.Contains(t, none.Body.String(), `class="empty-state"`)
	assert.Contains(t, none.Body.String(), `href="/books/`+book.book.ID+`">Show all words</a>`)
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, none.Body.String())

	emptyBook := seedWordList(t, ctx, store, owner.ID, "upcoming-empty", "Upcoming empty")
	emptyBook.start(t, ctx, store, owner.ID)
	emptyDetail := bookDetailURL(emptyBook.book.ID)
	empty := perform(t, h, http.MethodGet, emptyDetail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, empty.Code)
	assert.Contains(t, empty.Body.String(), "No words coming up in this Book match these filters.", "the upcoming empty state wins over an empty inventory")
	assert.NotContains(t, empty.Body.String(), "No eligible vocabulary in this analysis.")
	assert.Contains(t, empty.Body.String(), `class="empty-state"`)
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, empty.Body.String())

	// A Started Book whose counts are rebuilding remains eligible and shows the
	// withheld-list notice instead of the empty state.
	_, err := store.Pool().Exec(ctx, `DELETE FROM vocabulary_browse_count_readiness WHERE owner_id=$1 AND book_id=$2`, owner.ID, book.book.ID)
	require.NoError(t, err)
	updating := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, updating.Code)
	assert.Contains(t, updating.Body.String(), "Updating vocabulary counts")
	assert.NotContains(t, updating.Body.String(), "No words coming up in this Book match these filters.")
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, updating.Body.String())
}

func TestBookWordsUpcomingPagesBeforePagingAndCarriesTheFilter(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-paging")
	words := make([]testutil.CorpusWord, 0, 26)
	for i := range 26 {
		words = append(words, testutil.CorpusWord{Lemma: fmt.Sprintf("wort%02d", i), UPOS: "NOUN"})
	}
	book := seedWordList(t, ctx, store, owner.ID, "upcoming-paging", "Upcoming paging", words...)
	book.start(t, ctx, store, owner.ID)
	h, cookies := newUpcomingWebapp(t, store, "upcoming-paging")
	detail := bookDetailURL(book.book.ID)

	first := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, first.Code)
	body := first.Body.String()
	assert.Contains(t, body, "26 words in this Book · coming up")
	assert.Contains(t, body, "Page 1 of 2")
	assert.Equal(t, 25, strings.Count(body, "data-book-word tabindex"))
	assert.NotEmpty(t, wordRow(body, "wort00"))
	assert.Empty(t, wordRow(body, "wort25"))
	match := regexp.MustCompile(`<a[^>]*href="([^"]+)"[^>]*>Next</a>`).FindStringSubmatch(body)
	require.Len(t, match, 2, "the Next link carries the filter")
	next := html.UnescapeString(match[1])
	nextURL, err := url.Parse(next)
	require.NoError(t, err)
	assert.Equal(t, "1", nextURL.Query().Get("upcoming"))
	assert.Equal(t, "2", nextURL.Query().Get("page"))
	assert.NotEmpty(t, nextURL.Query().Get("rev"))

	second := perform(t, h, http.MethodGet, next, nil, cookies)
	require.Equal(t, http.StatusOK, second.Code)
	secondBody := second.Body.String()
	assert.Contains(t, secondBody, "Page 2 of 2")
	assert.Contains(t, secondBody, "26 words in this Book · coming up")
	assert.Equal(t, 1, strings.Count(secondBody, "data-book-word tabindex"))
	assert.NotEmpty(t, wordRow(secondBody, "wort25"))
	assert.Empty(t, wordRow(secondBody, "wort00"))
	prevMatch := regexp.MustCompile(`<a[^>]*href="([^"]+)"[^>]*>Previous</a>`).FindStringSubmatch(secondBody)
	require.Len(t, prevMatch, 2)
	prev, err := url.Parse(html.UnescapeString(prevMatch[1]))
	require.NoError(t, err)
	assert.Equal(t, "1", prev.Query().Get("upcoming"))
	assert.Empty(t, prev.Query().Get("page"), "page 1 is the default address")
}

func TestBookWordsUpcomingRevisionTracksReadingPositionAnchor(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-anchor")
	book := seedWordList(t, ctx, store, owner.ID, "upcoming-anchor", "Upcoming anchor",
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	h, cookies := newUpcomingWebapp(t, store, "upcoming-anchor")
	detail := bookDetailURL(book.book.ID)

	initial := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, initial.Code)
	revMatch := regexp.MustCompile(`from_rev=([0-9a-f]+)`).FindStringSubmatch(initial.Body.String())
	require.Len(t, revMatch, 2)
	oldRev := revMatch[1]
	withRev := perform(t, h, http.MethodGet, detail+"?upcoming=1&rev="+oldRev, nil, cookies)
	require.Equal(t, http.StatusOK, withRev.Code)
	plainBefore := perform(t, h, http.MethodGet, detail, nil, cookies)
	require.Equal(t, http.StatusOK, plainBefore.Code)
	plainRevMatch := regexp.MustCompile(`from_rev=([0-9a-f]+)`).FindStringSubmatch(plainBefore.Body.String())
	require.Len(t, plainRevMatch, 2)
	plainRev := plainRevMatch[1]

	book.anchorAt(t, ctx, store, owner.ID, 2, time.Now().UTC())
	// The Upcoming text now starts at the second beta sentence, dropping zeta
	// and the first beta.
	fresh := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, fresh.Code)
	assert.Contains(t, fresh.Body.String(), "2 words in this Book · coming up")
	assert.Empty(t, wordRow(fresh.Body.String(), "zeta"))
	assert.Contains(t, wordRow(fresh.Body.String(), "beta"), "<small data-upcoming>coming up 1×</small>")
	assert.Contains(t, wordRow(fresh.Body.String(), "alpha"), "<small data-upcoming>coming up 1×</small>")

	stale := perform(t, h, http.MethodGet, detail+"?upcoming=1&rev="+oldRev, nil, cookies)
	assert.Equal(t, http.StatusConflict, stale.Code)
	assert.Contains(t, stale.Body.String(), "Current evidence changed")
	assert.Contains(t, stale.Body.String(), "Refresh words")
	refreshMatch := regexp.MustCompile(`role="button" href="([^"]+)">Refresh words`).FindStringSubmatch(stale.Body.String())
	require.Len(t, refreshMatch, 2)
	refresh, err := url.Parse(html.UnescapeString(refreshMatch[1]))
	require.NoError(t, err)
	assert.Equal(t, "1", refresh.Query().Get("upcoming"), "Refresh words keeps the Coming up filter")
	assert.Empty(t, refresh.Query().Get("rev"))

	// When Coming up is off, the Reading position anchor does not change rev.
	plain := perform(t, h, http.MethodGet, detail+"?rev="+plainRev, nil, cookies)
	assert.Equal(t, http.StatusOK, plain.Code)
	assert.NotEmpty(t, wordRow(plain.Body.String(), "zeta"))
}

func TestBookWordsUpcomingConcordanceOriginRoundTrip(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-origin")
	book := seedWordList(t, ctx, store, owner.ID, "upcoming-origin", "Upcoming origin",
		testutil.CorpusWord{Lemma: "zeta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "beta", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "alpha", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)
	h, cookies := newUpcomingWebapp(t, store, "upcoming-origin")
	detail := bookDetailURL(book.book.ID)

	browse := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, browse.Code)
	linkMatch := regexp.MustCompile(`href="(/de/corpus/concordance\?[^"]*term=beta[^"]*)"`).FindStringSubmatch(browse.Body.String())
	require.Len(t, linkMatch, 2)
	concordanceHref := html.UnescapeString(linkMatch[1])
	parsed, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	assert.Equal(t, "1", parsed.Query().Get(originKeyUpcoming))
	assert.Equal(t, book.book.ID, parsed.Query().Get(originKeyBook))

	concordance := perform(t, h, http.MethodGet, concordanceHref, nil, cookies)
	require.Equal(t, http.StatusOK, concordance.Code)
	assert.Contains(t, concordance.Body.String(), "Back to book vocabulary")
	backMatch := originBackPattern.FindStringSubmatch(concordance.Body.String())
	require.Len(t, backMatch, 2)
	back := html.UnescapeString(backMatch[1])
	backURL, err := url.Parse(back)
	require.NoError(t, err)
	assert.Equal(t, "1", backURL.Query().Get("upcoming"))
	returned := perform(t, h, http.MethodGet, back, nil, cookies)
	require.Equal(t, http.StatusOK, returned.Code)
	assert.Contains(t, returned.Body.String(), "3 words in this Book · coming up")
	assert.Regexp(t, `id="vocabulary-upcoming"[^>]*checked`, returned.Body.String())

	malformed, err := url.Parse(strings.Replace(concordanceHref, "from_upcoming=1", "from_upcoming=0", 1))
	require.NoError(t, err)
	partial, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	partialQuery := partial.Query()
	partialQuery.Del(originKeyBook)
	partial.RawQuery = partialQuery.Encode()
	for name, bad := range map[string]string{
		"malformed upcoming": malformed.String(),
		"partial origin":     partial.String(),
	} {
		response := perform(t, h, http.MethodGet, bad, nil, cookies)
		assert.Equal(t, http.StatusOK, response.Code, name)
		assert.NotContains(t, response.Body.String(), "Back to book vocabulary", name)
	}
}

func TestBookWordsUpcomingCountAgreesWithStudyNewWordReason(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-agreement")
	book := seedWordList(t, ctx, store, owner.ID, "upcoming-agreement", "Upcoming agreement",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"},
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN"},
	)
	book.start(t, ctx, store, owner.ID)

	rows, err := store.Pool().Query(ctx, `
SELECT s.unit_id, t.start_offset, t.end_offset
  FROM corpus_tokens t
  JOIN corpus_sentences s ON s.owner_id=t.owner_id AND s.analysis_run_id=t.analysis_run_id AND s.sentence_ordinal=t.sentence_ordinal
 WHERE t.owner_id=$1 AND t.analysis_run_id=$2 AND t.canonical_lemma='haus'
 ORDER BY t.sentence_ordinal, t.token_ordinal`, owner.ID, book.runID)
	require.NoError(t, err)
	type tokenSpan struct {
		unit       string
		start, end int64
	}
	var spans []tokenSpan
	for rows.Next() {
		var span tokenSpan
		require.NoError(t, rows.Scan(&span.unit, &span.start, &span.end))
		spans = append(spans, span)
	}
	require.NoError(t, rows.Err())
	rows.Close()
	require.Len(t, spans, 4)
	// One occurrence is corrected to heim and one is excluded, leaving two
	// haus occurrences in the upcoming text.
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,canonical_lemma,normalization_profile,normalization_version,excluded) VALUES($1,$2,$3,$4,$5,$6,$7,'heim','de','1',false)`,
		owner.ID, book.book.ID, book.corpus.ID, book.runID, spans[0].unit, spans[0].start, spans[0].end)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO occurrence_lemma_corrections(owner_id,book_id,corpus_id,analysis_run_id,source_document_id,start_offset,end_offset,excluded) VALUES($1,$2,$3,$4,$5,$6,$7,true)`,
		owner.ID, book.book.ID, book.corpus.ID, book.runID, spans[1].unit, spans[1].start, spans[1].end)
	require.NoError(t, err)
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, persistence.BuildVocabularyBrowseCountsTx(ctx, tx, owner.ID, book.book.ID, book.source.ID, book.runID, book.corpus.ID, "de"))
	require.NoError(t, tx.Commit(ctx))

	h, cookies := newUpcomingWebapp(t, store, "upcoming-agreement")
	detail := bookDetailURL(book.book.ID)
	page := perform(t, h, http.MethodGet, detail+"?upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	body := page.Body.String()
	assert.Contains(t, wordRow(body, "haus"), "<small data-upcoming>coming up 2×</small>")
	assert.Contains(t, wordRow(body, "heim"), "<small data-upcoming>coming up 1×</small>")

	item := domain.WordItem("de", "haus", "NOUN", "")
	reason, ok, err := h.studyWordReason(ctx, store, owner.ID, "de", item)
	require.NoError(t, err)
	require.True(t, ok, "haus has a reading placement")
	assert.Equal(t, 2, reason.Count)
	assert.Contains(t, wordRow(body, "haus"), fmt.Sprintf("coming up %d×", reason.Count), "Browse agrees with the New-word reason")
}

func TestBookWordsUpcomingKeepsLookedUpAndMetMarks(t *testing.T) {
	t.Parallel()
	s := newReadSpansSetup(t)
	seedProjectionCurrent(t, t.Context(), s.store, s.alice.ID, s.book.ID)
	s.buildWordList(t)
	status, body := s.postAsAlice(t, lookupBatchJSON(t,
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "ging er nicht darauf ein. Das", ContextAfter: "am See ist alt. Berlin liegt", LookedUpAt: 1790000001},
		lookupJSON{Digest: lookupsDigest, Word: "Haus", Selection: "Haus", ContextBefore: "Berlin liegt weit entfernt. Das", ContextAfter: "am See gefällt mir.", LookedUpAt: 1790000002},
	))
	require.Equal(t, http.StatusOK, status, body)
	s.resolve(t)
	placeWholeUnit(t, s.store, s.alice.ID, s.aliceDevice, s.runID, s.book.ID)

	page := getAs(t, s.h, bookDetailURL(s.book.ID)+"?upcoming=1", s.aliceCookies)
	require.Equal(t, http.StatusOK, page.Code)
	haus := wordRow(page.Body.String(), "haus")
	assert.Contains(t, haus, "data-upcoming>coming up")
	assert.Contains(t, haus, "data-looked-up>looked up 2×</small>")
	assert.Contains(t, haus, "data-met>met 2×</small>")
}
