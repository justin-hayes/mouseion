package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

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

// TestStudyPageLinksToPrimingWithTheSourceBookAndDefaultCount holds the entry
// point: while the language is Acquiring, Today's details link to Priming with
// the source Book and the default span's Primer word count (ADR 0190 §9).
func TestStudyPageLinksToPrimingWithTheSourceBookAndDefaultCount(t *testing.T) {
	t.Parallel()
	store := primingFixtureStore(t)
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	page := getAs(t, h, "/de/study", cookies).Body.String()
	assert.Contains(t, page, `id="study-priming-link"`)
	assert.Contains(t, page, `href="/de/study/priming"`)
	assert.Contains(t, page, "Prime for upcoming reading")
	assert.Contains(t, page, `id="study-priming-source"`)
	assert.Contains(t, page, `id="study-priming-words">12 words to prime`)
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
	assert.Contains(t, page, "Prime for upcoming reading")
}

// TestStudyPageLeavesPrimingOutWhenItCannotBeOffered holds the gates #4028 keeps:
// only an Acquiring modern language links to Priming, and a language with no
// source Book links to none (#4030 relaxes the status).
func TestStudyPageLeavesPrimingOutWhenItCannotBeOffered(t *testing.T) {
	t.Parallel()
	for name, tc := range map[string]struct {
		status         domain.StudyStatus
		seedPrimerSpan bool
	}{
		"Maintaining":    {status: domain.StudyStatusMaintaining, seedPrimerSpan: true},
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
