package webapp

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// moveStudyLanguage posts one Move up or Move down request as the fixture
// learner. An empty token leaves it out, as a forged request would.
func moveStudyLanguage(t *testing.T, h http.Handler, cookies []*http.Cookie, token, language, direction string) *httptest.ResponseRecorder {
	t.Helper()
	form := url.Values{"language": {language}, "direction": {direction}}
	if token != "" {
		form.Set("csrf_token", token)
	}
	return performReadingRequest(t, h, http.MethodPost, "/study/priority", form, cookies)
}

// followedPage gets the page a redirect names, as a browser does: the fragment
// stays on the browser's side.
func followedPage(t *testing.T, h http.Handler, cookies []*http.Cookie, response *httptest.ResponseRecorder) string {
	t.Helper()
	location, _, _ := strings.Cut(response.Header().Get("Location"), "#")
	return getAs(t, h, location, cookies).Body.String()
}

// A forged request, a language outside the learner's list, a language Study
// does not serve and an unknown direction are refused with a page that says
// what happened, and record nothing.
func TestStudyMoveRefusesRequestsItCannotCarryOut(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)

	t.Run("a missing CSRF token", func(t *testing.T) {
		assert.Equal(t, http.StatusForbidden, moveStudyLanguage(t, h, cookies, "", "it", "up").Code)
	})
	t.Run("a language that is not one of the learner's", func(t *testing.T) {
		response := moveStudyLanguage(t, h, cookies, token, "el", "up")
		require.Equal(t, http.StatusNotFound, response.Code)
		assert.Contains(t, response.Body.String(), "Study priority applies only to the study languages Study serves.")
		assert.Contains(t, response.Body.String(), `href="/study"`, "the page leads back to Study")
	})
	t.Run("an unknown direction", func(t *testing.T) {
		response := moveStudyLanguage(t, h, cookies, token, "it", "sideways")
		require.Equal(t, http.StatusBadRequest, response.Code)
		assert.Contains(t, response.Body.String(), "Nothing was changed.")
		assert.Contains(t, response.Body.String(), `href="/study"`)
	})
	t.Run("a language Study does not serve", func(t *testing.T) {
		// The same learner's languages, with Italian unserved instead.
		unserved, unservedCookies, unservedToken, unservedStore := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
			services.StudyAvailable = func(language string) bool { return language != "it" }
		})
		response := moveStudyLanguage(t, unserved, unservedCookies, unservedToken, "it", "up")
		require.Equal(t, http.StatusNotFound, response.Code)
		assert.Contains(t, response.Body.String(), "Study priority applies only to the study languages Study serves.")
		positions, err := unservedStore.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, positions, "refusing an unserved language records nothing")
	})

	positions, err := store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Empty(t, positions, "a refusal records nothing")
}

// A move records the group's displayed order and swaps the language with its
// neighbour, and the overview the redirect names shows the language in its new
// place. Moving a language past either end of its group says so and records
// nothing.
func TestStudyMoveRecordsTheOrderAndTheOverviewFollowsIt(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)

	t.Run("listening writes nothing", func(t *testing.T) {
		page := getAs(t, h, "/study", cookies).Body.String()
		french, german, italian := strings.Index(page, `id="study-language-fr"`), strings.Index(page, `id="study-language-de"`), strings.Index(page, `id="study-language-it"`)
		require.True(t, french >= 0 && german > french && italian > german, "the overview starts in name order")
		positions, err := store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, positions)
	})

	response := moveStudyLanguage(t, h, cookies, token, "it", "up")
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/study?priority=moved&priority_language=it#study-language-it", response.Header().Get("Location"))
	positions, err := store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"fr": 1, "it": 2, "de": 3}, positions, "the group's displayed order was recorded, then swapped")

	page := followedPage(t, h, cookies, response)
	assert.Contains(t, page, "Italian is now number 2 of 3 of your study languages.")
	assert.Contains(t, page, `id="study-language-it"`)

	require.Equal(t, http.StatusSeeOther, moveStudyLanguage(t, h, cookies, token, "it", "up").Code)
	positions, err = store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"it": 1, "fr": 2, "de": 3}, positions)
	assert.Contains(t, getAs(t, h, "/study?priority=moved&priority_language=it", cookies).Body.String(),
		"Italian is now number 1 of 3 of your study languages.", "the notice names the place the saved order gives the language")
}

