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
	h := New(Services{Clock: time.Now, Auth: authService, WebAuth: webauth.New(authService, webauth.PublicAddress{}, time.Hour), Store: storeDependencies(store), Analysis: fixtures.Analysis{}, SessionLifetime: time.Hour})
	cookies, _ := loginCookies(t, h, username, username+"-password")
	return h, cookies
}

func createUpcomingAccount(t *testing.T, ctx context.Context, store *persistence.PostgresStore, username string) domain.User {
	t.Helper()
	return createAccount(t, ctx, store, username, username+"-password")
}

func TestVocabularyUpcomingFilterOrdersAndMarksRows(t *testing.T) {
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
	list := vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}})

	t.Run("filter off leaves the default order and marks", func(t *testing.T) {
		defaultPage := perform(t, h, http.MethodGet, list, nil, cookies)
		require.Equal(t, http.StatusOK, defaultPage.Code)
		defaultBody := defaultPage.Body.String()
		require.Contains(t, defaultBody, ">Coming up</a>", "a Started Book with a completed analysis offers the Coming up filter")
		require.NotContains(t, defaultBody, `data-upcoming`, "filter off shows no coming up mark")
		require.NotEmpty(t, wordRow(defaultBody, "beta"))
		// Default Browse order: beta has two Book occurrences, alphabetically first
		// among the singletons.
		require.Less(t, strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "beta", ""))), strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "alpha", ""))))
		require.Less(t, strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "alpha", ""))), strings.Index(defaultBody, browseRowElementID(browseRowKey("NOUN", "zeta", ""))))
	})

	t.Run("filter on orders by count then first occurrence and marks each row", func(t *testing.T) {
		page := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
		require.Equal(t, http.StatusOK, page.Code)
		body := page.Body.String()
		require.Contains(t, body, "3 words in your German books · coming up")
		require.Contains(t, body, ">Coming up</a>")
		require.Contains(t, body, `aria-current="true"`)
		require.Contains(t, body, `autofocus`, "the filtered results heading is focused")
		require.Contains(t, body, "from_upcoming=1", "the Concordance origin carries Coming up")
		// Upcoming count first (beta 2), then earliest first occurrence, which puts
		// zeta before alpha despite alpha's earlier lemma order and equal count.
		betaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "beta", "")))
		zetaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "zeta", "")))
		alphaAt := strings.Index(body, browseRowElementID(browseRowKey("NOUN", "alpha", "")))
		require.NotEqual(t, -1, betaAt)
		require.NotEqual(t, -1, zetaAt)
		require.NotEqual(t, -1, alphaAt)
		require.Less(t, betaAt, zetaAt)
		require.Less(t, zetaAt, alphaAt)
		require.Contains(t, wordRow(body, "beta"), `<small data-upcoming>coming up 2×</small>`)
		require.Contains(t, wordRow(body, "zeta"), `<small data-upcoming>coming up 1×</small>`)
		require.Contains(t, wordRow(body, "alpha"), `<small data-upcoming>coming up 1×</small>`)
	})

	t.Run("prefix combines with the filter", func(t *testing.T) {
		prefixed := perform(t, h, http.MethodGet, list+"&upcoming=1&q=z", nil, cookies)
		require.Equal(t, http.StatusOK, prefixed.Code)
		require.Contains(t, prefixed.Body.String(), "1 word in your German books · coming up · starting with “z”")
		require.Contains(t, wordRow(prefixed.Body.String(), "zeta"), "data-upcoming")
		require.Empty(t, wordRow(prefixed.Body.String(), "alpha"))
	})
}

func TestVocabularyUpcomingEligibilityDuringReanalysis(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "upcoming-reanalysis")
	h, cookies := newUpcomingWebapp(t, store, "upcoming-reanalysis")

	for _, tc := range []struct {
		name  string
		state string
	}{
		{name: "queued", state: ""},
		{name: "running", state: "running"},
		{name: "failed", state: "failed"},
	} {
		t.Run("a newer "+tc.name+" run leaves the completed analysis in effect", func(t *testing.T) {
			book := seedWordList(t, ctx, store, owner.ID, "upcoming-reanalysis-"+tc.name, "Upcoming reanalysis "+tc.name,
				testutil.CorpusWord{Lemma: "reanalyse", UPOS: "NOUN"})
			book.start(t, ctx, store, owner.ID)
			runID := seedNewerAnalysisRun(t, ctx, store, owner.ID, book.source)
			if tc.state != "" {
				setNewerRunState(t, ctx, store, owner.ID, runID, tc.state)
			}
			list := vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}})
			page := perform(t, h, http.MethodGet, list, nil, cookies)
			require.Equal(t, http.StatusOK, page.Code)
			require.Contains(t, page.Body.String(), ">Coming up</a>", "the Coming up filter remains during a newer "+tc.name+" run")
			filtered := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
			require.Equal(t, http.StatusOK, filtered.Code)
			require.Contains(t, filtered.Body.String(), "1 word in your German books · coming up")
			require.Contains(t, wordRow(filtered.Body.String(), "reanalyse"), `<small data-upcoming>coming up 1×</small>`)
		})
	}
}

