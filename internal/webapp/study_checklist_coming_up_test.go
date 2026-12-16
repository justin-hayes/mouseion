package webapp

import (
	"bytes"
	"context"
	"errors"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checklistFixtureSession is a signed-in learner whose German fixture store has
// both Checklist sources seeded.
func checklistFixtureSession(t *testing.T, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	if configure == nil {
		configure = func(services *Services) { services.Dictionary = fixtures.Dictionary{} }
	}
	return fixtureSessionWithStore(t, store, configure)
}

// seedDirectComingUpSession records a session directly on the fixture store,
// so a failing read wrapper can be installed before the session GET.
func seedDirectComingUpSession(t *testing.T, store *fixtures.Store) string {
	t.Helper()
	material, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	signals, err := store.StudyPrimerSignals(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	words := make([]domain.StudyBatchItem, 0, len(material))
	for _, item := range material {
		if item.State == domain.StudyMaterialReady && signals.Words[item.StudyItem].Count >= domain.UpcomingMinCount {
			words = append(words, domain.StudyBatchItem{StudyItem: item.StudyItem, MaterialID: item.ID})
		}
	}
	require.NotEmpty(t, words)
	batch, err := store.StartStudyPrimerSession(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault, time.Now(), words)
	require.NoError(t, err)
	return batch.ID
}

// startComingUpSession starts a session through the Coming-up start endpoint
// and returns its ID from the canonical session redirect.
func startComingUpSession(t *testing.T, h http.Handler, cookies []*http.Cookie, csrf string) string {
	t.Helper()
	response := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"6000"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	parsed, err := url.Parse(response.Header().Get("Location"))
	require.NoError(t, err)
	require.Equal(t, "/de/study/checklist/coming-up/session", parsed.Path)
	sessionID := parsed.Query().Get(studyPrimerSessionParam)
	require.NotEmpty(t, sessionID)
	return sessionID
}

// TestStudyChecklistComingUpPageShowsPickerAndLandingSection holds the
// Coming-up picker on the landing page and its own page: source Book, three
// spans with one qualifying count each (ready or not), the default
// preselected, and Start while any span holds a word (ADR 0191 §2, §9).
func TestStudyChecklistComingUpPageShowsPickerAndLandingSection(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := checklistFixtureSession(t, nil)

	for _, path := range []string{"/de/study/checklist", "/de/study/checklist/coming-up"} {
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusOK, response.Code, path)
		page := response.Body.String()
		assert.Contains(t, page, `id="study-checklist-coming-up-heading">Coming up`)
		assert.Contains(t, page, `id="study-checklist-coming-up-book">From <em lang="de">Der lange Weg nach Hause</em>`)
		assert.Equal(t, 3, strings.Count(page, `name="span"`), "three spans are offered")
		assert.Contains(t, page, `value="2500"`)
		assert.Contains(t, page, "About 10 pages")
		assert.Regexp(t, `value="6000"[^>]*checked`, page, "the default span is preselected")
		assert.Contains(t, page, `value="15000"`)
		assert.Contains(t, page, "About 60 pages")
		assert.Equal(t, 3, strings.Count(page, `>12 words<`), "one qualifying word count per span, ready or not")
		assert.Contains(t, page, `action="/study/checklist/coming-up/start"`)
		assert.Contains(t, page, `id="study-checklist-coming-up-start"`)
	}

	unprefixed := getAs(t, h, "/study/checklist/coming-up", cookies)
	require.Equal(t, http.StatusSeeOther, unprefixed.Code)
	assert.Equal(t, "/de/study/checklist/coming-up", unprefixed.Header().Get("Location"))
}

// TestStudyChecklistComingUpPageWithoutSourceBookSaysSo holds a language with
// no Primer source Book: the section says so and offers no Start.
func TestStudyChecklistComingUpPageWithoutSourceBookSaysSo(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(string) bool { return true }
	})

	for _, path := range []string{"/de/study/checklist", "/de/study/checklist/coming-up"} {
		response := getAs(t, h, path, cookies)
		require.Equal(t, http.StatusOK, response.Code, path)
		page := response.Body.String()
		assert.Contains(t, page, `id="study-checklist-coming-up-empty"`)
		assert.NotContains(t, page, `id="study-checklist-coming-up-start"`)
		assert.NotContains(t, page, `action="/study/checklist/coming-up/start"`)
	}
}

