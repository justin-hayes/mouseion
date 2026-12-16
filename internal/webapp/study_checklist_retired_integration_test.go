//go:build integration

package webapp

import (
	"fmt"
	"maps"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retiredStudyStateSnapshot captures the stored state the retired page and form
// addresses must leave untouched, including daily plans and the Last study
// language.
func retiredStudyStateSnapshot(t *testing.T, s *studyHarness) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{
		"study_progress", "study_primer_batch", "study_primer_card",
		"study_discard", "study_already_known_event", "study_screening_not_yet",
		"study_material", "study_review_log", "study_day_plan", "study_day_plan_item",
	} {
		var rows string
		query := fmt.Sprintf(`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM %s t WHERE owner_id=$1`, table)
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, query, s.owner.ID).Scan(&rows), table)
		fmt.Fprintf(&b, "%s:\n%s\n", table, rows)
	}
	var lastLanguage string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT COALESCE(active_study_language, '') FROM users WHERE id=$1`, s.owner.ID).Scan(&lastLanguage))
	fmt.Fprintf(&b, "active_study_language:\n%s\n", lastLanguage)
	var jobs string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM river_job t`).Scan(&jobs))
	fmt.Fprintf(&b, "river_job:\n%s\n", jobs)
	return b.String()
}

// retiredStudySeed is the historical state the retired addresses must leave
// untouched: a pre-cutover Primer batch/card and a real, otherwise-undoable
// discard, with no daily plan yet and Last study language nl while German is
// the resolved language.
type retiredStudySeed struct {
	batchID, cardID, discardID string
}

// retiredStudySeedState seeds German's Most-common Checklist, a Dutch Book so
// Last study language nl is known but offers no Checklist, historical Primer
// rows directly (without the retired session APIs), and one undiscarded
// discard; it creates no daily plan.
func (s *studyHarness) retiredStudySeedState(t *testing.T) retiredStudySeed {
	t.Helper()
	s.useFrequencies(studyFrequencySource(map[string]domain.StudyFrequencyTable{"de": aboveFloor(
		"haus", "buch", "wiese",
	)}))
	s.seedBook("reading",
		testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1},
		testutil.CorpusWord{Lemma: "wiese", UPOS: "NOUN", Occurrences: 1},
	)
	s.seedBookIn("nl", "dutch", testutil.CorpusWord{Lemma: "huis", UPOS: "NOUN", Occurrences: 2})
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "nl"))

	now := s.clock.Now().UTC()
	var batchID, cardID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, span, offered_at, answered_at, updated_at)
