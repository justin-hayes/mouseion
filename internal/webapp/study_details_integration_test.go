//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The Study details page shows its settings and links for every Study status;
// its Checklist link follows the sources the status offers.
func TestStudyDetailsPageShowsSettingsAndLinksForEachStudyStatus(t *testing.T) {
	t.Parallel()
	cases := map[domain.StudyStatus]struct {
		checklist     bool
		comingUp      bool
		mostCommon    bool
		headingFigure string
	}{
		domain.StudyStatusAcquiring: {
			checklist: true, comingUp: true, mostCommon: true,
			headingFigure: `<span id="study-checklist-link-most-common">3 common words to check · 0 words checked</span>`,
		},
		domain.StudyStatusMaintaining: {
			checklist: true, comingUp: true,
		},
		domain.StudyStatusPaused: {},
	}
	for status, tc := range cases {
		t.Run(status.Label(), func(t *testing.T) {
			t.Parallel()
			s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
			s.seedChecklistLinkSources()
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, s.clock.Now()))
			s.exec(`INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at) VALUES ($1, 'word', 'de', 'fort', 'NOUN', $2)`, s.owner.ID, s.clock.Now())

			response := getAs(t, s.h, "/de/study/details", s.cookies)
			require.Equal(t, http.StatusOK, response.Code)
			page := response.Body.String()

			assert.Contains(t, page, `aria-label="German Study status: `+status.Label()+`"`)
			assert.Contains(t, page, `name="status" value="`+string(status)+`" aria-pressed="true" disabled`)
			assert.NotContains(t, page, `name="origin"`, "the details page is the only status form and return")
			assert.Contains(t, page, `id="study-new-words-per-day-heading"`)
			assert.Contains(t, page, `action="/study/new-words-per-day"`)
			assert.Contains(t, page, `aria-label="Reported words in German"`)
			assert.Contains(t, page, `href="/de/study/reports"`)
			assert.Contains(t, page, `href="/de/corpus#study-discards-heading"`)
			assert.Contains(t, page, `aria-label="Discarded words in German, 1 item"`)
			assert.Contains(t, page, `aria-label="Study evidence for German"`)
			assert.Contains(t, page, `href="/de/study/evidence"`)

			if tc.checklist {
				assert.Contains(t, page, `href="/de/study/checklist"`)
			} else {
				assert.NotContains(t, page, `href="/de/study/checklist"`)
				assert.NotContains(t, page, `class="study-overview__checklist"`)
			}
			if tc.comingUp {
				assert.Contains(t, page, `id="study-checklist-link-coming-up"`)
				assert.Contains(t, page, "2 coming up")
				assert.Contains(t, page, "Study priming")
			} else {
				assert.NotContains(t, page, `id="study-checklist-link-coming-up"`)
			}
			if tc.mostCommon {
				assert.Contains(t, page, tc.headingFigure)
			} else {
				assert.NotContains(t, page, `id="study-checklist-link-most-common"`)
			}

			row := s.overviewRow("de")
			assert.Contains(t, row, `href="/de/study/details"`)
			assert.NotContains(t, row, `href="/de/study/evidence"`, "the evidence link lives on the details page")
			assert.NotContains(t, row, `action="/study/status"`, "the status control lives on the details page")
			if status == domain.StudyStatusAcquiring {
				assert.NotContains(t, row, "Study status:")
			} else {
				assert.Contains(t, row, "Study status: "+status.Label())
			}
		})
	}
}

// A listed language Study does not serve has no Study details page, and its
// overview row has no Details link.
func TestStudyDetailsIsNotFoundForALanguageStudyDoesNotServe(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "it")
	s.seedBookIn("it", "italian", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 1})
	response := getAs(t, s.h, "/it/study/details", s.cookies)
	assert.Equal(t, http.StatusNotFound, response.Code)
	assert.NotContains(t, s.overviewRow("it"), `href="/it/study/details"`)
}

