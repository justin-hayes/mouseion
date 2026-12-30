//go:build integration

package webapp

import (
	"net/http"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// overviewRows is the languages the Study overview lists, in page order.
func (s *studyHarness) overviewRows() (languages []string, rows map[string]string) {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	return overviewRowsFromPage(s.t, response.Body.String())
}

// overviewDeRow is the German row the Study overview lists.
func (s *studyHarness) overviewDeRow() string {
	s.t.Helper()
	_, rows := s.overviewRows()
	return rows["de"]
}

// studyStatuses is the Study status the learner chose for each language.
func (s *studyHarness) studyStatuses() map[string]domain.StudyStatus {
	s.t.Helper()
	statuses, err := s.store.StudyLanguageStatuses(s.ctx, s.owner.ID)
	require.NoError(s.t, err)
	return statuses
}

// The overview's essential path: every study language, named, with the reviews
// still due in it, and the served ones linking into Today. A language Study
// does not serve is listed last without a count or a link.
func TestStudyOverviewListsEachLanguageByNameWithItsDueReviews(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWithout(t, "xx")
	s.prepared()
	s.clock.Set(berlinTime(t, 26, 9))
	for i := range 3 {
		s.seedWord("de", "de-"+strconv.Itoa(i), berlinTime(t, 26, 8))
	}
	s.seedWord("it", "casa", berlinTime(t, 26, 8))
	s.seedWord("fr", "maison", berlinTime(t, 27, 8)) // tomorrow's
	s.seedWord("xx", "unserved", berlinTime(t, 26, 8))

	languages, rows := s.overviewRows()
	// German and Italian have cards left today, ordered by name; French has
	// none left, so comes after them; the unserved language last.
	assert.Equal(t, []string{"de", "it", "fr", "xx"}, languages)
	assert.Contains(t, s.overviewDeRow(), "5 cards left")
	assert.NotContains(t, rows["de"], "New words left in today's plan")
	assert.NotContains(t, rows["de"], `study-overview__new-words`)
	assert.Contains(t, rows["de"], `href="/de/study"`)
	assert.Contains(t, rows["de"], `href="/de/study/details"`)
	assert.Contains(t, rows["de"], `href="/de/corpus/held#study-known-marks-heading"`, "a served row links its Marked known words")
	assert.Contains(t, rows["de"], `aria-label="Marked known words in German, none"`)
	assert.NotContains(t, rows["de"], `action="/study/status"`)
	assert.NotContains(t, rows["de"], `href="/de/study/evidence"`)
	assert.NotContains(t, rows["de"], `href="/de/study/reports"`)
	assert.NotContains(t, rows["de"], `href="/de/corpus/held#study-discards-heading"`)
	assert.Contains(t, rows["it"], "1 card left")
	assert.Contains(t, rows["it"], `href="/it/study"`)
	assert.Contains(t, rows["fr"], "Nothing yet", "a plan that has never held an entry is Nothing yet")
	assert.NotContains(t, rows["fr"], "review due")
	assert.NotContains(t, rows["fr"], "Done")
	assert.Contains(t, rows["xx"], "Study not available yet")
	assert.Contains(t, rows["xx"], `href="/xx/corpus/held#study-discards-heading"`, "an unserved language keeps its Discarded words recovery link")
	assert.Contains(t, rows["xx"], `href="/xx/corpus/held#study-known-marks-heading"`, "and its Marked known words link")
	assert.Contains(t, rows["xx"], `Marked known words<span class="metadata">none</span>`)
	assert.NotContains(t, rows["xx"], `href="/xx/study/details"`, "an unserved language has no Details page")
	assert.NotContains(t, rows["xx"], `aria-label="Continue Xx"`, "and no action into Today")
	assert.NotContains(t, rows["xx"], "Study status:")
	assert.NotContains(t, rows["xx"], `study-overview__figures`)
	assert.NotContains(t, rows["xx"], "review", "an unserved language has no count")
	assert.NotContains(t, rows["xx"], `href="/xx/study"`, "and no link to Today")
}

// Each served status row shows its language, Study status label only when not
// Acquiring, cards left, Continue, Marked known words, Details and no removed
// fields; a held plan with nothing due left says Done.
func TestStudyOverviewRowShowsOnlyNextStepsForEachStatus(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 26, 9))
	s.seedWord("de", "haus", berlinTime(t, 26, 8))

	for _, status := range []domain.StudyStatus{domain.StudyStatusAcquiring, domain.StudyStatusMaintaining, domain.StudyStatusPaused} {
		t.Run(status.Label(), func(t *testing.T) {
			require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", status, s.clock.Now()))
			row := s.overviewDeRow()
			assert.Contains(t, row, `<h2 class="study-overview__language">German</h2>`)
			assert.Contains(t, row, "1 card left")
			assert.Contains(t, row, `aria-label="Continue German"`)
			assert.Contains(t, row, `class="button button--outline study-overview__link" href="/de/study"`)
			assert.Contains(t, row, `href="/de/study/details"`)
			assert.Contains(t, row, `>Details</a>`)
			assert.Contains(t, row, `href="/de/corpus/held#study-known-marks-heading"`)
			assert.Contains(t, row, `aria-label="Marked known words in German, none"`)
			if status == domain.StudyStatusAcquiring {
				assert.NotContains(t, row, "Study status:")
			} else {
				assert.Contains(t, row, "Study status: "+status.Label())
			}
			assert.NotContains(t, row, `action="/study/status"`)
			assert.NotContains(t, row, "New words left in today's plan")
			assert.NotContains(t, row, `study-overview__new-words`)
			assert.NotContains(t, row, "more new word")
			assert.NotContains(t, row, `href="/de/study/evidence"`)
			assert.NotContains(t, row, `href="/de/study/reports"`)
			assert.NotContains(t, row, `href="/de/corpus/held#study-discards-heading"`)
		})
	}

	t.Run("Done", func(t *testing.T) {
		s := newStudyHarness(t)
		s.clock.Set(berlinTime(t, 26, 9))
		s.seedWord("de", "buch", berlinTime(t, 26, 8))
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Len(t, plan.Items, 1)
		s.exec(`UPDATE study_day_plan_item SET completed_at = $2 WHERE owner_id = $1 AND plan_id = $3`,
			s.owner.ID, s.clock.Now(), plan.ID)
		row := s.overviewDeRow()
		assert.Contains(t, row, "Done")
		assert.Contains(t, row, `study-overview__due--done`)
		assert.NotContains(t, row, "Nothing yet")
		assert.NotContains(t, row, "cards left")
		assert.Contains(t, row, `aria-label="Continue German"`, "a Done row keeps its one action")
		assert.Contains(t, row, `href="/de/study/details"`)
	})
}