// TestStudyChecklistComingUpHasWordsHoldsTheStartGate holds that Start is
// offered when any span holds a word, even when the default span is empty, and
// hidden only when every span is empty.
func TestStudyChecklistComingUpHasWordsHoldsTheStartGate(t *testing.T) {
	t.Parallel()
	assert.False(t, studyChecklistComingUpHasWords(nil))
	assert.False(t, studyChecklistComingUpHasWords(&studyChecklistComingUpPicker{}))
	assert.False(t, studyChecklistComingUpHasWords(&studyChecklistComingUpPicker{Spans: []studyChecklistSpanView{{Words: 0}, {Words: 0}, {Words: 0}}}))
	assert.True(t, studyChecklistComingUpHasWords(&studyChecklistComingUpPicker{Spans: []studyChecklistSpanView{{Words: 0}, {Words: 2}, {Words: 0}}}),
		"a longer span holding words keeps Start even when the default span is empty")
}

// checklistSpanSignalsStore returns no signals for one span while delegating
// every other read and write to the fixture store.
type checklistSpanSignalsStore struct {
	StudyStore
	emptySpan int
}

func (s checklistSpanSignalsStore) StudyPrimerSignals(ctx context.Context, owner, language string, span int) (domain.StudyPrimerSignals, error) {
	if span == s.emptySpan {
		signals, err := s.StudyStore.StudyPrimerSignals(ctx, owner, language, span)
		return domain.StudyPrimerSignals{Source: signals.Source, Words: nil}, err
	}
	return s.StudyStore.StudyPrimerSignals(ctx, owner, language, span)
}

// TestStudyChecklistComingUpStartRefusesAnEmptySpan holds that choosing a span
// with no qualifying word records nothing: no session, card or preparation
// queue, and the Coming-up picker comes back with a notice; a span with words
// still starts (ADR 0191 §2).
func TestStudyChecklistComingUpStartRefusesAnEmptySpan(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	recorder := newRecordingPrimerService(store)
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Study = recorder
		services.Store.Study = checklistSpanSignalsStore{StudyStore: services.Store.Study, emptySpan: domain.PrimerSpanShort}
	})

	empty := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"2500"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, empty.Code)
	assert.Equal(t, studyChecklistComingUpPath("de")+"?notice="+studyChecklistNoWordsNotice, empty.Header().Get("Location"))
	assert.Empty(t, recorder.spans, "an empty span queues no preparation")
	records, err := store.ListStudyPrimerCardRecords(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, records, "an empty span records no session or cards")

	notice := getAs(t, h, empty.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, notice.Code)
	assert.Contains(t, notice.Body.String(), `id="study-checklist-coming-up-notice"`)
	assert.Contains(t, notice.Body.String(), "That span has no qualifying words. Choose another span.")

	started := startComingUpSession(t, h, cookies, csrf)
	batch, err := store.StudyPrimerSession(t.Context(), fixtures.OwnerID, "de", started)
	require.NoError(t, err)
	assert.Equal(t, domain.PrimerSpanDefault, batch.Span, "a nonempty span still starts")
}