// Changing Study status and New words a day from Study details returns there
// with a confirmation, and the persisted choices are reflected.
func TestStudyDetailsChangingSettingsReturnsWithMessage(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.seedBook("reading", studyWordPair()...)

	before := getAs(t, s.h, "/de/study/details", s.cookies)
	require.Equal(t, http.StatusOK, before.Code)
	assert.Contains(t, before.Body.String(), `aria-label="German Study status: Acquiring"`)
	assert.Contains(t, before.Body.String(), `<option value="10" selected>10</option>`)

	response := s.post("/study/status", url.Values{"language": {"de"}, "status": {"paused"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
	assert.Equal(t, domain.StudyStatusPaused, s.studyStatuses()["de"])
	page := getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, page, "German is now Paused.")
	assert.Contains(t, page, `aria-label="German Study status: Paused"`)

	response = s.post("/study/new-words-per-day", url.Values{"language": {"de"}, "new_words_per_day": {"20"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=new-words-per-day", response.Header().Get("Location"))
	saved, err := s.store.StudyNewWordsPerDay(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, domain.StudyNewWordsPerDay(20), saved)
	page = getAs(t, s.h, response.Header().Get("Location"), s.cookies).Body.String()
	assert.Contains(t, page, "German: New words a day is now 20.")
	assert.Contains(t, page, `<option value="20" selected>20</option>`)

	// The overview row has no status form, so every status post returns here.
	response = s.post("/study/status", url.Values{"language": {"de"}, "status": {"acquiring"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/details?saved=status", response.Header().Get("Location"))
}

// Opening Study details reads Checklist reservations from an existing plan:
// words holding an active planned new-word entry are not counted as waiting to
// check in the Most common source (ADR 0193 §10, ADR 0194 §2).
func TestStudyDetailsChecklistFiguresReserveAnExistingPlansNewWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
	s.seedChecklistLinkSources()
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)
	plan, err := s.store.GetStudyDayPlan(s.ctx, s.owner.ID, "de", domain.StudyDay(s.clock.Now()))
	require.NoError(t, err)
	require.NotEmpty(t, plan.ActiveNewWordIdentities(), "Today planned its new words")

	response := getAs(t, s.h, "/de/study/details", s.cookies)
	require.Equal(t, http.StatusOK, response.Code)
	page := response.Body.String()
	assert.Contains(t, page, `id="study-checklist-link-most-common">0 common words to check · 0 words checked`)
	assert.Contains(t, page, `id="study-checklist-link-coming-up">2 coming up`)
}

// Opening Study details with both Checklist sources seeded and no plan makes
// and records nothing: no plan, report, discard, progress, material or job
// changes, and the Last study language stays as it was (ADR 0194 §2).
func TestStudyDetailsOpeningIsReadOnly(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
	s.seedChecklistLinkSources()
	reportBook := s.seedBook("detail-report", testutil.CorpusWord{Lemma: "fenster", UPOS: "NOUN", Occurrences: 1})
	s.seedScreeningHeldReport(reportBook, "fenster")
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "it"))

	snapshot := func() []int {
		var counts []int
		for _, table := range []string{"study_report", "study_discard", "study_progress", "study_material", "river_job", "study_day_plan"} {
			var n int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, "SELECT count(*) FROM "+table).Scan(&n))
			counts = append(counts, n)
		}
		return counts
	}
	var reportEnds string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEnds))
	storedBefore, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	require.Equal(t, "it", storedBefore)
	before := snapshot()
	require.Zero(t, before[5], "no daily plan exists before opening Study details")

	for range 2 {
		response := getAs(t, s.h, "/de/study/details", s.cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		assert.Contains(t, page, `href="/de/study/checklist"`)
		assert.Contains(t, page, "2 coming up")
		assert.Contains(t, page, `id="study-checklist-link-most-common">3 common words to check · 0 words checked`)
	}

	assert.Equal(t, before, snapshot(), "opening Study details prepares nothing and records nothing")
	var reportEndsAfter string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEndsAfter))
	assert.Equal(t, reportEnds, reportEndsAfter, "reports are not retired")
	storedAfter, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, storedBefore, storedAfter, "the Last study language is unchanged")
}
