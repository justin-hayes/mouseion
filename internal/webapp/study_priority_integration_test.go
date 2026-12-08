//go:build integration

package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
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

func TestStudyOverviewKeepsNameOrderUntilALanguageIsMoved(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	assert.Equal(t, []string{"fr", "de", "it"}, s.order())
	assert.Empty(t, s.priorities(), "showing the order writes nothing")
}

func TestMovingANeverPlacedLanguageRecordsTheGroupThenSwaps(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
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
}

func TestStudyMoveControlsAreHiddenWhereNoMoveApplies(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	_, rows := s.overviewRows()
	t.Run("the first row cannot move up", func(t *testing.T) {
		require.NotContains(t, rows["fr"], `aria-label="Move French up"`)
		require.Contains(t, rows["fr"], `aria-label="Move French down"`)
	})
	t.Run("a middle row moves either way", func(t *testing.T) {
		require.Contains(t, rows["de"], `aria-label="Move German up"`)
		require.Contains(t, rows["de"], `aria-label="Move German down"`)
	})
	t.Run("the last row cannot move down", func(t *testing.T) {
		require.Contains(t, rows["it"], `aria-label="Move Italian up"`)
		require.NotContains(t, rows["it"], `aria-label="Move Italian down"`)
	})
	t.Run("the buttons read Move up and Move down", func(t *testing.T) {
		require.Contains(t, rows["de"], ">Move up</button>")
		require.Contains(t, rows["de"], ">Move down</button>")
	})
}

func TestStudyMoveRefusesPastTheEndsWithAMessageAndNoChange(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	t.Run("first", func(t *testing.T) {
		response := s.move("fr", "up")
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, s.priorities())
		assert.Contains(t, s.follow(response).Body.String(), "French is already first.")
	})
	t.Run("last", func(t *testing.T) {
		response := s.move("it", "down")
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Empty(t, s.priorities())
		assert.Contains(t, s.follow(response).Body.String(), "Italian is already last.")
	})
}

func TestStudyMoveRefusesForgedRequests(t *testing.T) {
	t.Parallel()
	s := seedThreeStudyLanguages(t, newStudyHarnessWithout(t, "xx"))
	form := url.Values{"language": {"it"}, "direction": {"up"}}
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	t.Run("a missing CSRF token", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, perform(t, s.h, http.MethodPost, "/study/priority", form, s.cookies).Code)
	})
	t.Run("a language Study does not serve", func(t *testing.T) {
		response := s.move("xx", "up")
		require.Equal(t, http.StatusNotFound, response.Code)
		assert.Contains(t, response.Body.String(), "Study priority applies only to the study languages Study serves.")
		assert.Contains(t, response.Body.String(), `href="/study"`, "the page leads back to Study")
	})
	t.Run("a language that is not one of the learner's", func(t *testing.T) {
		assert.Equal(t, http.StatusNotFound, s.move("el", "up").Code)
	})
	t.Run("an unknown direction", func(t *testing.T) {
		response := s.move("it", "sideways")
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "Nothing was changed.")
		assert.Contains(t, response.Body.String(), `href="/study"`)
	})
	assert.Empty(t, s.priorities(), "a refusal records nothing")
}

func TestStudyMoveIsOfferedOnlyForServedLanguages(t *testing.T) {
	t.Parallel()
	s := seedThreeStudyLanguages(t, newStudyHarnessWithout(t, "xx"))
	s.seedWord("xx", "unserved", "review", berlinTime(t, 26, 8, 0), nil)
	_, rows := s.overviewRows()
	assert.NotContains(t, rows["xx"], "Move")
	assert.NotContains(t, rows["xx"], "/study/priority")
}

func TestStudyMovesWorkInsideThePausedGroupAndPausingKeepsThePlace(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	require.Equal(t, []string{"it", "fr", "de"}, s.order())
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
	assert.Contains(t, page, "French is now number 1 of 2 of your paused languages.")
	assert.Equal(t, http.StatusSeeOther, s.move("fr", "up").Code)
	assert.Equal(t, []string{"de", "fr", "it"}, s.order(), "a move past the group's end changes nothing")

	s.post("/study/status", url.Values{"language": {"it"}, "status": {"acquiring"}})
	s.post("/study/status", url.Values{"language": {"fr"}, "status": {"acquiring"}})
	assert.Equal(t, []string{"fr", "it", "de"}, s.order(), "un-pausing returns each language to the place its position gives")
}