// A move past either end of a language's group says so on the overview and
// records nothing.
func TestStudyMovePastTheEndsSaysSoAndRecordsNothing(t *testing.T) {
	t.Parallel()
	h, cookies, token, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)

	t.Run("first", func(t *testing.T) {
		response := moveStudyLanguage(t, h, cookies, token, "fr", "up")
		require.Equal(t, http.StatusSeeOther, response.Code)
		positions, err := store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, positions)
		assert.Contains(t, followedPage(t, h, cookies, response), "French is already first.")
	})
	t.Run("last", func(t *testing.T) {
		response := moveStudyLanguage(t, h, cookies, token, "it", "down")
		require.Equal(t, http.StatusSeeOther, response.Code)
		positions, err := store.StudyLanguagePriorities(t.Context(), fixtures.OwnerID)
		require.NoError(t, err)
		assert.Empty(t, positions)
		assert.Contains(t, followedPage(t, h, cookies, response), "Italian is already last.")
	})
}

// A position row for a language that is not one of the learner's never adds a
// language to the overview or moves one into its order.
func TestStudyOverviewIgnoresAPositionForALanguageThatIsNotListed(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
	require.NoError(t, store.SetStudyLanguagePriorities(t.Context(), fixtures.OwnerID, map[string]int{"zz": 1}, time.Now()))

	page := getAs(t, h, "/study", cookies).Body.String()
	require.NotContains(t, page, `id="study-language-zz"`)
	french, german, italian := strings.Index(page, `id="study-language-fr"`), strings.Index(page, `id="study-language-de"`), strings.Index(page, `id="study-language-it"`)
	require.True(t, french >= 0 && german > french && italian > german, "the listed languages keep their name order")
}

// The notice a move leaves on the overview names the place the saved order
// gives the language, and is left off when the query does not describe a
// listed, served language or the save did not produce the outcome it claims.
func TestStudyPriorityNoticeFollowsTheListedRows(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Group: domain.StudyPriorityActive, Place: 1, GroupSize: 3, CanMoveDown: true},
		{Language: "de", Label: "German", Available: true, Group: domain.StudyPriorityActive, Place: 2, GroupSize: 3, CanMoveUp: true, CanMoveDown: true},
		{Language: "it", Label: "Italian", Available: true, Group: domain.StudyPriorityActive, Place: 3, GroupSize: 3, CanMoveUp: true},
		{Language: "el", Label: "Greek", Available: true, Group: domain.StudyPriorityPaused, Place: 1, GroupSize: 2, CanMoveDown: true},
		{Language: "ru", Label: "Russian", Available: true, Group: domain.StudyPriorityPaused, Place: 2, GroupSize: 2, CanMoveUp: true},
		{Language: "xx", Label: "Klingon", Available: false, Group: domain.StudyPriorityUnserved},
	}
	tests := []struct {
		name   string
		query  url.Values
		notice string
	}{
		{
			name:   "a moved language names its place in the study languages",
			query:  url.Values{"priority_language": {"de"}, "priority": {"moved"}},
			notice: "German is now number 2 of 3 of your study languages.",
		},
		{
			name:   "a moved paused language names its place in the paused languages",
			query:  url.Values{"priority_language": {"el"}, "priority": {"moved"}},
			notice: "Greek is now number 1 of 2 of your paused languages.",
		},
		{
			name:   "first is said only when the order agrees",
			query:  url.Values{"priority_language": {"fr"}, "priority": {"first"}},
			notice: "French is already first.",
		},
		{
			name:  "a language that can move up is not first",
			query: url.Values{"priority_language": {"de"}, "priority": {"first"}},
		},
		{
			name:   "last is said only when the order agrees",
			query:  url.Values{"priority_language": {"it"}, "priority": {"last"}},
			notice: "Italian is already last.",
		},
		{
			name:  "a language that can move down is not last",
			query: url.Values{"priority_language": {"de"}, "priority": {"last"}},
		},
		{
			name:  "a language that is not listed gets no notice",
			query: url.Values{"priority_language": {"zz"}, "priority": {"moved"}},
		},
		{
			name:  "a language Study does not serve gets no notice",
			query: url.Values{"priority_language": {"xx"}, "priority": {"moved"}},
		},
		{
			name:  "an unknown outcome gets no notice",
			query: url.Values{"priority_language": {"de"}, "priority": {"bogus"}},
		},
		{
			name:  "no query gets no notice",
			query: url.Values{},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.notice, studyPriorityNotice(tt.query, rows))
		})
	}
}