VALUES ($1, 'de', $2::date, 'taken', $3, $4, $4, $4)
RETURNING id::text`, s.owner.ID, domain.StudyDay(now), domain.PrimerSpanDefault, now).Scan(&batchID))
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position",
                               first_answer, first_answered_at, checked_at)
VALUES ($1, $2, 'de', 'alt', 'NOUN', '', NULL, 0, 'already-known', $3, NULL)
RETURNING id::text`, s.owner.ID, batchID, now).Scan(&cardID))

	var discardID string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx, `
INSERT INTO study_discard (owner_id, language, canonical_lemma, upos, discarded_at)
VALUES ($1, 'de', 'katze', 'NOUN', $2)
RETURNING id::text`, s.owner.ID, now).Scan(&discardID))

	var plans int
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT count(*) FROM study_day_plan WHERE owner_id=$1`, s.owner.ID).Scan(&plans))
	require.Zero(t, plans, "the seed starts with no daily plan")
	return retiredStudySeed{batchID: batchID, cardID: cardID, discardID: discardID}
}

// TestRetiredStudyChecklistAddressesRedirectToChecklist covers every old
// Coming-up and Priming page address in integration: prefixed and unprefixed,
// the Last study language, ?language=, language fallback, dropped old queries,
// both destination branches, Screening's unchanged skipped notice, and no study
// language going to Reading (ADR 0196 §6, ADR 0191 §7). No request changes
// stored state.
func TestRetiredStudyChecklistAddressesRedirectToChecklist(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities()})
	seed := s.retiredStudySeedState(t)
	before := retiredStudyStateSnapshot(t, s)

	offered := "/de/study/checklist/most-common"
	unoffered := "/nl/study"
	for _, tc := range []struct{ name, path, location string }{
		{"prefixed Coming-up picker", "/de/study/checklist/coming-up", offered},
		{"prefixed Coming-up session drops its query", "/de/study/checklist/coming-up/session?session=" + seed.batchID + "&notice=no-words", offered},
		{"prefixed Priming", "/de/study/priming", offered},
		{"prefixed Priming session drops its session", "/de/study/priming/session?session=" + seed.batchID, offered},
		{"prefixed Dutch Coming-up goes to Study", "/nl/study/checklist/coming-up", unoffered},
		{"prefixed Dutch Priming goes to Study", "/nl/study/priming", unoffered},
		{"unprefixed Coming-up uses ?language=", "/study/checklist/coming-up?language=de", offered},
		{"unprefixed Coming-up session drops its session", "/study/checklist/coming-up/session?session=" + seed.batchID + "&language=de", offered},
		{"unprefixed Priming uses ?language=", "/study/priming?language=de", offered},
		{"unprefixed Priming session uses ?language=", "/study/priming/session?session=" + seed.batchID + "&language=de", offered},
		{"unprefixed Coming-up without a query uses Last language", "/study/checklist/coming-up?session=" + seed.batchID, unoffered},
		{"unprefixed Priming uses Last language", "/study/priming?session=old", unoffered},
		{"unknown prefix falls back to Last language", "/fr/study/priming", unoffered},
		{"unknown prefix Coming-up session falls back", "/fr/study/checklist/coming-up/session?session=old", unoffered},
		{"prefixed Screening keeps skipped", "/de/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		{"unprefixed Screening uses Last language", "/study/screening?skipped=2", "/nl/study/checklist/most-common?skipped=2"},
		{"unavailable prefix Screening falls back", "/fr/study/screening?skipped=2", "/nl/study/checklist"},
	} {
		response := getAs(t, s.h, tc.path, s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
		assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		assert.NotContains(t, response.Body.String(), "study-checklist-words", tc.name)
		assert.NotContains(t, response.Header().Get("Location"), "session=", tc.name)
		assert.Equal(t, before, retiredStudyStateSnapshot(t, s), tc.name+" writes nothing")
	}

	empty := createAccount(t, s.ctx, s.store, "retired-empty-learner", "empty-password")
	cookies, _ := loginCookies(t, s.h, empty.Username, "empty-password")
	for _, path := range []string{
		"/study/checklist/coming-up", "/study/checklist/coming-up/session",
		"/study/priming", "/study/priming/session",
		"/de/study/checklist/coming-up", "/de/study/priming",
	} {
		response := getAs(t, s.h, path, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, path)
		assert.Equal(t, "/reading", response.Header().Get("Location"), path)
	}
}

// TestRetiredStudyChecklistFormEndpointsRedirectAndRecordNothing covers every
// old Coming-up, Priming and Primer form endpoint against real stored state:
// each redirects to the language's destination (Most common when offered,
// otherwise Study), ignores obsolete fields, and records nothing. Forged and
// missing CSRF stay 403 and an unserved language stays 404.
func TestRetiredStudyChecklistFormEndpointsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: checklistLinksCapabilities(),
		studyAvailable: func(language string) bool {
			return language == "de" || language == "nl"
		},
	})
	seed := s.retiredStudySeedState(t)
	before := retiredStudyStateSnapshot(t, s)

	formCases := func(language, destination string) []struct {
		name, path string
		form       url.Values
		location   string
	} {
		form := func(extra url.Values) url.Values {
			values := url.Values{
				"language": {language}, "session": {seed.batchID}, "card": {seed.cardID},
				"grade": {"got-it"}, "span": {"5000"}, "word": {"not-a-word"},
				"not_yet": {"not-a-word"}, "discard": {"not-a-word"},
			}
			maps.Copy(values, extra)
			return values
		}
		return []struct {
			name, path string
			form       url.Values
			location   string
		}{
			{"Coming-up start ignores an invalid span", "/study/checklist/coming-up/start", form(url.Values{"span": {"5000"}}), destination},
			{"Coming-up confirm ignores malformed words", "/study/checklist/coming-up/confirm", form(url.Values{"word": {"not-a-word"}}), destination},
			{"Coming-up card grade", "/study/checklist/coming-up/cards/grades", form(url.Values{"grade": {"got-it"}}), destination},
			{"Coming-up card reveal", "/study/checklist/coming-up/cards/reveals", form(nil), destination},
			{"Coming-up card discard", "/study/checklist/coming-up/cards/discards", form(nil), destination},
			{"old Priming start ignores an invalid span", "/study/priming/start", form(url.Values{"span": {"5000"}}), destination},
			{"old Primer grade", "/study/primer/grades", form(url.Values{"grade": {"got-it"}}), destination},
			{"old Primer Already-known grade", "/study/primer/grades", form(url.Values{"grade": {"already-known"}}), destination},
			{"old Primer reveal", "/study/primer/reveals", form(nil), destination},
			{"old Primer Already-known undo", "/study/primer/already-known/undo", form(nil), destination},
			{"old Primer discard", "/study/primer/discards", form(nil), destination},
		}
	}

	for _, branch := range []struct {
		name, language, destination string
	}{
		{"offered", "de", "/de/study/checklist/most-common"},
		{"unoffered", "nl", "/nl/study"},
	} {
		for _, tc := range formCases(branch.language, branch.destination) {
			response := s.post(tc.path, tc.form)
			require.Equal(t, http.StatusSeeOther, response.Code, branch.name+" "+tc.name)
			assert.Equal(t, tc.location, response.Header().Get("Location"), branch.name+" "+tc.name)
			assert.NotContains(t, response.Header().Get("Location"), "session=", branch.name+" "+tc.name)
			assert.Equal(t, before, retiredStudyStateSnapshot(t, s), branch.name+" "+tc.name+" records nothing")
		}
	}

	// A forged or missing CSRF token is refused on every retired form endpoint
	// before any redirect and records nothing.
	for name, token := range map[string]string{"forged": "forged", "missing": ""} {
		for _, tc := range formCases("de", "") {
			form := url.Values{}
			for key, value := range tc.form {
				form[key] = append([]string(nil), value...)
			}
			if token == "" {
				form.Del("csrf_token")
			} else {
				form.Set("csrf_token", token)
			}
			response := perform(t, s.h, http.MethodPost, tc.path, form, s.cookies)
			require.Equal(t, http.StatusForbidden, response.Code, name+" "+tc.name)
			assert.Empty(t, response.Header().Get("Location"), name+" "+tc.name)
		}
		assert.Equal(t, before, retiredStudyStateSnapshot(t, s), name+" CSRF records nothing")
	}

	// An unserved language is refused on every retired form endpoint with 404
	// before any redirect and records nothing.
	for _, tc := range formCases("fr", "") {
		response := s.post(tc.path, tc.form)
		require.Equal(t, http.StatusNotFound, response.Code, tc.name)
		assert.Empty(t, response.Header().Get("Location"), tc.name)
	}
	// A missing language is refused the same way.
	for _, tc := range formCases("de", "") {
		form := url.Values{}
		maps.Copy(form, tc.form)
		form.Del("language")
		response := s.post(tc.path, form)
		require.Equal(t, http.StatusNotFound, response.Code, "missing language "+tc.name)
		assert.Empty(t, response.Header().Get("Location"), "missing language "+tc.name)
	}
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s))

	// The Checklist routes still work after the old addresses retired, and the
	// historical session is never reopened.
	landing := getAs(t, s.h, "/de/study/checklist", s.cookies)
	require.Equal(t, http.StatusSeeOther, landing.Code)
	assert.Equal(t, "/de/study/checklist/most-common", landing.Header().Get("Location"))
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Code)
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "a confirmed old page does not write an event")
}

// TestMarkedRetiredComingUpUndoLeavesADiscardIntact holds the shared Discard
// Undo route: an old Coming-up card's Undo carried a hidden session field and
// redirects to the §6 destination without looking up the session or touching a
// real, otherwise-undoable discard. An unmarked Today Undo still works.
func TestMarkedRetiredComingUpUndoLeavesADiscardIntact(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: checklistLinksCapabilities(),
		studyAvailable: func(language string) bool {
			return language == "de"
		},
	})
	seed := s.retiredStudySeedState(t)
	_, undoable, err := s.store.StudyDiscardUndoable(s.ctx, s.owner.ID, seed.discardID)
	require.NoError(t, err)
	require.True(t, undoable, "the seeded discard is otherwise undoable")
	before := retiredStudyStateSnapshot(t, s)

	for name, token := range map[string]string{"forged": "forged", "missing": ""} {
		form := url.Values{"language": {"de"}, "session": {seed.batchID}}
		if token != "" {
			form.Set("csrf_token", token)
		}
		refused := perform(t, s.h, http.MethodPost, "/study/discards/"+seed.discardID+"/undo", form, s.cookies)
		require.Equal(t, http.StatusForbidden, refused.Code, name)
		assert.Empty(t, refused.Header().Get("Location"), name)
	}
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s), "refused CSRF changes nothing")

	response := s.post("/study/discards/"+seed.discardID+"/undo", url.Values{
		"language": {"de"}, "session": {seed.batchID},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s), "the marked old form claims nothing")
	_, undoable, err = s.store.StudyDiscardUndoable(s.ctx, s.owner.ID, seed.discardID)
	require.NoError(t, err)
	assert.True(t, undoable, "the discard stays intact and undoable")

	// The unoffered branch: an old marked form for a language without Most
	// common goes to Study and still records nothing.
	require.NoError(t, s.store.SetStudyLanguageStatus(s.ctx, s.owner.ID, "de", domain.StudyStatusMaintaining, s.clock.Now()))
	unofferedBefore := retiredStudyStateSnapshot(t, s)
	response = s.post("/study/discards/"+seed.discardID+"/undo", url.Values{
		"language": {"de"}, "session": {seed.batchID},
	})
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study", response.Header().Get("Location"))
	assert.Equal(t, unofferedBefore, retiredStudyStateSnapshot(t, s), "the unoffered marked form claims nothing")
	_, undoable, err = s.store.StudyDiscardUndoable(s.ctx, s.owner.ID, seed.discardID)
	require.NoError(t, err)
	assert.True(t, undoable, "the discard stays intact after the unoffered branch")

	// The same discard is still undoable by an ordinary unmarked Today Undo.
	unmarked := s.post("/study/discards/"+seed.discardID+"/undo", url.Values{"language": {"de"}})
	require.Equal(t, http.StatusSeeOther, unmarked.Code)
	assert.Equal(t, "/de/study", unmarked.Header().Get("Location"))
	_, undoable, err = s.store.StudyDiscardUndoable(s.ctx, s.owner.ID, seed.discardID)
	require.NoError(t, err)
	assert.False(t, undoable, "an ordinary Today Undo still lifts the discard")
}
