//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// threeLanguages is a harness listing French, German and Italian.
func threeLanguages(t *testing.T) *studyHarness {
	t.Helper()
	return seedThreeStudyLanguages(t, newStudyHarness(t))
}

// seedThreeStudyLanguages prepares the harness and seeds French and Italian
// into it, on top of the German it starts with.
func seedThreeStudyLanguages(t *testing.T, s *studyHarness) *studyHarness {
	t.Helper()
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

// The essential priority path: the Study overview lists the learner's
// languages in name order until a move records their order, the overview then
// shows the moved language and its place, and the move changes no Study status
// or due count.
func TestMovingALanguageReordersTheOverviewAndPersists(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	chip := s.assertChipIsTodaysCount("before")
	assert.Equal(t, []string{"fr", "de", "it"}, s.order())
	assert.Empty(t, s.priorities(), "showing the order writes nothing")

	response := s.move("it", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?priority=moved&priority_language=it#study-language-it", response.Header().Get("Location"))
	assert.Equal(t, []string{"fr", "it", "de"}, s.order())
	assert.Equal(t, map[string]int{"fr": 1, "it": 2, "de": 3}, s.priorities(), "the group's displayed order was recorded, then swapped")

	page := s.follow(response).Body.String()
	assert.Contains(t, page, "Italian is now number 2 of 3 of your study languages.")
	assert.Contains(t, page, `id="study-language-it"`)

	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	assert.Equal(t, []string{"it", "fr", "de"}, s.order(), "the order persists and the others keep their relative order")
	require.Equal(t, http.StatusSeeOther, s.move("it", "down").Code)
	require.Equal(t, http.StatusSeeOther, s.move("fr", "down").Code)
	assert.Equal(t, []string{"it", "fr", "de"}, s.order())

	assert.Equal(t, chip, s.assertChipIsTodaysCount("after a move"))
	for language, status := range s.studyStatuses() {
		assert.Equal(t, domain.StudyStatusAcquiring, status, "placing gives %s Acquiring", language)
	}
}

// The essential Paused path: a move inside the Paused group keeps both groups'
// places, opens the group on the moved row, and un-pausing returns a language
// to the place its position gives.
func TestMovesInsideThePausedGroupKeepBothGroupsPlaces(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	s.seedWord("el", "σπίτι", "review", berlinTime(t, 27, 8, 0), nil)
	require.NoError(t, s.store.SetStudyLanguagePriorities(s.ctx, s.owner.ID, map[string]int{"de": 1, "it": 2, "el": 3}, s.clock.Now()))
	require.Equal(t, []string{"de", "it", "el", "fr"}, s.order())
	s.post("/study/status", url.Values{"language": {"el"}, "status": {"paused"}})
	s.post("/study/status", url.Values{"language": {"fr"}, "status": {"paused"}})
	require.Equal(t, []string{"de", "it", "el", "fr"}, s.order())
	assert.Equal(t, map[string]int{"de": 1, "it": 2, "el": 3}, s.priorities(), "pausing rewrites no position")

	response := s.move("fr", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	t.Run("the recorded places are distinct across both groups", func(t *testing.T) {
		assert.Equal(t, map[string]int{"de": 1, "it": 2, "fr": 3, "el": 4}, s.priorities())
	})
	t.Run("the Paused group shows the move", func(t *testing.T) {
		assert.Equal(t, []string{"de", "it", "fr", "el"}, s.order())
	})
	page := s.follow(response).Body.String()
	assert.Contains(t, page, "<details open>", "the Paused group is open when the moved row is in it")
	assert.Contains(t, page, "French is now number 1 of 2 of your paused languages.")
	t.Run("a move past the group's end changes nothing", func(t *testing.T) {
		assert.Equal(t, http.StatusSeeOther, s.move("fr", "up").Code)
		assert.Equal(t, []string{"de", "it", "fr", "el"}, s.order())
	})
	t.Run("un-pausing a language lands it after the active ones it followed", func(t *testing.T) {
		s.post("/study/status", url.Values{"language": {"el"}, "status": {"acquiring"}})
		assert.Equal(t, []string{"de", "it", "el", "fr"}, s.order())
	})
}
