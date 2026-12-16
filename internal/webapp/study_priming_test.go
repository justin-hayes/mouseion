package webapp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// Today no longer offers a Primer batch and redirects to the overview when
// nothing is left; its Study details page carries one Checklist link instead
// of the old duplicate Priming links (ADR 0190 §1, ADR 0191 §7, ADR 0195 §1).
func TestDoneTodayRedirectsAndOffersNoPrimerBatch(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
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

// TestTodayLeavesAPreScreenedWordOutOfNewWords holds that a word with a
// historical Primer card first answered Already known is not introduced as new
// while its pre-screen stands: the plan drops it, and the new-word count leaves
// it out (ADR 0190 §5, ADR 0191 §4).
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

	now := time.Now()
	store.SeedStudyPreScreen(fixtures.OwnerID, "de", preScreened, now)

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
