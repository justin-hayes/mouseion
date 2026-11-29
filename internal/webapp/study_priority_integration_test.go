//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// threeLanguages is a harness listing Deutsch, fr (fr) and Italiano.
func threeLanguages(t *testing.T) *studyHarness {
	t.Helper()
	s := newStudyHarness(t)
	s.prepared()
	s.seedWord("fr", "maison", "review", berlinTime(t, 27, 8, 0), nil)
	s.seedWord("it", "casa", "review", berlinTime(t, 27, 8, 0), nil)
	return s
}

func (s *studyHarness) move(language, direction string) *httptest.ResponseRecorder {
	s.t.Helper()
	return s.post("/study/priority", url.Values{"language": {language}, "direction": {direction}})
}

// follow gets the page a redirect names, as a browser does: the fragment stays
// on the browser's side.
func (s *studyHarness) follow(response *httptest.ResponseRecorder) *httptest.ResponseRecorder {
	s.t.Helper()
	location, _, _ := strings.Cut(response.Header().Get("Location"), "#")
	return getAs(s.t, s.h, location, s.cookies)
}

func (s *studyHarness) order() []string {
	s.t.Helper()
	languages, _ := s.overviewRows()
	return languages
}

func (s *studyHarness) priorities() map[string]int {
	s.t.Helper()
	positions, err := s.store.StudyLanguagePriorities(s.ctx, s.owner.ID)
	require.NoError(s.t, err)
	return positions
}

func TestStudyOverviewKeepsNameOrderUntilALanguageIsMoved(t *testing.T) {
	s := threeLanguages(t)
	assert.Equal(t, []string{"de", "fr", "it"}, s.order())
	assert.Empty(t, s.priorities(), "showing the order writes nothing")
}