// The overview gives each served row its place in its group and whether a move
// applies: the first row cannot move up, the last cannot move down, a group of
// one can do neither, and a language Study does not serve gets no place.
func TestStudyOverviewPlacesMarkTheEndsOfEachGroup(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "fr", Label: "French", Available: true, Group: domain.StudyPriorityActive},
		{Language: "de", Label: "German", Available: true, Group: domain.StudyPriorityActive},
		{Language: "it", Label: "Italian", Available: true, Group: domain.StudyPriorityActive},
		{Language: "el", Label: "Greek", Available: true, Group: domain.StudyPriorityPaused},
		{Language: "xx", Label: "Klingon", Available: false, Group: domain.StudyPriorityUnserved},
	}
	studyOverviewPlaces(rows)

	t.Run("the first row of a group cannot move up", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, rows[0].Place)
		assert.Equal(t, 3, rows[0].GroupSize)
		assert.False(t, rows[0].CanMoveUp)
		assert.True(t, rows[0].CanMoveDown)
	})
	t.Run("a middle row moves either way", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 2, rows[1].Place)
		assert.True(t, rows[1].CanMoveUp)
		assert.True(t, rows[1].CanMoveDown)
	})
	t.Run("the last row of a group cannot move down", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 3, rows[2].Place)
		assert.Equal(t, 3, rows[2].GroupSize)
		assert.True(t, rows[2].CanMoveUp)
		assert.False(t, rows[2].CanMoveDown)
	})
	t.Run("a group of one can do neither", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, 1, rows[3].Place)
		assert.Equal(t, 1, rows[3].GroupSize)
		assert.False(t, rows[3].CanMoveUp)
		assert.False(t, rows[3].CanMoveDown)
	})
	t.Run("an unserved row gets no place and no move", func(t *testing.T) {
		t.Parallel()
		assert.Zero(t, rows[4].Place)
		assert.Zero(t, rows[4].GroupSize)
		assert.False(t, rows[4].CanMoveUp)
		assert.False(t, rows[4].CanMoveDown)
	})
}

// The Paused group opens only when the moved language is in it.
func TestStudyPriorityPausedOpensOnlyForAPausedRow(t *testing.T) {
	t.Parallel()
	rows := []studyOverviewRow{
		{Language: "de", Label: "German", Available: true, Group: domain.StudyPriorityActive},
		{Language: "el", Label: "Greek", Available: true, Group: domain.StudyPriorityPaused},
		{Language: "xx", Label: "Klingon", Available: false, Group: domain.StudyPriorityUnserved},
	}
	tests := []struct {
		name  string
		query url.Values
		want  bool
	}{
		{name: "a paused row opens it", query: url.Values{"priority_language": {"el"}}, want: true},
		{name: "an active row does not", query: url.Values{"priority_language": {"de"}}},
		{name: "a language that is not listed does not", query: url.Values{"priority_language": {"zz"}}},
		{name: "a language Study does not serve does not", query: url.Values{"priority_language": {"xx"}}},
		{name: "no query does not", query: url.Values{}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, studyPriorityPausedOpen(tt.query, rows))
		})
	}
}