// TestStudyChecklistComingUpPageWhenNoSourceBookHasNoWords covers a source Book
// with no qualifying Primer word in any span: it says so and offers no Start.
func TestStudyChecklistComingUpPageWhenNoSourceBookHasNoWords(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", fixtures.BookID, nil)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	response := getAs(t, h, "/de/study/checklist/coming-up", cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-coming-up-no-words"`)
	assert.NotContains(t, page, `id="study-checklist-coming-up-start"`)
}

// TestStudyChecklistComingUpOfferedGates holds a language that does not offer
// Coming up: Paused or Study unavailable goes to Study.
func TestStudyChecklistComingUpOfferedGates(t *testing.T) {
	t.Parallel()
	for name, configure := range map[string]func(*fixtures.Store, *Services){
		"Paused": func(store *fixtures.Store, _ *Services) {
			require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusPaused, time.Now()))
		},
		"Study unavailable": func(_ *fixtures.Store, services *Services) {
			services.StudyAvailable = func(string) bool { return false }
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			store := fixtures.NewStore()
			require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
			h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) {
				configure(store, services)
			})
			response := getAs(t, h, "/de/study/checklist/coming-up", cookies)
			require.Equal(t, http.StatusSeeOther, response.Code)
			assert.Equal(t, "/de/study", response.Header().Get("Location"))

			start := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
				"csrf_token": {csrf}, "language": {"de"}, "span": {"6000"},
			}, cookies)
			if name == "Study unavailable" {
				assert.Equal(t, http.StatusNotFound, start.Code, "studyForm refuses an unserved language")
				return
			}
			require.Equal(t, http.StatusSeeOther, start.Code)
			assert.Equal(t, "/de/study", start.Header().Get("Location"))

			confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
				"csrf_token": {csrf}, "language": {"de"}, "session": {"session-1"}, "word": {"card-1"},
			}, cookies)
			require.Equal(t, http.StatusSeeOther, confirm.Code)
			assert.Equal(t, "/de/study", confirm.Header().Get("Location"))
		})
	}
}

// TestStudyChecklistSourceRefusalPath holds where a source refusal goes.
func TestStudyChecklistSourceRefusalPath(t *testing.T) {
	t.Parallel()
	assert.Equal(t, "/de/study/checklist", studyChecklistSourceRefusalPath("de", domain.StudyChecklistSources{ComingUp: true}))
	assert.Equal(t, "/de/study/checklist", studyChecklistSourceRefusalPath("de", domain.StudyChecklistSources{MostCommon: true}))
	assert.Equal(t, "/de/study", studyChecklistSourceRefusalPath("de", domain.StudyChecklistSources{}))
}

// TestStudyChecklistComingUpPageReadFailures holds a dedicated Coming-up page's
// read failures: progress and signal reads fail the page with 500.
func TestStudyChecklistComingUpPageReadFailures(t *testing.T) {
	t.Parallel()
	for name, wrap := range map[string]func(StudyStore) StudyStore{
		"progress": func(store StudyStore) StudyStore { return screeningProgressFailure{StudyStore: store} },
		"signals":  func(store StudyStore) StudyStore { return checklistSignalsFailure{StudyStore: store} },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, cookies, _, _ := checklistFixtureSession(t, func(services *Services) {
				services.Store.Study = wrap(services.Store.Study)
			})
			assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/coming-up", cookies).Code)
			assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist", cookies).Code)
		})
	}
}

// TestStudyChecklistComingUpStartRedirectsToCanonicalSession holds session
// start: a taken session with its span, one card per qualifying word in rank
// order, and a redirect to the canonical Checklist session (ADR 0191 §2, §8).
// The retired old Priming start address answers with a redirect to the picker
// and records nothing.
func TestStudyChecklistComingUpStartRedirectsToCanonicalSession(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	response := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"2500"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Contains(t, location, "/de/study/checklist/coming-up/session?session=")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	sessionID := parsed.Query().Get(studyPrimerSessionParam)
	require.NotEmpty(t, sessionID)
	batch, err := store.StudyPrimerSession(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	assert.Equal(t, domain.PrimerSpanShort, batch.Span)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 12)
	assert.Equal(t, domain.WordItem("de", "garten", "NOUN", ""), cards[0].StudyItem, "cards are in rank order")

	old := readingTestRequest(t, h, "/study/priming/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"2500"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, old.Code)
	assert.Equal(t, "/de/study/checklist/coming-up", old.Header().Get("Location"),
		"the old Priming start address redirects to Coming up")
	sessions, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, sessions)

	invalid := readingTestRequest(t, h, "/study/checklist/coming-up/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "span": {"5000"},
	}, cookies)
	assert.Equal(t, http.StatusBadRequest, invalid.Code)
}

// TestStudyChecklistComingUpSessionConfirmsChecklistPagesThenServesCards is the
// essential flow: the session serves its Checklist page first, confirming mixed
// answers stamps checked_at, pre-screens Already known, discards Discard and
// leaves Not yet unanswered, and the card step then serves only the Not-yet
// cards with the new card actions and no Already known (ADR 0191 §2-§6, §8).
func TestStudyChecklistComingUpSessionConfirmsChecklistPagesThenServesCards(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID := startComingUpSession(t, h, cookies, csrf)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)

	page := getAs(t, h, sessionPath, cookies)
	require.Equal(t, http.StatusOK, page.Code)
	checklist := page.Body.String()
	assert.Contains(t, checklist, `id="study-checklist-words"`)
	assert.Equal(t, 12, strings.Count(checklist, `class="study-checklist__word"`))
	assert.Contains(t, checklist, `>Garten<`)
	assert.Contains(t, checklist, `>Noun<`)
	assert.Contains(t, checklist, `id="study-checklist-count">12 words.`)
	assert.Contains(t, checklist, `action="/study/checklist/coming-up/confirm"`)
	assert.Contains(t, checklist, `name="session" value="`+sessionID+`"`)
	assert.Contains(t, checklist, `id="study-checklist-confirm"`)
	assert.Equal(t, 12, strings.Count(checklist, `type="checkbox" name="not_yet"`))
	assert.Equal(t, 12, strings.Count(checklist, `type="checkbox" name="discard"`))
	for _, absent := range []string{"study-card__sentence", "study-card__gloss", "study-card__translation", "Meaning"} {
		assert.NotContains(t, checklist, absent)
	}
	values := screeningFormWords(t, checklist)
	require.Len(t, values, 12)

	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
		"word": values, "not_yet": {values[0]}, "discard": {values[1]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)
	assert.Equal(t, sessionPath, confirm.Header().Get("Location"))

	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	require.Len(t, cards, 12)
	assert.False(t, cards[0].CheckedAt.IsZero(), "the Not-yet word is checked")
	assert.Empty(t, cards[0].FirstAnswer, "the Not-yet word stays unanswered")
	assert.False(t, cards[1].CheckedAt.IsZero(), "the Discarded word is checked")
	assert.Empty(t, cards[1].FirstAnswer)
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, cards[2].FirstAnswer)
	assert.False(t, cards[2].FirstAnsweredAt.IsZero())
	assert.True(t, cards[2].GotItAt.IsZero())
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, cards[1].StudyItem, discards[0].StudyItem)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "confirming a Coming-up page claims no Study progress")
	events, err := store.ListStudyAlreadyKnownEvents(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "the pre-screen event waits for Read-text entry")

	cardStep := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, cardStep, `id="study-primer-headword"`)
	assert.Contains(t, cardStep, `>Garten<`)
	assert.Contains(t, cardStep, `id="study-checklist-coming-up-progress-label"`)
	assert.Contains(t, cardStep, "Word 1 of 1")
	assert.Contains(t, cardStep, `action="/study/checklist/coming-up/cards/grades"`)
	assert.Contains(t, cardStep, `action="/study/checklist/coming-up/cards/reveals"`)
	assert.NotContains(t, cardStep, `action="/study/checklist/coming-up/cards/discards"`, "the front offers no Discard")
	assert.NotContains(t, cardStep, `id="study-more"`, "the front offers no More menu")
	assert.NotContains(t, cardStep, `id="study-primer-discard"`)
	assert.NotContains(t, cardStep, `study-primer-already-known`)
	assert.NotContains(t, cardStep, `study-pre-screened`)
	assert.Contains(t, cardStep, `data-study-answer hidden`, "the front is shown first")
	assert.NotContains(t, cardStep, "study-card__sentence", "a Primer card never shows a sentence")

	reveal := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, reveal.Code)
	assert.Equal(t, sessionPath, reveal.Header().Get("Location"))
	revealed := getAs(t, h, sessionPath, cookies).Body.String()
	assert.NotContains(t, revealed, `data-study-answer hidden`, "a reload keeps the back shown")
	assert.Contains(t, revealed, `id="study-primer-gloss"`)
	assert.Contains(t, revealed, "the meaning of garten")
	assert.Contains(t, revealed, `<details class="study-more" id="study-more" data-study-more>`)
	assert.Contains(t, revealed, `action="/study/checklist/coming-up/cards/discards"`)
	assert.Equal(t, 1, strings.Count(revealed, `id="study-primer-discard"`), "Discard appears once, in the More menu")
	assert.NotContains(t, revealed, `id="study-primer-discard-front"`)
	assert.NotContains(t, revealed, `id="study-discard"`, "a Primer card uses its own discard form")
	assert.NotContains(t, revealed, `id="study-practise-producing"`, "a Primer card never offers Production choice")
	assert.NotContains(t, revealed, `id="study-dont-practise-producing"`)
	discardName, discardPartOfSpeech := studyDiscardName("de", cards[0].StudyItem)
	assert.Contains(t, revealed, `<span>Never study <strong lang="de">`+discardName+`</strong> (`+discardPartOfSpeech+`)<span class="sr-only"> everywhere</span></span>`)

	// Again repeats on the front, and Got it ends the card step.
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"again"},
	}, cookies).Code)
	repeat := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, repeat, `data-study-answer hidden`, "an Again repeat starts on the front")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
	}, cookies).Code)
	finished := getAs(t, h, sessionPath, cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code)
	assert.Equal(t, "/study?finished=checklist&language=de", finished.Header().Get("Location"))
	overview := getAs(t, h, finished.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	assert.Contains(t, overview.Body.String(), `id="study-completion-notice"`)
	assert.Contains(t, overview.Body.String(), "German: checklist complete.")
}

// TestStudyChecklistComingUpCardStepProgressAndDiscardUndo holds "N of M" over
// the checked Not-yet cohort with Got it kept in progress, Discard applying by
// identity with the shared Undo returning to the canonical session (ADR 0191
// §5-§6).
func TestStudyChecklistComingUpCardStepProgressAndDiscardUndo(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID := startComingUpSession(t, h, cookies, csrf)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())

	confirm := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
		"word": values, "not_yet": {values[0], values[1]},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)

	first := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, first, "Word 1 of 2")
	assert.NotContains(t, first, `id="study-more"`, "the front offers no More menu")
	assert.NotContains(t, first, `action="/study/checklist/coming-up/cards/discards"`, "the front offers no Discard")
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
	}, cookies).Code)
	second := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, second, "Word 2 of 2")
	assert.Contains(t, second, `>`+lemmadisplay.Format("de", cards[1].CanonicalLemma, cards[1].UPOS)+`<`)
	assert.NotContains(t, second, `id="study-more"`, "the next front offers no More menu")

	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID},
	}, cookies).Code)
	revealed := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, revealed, `<details class="study-more" id="study-more" data-study-more>`)
	assert.Equal(t, 1, strings.Count(revealed, `id="study-primer-discard"`), "Discard appears once in the More menu")
	assert.Equal(t, 1, strings.Count(revealed, `action="/study/checklist/coming-up/cards/discards"`))

	discard := readingTestRequest(t, h, "/study/checklist/coming-up/cards/discards", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, discard.Code)
	location := discard.Header().Get("Location")
	assert.Contains(t, location, sessionPath)
	assert.Contains(t, location, "discarded=")
	undone := getAs(t, h, location, cookies).Body.String()
	assert.Contains(t, undone, `id="study-discarded"`)
	assert.Contains(t, undone, `action="/study/discards/`)
	discards, err := store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, cards[1].StudyItem, discards[0].StudyItem, "the discarded Primer word leaves the cohort")
	parsed, err := url.Parse(location)
	require.NoError(t, err)
	discardID := parsed.Query().Get(studyDiscardedParam)
	require.NotEmpty(t, discardID)

	undo := readingTestRequest(t, h, "/study/discards/"+discardID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, sessionPath, undo.Header().Get("Location"))
	restored := getAs(t, h, sessionPath, cookies).Body.String()
	assert.Contains(t, restored, "Word 2 of 2", "Undo restores the discarded card")
	discards, err = store.ListStudyDiscards(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "Undo removes the discard")
	// Answering the restored last card ends the real session on the overview
	// once the receipt is gone.
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[1].ID}, "grade": {"got-it"},
	}, cookies).Code)
	finished := getAs(t, h, sessionPath, cookies)
	require.Equal(t, http.StatusSeeOther, finished.Code)
	assert.Equal(t, "/study?finished=checklist&language=de", finished.Header().Get("Location"))
}

