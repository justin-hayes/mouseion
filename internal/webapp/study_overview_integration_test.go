//go:build integration

package webapp

import (
	"net/http"
	"regexp"
	"strconv"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var studyOverviewRowPattern = regexp.MustCompile(`(?s)<li class="study-overview__row" id="[^"]*" data-language="([^"]+)">(.*?)</li>`)

// overviewRows is the languages the Study overview lists, in page order.
func (s *studyHarness) overviewRows() (languages []string, rows map[string]string) {
	s.t.Helper()
	response := getAs(s.t, s.h, "/study", s.cookies)
	require.Equal(s.t, http.StatusOK, response.Code)
	rows = map[string]string{}
	for _, match := range studyOverviewRowPattern.FindAllStringSubmatch(response.Body.String(), -1) {
		languages = append(languages, match[1])
		rows[match[1]] = match[2]
	}
	return languages, rows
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
	s.clock.Set(berlinTime(t, 26, 9, 0))
	for i := range 3 {
		s.seedWord("de", "de-"+strconv.Itoa(i), "review", berlinTime(t, 26, 8, 0), nil)
	}
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	s.seedWord("fr", "maison", "review", berlinTime(t, 27, 8, 0), nil) // tomorrow's
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)

	languages, rows := s.overviewRows()
	// French, German, Italian by language name; the unserved language last.
	assert.Equal(t, []string{"fr", "de", "it", "xx"}, languages)
	assert.Contains(t, s.overviewDeRow(), "3 reviews due")
	assert.Contains(t, rows["de"], `href="/de/study"`)
	assert.Contains(t, rows["it"], "1 review due")
	assert.Contains(t, rows["it"], `href="/it/study"`)
	assert.Contains(t, rows["fr"], "Done", "a language with nothing due today is Done")
	assert.NotContains(t, rows["fr"], "review due")
	assert.Contains(t, rows["xx"], "Study not available yet")
	assert.NotContains(t, rows["xx"], "review", "an unserved language has no count")
	assert.NotContains(t, rows["xx"], `href="/xx/study"`, "and no link to Today")
}

// Opening the overview is a read: it prepares nothing, records no report or
// batch offer, and leaves the Last study language alone.
func TestStudyOverviewIsReadOnly(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	s.seedWord("it", "casa", "review", berlinTime(t, 26, 8, 0), nil)
	require.Equal(t, http.StatusSeeOther, s.report(s.progress()[0], "wrong_word", "held").Code)

	snapshot := func() []int {
		var counts []int
		for _, table := range []string{"study_batch_ledger", "study_report", "study_discard", "study_progress", "study_material", "river_job"} {
			var n int
			require.NoError(t, s.store.Pool().QueryRow(s.ctx, "SELECT count(*) FROM "+table).Scan(&n))
			counts = append(counts, n)
		}
		return counts
	}
	var reportEnds, ledgers string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEnds))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(l::text, ','), '') FROM study_batch_ledger l`).Scan(&ledgers))
	before := snapshot()
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "it"))
	storedBefore, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)

	for range 2 {
		require.Equal(t, http.StatusOK, getAs(t, s.h, "/study", s.cookies).Code)
	}

	assert.Equal(t, before, snapshot(), "opening the overview prepares nothing and records nothing")
	var reportEndsAfter, ledgersAfter string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(r::text, ','), '') FROM study_report r`).Scan(&reportEndsAfter))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `SELECT coalesce(string_agg(l::text, ','), '') FROM study_batch_ledger l`).Scan(&ledgersAfter))
	assert.Equal(t, reportEnds, reportEndsAfter, "reports are not retired")
	assert.Equal(t, ledgers, ledgersAfter, "no batch offer is recorded")
	storedAfter, err := s.store.GetStoredActiveStudyLanguage(s.ctx, s.owner.ID)
	require.NoError(t, err)
	assert.Equal(t, "it", storedBefore)
	assert.Equal(t, storedBefore, storedAfter, "the Last study language is unchanged")
}
