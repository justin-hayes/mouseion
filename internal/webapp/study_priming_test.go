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
// nothing is left; its Study details page shows no Checklist link instead of
// the old duplicate Priming links (ADR 0190 §1, ADR 0191 §7, ADR 0195 §1).
func TestDoneTodayRedirectsAndOffersNoPrimerBatch(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, _, _ := fixtureSessionWithStore(t, store, nil)

	idle := getAs(t, h, "/de/study", cookies)
	require.Equal(t, http.StatusOK, idle.Code, "a plan that has never held an entry shows the ordinary empty state")
	assert.Contains(t, idle.Body.String(), `id="study-idle"`)
	assert.Contains(t, idle.Body.String(), "Nothing to study right now.")

	page := getAs(t, h, "/de/study/details", cookies).Body.String()
	assert.NotContains(t, page, `id="study-primer-batch-heading"`, "Today offers no Primer batch")
	assert.NotContains(t, page, `id="study-primer-offer"`)
	assert.NotContains(t, page, `action="/study/primer/batches/take"`)
	assert.Zero(t, strings.Count(page, `class="study-overview__checklist"`), "no Checklist link on details")
	assert.NotContains(t, page, `href="/de/study/checklist"`)
	assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
	assert.NotContains(t, page, `id="study-checklist-link-coming-up"`)
	assert.NotContains(t, page, "coming up")
	assert.NotContains(t, page, `id="study-done-priming"`)
	assert.NotContains(t, page, `id="study-priming-link"`)
	assert.NotContains(t, page, `href="/de/study/priming"`)
	assert.NotContains(t, page, "Prime for upcoming reading")
}

// TestTodayOffersAnOrdinaryNewWord holds ADR 0196 §4: a word with no Study
// progress is an ordinary new-word candidate, in the plan and in the count.
func TestTodayOffersAnOrdinaryNewWord(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h := &Handler{services: Services{Store: StoreDependencies{Study: store}}}
	first := domain.WordItem("de", "tisch", "NOUN", "")
	second := domain.WordItem("de", "stuhl", "NOUN", "")
	readyFixtureWord(t, store, first)
	readyFixtureWord(t, store, second)
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: first})
	store.SeedStudyCandidate(fixtures.OwnerID, domain.StudyCandidate{StudyItem: second})

	now := time.Now()
	plan, err := store.EnsureStudyDayPlan(t.Context(), fixtures.OwnerID, "de", now)
	require.NoError(t, err)
	var newWords []domain.StudyItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord {
			newWords = append(newWords, item.Item)
		}
	}
	require.ElementsMatch(t, []domain.StudyItem{first, second}, newWords,
		"a word with no Study progress is offered in the plan")

	counts, idioms, err := h.newWordMaterialCounts(httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study", nil), store, fixtures.OwnerID, "de", nil)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyMaterialCounts{Ready: 2}, counts, "the count includes both words")
	assert.Equal(t, domain.StudyMaterialCounts{}, idioms)
}
