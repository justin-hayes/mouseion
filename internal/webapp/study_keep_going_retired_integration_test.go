//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retiredKeepGoingStateSnapshot captures every stored Study table a retired
// Keep going address or form post must leave untouched.
func retiredKeepGoingStateSnapshot(t *testing.T, s *studyHarness) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{
		"study_progress", "study_material", "study_review_log",
		"study_day_plan", "study_day_plan_item",
		"study_production_progress", "study_production_review_log", "study_production_choice",
		"study_discard", "study_report", "study_language_setting",
		"study_review_context", "study_already_known_event",
	} {
		var rows string
		query := fmt.Sprintf(`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM %s t`, table)
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, query).Scan(&rows), table)
		fmt.Fprintf(&b, "%s:\n%s\n", table, rows)
	}
	var jobs string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM river_job t`).Scan(&jobs))
	fmt.Fprintf(&b, "river_job:\n%s\n", jobs)
	return b.String()
}

// TestRetiredStudyKeepGoingAddressesRedirectAndRecordNothing covers every old
// Keep going GET address: prefixed and unprefixed, any old query, the Last
// study language, a valid ?language=, an unavailable prefix falling back to the
// Last study language, and a learner with no study language going to the Study
// overview. No request changes stored state.
func TestRetiredStudyKeepGoingAddressesRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus"}, map[string]float64{"haus": 4.2})
	word := s.seedProductionWords("haus")["haus"]
	s.seedDueProductionReview(word, s.clock.Now().Add(-time.Hour))
	s.seedMatureWord("it", "casa")
	page := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "de"))
	before := retiredKeepGoingStateSnapshot(t, s)

	for _, tc := range []struct{ name, path, location string }{
		{"prefixed session", "/de/study/keep-going", "/de/study"},
		{"prefixed drops the answer, card and reveal query", "/de/study/keep-going?answer=1&keep-going=1&keep-going-start=1&card=p-1&production=1&context_kind=introducing&context_id=ctx-1", "/de/study"},
		{"unprefixed uses the Last study language", "/study/keep-going?answer=1", "/de/study"},
		{"unprefixed uses a valid ?language=", "/study/keep-going?language=it&card=p-1", "/it/study"},
		{"prefixed ignores ?language=", "/de/study/keep-going?language=it&answer=1", "/de/study"},
		{"unavailable prefix falls back to the Last study language", "/fr/study/keep-going?answer=1", "/de/study"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, s.h, tc.path, s.cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.path)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.path)
		})
	}
	assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s), "retired Keep going addresses write nothing")

	empty := createAccount(t, s.ctx, s.store, "retired-keep-going-empty", "empty-password")
	emptyCookies, _ := loginCookies(t, s.h, empty.Username, "empty-password")
	for _, path := range []string{"/study/keep-going", "/study/keep-going?answer=1", "/de/study/keep-going?answer=1"} {
		response := getAs(t, s.h, path, emptyCookies)
		require.Equal(t, http.StatusSeeOther, response.Code, path)
		assert.Equal(t, "/study", response.Header().Get("Location"), path)
	}
}

// TestRetiredStudyKeepGoingFormPostsRedirectAndRecordNothing posts the old Keep
// going forms to every shared Study action route: each detects the old
// keep-going marker, redirects to the language's Today session, and records
// nothing.
func TestRetiredStudyKeepGoingFormPostsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	s := newPlanProductionHarness(t, []string{"haus", "buch", "maus"}, map[string]float64{"haus": 4.2, "buch": 4.2, "maus": 4.2})
	s.h.services.StudyAvailable = func(language string) bool { return language == "de" }
	words := s.seedProductionWords("haus", "buch", "maus")
	s.makeRecognitionCardDue(words["buch"].ID)
	s.seedDueProductionReview(words["haus"], s.clock.Now().Add(-time.Hour))
	change, err := s.store.SetStudyProductionChoice(s.ctx, s.owner.ID, "de", words["maus"].ID, domain.StudyProductionExclude, s.clock.Now())
	require.NoError(t, err)
	undoToken, err := s.h.signStudyProductionChoiceUndo(s.owner.ID, "de", change)
	require.NoError(t, err)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study", s.cookies).Code)

	buch := s.progressByID(words["buch"].ID)
	haus := s.progressByID(words["haus"].ID)
	production, ok := s.productionProgress(haus.ID)
	require.True(t, ok)
	before := retiredKeepGoingStateSnapshot(t, s)

	forms := []struct {
		name, path string
		form       url.Values
	}{
		{"old grade", "/study/grades", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "grade": {"got-it"},
		}},
		{"old grade with reveal and card markers", "/study/grades", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "keep-going-start": {"1"}, "card": {buch.ID},
			"production": {"1"}, "context_kind": {"introducing"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "grade": {"got-it"},
		}},
		{"old Already known", "/study/already-known", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)},
		}},
		{"old Discard", "/study/discards", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "material": {buch.MaterialID},
		}},
		{"old Discard Undo", "/study/discards/00000000-0000-0000-0000-000000000001/undo", url.Values{
			"language": {"de"}, "keep-going": {"1"},
		}},
		{"old Discard Restore", "/study/discards/00000000-0000-0000-0000-000000000001/restore", url.Values{
			"language": {"de"}, "keep-going": {"1"},
		}},
		{"old Report", "/study/reports", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "material": {buch.MaterialID},
			"kind": {"unsuitable_context"}, "context_kind": {"introducing"},
		}},
		{"old Report Undo", "/study/reports/00000000-0000-0000-0000-000000000001/undo", url.Values{
			"language": {"de"}, "keep-going": {"1"},
		}},
		{"old Report Next", "/study/reports/00000000-0000-0000-0000-000000000001/next", url.Values{
			"language": {"de"}, "keep-going": {"1"},
		}},
		{"old Report Dismiss", "/study/reports/00000000-0000-0000-0000-000000000001/dismiss", url.Values{
			"language": {"de"}, "keep-going": {"1"},
		}},
		{"old Production grade", "/study/production/grades", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {haus.ID},
			"reps": {strconv.FormatInt(production.Memory.Reps, 10)}, "grade": {"got-it"},
			"context_kind": {"introducing"}, "material": {haus.MaterialID},
		}},
		{"old Production choice", "/study/production/choices", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {haus.ID},
			"choice": {"exclude"}, "source": {"production"},
		}},
		{"old Production choice Undo with reveal markers", "/study/production/choices/undo", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "card": {haus.ID},
			"production": {"1"}, "context_kind": {"review-context"}, "context_id": {"ctx-1"},
			"undo_token": {undoToken},
		}},
		{"old start marker on a form", "/study/grades", url.Values{
			"language": {"de"}, "keep-going-start": {"1"}, "progress": {buch.ID},
			"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "grade": {"got-it"},
		}},
	}
	for _, tc := range forms {
		t.Run(tc.name, func(t *testing.T) {
			response := s.post(tc.path, tc.form)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, "/de/study", response.Header().Get("Location"), tc.name)
			assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s), tc.name+" records nothing")
		})
	}

	// Forged CSRF stays refused and records nothing.
	forged := perform(t, s.h, http.MethodPost, "/study/grades", url.Values{
		"csrf_token": {"forged"}, "language": {"de"}, "keep-going": {"1"}, "progress": {buch.ID},
		"reps": {strconv.FormatInt(buch.Memory.Reps, 10)}, "grade": {"got-it"},
	}, s.cookies)
	require.Equal(t, http.StatusForbidden, forged.Code)
	assert.Empty(t, forged.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s))

	// An unserved language is refused before any redirect and records nothing.
	unserved := perform(t, s.h, http.MethodPost, "/study/grades", url.Values{
		"csrf_token": {s.cookies[0].Value}, "language": {"nl"}, "keep-going": {"1"},
	}, s.cookies)
	require.Equal(t, http.StatusNotFound, unserved.Code)
	assert.Empty(t, unserved.Header().Get("Location"))
	assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s))
}

// TestRetiredStudyKeepGoingNewWordFormPostsRedirectAndRecordNothing anchors the
// old marker check on an offered introduction, where grades, Already known,
// Discard and Report would otherwise record an answer, progress change or
// report.
func TestRetiredStudyKeepGoingNewWordFormPostsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.clock.Set(berlinTime(t, 25, 9))
	s.prepared()
	card := s.currentCard()
	plan := s.dayPlan("de", domain.StudyDay(s.clock.Now()))
	var entry domain.StudyDayPlanItem
	for _, item := range plan.Items {
		if item.Kind == domain.StudyDayPlanNewWord && item.Active() &&
			item.Item.CanonicalLemma == card.CanonicalLemma && item.Item.UPOS == card.UPOS {
			entry = item
			break
		}
	}
	require.NotEmpty(t, entry.ID, "Today serves a planned new-word entry")
	before := retiredKeepGoingStateSnapshot(t, s)

	planFields := url.Values{"plan_item": {entry.ID}, "plan_kind": {string(entry.Kind)}}
	reps := strconv.FormatInt(card.Memory.Reps, 10)
	for _, tc := range []struct {
		name, path string
		form       url.Values
	}{
		{"old grade", "/study/grades", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {card.ID}, "reps": {reps}, "grade": {"got-it"},
		}},
		{"old Already known", "/study/already-known", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {card.ID}, "reps": {reps},
		}},
		{"old Discard", "/study/discards", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {card.ID}, "reps": {reps}, "material": {card.MaterialID},
		}},
		{"old Report", "/study/reports", url.Values{
			"language": {"de"}, "keep-going": {"1"}, "progress": {card.ID}, "reps": {reps}, "material": {card.MaterialID},
			"kind": {"wrong_word"}, "context_kind": {"introducing"},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			form := tc.form
			for key, values := range planFields {
				form.Set(key, values[0])
			}
			response := s.post(tc.path, form)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, "/de/study", response.Header().Get("Location"), tc.name)
			assert.Equal(t, before, retiredKeepGoingStateSnapshot(t, s), tc.name+" records nothing")
		})
	}
}
