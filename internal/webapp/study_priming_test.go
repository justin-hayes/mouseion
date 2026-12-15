package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// recordingPrimerService is the fixture Study service with its
// Primer-preparation seam recorded, so a handler test asserts what starting a
// session asks for without a database or River.
type recordingPrimerService struct {
	fixtures.Study
	spans []int
	err   error
}

func (s *recordingPrimerService) EnqueuePrimerPreparation(_ context.Context, _, _ string, span int) error {
	s.spans = append(s.spans, span)
	return s.err
}

// newRecordingPrimerService is the fixture Study service with its
// Primer-preparation seam recorded.
func newRecordingPrimerService(store *fixtures.Store) *recordingPrimerService {
	recorder := &recordingPrimerService{}
	recorder.Store = store
	return recorder
}

// startPrimingSessionAs posts a span choice and returns the session ID the start
// redirect names.
func startPrimingSessionAs(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf, span string) string {
	t.Helper()
	response := readingTestRequest(t, h, "/study/priming/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {span},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	require.Contains(t, parsed.Path, "/study/checklist/coming-up/session")
	sessionID := parsed.Query().Get(studyPrimerSessionParam)
	require.NotEmpty(t, sessionID)
	return sessionID
}

// primingFixtureStore is a German fixture learner with the browser's Priming
// seed: twelve ready Primer words in a seeded span.
func primingFixtureStore(t *testing.T) *fixtures.Store {
	t.Helper()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
	return store
}

// TestStudyPrimingPageOffersTheThreeSpansWithTheDefaultChosen holds the span
// choice: three spans labelled by approximate pages, the default preselected,
// and the source Book with the default span's word count (ADR 0190 §2, §9).
func TestStudyPrimingPageOffersTheThreeSpansWithTheDefaultChosen(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/de/study/priming", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-priming-heading"`)
	assert.Contains(t, page, `id="study-priming-source"`)
	assert.Contains(t, page, `id="study-priming-words">12 Primer words in the default span.`)
	assert.Equal(t, 3, strings.Count(page, `name="span"`), "three spans are offered")
	assert.Contains(t, page, `value="2500"`)
	assert.Contains(t, page, "About 10 pages")
	assert.Regexp(t, `value="6000"[^>]*checked`, page, "the default span is preselected")
	assert.Contains(t, page, `value="15000"`)
	assert.Contains(t, page, "About 60 pages")
	assert.Contains(t, page, "Start priming")
}

// TestStudyPrimingPageSaysNothingToPrime holds a language with no source Book:
// the page says there is nothing to prime and offers no span (ADR 0190 §9).
func TestStudyPrimingPageSaysNothingToPrime(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), nil)

	response := getAs(t, h, "/de/study/priming", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, "Nothing to prime")
	assert.NotContains(t, page, `action="/study/priming/start"`)
	assert.NotContains(t, page, `name="span"`)
}

// TestStudyPrimingPageOffersTheSpansWhenTheDefaultSpanIsEmpty holds that a
// source Book always offers the spans, even when the default span holds no
// Primer word yet: a longer span may hold some, and the session says when none
// is ready (ADR 0190 §2-§3, §9).
func TestStudyPrimingPageOffersTheSpansWhenTheDefaultSpanIsEmpty(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", fixtures.BookID, nil)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/de/study/priming", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.NotContains(t, page, "Nothing to prime")
	assert.Contains(t, page, `id="study-priming-words">0 Primer words in the default span.`)
	assert.Equal(t, 3, strings.Count(page, `name="span"`))
	assert.Contains(t, page, `action="/study/priming/start"`)
}

// TestStudyPageLinksToPrimingForAcquiringAndMaintainingLanguages holds the entry
// point: an Acquiring or Maintaining language links to Priming with the source
// Book and the default span's Primer word count (ADR 0190 §4, §9).
func TestStudyPageLinksToPrimingForAcquiringAndMaintainingLanguages(t *testing.T) {
	t.Parallel()
	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining} {
		t.Run(string(status), func(t *testing.T) {
			t.Parallel()
			store := primingFixtureStore(t)
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

			page := getAs(t, h, "/de/study", cookies).Body.String()
			assert.Contains(t, page, `id="study-priming-link"`)
			assert.Contains(t, page, `href="/de/study/priming"`)
			assert.Contains(t, page, "Prime for upcoming reading")
			assert.Contains(t, page, `id="study-priming-source"`)
			assert.Contains(t, page, `id="study-priming-words">12 words to prime`)
		})
	}
}

// TestStudyPageLinksToPrimingWhenTheDefaultSpanIsEmpty holds that a source Book
// with no word in the default span still shows the links, with a zero count: a
// longer span may hold some, and a session says when none is ready (ADR 0190
// §2-§3, §9).
func TestStudyPageLinksToPrimingWhenTheDefaultSpanIsEmpty(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", fixtures.BookID, nil)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	page := getAs(t, h, "/de/study", cookies).Body.String()

	require.Contains(t, page, `id="study-priming-link"`, "a source Book keeps the link")
	require.Contains(t, page, `id="study-priming-words">0 words to prime`)
	require.Contains(t, page, `id="study-done-priming"`, "a Done Today still links to Priming")
}

// TestDoneTodayLinksToPrimingAndOffersNoPrimerBatch holds ADR 0190 §1 and §9:
// Today no longer shows a Primer batch offer, and a Done Today links quietly to
// Priming.
func TestDoneTodayLinksToPrimingAndOffersNoPrimerBatch(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.NotContains(t, page, `id="study-primer-batch-heading"`, "Today offers no Primer batch")
	assert.NotContains(t, page, `id="study-primer-offer"`)
	assert.NotContains(t, page, `action="/study/primer/batches/take"`)
	assert.Contains(t, page, `id="study-finished"`)
	assert.Contains(t, page, `id="study-done-priming"`)
	assert.Contains(t, page, `href="/de/study/priming"`)
	assert.Contains(t, page, `>Priming</a>`)
	assert.Contains(t, page, "Prime for upcoming reading")
}

// TestStudyPageLeavesPrimingOutWhenItCannotBeOffered holds the remaining gates:
// a Paused language and a language with no source Book link to none (ADR 0190
// §4, §9).
func TestStudyPageLeavesPrimingOutWhenItCannotBeOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status         domain.StudyStatus
		seedPrimerSpan bool
	}{
		"Paused":         {status: domain.StudyStatusPaused, seedPrimerSpan: true},
		"no source Book": {status: domain.StudyStatusAcquiring},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore()
			if tc.seedPrimerSpan {
				require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
			}
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", tc.status, time.Now()))
			h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

			page := getAs(t, h, "/de/study", cookies).Body.String()
			assert.NotContains(t, page, `id="study-priming-link"`)
		})
	}
}

// Starting a session with a longer span asks Study to prepare the rest of its
// words; the default span asks for nothing, since the lane keeps it prepared
// (ADR 0190 §8).
func TestStudyPrimingStartQueuesOnlyALongerSpan(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	recorder := newRecordingPrimerService(store)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Study = recorder })

	startPrimingSessionAs(t, h, cookies, csrf, "6000")
	assert.Empty(t, recorder.spans, "the default span is the lane's standing span")

	startPrimingSessionAs(t, h, cookies, csrf, "15000")
	assert.Equal(t, []int{domain.PrimerSpanLong}, recorder.spans, "the longer span queues its words")
}

// A failure to queue a longer span's preparation fails the request, as the other
// Study enqueues do; the session's ledger row stays for a fresh session to
// replace.
func TestStudyPrimingStartReportsAnEnqueueFailure(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	recorder := newRecordingPrimerService(store)
	recorder.err = errors.New("river unavailable")
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Study = recorder })

	response := readingTestRequest(t, h, "/study/priming/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"15000"},
	}, cookies)

	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

// TestTodayLeavesAPreScreenedWordOutOfNewWords holds that a word answered
// Already known on a Coming-up Checklist page is not introduced as new: the
// batch that selects it drops it, and the new-word count leaves it out
// (ADR 0190 §5, ADR 0191 §4).
func TestTodayLeavesAPreScreenedWordOutOfNewWords(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	preScreened := domain.WordItem("de", "tisch", "NOUN", "")
	ordinary := domain.WordItem("de", "stuhl", "NOUN", "")
	readyFixtureWord(t, store, preScreened)
	readyFixtureWord(t, store, ordinary)
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: preScreened})
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: ordinary})

	material, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var materialID string
	for _, item := range material {
		if item.StudyItem == preScreened {
			materialID = item.ID
		}
	}
	require.NotEmpty(t, materialID)
	now := time.Now()
	session, err := store.StartStudyPrimerSession(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault, now,
		[]domain.StudyBatchItem{{StudyItem: preScreened, MaterialID: materialID}})
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	_, err = store.RecordStudyPrimerChecklistPage(t.Context(), fixtures.OwnerID, "de", session.ID,
		domain.StudyPrimerChecklistAnswer{Cards: []string{cards[0].ID}, AnsweredAt: now})
	require.NoError(t, err)

	batch, err := h.nextStudyBatch(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, fixtures.OwnerID, "de", nil, now)
	require.NoError(t, err)
	require.Len(t, batch, 1)
	assert.Equal(t, ordinary, batch[0].StudyItem, "the Pre-screened word is never introduced as new")

	counts, idioms, err := h.newWordMaterialCounts(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, fixtures.OwnerID, "de", nil)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyMaterialCounts{Ready: 1}, counts, "the count leaves the Pre-screened word out")
	assert.Equal(t, domain.StudyMaterialCounts{}, idioms)
}

// A Coming-up session's Checklist page lists every qualifying word, ready or
// not; a Not-yet card whose material is still being prepared waits at the card
// step with the being-prepared count, then takes its material when first
// served and keeps it across reloads (ADR 0191 §2, §6).
func TestStudyPrimingSessionWaitsForUnreadyCardThenTakesItsMaterial(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	signals, err := store.StudyPrimerSignals(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	kamin := domain.WordItem("de", "kamin", "NOUN", "")
	signals.Words[kamin] = domain.StudyPrimerSignal{Count: 2, First: 12}
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", signals.Source.BookID, signals.Words)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, nil)

	sessionID := startPrimingSessionAs(t, h, cookies, csrf, "6000")
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	checklist := getAs(t, h, sessionPath, cookies).Body.String()
	values := screeningFormWords(t, checklist)
	require.Len(t, values, 13, "the unready word is on the session's Checklist page too")
	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
		"word": values, "not_yet": {values[12]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)

	waiting := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, waiting, `id="study-checklist-coming-up-preparing"`)
	assert.Contains(t, waiting, "1 being prepared")
	assert.NotContains(t, waiting, `id="study-primer-headword"`, "only waiting cards remain: no card is shown")
	assert.NotContains(t, waiting, `id="study-checklist-coming-up-done"`)

	readyFixtureWord(t, store, kamin)
	served := getAs(t, h, sessionPath, cookies).Body.String()
	assert.NotContains(t, served, `id="study-checklist-coming-up-preparing"`, "no card waits once material is ready")
	assert.Contains(t, served, `id="study-primer-headword"`)
	assert.Contains(t, served, "Word 1 of 1")
	assert.Contains(t, served, "the meaning", "the card shows the taken material's Gloss")
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	var taken string
	for _, card := range cards {
		if card.StudyItem == kamin {
			taken = card.MaterialID
		}
	}
	require.NotEmpty(t, taken, "serving the card records its material on the row")

	reload := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, reload, "the meaning", "a reload keeps the taken material")
	cards, err = store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	for _, card := range cards {
		if card.StudyItem == kamin {
			assert.Equal(t, taken, card.MaterialID, "a reload keeps the recorded material")
		}
	}
}