// TestStudyChecklistComingUpConfirmBadRequestsAndErrors holds the confirm
// validation and failure paths: malformed pages are 400, missing CSRF 403,
// stale or foreign pages redirect without writing, a skipped count is reported,
// and storage/status failures are 500.
func TestStudyChecklistComingUpConfirmBadRequestsAndErrors(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, _ := checklistFixtureSession(t, nil)
	sessionID := startComingUpSession(t, h, cookies, csrf)
	values := screeningFormWords(t, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Body.String())
	tooMany := make([]string, 0, domain.ScreeningPageSize+1)
	for i := 0; i <= domain.ScreeningPageSize; i++ {
		tooMany = append(tooMany, "card-"+strings.Repeat("x", i+1))
	}
	for name, tc := range map[string]struct {
		values url.Values
		want   int
	}{
		"no session": {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {values[0]}}, want: http.StatusBadRequest},
		"no word":    {values: url.Values{"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}}, want: http.StatusBadRequest},
		"too many words": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": tooMany,
		}, want: http.StatusBadRequest},
		"repeated word": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": {values[0], values[0]},
		}, want: http.StatusBadRequest},
		"Not yet not on page": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": {values[0]}, "not_yet": {"card-other"},
		}, want: http.StatusBadRequest},
		"repeated Not yet": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": {values[0], values[1]},
			"not_yet": {values[0], values[0]},
		}, want: http.StatusBadRequest},
		"Discard not on page": {values: url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": {values[0]}, "discard": {"card-other"},
		}, want: http.StatusBadRequest},
		"missing CSRF": {values: url.Values{"language": {"de"}, "session": {sessionID}, "word": {values[0]}}, want: http.StatusForbidden},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", tc.values, cookies)
			assert.Equal(t, tc.want, response.Code)
		})
	}

	t.Run("stale page goes back with no write", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, store := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistConfirmFailure{StudyStore: services.Store.Study, err: domain.ErrStudyStale}
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		values := screeningFormWords(t, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Body.String())
		response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, studyChecklistComingUpSessionPath("de", sessionID), response.Header().Get("Location"))
		cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
		require.NoError(t, err)
		assert.True(t, cards[0].CheckedAt.IsZero())
	})
	t.Run("missing session goes to the picker", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistConfirmFailure{StudyStore: services.Store.Study, err: domain.ErrNotFound}
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		values := screeningFormWords(t, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Body.String())
		response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))
	})
	t.Run("write failure is 500", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistConfirmFailure{StudyStore: services.Store.Study, err: assert.AnError}
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		values := screeningFormWords(t, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Body.String())
		response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
	t.Run("status read failure is 500", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = screeningStatusFailure{StudyStore: services.Store.Study}
		})
		response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {"session-1"}, "word": {"card-1"},
		}, cookies)
		assert.Equal(t, http.StatusInternalServerError, response.Code)
	})
	t.Run("skipped count is reported on the next view", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistConfirmSkipped{StudyStore: services.Store.Study, skipped: 2}
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		values := screeningFormWords(t, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Body.String())
		response := readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Contains(t, response.Header().Get("Location"), "skipped=2")
		next := getAs(t, h, response.Header().Get("Location"), cookies).Body.String()
		assert.Contains(t, next, `id="study-checklist-skipped"`)
		assert.Contains(t, next, "2 words were no longer available and were left untouched.")
	})
}