func TestStudyPriorityIsKeptWhenTheLastBookLeavesAndComesBack(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	book := s.seedBookIn("el", "haus", testutil.CorpusWord{Lemma: "σπίτι", UPOS: "NOUN", Occurrences: 2})
	require.Equal(t, []string{"fr", "de", "el", "it"}, s.order())
	for range 3 {
		require.Equal(t, http.StatusSeeOther, s.move("el", "up").Code)
	}
	require.Equal(t, []string{"el", "fr", "de", "it"}, s.order())
	require.Equal(t, 1, s.priorities()["el"])

	// Reading no longer offers Remove, so the store operation is called
	// directly to end the Book's membership.
	require.NoError(t, s.store.RemoveBookFromMyBooks(s.ctx, s.owner.ID, book.ID))
	assert.NotContains(t, s.order(), "el", "the language left the derived set")
	assert.Equal(t, 1, s.priorities()["el"], "its position stayed")

	s.exec(`UPDATE book_membership SET state = 'active', removed_at = NULL WHERE owner_id = $1 AND book_id = $2`, s.owner.ID, book.ID)
	assert.Equal(t, []string{"el", "fr", "de", "it"}, s.order(), "it returns to its place")
}

func TestStudyPriorityNoticeFollowsTheSavedOrderAndNeverAddsALanguage(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	t.Run("the notice follows the saved order", func(t *testing.T) {
		page := getAs(t, s.h, "/study?priority_language=it&priority=moved", s.cookies).Body.String()
		assert.Contains(t, page, "Italian is now number 3 of 3 of your study languages.")
	})
	t.Run("a language that is not listed gets no notice", func(t *testing.T) {
		assert.NotContains(t, getAs(t, s.h, "/study?priority_language=zz&priority=moved", s.cookies).Body.String(), "is now number")
	})
	t.Run("an outcome the order does not bear out gets no notice", func(t *testing.T) {
		assert.NotContains(t, getAs(t, s.h, "/study?priority_language=de&priority=last", s.cookies).Body.String(), "already last")
	})
	t.Run("an unknown outcome gets no notice", func(t *testing.T) {
		assert.NotContains(t, getAs(t, s.h, "/study?priority_language=de&priority=bogus", s.cookies).Body.String(), "is now number")
	})

	require.NoError(t, s.store.SetStudyLanguagePriorities(s.ctx, s.owner.ID, map[string]int{"zz": 1}, s.clock.Now()))
	assert.Equal(t, []string{"fr", "de", "it"}, s.order(), "a position row never adds a language")
}

func TestStudyPriorityLeavesTheDueChipAndStatusesAlone(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	s.clock.Set(berlinTime(t, 26, 9, 0))
	chip := s.assertChipIsTodaysCount("before")
	require.Equal(t, http.StatusSeeOther, s.move("it", "up").Code)
	assert.Equal(t, chip, s.assertChipIsTodaysCount("after a move"))
	assert.Empty(t, s.studyStatuses()[domain.StudyStatusPaused.Label()])
	for language, status := range s.studyStatuses() {
		assert.Equal(t, domain.StudyStatusAcquiring, status, "placing gives %s Acquiring", language)
	}
}

func TestStudyMoveInPausedKeepsTheOtherGroupsPlaces(t *testing.T) {
	t.Parallel()
	s := threeLanguages(t)
	s.seedWord("el", "σπίτι", "review", berlinTime(t, 27, 8, 0), nil)
	require.NoError(t, s.store.SetStudyLanguagePriorities(s.ctx, s.owner.ID, map[string]int{"de": 1, "it": 2, "el": 3}, s.clock.Now()))
	require.Equal(t, []string{"de", "it", "el", "fr"}, s.order())
	s.post("/study/status", url.Values{"language": {"el"}, "status": {"paused"}})
	s.post("/study/status", url.Values{"language": {"fr"}, "status": {"paused"}})
	require.Equal(t, []string{"de", "it", "el", "fr"}, s.order())

	response := s.move("fr", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	t.Run("the recorded places are distinct across both groups", func(t *testing.T) {
		assert.Equal(t, map[string]int{"de": 1, "it": 2, "fr": 3, "el": 4}, s.priorities())
	})
	t.Run("the Paused group shows the move", func(t *testing.T) {
		assert.Equal(t, []string{"de", "it", "fr", "el"}, s.order())
	})
	t.Run("un-pausing a language lands it after the active ones it followed", func(t *testing.T) {
		s.post("/study/status", url.Values{"language": {"el"}, "status": {"acquiring"}})
		assert.Equal(t, []string{"de", "it", "el", "fr"}, s.order())
	})
}
