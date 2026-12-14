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
			// Today's own Primer offers take the focus layout; declining both of
			// the day's places shows Today's details, where the link is.
			day := domain.StudyDay(time.Now())
			for range domain.PrimerBatchesPerDay {
				batch, err := store.RecordStudyPrimerBatchOffer(t.Context(), fixtures.OwnerID, "de", day, time.Now())
				require.NoError(t, err)
				require.NoError(t, store.DeclineStudyPrimerBatch(t.Context(), fixtures.OwnerID, "de", time.Now(), domain.PrimerBatchesPerDay, batch.ID))
			}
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