type checklistConfirmFailure struct {
	StudyStore
	err error
}

func (s checklistConfirmFailure) RecordStudyPrimerChecklistPage(context.Context, string, string, string, domain.StudyPrimerChecklistAnswer) (int, error) {
	return 0, s.err
}

type checklistConfirmSkipped struct {
	StudyStore
	skipped int
}

func (s checklistConfirmSkipped) RecordStudyPrimerChecklistPage(context.Context, string, string, string, domain.StudyPrimerChecklistAnswer) (int, error) {
	return s.skipped, nil
}

// TestStudyChecklistComingUpSessionErrorsAndRedirects holds session GET's
// redirects, end states and failure paths.
func TestStudyChecklistComingUpSessionErrorsAndRedirects(t *testing.T) {
	t.Parallel()
	t.Run("missing and unknown sessions go to the picker", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := checklistFixtureSession(t, nil)
		for _, path := range []string{"/de/study/checklist/coming-up/session", "/de/study/checklist/coming-up/session?session=missing"} {
			response := getAs(t, h, path, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, path)
			assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))
		}
	})
	t.Run("old Primer session redirects to the Coming-up picker dropping session", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := checklistFixtureSession(t, nil)
		response := getAs(t, h, "/de/study/priming/session?session=old", cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))
	})
	t.Run("old Already-known undo without a session goes to the picker", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, nil)
		response := readingTestRequest(t, h, "/study/primer/already-known/undo", url.Values{
			"csrf_token": {csrf}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study/checklist/coming-up", response.Header().Get("Location"))
	})
	t.Run("Paused goes to Study", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, store := checklistFixtureSession(t, nil)
		require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusPaused, time.Now()))
		response := getAs(t, h, "/de/study/checklist/coming-up/session?session=x", cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"))
	})
	t.Run("status failure is 500", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = screeningStatusFailure{StudyStore: services.Store.Study}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/coming-up", cookies).Code)
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/coming-up/session?session=x", cookies).Code)
	})
	t.Run("session read failure is 500", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistSessionFailure{StudyStore: services.Store.Study}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, "/de/study/checklist/coming-up/session?session=x", cookies).Code)
	})
	t.Run("session card read failure is 500", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			services.Store.Study = checklistSessionCardsFailure{StudyStore: services.Store.Study}
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("progress read failure is 500", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
		sessionID := seedDirectComingUpSession(t, store)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = screeningProgressFailure{StudyStore: services.Store.Study}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("signal read failure is 500", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
		sessionID := seedDirectComingUpSession(t, store)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = checklistSignalsFailure{StudyStore: services.Store.Study}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("discard read failure on the card step is 500", func(t *testing.T) {
		t.Parallel()
		failure := &checklistDiscardsFailure{}
		h, cookies, csrf, _ := checklistFixtureSession(t, func(services *Services) {
			failure.StudyStore = services.Store.Study
			services.Store.Study = failure
		})
		sessionID := startComingUpSession(t, h, cookies, csrf)
		sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
		values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
		require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies).Code)
		failure.fail = true
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, sessionPath, cookies).Code)
	})
	t.Run("all confirmed Already known ends on the overview", func(t *testing.T) {
		t.Parallel()
		h, cookies, csrf, _ := checklistFixtureSession(t, nil)
		sessionID := startComingUpSession(t, h, cookies, csrf)
		sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
		values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
		require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values,
		}, cookies).Code)
		finished := getAs(t, h, sessionPath, cookies)
		require.Equal(t, http.StatusSeeOther, finished.Code)
		assert.Equal(t, "/study?finished=checklist&language=de", finished.Header().Get("Location"))
	})
	t.Run("zero-card session says No words are coming up", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		store.SeedStudyPrimerSignals(fixtures.OwnerID, "de", fixtures.BookID, map[domain.StudyItem]domain.StudyPrimerSignal{})
		h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)
		batch, err := store.StartStudyPrimerSession(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault, time.Now(), nil)
		require.NoError(t, err)
		page := getAs(t, h, studyChecklistComingUpSessionPath("de", batch.ID), cookies).Body.String()
		assert.Contains(t, page, `id="study-checklist-coming-up-empty"`)
		assert.Contains(t, page, "No words are coming up")
	})
}

