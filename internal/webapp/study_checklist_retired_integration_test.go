//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// retiredStudyStateSnapshot captures the stored state the retired page and form
// addresses must leave untouched.
func retiredStudyStateSnapshot(t *testing.T, s *studyHarness) string {
	t.Helper()
	var b strings.Builder
	for _, table := range []string{
		"study_progress", "study_primer_batch", "study_primer_card",
		"study_discard", "study_already_known_event", "study_screening_not_yet",
		"study_material", "study_review_log", "study_batch_ledger",
	} {
		var rows string
		query := fmt.Sprintf(`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM %s t WHERE owner_id=$1`, table)
		require.NoError(t, s.store.Pool().QueryRow(s.ctx, query, s.owner.ID).Scan(&rows), table)
		fmt.Fprintf(&b, "%s:\n%s\n", table, rows)
	}
	var jobs string
	require.NoError(t, s.store.Pool().QueryRow(s.ctx,
		`SELECT COALESCE(string_agg(t::text, E'\n' ORDER BY t::text), '') FROM river_job t`).Scan(&jobs))
	fmt.Fprintf(&b, "river_job:\n%s\n", jobs)
	return b.String()
}

// retiredStudySeedState gives the harness both Checklist sources and one
// Coming-up session at its card step, so a retired endpoint that still wrote
// anything would change the snapshot.
func (s *studyHarness) retiredStudySeedState(t *testing.T) (string, []string) {
	t.Helper()
	s.seedChecklistLinkSources()
	sessionID := s.startComingUpChecklistSession(t, "6000")
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.NotEmpty(t, cards)
	ids := make([]string, 0, len(cards))
	for _, card := range cards {
		ids = append(ids, card.ID)
	}
	s.confirmComingUp(t, sessionID, ids, nil)
	page := getAs(t, s.h, "/de/study/checklist/most-common", s.cookies)
	require.Equal(t, http.StatusOK, page.Code)
	return sessionID, screeningFormWords(t, page.Body.String())
}

// TestRetiredStudyChecklistAddressesRedirectToChecklist covers every old
// Priming and Screening page address in integration: prefixed and unprefixed,
// the Last study language, ?language=, language fallback, the dropped Primer
// session query, and no study language going to Reading (ADR 0191 §7). No
// request changes stored state.
func TestRetiredStudyChecklistAddressesRedirectToChecklist(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: checklistLinksCapabilities(), primer: true})
	s.seedBookIn("nl", "dutch", testutil.CorpusWord{Lemma: "huis", UPOS: "NOUN", Occurrences: 2})
	s.retiredStudySeedState(t)
	require.NoError(t, s.store.SetActiveStudyLanguage(s.ctx, s.owner.ID, "de"))
	before := retiredStudyStateSnapshot(t, s)

	for _, tc := range []struct{ name, path, location string }{
		{"prefixed Screening", "/de/study/screening", "/de/study/checklist/most-common"},
		{"prefixed Screening keeps skipped", "/de/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		{"prefixed Priming", "/de/study/priming", "/de/study/checklist/coming-up"},
		{"prefixed Primer session drops session", "/de/study/priming/session?session=old", "/de/study/checklist/coming-up"},
		{"unprefixed Screening uses Last language", "/study/screening", "/de/study/checklist/most-common"},
		{"unprefixed Priming uses ?language=", "/study/priming?language=nl", "/nl/study/checklist/coming-up"},
		{"unprefixed Screening uses ?language=", "/study/screening?language=nl&skipped=3", "/nl/study/checklist/most-common?skipped=3"},
		{"unprefixed Primer session drops session", "/study/priming/session?session=old&language=de", "/de/study/checklist/coming-up"},
		{"unavailable language falls back Screening", "/fr/study/screening?skipped=2", "/de/study/checklist"},
		{"unavailable language falls back Priming", "/fr/study/priming", "/de/study/checklist"},
		{"unavailable language falls back session", "/fr/study/priming/session?session=old", "/de/study/checklist"},
	} {
		response := getAs(t, s.h, tc.path, s.cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
		assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		assert.NotContains(t, response.Body.String(), "study-checklist-words", tc.name)
	}
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s), "old page addresses write nothing")

	empty := createAccount(t, s.ctx, s.store, "retired-empty-learner", "empty-password")
	cookies, _ := loginCookies(t, s.h, empty.Username, "empty-password")
	for _, path := range []string{"/study/screening", "/study/priming", "/study/priming/session?session=old"} {
		response := getAs(t, s.h, path, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code, path)
		assert.Equal(t, "/reading", response.Header().Get("Location"), path)
	}
}

