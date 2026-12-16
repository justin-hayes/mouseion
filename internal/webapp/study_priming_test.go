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

// startComingUpSessionAs posts a span choice to the Coming-up start endpoint
// and returns the session ID the start redirect names.
func startComingUpSessionAs(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf, span string) string {
	t.Helper()
	response := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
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

// Today no longer offers a Primer batch and redirects to the overview when
// nothing is left; its Study details page carries one Checklist link instead
// of the old duplicate Priming links (ADR 0190 §1, ADR 0191 §7, ADR 0195 §1).
func TestDoneTodayRedirectsAndOffersNoPrimerBatch(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	done := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusSeeOther, done.Code)
	assert.Equal(t, "/study", done.Header().Get("Location"))

	page := getAs(t, h, "/de/study/details", cookies).Body.String()
	assert.NotContains(t, page, `id="study-primer-batch-heading"`, "Today offers no Primer batch")
	assert.NotContains(t, page, `id="study-primer-offer"`)
	assert.NotContains(t, page, `action="/study/primer/batches/take"`)
	assert.Equal(t, 1, strings.Count(page, `class="study-overview__checklist"`), "one Checklist link on details")
	assert.Contains(t, page, `href="/de/study/checklist"`)
	assert.Contains(t, page, `id="study-checklist-link-most-common"`)
	assert.NotContains(t, page, `id="study-checklist-link-coming-up"`)
	assert.NotContains(t, page, "coming up")
	assert.NotContains(t, page, `id="study-done-priming"`)
	assert.NotContains(t, page, `id="study-priming-link"`)
	assert.NotContains(t, page, `href="/de/study/priming"`)
	assert.NotContains(t, page, "Prime for upcoming reading")
}

// Starting a session with a longer span asks Study to prepare the rest of its
// words; the default span asks for nothing, since the lane keeps it prepared
// (ADR 0190 §8).
func TestStudyPrimingStartQueuesOnlyALongerSpan(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	recorder := newRecordingPrimerService(store)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Study = recorder })

	startComingUpSessionAs(t, h, cookies, csrf, "6000")
	assert.Empty(t, recorder.spans, "the default span is the lane's standing span")

	startComingUpSessionAs(t, h, cookies, csrf, "15000")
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

	response := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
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
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", fixtures.BookID, map[domain.StudyItem]domain.StudyPrimerSignal{
		preScreened: {Count: domain.UpcomingMinCount},
	})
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

	plan, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	var newWords []domain.StudyItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			newWords = append(newWords, item.Item)
		}
	}
	require.Len(t, newWords, 1)
	assert.Equal(t, ordinary, newWords[0], "the Pre-screened word is never introduced as new")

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

	sessionID := startComingUpSessionAs(t, h, cookies, csrf, "6000")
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

// A waiting card becomes served once preparation makes its material ready even
// when the current span has no signals left (ADR 0191 §6).
func TestStudyPrimingSessionServesReadyMaterialWithEmptySpanSignals(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	signals, err := store.StudyPrimerSignals(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	kamin := domain.WordItem("de", "kamin", "NOUN", "")
	signals.Words[kamin] = domain.StudyPrimerSignal{Count: 2, First: 12}
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", signals.Source.BookID, signals.Words)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, nil)

	sessionID := startComingUpSessionAs(t, h, cookies, csrf, "6000")
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
	require.Len(t, values, 13)
	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
		"word": values, "not_yet": {values[12]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)
	waiting := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, waiting, "1 being prepared")
	assert.NotContains(t, waiting, `id="study-primer-headword"`)

	readyFixtureWord(t, store, kamin)
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", "", nil)
	served := getAs(t, h, sessionPath, cookies).Body.String()
	assert.NotContains(t, served, `id="study-checklist-coming-up-preparing"`, "no card is waiting")
	assert.Contains(t, served, `id="study-primer-headword"`, "a ready card is served with no span signals")
	assert.Contains(t, served, "the meaning", "the card shows the ready material's Gloss")
}