// TestStudyChecklistComingUpSessionRendersWaitingCountInsteadOfCard holds the
// waiting-only view: the step says how many cards are being prepared and shows
// neither a Primer card nor an end state (ADR 0191 §6).
func TestStudyChecklistComingUpSessionRendersWaitingCountInsteadOfCard(t *testing.T) {
	t.Parallel()
	view := studyChecklistComingUpSessionView{Page: studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		PrimerSessionID: "session-1", PrimerSessionTotal: 2, PrimerSessionPreparing: 1,
	}}
	var body bytes.Buffer
	require.NoError(t, StudyChecklistComingUpSession(domain.User{Username: "learner"}, "csrf", view).Render(t.Context(), &body))
	page := body.String()
	assert.Contains(t, page, `id="study-checklist-coming-up-preparing"`)
	assert.Contains(t, page, "1 being prepared")
	assert.NotContains(t, page, `id="study-primer-headword"`)
	assert.NotContains(t, page, "No words are coming up")
	assert.NotContains(t, page, "Session done")
}

// TestStudyChecklistComingUpFinished locks the finished-session rule: only a
// real session with cards and nothing left to serve or undo is complete; a
// zero-card session, a served card, a waiting count, an actionable Discard Undo
// receipt and a Primer report's Undo are not (ADR 0195 §1).
func TestStudyChecklistComingUpFinished(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		cards int
		view  studyPageView
		want  bool
	}{
		"finished session":                      {cards: 3, want: true},
		"zero-card session":                     {cards: 0, want: false},
		"a card is served":                      {cards: 3, view: studyPageView{PrimerCard: &studyPrimerCardView{}}, want: false},
		"waiting cards remain":                  {cards: 3, view: studyPageView{PrimerSessionPreparing: 1}, want: false},
		"an actionable Discard Undo is offered": {cards: 3, view: studyPageView{Discarded: &studyDiscardedView{}}, want: false},
		"a Primer report's Undo is offered":     {cards: 3, view: studyPageView{PrimerReported: &studyPrimerReportedView{}}, want: false},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, studyChecklistComingUpFinished(tc.cards, tc.view))
		})
	}
}