// An all-empty overview is not done: every never-held plan says Nothing yet
// and no done note appears. A plan that has held an entry and has nothing left
// is Done, and with every served language in that state the overview is done.
func TestStudyOverviewNeverHeldVersusTrulyCompletedDay(t *testing.T) {
	t.Parallel()
	t.Run("an all-empty overview is not done", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.clock.Set(berlinTime(t, 26, 9))
		s.seedWord("de", "buch", berlinTime(t, 27, 8))
		s.seedWord("it", "casa", berlinTime(t, 27, 8))
		response := getAs(t, s.h, "/study", s.cookies)
		require.Equal(t, http.StatusOK, response.Code)
		page := response.Body.String()
		_, rows := overviewRowsFromPage(t, page)
		for _, language := range []string{"de", "it"} {
			require.Contains(t, rows[language], "Nothing yet")
			assert.NotContains(t, rows[language], "Done")
			assert.False(t, s.dayPlan(language, domain.StudyDay(s.clock.Now())).HasHeldEntry())
		}
		assert.NotContains(t, page, `id="study-overview-done"`)
		assert.NotContains(t, page, "You&#39;re done for today")
	})
	t.Run("a truly completed day is done", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.clock.Set(berlinTime(t, 26, 9))
		s.seedWord("de", "haus", berlinTime(t, 26, 8))
		s.seedWord("it", "casa", berlinTime(t, 26, 8))
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
		for _, language := range []string{"de", "it"} {
			plan := s.dayPlan(language, domain.StudyDay(s.clock.Now()))
			require.Len(t, plan.Items, 1)
			s.exec(`UPDATE study_day_plan_item SET completed_at = $2 WHERE owner_id = $1 AND plan_id = $3`,
				s.owner.ID, s.clock.Now(), plan.ID)
		}
		page := getAs(t, s.h, "/study", s.cookies).Body.String()
		_, rows := overviewRowsFromPage(t, page)
		for _, language := range []string{"de", "it"} {
			require.Contains(t, rows[language], "Done")
			assert.Contains(t, rows[language], `study-overview__due--done`)
			assert.NotContains(t, rows[language], "Nothing yet")
		}
		assert.Contains(t, page, `id="study-overview-done"`)
		assert.Contains(t, page, "You&#39;re done for today")
	})
	t.Run("one never-held plan keeps the overview not done", func(t *testing.T) {
		t.Parallel()
		s := newStudyHarness(t)
		s.clock.Set(berlinTime(t, 26, 9))
		s.seedWord("de", "haus", berlinTime(t, 26, 8))
		s.seedWord("it", "casa", berlinTime(t, 27, 8))
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
		plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
		require.Len(t, plan.Items, 1)
		s.exec(`UPDATE study_day_plan_item SET completed_at = $2 WHERE owner_id = $1 AND plan_id = $3`,
			s.owner.ID, s.clock.Now(), plan.ID)
		page := getAs(t, s.h, "/study", s.cookies).Body.String()
		_, rows := overviewRowsFromPage(t, page)
		require.Contains(t, rows["de"], "Done")
		require.Contains(t, rows["it"], "Nothing yet")
		assert.NotContains(t, page, `id="study-overview-done"`)
		assert.NotContains(t, page, "You&#39;re done for today")
	})
}

// Opening the overview is a read: it prepares nothing, records no report,
// and leaves the Last study language alone.
func TestStudyOverviewIsReadOnly(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.seedWord("it", "casa", berlinTime(t, 26, 8))
	require.Equal(t, http.StatusSeeOther, s.report(s.progress()[0], "wrong_word", "held").Code)

	snapshot := func() []int {
		var counts []int
		for _, table := range []string{"study_report", "study_discard", "study_progress", "study_material", "river_job"} {
			var n int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, "SELECT count(*) FROM "+table).Scan(&n))
			counts = append(counts, n)
		}
		return counts
	}
	var reportEnds string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEnds))
	before := snapshot()
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "it"))
	storedBefore, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)

	for range 2 {
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
	}

	assert.Equal(t, before, snapshot(), "opening the overview prepares nothing and records nothing")
	var reportEndsAfter string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEndsAfter))
	assert.Equal(t, reportEnds, reportEndsAfter, "reports are not retired")
	storedAfter, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", storedBefore)
	assert.Equal(t, storedBefore, storedAfter, "the Last study language is unchanged")
}