// TestVocabularyComingUpEligibility holds the shared Coming up offer rule over
// Vocabulary: only a Started Book with a current completed analysis offers the
// filter, while To Read, On hold, Read and unanalyzed Books do not (ADR 0208
// §2).
func TestVocabularyComingUpEligibility(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openWebappIntegrationStore(t, ctx)
	owner := createUpcomingAccount(t, ctx, store, "vocabulary-upcoming-eligibility")
	h, cookies := newVocabularyWebapp(t, store, "vocabulary-upcoming-eligibility")

	started := seedWordList(t, ctx, store, owner.ID, "vocab-upcoming-started", "Vocabulary upcoming started",
		testutil.CorpusWord{Lemma: "gehen", UPOS: "NOUN"})
	started.start(t, ctx, store, owner.ID)
	toRead := seedWordList(t, ctx, store, owner.ID, "vocab-upcoming-toread", "Vocabulary upcoming to read",
		testutil.CorpusWord{Lemma: "lesen", UPOS: "NOUN"})
	onHold := seedWordList(t, ctx, store, owner.ID, "vocab-upcoming-onhold", "Vocabulary upcoming on hold",
		testutil.CorpusWord{Lemma: "stehen", UPOS: "NOUN"})
	onHold.recordStatus(t, ctx, store, owner.ID, domain.BookStatusAbandoned)
	read := seedWordList(t, ctx, store, owner.ID, "vocab-upcoming-read", "Vocabulary upcoming read",
		testutil.CorpusWord{Lemma: "schreiben", UPOS: "NOUN"})
	read.recordStatus(t, ctx, store, owner.ID, domain.BookStatusComplete)
	noAnalysis := seedWordList(t, ctx, store, owner.ID, "vocab-upcoming-noanalysis", "Vocabulary upcoming no analysis",
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN"})
	_, err := store.Pool().Exec(ctx, `DELETE FROM book_current_analyses WHERE owner_id=$1 AND book_id=$2`, owner.ID, noAnalysis.book.ID)
	require.NoError(t, err)

	for _, tc := range []struct {
		name    string
		book    *seededWordList
		offered bool
	}{
		{name: "Started analyzed", book: started, offered: true},
		{name: "To Read", book: toRead},
		{name: "On hold", book: onHold},
		{name: "Read", book: read},
		{name: "no analysis", book: noAnalysis},
	} {
		t.Run(tc.name, func(t *testing.T) {
			list := vocabularyURL("de", vocabularyAddress{Books: []string{tc.book.book.ID}})
			page := perform(t, h, http.MethodGet, list, nil, cookies)
			require.Equal(t, http.StatusOK, page.Code)
			body := page.Body.String()
			filtered := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
			if tc.offered {
				require.Contains(t, body, ">Coming up</a>")
				require.Contains(t, body, "&amp;upcoming=1", "the filter link keeps the selected Book")
				require.Equal(t, http.StatusOK, filtered.Code)
				require.Contains(t, filtered.Body.String(), "1 word in your German books · coming up")
				return
			}
			require.NotContains(t, body, ">Coming up</a>", "an ineligible Book offers no Coming up filter")
			require.Equal(t, http.StatusBadRequest, filtered.Code)
			require.Contains(t, filtered.Body.String(), "The Coming up view is not available")
			require.Contains(t, filtered.Body.String(), `href="`+list+`"`, "the recovery link keeps the selected Book")
			require.NotContains(t, filtered.Body.String(), "data-book-word")
		})
	}
}

func TestVocabularyUpcomingRevisionTracksReadingPositionAnchor(t *testing.T) {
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
	list := vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}})

	initial := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, initial.Code)
	revMatch := regexp.MustCompile(`from_rev=([0-9a-f]+)`).FindStringSubmatch(initial.Body.String())
	require.Len(t, revMatch, 2)
	oldRev := revMatch[1]
	withRev := perform(t, h, http.MethodGet, list+"&upcoming=1&rev="+oldRev, nil, cookies)
	require.Equal(t, http.StatusOK, withRev.Code)
	plainBefore := perform(t, h, http.MethodGet, list, nil, cookies)
	require.Equal(t, http.StatusOK, plainBefore.Code)
	plainRevMatch := regexp.MustCompile(`from_rev=([0-9a-f]+)`).FindStringSubmatch(plainBefore.Body.String())
	require.Len(t, plainRevMatch, 2)
	plainRev := plainRevMatch[1]

	book.anchorAt(t, ctx, store, owner.ID, 2, time.Now().UTC())
	// The Upcoming text now starts at the second beta sentence, dropping zeta
	// and the first beta.
	fresh := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
	require.Equal(t, http.StatusOK, fresh.Code)
	assert.Contains(t, fresh.Body.String(), "2 words in your German books · coming up")
	assert.Empty(t, wordRow(fresh.Body.String(), "zeta"))
	assert.Contains(t, wordRow(fresh.Body.String(), "beta"), "<small data-upcoming>coming up 1×</small>")
	assert.Contains(t, wordRow(fresh.Body.String(), "alpha"), "<small data-upcoming>coming up 1×</small>")

	stale := perform(t, h, http.MethodGet, list+"&upcoming=1&rev="+oldRev, nil, cookies)
	assert.Equal(t, http.StatusConflict, stale.Code)
	assert.Contains(t, stale.Body.String(), "Current evidence changed")
	assert.Contains(t, stale.Body.String(), "Refresh words")
	refreshMatch := regexp.MustCompile(`class="button" href="([^"]+)">Refresh words`).FindStringSubmatch(stale.Body.String())
	require.Len(t, refreshMatch, 2)
	refresh, err := url.Parse(html.UnescapeString(refreshMatch[1]))
	require.NoError(t, err)
	assert.Equal(t, "1", refresh.Query().Get("upcoming"), "Refresh words keeps the Coming up filter")
	assert.Empty(t, refresh.Query().Get("rev"))

	// When Coming up is off, the Reading position anchor does not change rev.
	plain := perform(t, h, http.MethodGet, list+"&rev="+plainRev, nil, cookies)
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
	concordanceHref := browseOrigin{BookID: book.book.ID, Upcoming: true}.Apply(vocabularyConcordanceURL("de", "beta", "NOUN"))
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
	require.Equal(t, http.StatusSeeOther, returned.Code, "the retired Book word-list address moves to Vocabulary")
	assert.Equal(t, vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}, Upcoming: true}), returned.Header().Get("Location"))
	list := perform(t, h, http.MethodGet, returned.Header().Get("Location"), nil, cookies)
	require.Equal(t, http.StatusOK, list.Code)
	assert.Contains(t, list.Body.String(), "3 words in your German books · coming up")
	assert.Regexp(t, `class="corpus-form"[^>]*aria-current="true"[^>]*>Coming up</a>`, list.Body.String())

	malformed, err := url.Parse(strings.Replace(concordanceHref, "from_upcoming=1", "from_upcoming=0", 1))
	require.NoError(t, err)
	duplicateSame, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	duplicateSameQuery := duplicateSame.Query()
	duplicateSameQuery.Add(originKeyUpcoming, "1")
	duplicateSame.RawQuery = duplicateSameQuery.Encode()
	duplicateConflicting, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	duplicateConflictingQuery := duplicateConflicting.Query()
	duplicateConflictingQuery.Add(originKeyUpcoming, "0")
	duplicateConflicting.RawQuery = duplicateConflictingQuery.Encode()
	partial, err := url.Parse(concordanceHref)
	require.NoError(t, err)
	partialQuery := partial.Query()
	partialQuery.Del(originKeyBook)
	partial.RawQuery = partialQuery.Encode()
	for _, tc := range []struct {
		name string
		url  string
	}{
		{name: "malformed upcoming", url: malformed.String()},
		{name: "repeated same upcoming", url: duplicateSame.String()},
		{name: "repeated conflicting upcoming", url: duplicateConflicting.String()},
		{name: "partial origin", url: partial.String()},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := perform(t, h, http.MethodGet, tc.url, nil, cookies)
			require.Equal(t, http.StatusOK, response.Code)
			require.NotContains(t, response.Body.String(), "Back to book vocabulary")
		})
	}
}

func TestVocabularyUpcomingCountAgreesWithStudyNewWordReason(t *testing.T) {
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
	list := vocabularyURL("de", vocabularyAddress{Books: []string{book.book.ID}})
	page := perform(t, h, http.MethodGet, list+"&upcoming=1", nil, cookies)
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

func TestVocabularyUpcomingKeepsLookedUpAndMetMarks(t *testing.T) {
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

	page := getAs(t, s.h, vocabularyBookWordsURL(s.book.ID, url.Values{"upcoming": {"1"}}), s.aliceCookies)
	require.Equal(t, http.StatusOK, page.Code)
	haus := wordRow(page.Body.String(), "haus")
	assert.Contains(t, haus, "data-upcoming>coming up")
	assert.Contains(t, haus, "data-looked-up>looked up 2×</small>")
	assert.Contains(t, haus, "data-met>met 2×</small>")
}