// seedReadyCardWithoutMaterial starts a one-card session whose word's material
// is ready but whose card holds none yet, and confirms the card Not yet, so the
// card step takes the material on GET.
func seedReadyCardWithoutMaterial(t *testing.T, store *fixtures.Store) string {
	t.Helper()
	require.NoError(t, store.SeedPrimingScenario(fixtures.OwnerID))
	materials, err := store.ListCurrentStudyMaterial(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var item domain.StudyItem
	for _, material := range materials {
		if material.State == domain.StudyMaterialReady {
			item = material.StudyItem
			break
		}
	}
	require.NotEmpty(t, item.CanonicalLemma)
	batch, err := store.StartStudyPrimerSession(t.Context(), fixtures.OwnerID, "de", domain.PrimerSpanDefault, time.Now(),
		[]domain.StudyBatchItem{{StudyItem: item}})
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", batch.ID)
	require.NoError(t, err)
	require.Len(t, cards, 1)
	_, err = store.RecordStudyPrimerChecklistPage(t.Context(), fixtures.OwnerID, "de", batch.ID,
		domain.StudyPrimerChecklistAnswer{Cards: []string{cards[0].ID}, NotYet: []string{cards[0].ID}, AnsweredAt: time.Now()})
	require.NoError(t, err)
	return batch.ID
}

// TestStudyChecklistComingUpSessionMaterialFailures checks the card step's
// material paths: taking material and reading the card's material both fail
// the session view with 500.
func TestStudyChecklistComingUpSessionMaterialFailures(t *testing.T) {
	t.Parallel()
	t.Run("take material failure is 500", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		sessionID := seedReadyCardWithoutMaterial(t, store)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = checklistTakeMaterialFailure{StudyStore: services.Store.Study, err: assert.AnError}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
	t.Run("read material failure is 500", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
		sessionID := seedDirectComingUpSession(t, store)
		cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
		require.NoError(t, err)
		require.NotEmpty(t, cards)
		ids := make([]string, 0, len(cards))
		for _, card := range cards {
			ids = append(ids, card.ID)
		}
		_, err = store.RecordStudyPrimerChecklistPage(t.Context(), fixtures.OwnerID, "de", sessionID,
			domain.StudyPrimerChecklistAnswer{Cards: ids, NotYet: ids, AnsweredAt: time.Now()})
		require.NoError(t, err)
		h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = checklistGetMaterialFailure{StudyStore: services.Store.Study, err: assert.AnError}
		})
		assert.Equal(t, http.StatusInternalServerError, getAs(t, h, studyChecklistComingUpSessionPath("de", sessionID), cookies).Code)
	})
}

type checklistTakeMaterialFailure struct {
	StudyStore
	err error
}

func (s checklistTakeMaterialFailure) TakeStudyPrimerCardMaterial(context.Context, string, string, string, time.Time) (domain.StudyPrimerCard, error) {
	return domain.StudyPrimerCard{}, s.err
}

type checklistGetMaterialFailure struct {
	StudyStore
	err error
}

func (s checklistGetMaterialFailure) GetStudyMaterial(context.Context, string, string) (domain.StudyMaterial, error) {
	return domain.StudyMaterial{}, s.err
}