func TestMovingANeverPlacedLanguageRecordsTheGroupThenSwaps(t *testing.T) {
	s := threeLanguages(t)
	response := s.move("it", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?priority=moved&priority_language=it#study-language-it", response.Header().Get("Location"))
	assert.Equal(t, []string{"de", "it", "fr"}, s.order())
	assert.Equal(t, map[string]int{"de": 1, "it": 2, "fr": 3}, s.priorities(), "the group's displayed order was recorded, then swapped")

	page := s.follow(response).Body.String()
	assert.Contains(t, page, "Italiano is now number 2 of 3 of your study languages.")
	assert.Contains(t, page, `id="study-language-it"`)

	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	assert.Equal(t, []string{"it", "de", "fr"}, s.order(), "the order persists and the others keep their relative order")
	require.Equal(t, http.StatusSeeOther, s.move("it", "down").Code)
	require.Equal(t, http.StatusSeeOther, s.move("de", "down").Code)
	assert.Equal(t, []string{"it", "de", "fr"}, s.order())
}

func TestStudyMoveControlsAreHiddenWhereNoMoveApplies(t *testing.T) {
	s := threeLanguages(t)
	_, rows := s.overviewRows()
	assert.NotContains(t, rows["de"], `aria-label="Move Deutsch up"`, "the first row cannot move up")
	assert.Contains(t, rows["de"], `aria-label="Move Deutsch down"`)
	assert.Contains(t, rows["fr"], `aria-label="Move fr (fr) up"`)
	assert.Contains(t, rows["fr"], `aria-label="Move fr (fr) down"`)
	assert.Contains(t, rows["it"], `aria-label="Move Italiano up"`)
	assert.NotContains(t, rows["it"], `aria-label="Move Italiano down"`, "the last row cannot move down")
}

func TestStudyMoveRefusesPastTheEndsWithAMessageAndNoChange(t *testing.T) {
	s := threeLanguages(t)
	response := s.move("de", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Empty(t, s.priorities())
	assert.Contains(t, s.follow(response).Body.String(), "Deutsch is already first.")
	response = s.move("it", "down")
	assert.Empty(t, s.priorities())
	assert.Contains(t, s.follow(response).Body.String(), "Italiano is already last.")
}

func TestStudyMoveRefusesForgedRequests(t *testing.T) {
	s := threeLanguages(t)
	form := url.Values{"language": {"it"}, "direction": {"up"}}
	require.Equal(t, http.StatusForbidden, perform(t, s.h, http.MethodPost, "/study/priority", form, s.cookies).Code, "a missing CSRF token is refused")
	t.Cleanup(cardpolicy.OverrideStudyForTest("xx", false))
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	assert.Equal(t, http.StatusNotFound, s.move("xx", "up").Code, "a language Study does not serve")
	assert.Equal(t, http.StatusNotFound, s.move("el", "up").Code, "a language that is not one of the learner's")
	assert.Equal(t, http.StatusBadRequest, s.move("it", "sideways").Code)
	assert.Empty(t, s.priorities(), "a refusal records nothing")
}

func TestStudyMoveIsOfferedOnlyForServedLanguages(t *testing.T) {
	s := threeLanguages(t)
	t.Cleanup(cardpolicy.OverrideStudyForTest("xx", false))
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	_, rows := s.overviewRows()
	assert.NotContains(t, rows["xx"], "Move")
	assert.NotContains(t, rows["xx"], "/study/priority")
}

func TestStudyMovesWorkInsideThePausedGroupAndPausingKeepsThePlace(t *testing.T) {
	s := threeLanguages(t)
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	require.Equal(t, []string{"it", "de", "fr"}, s.order())
	before := s.priorities()

	s.post("/study/status", url.Values{"language": {"it"}, "status": {"paused"}})
	s.post("/study/status", url.Values{"language": {"fr"}, "status": {"paused"}})
	assert.Equal(t, []string{"de", "it", "fr"}, s.order(), "the Paused group follows the others in its own order")
	assert.Equal(t, before, s.priorities(), "pausing rewrites no position")

	response := s.move("fr", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, []string{"de", "fr", "it"}, s.order())
	page := s.follow(response).Body.String()
	assert.Contains(t, page, "<details open>", "the Paused group is open when the moved row is in it")
	assert.Contains(t, page, "fr (fr) is now number 1 of 2 of your paused languages.")
	assert.Equal(t, http.StatusSeeOther, s.move("fr", "up").Code)
	assert.Equal(t, []string{"de", "fr", "it"}, s.order(), "a move past the group's end changes nothing")

	s.post("/study/status", url.Values{"language": {"it"}, "status": {"acquiring"}})
	s.post("/study/status", url.Values{"language": {"fr"}, "status": {"acquiring"}})
	assert.Equal(t, []string{"fr", "de", "it"}, s.order(), "un-pausing returns each language to the place its position gives")
}

func TestStudyPriorityIsKeptWhenTheLastBookLeavesAndComesBack(t *testing.T) {
	s := threeLanguages(t)
	book := s.seedBookIn("el", "haus", testutil.CorpusWord{Lemma: "σπίτι", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, []string{"de", "fr", "it", "el"}, s.order())
	for range 3 {
		require.Equal(t, http.StatusSeeOther, s.move("el", "up").Code)
	}
	require.Equal(t, []string{"el", "de", "fr", "it"}, s.order())
	require.Equal(t, 1, s.priorities()["el"])

	removed := s.post("/library/books/"+book.ID+"/remove", url.Values{})
	require.Equal(t, http.StatusSeeOther, removed.Code, removed.Body.String())
	assert.NotContains(t, s.order(), "el", "the language left the derived set")
	assert.Equal(t, 1, s.priorities()["el"], "its position stayed")

	s.exec(`UPDATE book_membership SET state = 'active', removed_at = NULL WHERE owner_id = $1 AND book_id = $2`, s.owner.ID, book.ID)
	assert.Equal(t, []string{"el", "de", "fr", "it"}, s.order(), "it returns to its place")
}

func TestStudyPriorityNoticeFollowsTheSavedOrderAndNeverAddsALanguage(t *testing.T) {
	s := threeLanguages(t)
	page := getAs(t, s.h, "/study?priority_language=it&priority=moved", s.cookies).Body.String()
	assert.Contains(t, page, "Italiano is now number 3 of 3 of your study languages.", "the notice follows the saved order")
	assert.NotContains(t, getAs(t, s.h, "/study?priority_language=zz&priority=moved", s.cookies).Body.String(), "is now number")
	assert.NotContains(t, getAs(t, s.h, "/study?priority_language=de&priority=last", s.cookies).Body.String(), "already last")

	require.NoError(t, s.store.SetStudyLanguagePriorities(s.ctx, s.owner.ID, map[string]int{"zz": 1}, s.clock.Now()))
	assert.Equal(t, []string{"de", "fr", "it"}, s.order(), "a position row never adds a language")
}

func TestStudyPriorityLeavesTheDueChipAndStatusesAlone(t *testing.T) {
	s := threeLanguages(t)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	chip := s.assertChipIsTodaysCount("before")
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	assert.Equal(t, chip, s.assertChipIsTodaysCount("after a move"))
	assert.Empty(t, s.studyStatuses()[domain.StudyStatusPaused.Label()])
	for _, status := range s.studyStatuses() {
		assert.Equal(t, domain.StudyStatusAcquiring, status, "placing gives a new row Acquiring")
	}
}
