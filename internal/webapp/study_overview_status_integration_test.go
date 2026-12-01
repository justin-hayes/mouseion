//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func (s *studyHarness) studyStatuses() map[string]domain.StudyStatus {
	s.t.Helper()
	statuses, err := s.store.StudyLanguageStatuses(s.ctx, s.owner.ID)
	require.NoError(s.t, err)
	return statuses
}

func TestStudyOverviewShowsAcquiringUntilAStatusIsChosen(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	_, rows := s.overviewRows()
	assert.Contains(t, rows["de"], `aria-label="Deutsch Study status: Acquiring"`)
	assert.Contains(t, rows["de"], `action="/study/status"`)
	assert.Contains(t, rows["de"], `name="csrf_token"`)
	assert.Empty(t, s.studyStatuses(), "showing the default writes nothing")
}

func TestChoosingAStudyStatusPersistsItAndChangesNothingElse(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.take()
	before, countsBefore := s.progress(), s.counts()

	response := s.post("/study/status", url.Values{"language": {"de"}, "status": {"paused"}})
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	assert.Equal(t, "/study?status=paused&status_language=de", location)
	assert.Equal(t, domain.StudyStatusPaused, s.studyStatuses()["de"])

	page := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, page, "Deutsch is now Paused.")
	_, rows := s.overviewRows()
	assert.Contains(t, rows["de"], `aria-label="Deutsch Study status: Paused"`)
	assert.Equal(t, before, s.progress(), "Study progress is unchanged")
	assert.Equal(t, countsBefore, s.counts(), "Study material is unchanged")

	s.post("/study/status", url.Values{"language": {"de"}, "status": {"maintaining"}})
	assert.Equal(t, domain.StudyStatusMaintaining, s.studyStatuses()["de"], "choosing again replaces the status")
}

func TestStudyStatusRefusesForgedRequests(t *testing.T) {
	// Not parallel: cardpolicy.OverrideStudyForTest switches Study process-wide.
	s := newStudyHarness(t)
	s.prepared()
	response := perform(t, s.h, http.MethodPost, "/study/status", url.Values{"language": {"de"}, "status": {"paused"}}, s.cookies)
	require.Equal(t, http.StatusForbidden, response.Code, "a missing CSRF token is refused")

	restore := cardpolicy.OverrideStudyForTest("xx", false)
	t.Cleanup(restore)
	for name, form := range map[string]struct {
		values url.Values
		code   int
	}{
		"a language Study does not serve":             {url.Values{"language": {"xx"}, "status": {"paused"}}, http.StatusNotFound},
		"a language that is not one of the learner's": {url.Values{"language": {"it"}, "status": {"paused"}}, http.StatusNotFound},
		"a status that does not exist":                {url.Values{"language": {"de"}, "status": {"asleep"}}, http.StatusBadRequest},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, form.code, s.post("/study/status", form.values).Code)
		})
	}
	t.Run("a refusal records nothing", func(t *testing.T) {
		require.Empty(t, s.studyStatuses())
	})
}

func TestStudyStatusNoticeNamesTheSavedStatusAndOnlyForServedLanguages(t *testing.T) {
	// Not parallel: cardpolicy.OverrideStudyForTest switches Study process-wide.
	s := newStudyHarness(t)
	s.prepared()
	s.setStatus(domain.StudyStatusPaused)

	page := getAs(t, s.h, "/study?status_language=de&status=acquiring", s.cookies).Body.String()
	assert.Contains(t, page, "Deutsch is now Paused.", "the notice follows the saved status, not the query")
	assert.NotContains(t, page, "is now Acquiring")

	restore := cardpolicy.OverrideStudyForTest("xx", false)
	t.Cleanup(restore)
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	page = getAs(t, s.h, "/study?status_language=xx&status=paused", s.cookies).Body.String()
	assert.NotContains(t, page, "is now")
}

func TestStudyStatusIsOfferedOnlyForServedLanguages(t *testing.T) {
	// Not parallel: cardpolicy.OverrideStudyForTest switches Study process-wide.
	s := newStudyHarness(t)
	s.prepared()
	restore := cardpolicy.OverrideStudyForTest("xx", false)
	t.Cleanup(restore)
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	_, rows := s.overviewRows()
	assert.NotContains(t, rows["xx"], "<form")
	assert.Contains(t, rows["de"], "<form")
}

func TestStudyStatusSurvivesTheLastBookLeavingAndComingBack(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	book := s.seedBookIn("it", "casa", testutil.CorpusWord{Lemma: "casa", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, http.StatusSeeOther, s.post("/study/status", url.Values{"language": {"it"}, "status": {"paused"}}).Code)

	removed := s.post("/library/books/"+book.ID+"/remove", url.Values{})
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	assert.Equal(t, domain.StudyStatusPaused, s.studyStatuses()["it"], "the language left the derived set, its status did not")

	languages, _ := s.overviewRows()
	assert.NotContains(t, languages, "it", "the language left the derived set")

	// The Book comes back (Add itself is covered elsewhere): membership is active again.
	s.exec(`UPDATE book_membership SET state = 'active', removed_at = NULL WHERE owner_id = $1 AND book_id = $2`, s.owner.ID, book.ID)
	_, rows := s.overviewRows()
	assert.Contains(t, rows["it"], `aria-label="Italiano Study status: Paused"`)
}