type checklistSessionFailure struct{ StudyStore }

func (checklistSessionFailure) StudyPrimerSession(context.Context, string, string, string) (domain.StudyPrimerBatch, error) {
	return domain.StudyPrimerBatch{}, errors.New("session unavailable")
}

type checklistSessionCardsFailure struct{ StudyStore }

func (checklistSessionCardsFailure) StudyPrimerSessionCards(context.Context, string, string, string) ([]domain.StudyPrimerCard, error) {
	return nil, errors.New("cards unavailable")
}

type checklistSignalsFailure struct{ StudyStore }

func (checklistSignalsFailure) StudyPrimerSignals(context.Context, string, string, int) (domain.StudyPrimerSignals, error) {
	return domain.StudyPrimerSignals{}, errors.New("signals unavailable")
}

type checklistDiscardsFailure struct {
	StudyStore
	fail bool
}

func (f *checklistDiscardsFailure) ListStudyDiscards(ctx context.Context, owner, language string) ([]domain.StudyDiscard, error) {
	if f.fail {
		return nil, errors.New("discards unavailable")
	}
	return f.StudyStore.ListStudyDiscards(ctx, owner, language)
}

// TestStudyChecklistComingUpCardActionsCannotBypassChecklistPages holds the
// card-action guard: before the Checklist page is confirmed, a card action
// writes nothing and returns to the canonical session; the retired old card
// endpoints return to the Coming-up picker. After it, the old Already-known
// grade and old card undo record nothing and return to the picker (ADR 0191 §3,
// §6-§7).
func TestStudyChecklistComingUpCardActionsCannotBypassChecklistPages(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	sessionID := startComingUpSession(t, h, cookies, csrf)
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	cards, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	require.NotEmpty(t, cards)

	for _, tc := range []struct{ endpoint, want string }{
		{"/study/checklist/coming-up/cards/grades", sessionPath},
		{"/study/primer/grades", studyChecklistComingUpPath("de")},
	} {
		response := readingTestRequest(t, h, tc.endpoint, url.Values{
			"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, tc.endpoint)
		assert.Equal(t, tc.want, response.Header().Get("Location"), tc.endpoint)
	}
	stored, err := store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	assert.Empty(t, stored[0].FirstAnswer, "a card action never bypasses the Checklist pages")
	assert.True(t, stored[0].GotItAt.IsZero())

	values := screeningFormWords(t, getAs(t, h, sessionPath, cookies).Body.String())
	require.Equal(t, http.StatusSeeOther, readingTestRequest(t, h, "/study/checklist/coming-up/confirm", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "word": values, "not_yet": {values[0]},
	}, cookies).Code)

	// The old Already-known grade and old card undo write nothing and drop the
	// old session.
	already := readingTestRequest(t, h, "/study/primer/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"already-known"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, already.Code)
	assert.Equal(t, studyChecklistComingUpPath("de"), already.Header().Get("Location"))
	undo := readingTestRequest(t, h, "/study/primer/already-known/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, undo.Code)
	assert.Equal(t, studyChecklistComingUpPath("de"), undo.Header().Get("Location"))
	stored, err = store.StudyPrimerSessionCards(t.Context(), fixtures.OwnerID, "de", sessionID)
	require.NoError(t, err)
	assert.Empty(t, stored[0].FirstAnswer)

	// A card action on a missing session goes to the Coming-up picker.
	missing := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {"missing"}, "card": {cards[0].ID},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, missing.Code)
	assert.Equal(t, "/de/study/checklist/coming-up", missing.Header().Get("Location"))

	// A card action for a card outside the session changes nothing.
	foreign := readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {"other-card"}, "grade": {"got-it"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, foreign.Code)
	assert.Equal(t, sessionPath, foreign.Header().Get("Location"))

	// Malformed grade and reveal requests are 400.
	badGrade := readingTestRequest(t, h, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"bogus"},
	}, cookies)
	assert.Equal(t, http.StatusBadRequest, badGrade.Code)
	badReveal := readingTestRequest(t, h, "/study/checklist/coming-up/cards/reveals", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {sessionID},
	}, cookies)
	assert.Equal(t, http.StatusBadRequest, badReveal.Code)

	// A read failure in the guard is 500.
	h2, cookies2, csrf2, _ := checklistFixtureSession(t, func(services *Services) {
		services.Store.Study = checklistSessionFailure{StudyStore: services.Store.Study}
	})
	failed := readingTestRequest(t, h2, "/study/checklist/coming-up/cards/grades", url.Values{
		"csrf_token": {csrf2}, "language": {"de"}, "session": {sessionID}, "card": {cards[0].ID}, "grade": {"got-it"},
	}, cookies2)
	assert.Equal(t, http.StatusInternalServerError, failed.Code)
}