// TestRetiredStudyChecklistFormEndpointsRedirectAndRecordNothing covers every
// old form endpoint against real stored state: each is refused with a redirect
// to the Checklist source and records nothing (ADR 0191 §7).
func TestRetiredStudyChecklistFormEndpointsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{
		capabilities: checklistLinksCapabilities(), primer: true,
		studyAvailable: func(language string) bool { return language == "de" },
	})
	sessionID, words := s.retiredStudySeedState(t)
	require.NotEmpty(t, words)
	cards, err := s.store.StudyPrimerSessionCards(s.ctx, s.owner.ID, "de", sessionID)
	require.NoError(t, err)
	require.NotEmpty(t, cards)
	cardID := cards[0].ID
	sessionPath := studyChecklistComingUpSessionPath("de", sessionID)
	before := retiredStudyStateSnapshot(t, s)

	for _, tc := range []struct {
		name, path string
		form       url.Values
		location   string
	}{
		{
			"old Screening confirm", "/study/screening",
			url.Values{"language": {"de"}, "word": words, "not_yet": {words[0]}, "discard": {words[1]}},
			"/de/study/checklist/most-common",
		},
		{
			"old Priming start", "/study/priming/start",
			url.Values{"language": {"de"}, "span": {"2500"}},
			"/de/study/checklist/coming-up",
		},
		{
			"old Priming start ignores an invalid span", "/study/priming/start",
			url.Values{"language": {"de"}, "span": {"5000"}},
			"/de/study/checklist/coming-up",
		},
		{
			"old Screening confirm ignores malformed words", "/study/screening",
			url.Values{"language": {"de"}, "word": {"not-a-word"}},
			"/de/study/checklist/most-common",
		},
		{
			"old Primer grade", "/study/primer/grades",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}, "grade": {"got-it"}},
			sessionPath,
		},
		{
			"old Primer Again grade", "/study/primer/grades",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}, "grade": {"again"}},
			sessionPath,
		},
		{
			"old Primer Already-known grade", "/study/primer/grades",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}, "grade": {"already-known"}},
			sessionPath,
		},
		{
			"old Primer reveal", "/study/primer/reveals",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}},
			sessionPath,
		},
		{
			"old Primer discard", "/study/primer/discards",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}},
			sessionPath,
		},
		{
			"old Primer Already-known undo", "/study/primer/already-known/undo",
			url.Values{"language": {"de"}, "session": {sessionID}, "card": {cardID}},
			sessionPath,
		},
	} {
		response := s.post(tc.path, tc.form)
		require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
		assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		assert.Equal(t, before, retiredStudyStateSnapshot(t, s), tc.name+" records nothing")
	}

	// A forged CSRF token is refused before any redirect and records nothing.
	forged := url.Values{"csrf_token": {"forged"}, "language": {"de"}, "word": words}
	response := perform(t, s.h, http.MethodPost, "/study/screening", forged, s.cookies)
	require.Equal(t, http.StatusForbidden, response.Code)
	assert.Empty(t, response.Header().Get("Location"))
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s))

	// An unserved language is refused before any redirect and records nothing.
	unserved := s.post("/study/screening", url.Values{"language": {"nl"}, "word": words})
	require.Equal(t, http.StatusNotFound, unserved.Code)
	assert.Empty(t, unserved.Header().Get("Location"))
	assert.Equal(t, before, retiredStudyStateSnapshot(t, s))

	// The Checklist routes still work after the old addresses retired.
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist", s.cookies).Code)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist/most-common", s.cookies).Code)
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/checklist/coming-up", s.cookies).Code)
	require.Equal(t, http.StatusOK, getAs(t, s.h, sessionPath, s.cookies).Code)
	events, err := s.store.ListStudyAlreadyKnownEvents(s.ctx, s.owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events, "a confirmed old page does not write an event")
}
