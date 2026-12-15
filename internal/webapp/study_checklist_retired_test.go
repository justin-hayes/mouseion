package webapp

import (
	"fmt"
	"net/http"
	"net/url"
	"testing"

	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestRetiredStudyPageAddressesRedirectToChecklist holds the retired Priming
// and Screening page addresses: each answers with a redirect to the Checklist
// source that replaced it, preserving the language prefix or resolving the
// Last study language like the other retired per-language addresses (ADR 0191
// §7). The old Primer-session query is dropped because sessions are never
// resumed (ADR 0190 §3).
func TestRetiredStudyPageAddressesRedirectToChecklist(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := checklistFixtureSession(t, nil)
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "de"))
	before := retiredFixtureState(t, store)

	for _, tc := range []struct{ name, path, location string }{
		{"prefixed Screening", "/de/study/screening", "/de/study/checklist/most-common"},
		{"prefixed Screening keeps its skipped notice", "/de/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		{"prefixed Priming", "/de/study/priming", "/de/study/checklist/coming-up"},
		{"prefixed Primer session drops its session", "/de/study/priming/session?session=old&skipped=2", "/de/study/checklist/coming-up"},
		{"unprefixed Screening uses the Last study language", "/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		{"unprefixed Priming uses the queried language", "/study/priming?language=de", "/de/study/checklist/coming-up"},
		{"unprefixed Primer session drops its session", "/study/priming/session?session=old&language=de", "/de/study/checklist/coming-up"},
		{"unavailable prefix Screening falls back to the Checklist landing", "/nl/study/screening?skipped=2", "/de/study/checklist"},
		{"unavailable prefix Priming falls back to the Checklist landing", "/nl/study/priming", "/de/study/checklist"},
		{"unavailable prefix Primer session falls back to the Checklist landing", "/nl/study/priming/session?session=old", "/de/study/checklist"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.path)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.path)
		})
	}

	assert.Equal(t, before, retiredFixtureState(t, store), "retired page redirects write nothing")
}

// retiredFixtureState stringifies the fixture learner's stored Study state so
// a test can assert a retired address wrote nothing.
func retiredFixtureState(t *testing.T, store *fixtures.Store) string {
	t.Helper()
	ctx := t.Context()
	progress, err := store.ListStudyProgress(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	discards, err := store.ListStudyDiscards(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	events, err := store.ListStudyAlreadyKnownEvents(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	records, err := store.ListStudyPrimerCardRecords(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	material, err := store.ListCurrentStudyMaterial(ctx, fixtures.OwnerID, "de")
	require.NoError(t, err)
	return fmt.Sprintf("progress=%+v\ndiscards=%+v\nevents=%+v\nrecords=%+v\nmaterial=%+v", progress, discards, events, records, material)
}

// TestRetiredStudyFormEndpointsRedirectAndRecordNothing holds the old
// Screening, Priming start and Primer card form endpoints: with a valid
// session and CSRF token each answers with a redirect to the Checklist source
// that replaced it and changes nothing stored (ADR 0191 §7).
func TestRetiredStudyFormEndpointsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	before := retiredFixtureState(t, store)

	for _, tc := range []struct {
		name, path string
		form       url.Values
		location   string
	}{
		{
			"old Screening confirm", "/study/screening",
			url.Values{"language": {"de"}, "word": {"haus"}},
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
			url.Values{"language": {"de"}, "session": {"session-1"}, "card": {"card-1"}, "grade": {"got-it"}},
			"/de/study/checklist/coming-up/session?session=session-1",
		},
		{
			"old Primer Already-known grade", "/study/primer/grades",
			url.Values{"language": {"de"}, "session": {"session-1"}, "card": {"card-1"}, "grade": {"already-known"}},
			"/de/study/checklist/coming-up/session?session=session-1",
		},
		{
			"old Primer reveal", "/study/primer/reveals",
			url.Values{"language": {"de"}, "session": {"session-1"}, "card": {"card-1"}},
			"/de/study/checklist/coming-up/session?session=session-1",
		},
		{
			"old Primer discard", "/study/primer/discards",
			url.Values{"language": {"de"}, "session": {"session-1"}, "card": {"card-1"}},
			"/de/study/checklist/coming-up/session?session=session-1",
		},
		{
			"old Primer Already-known undo", "/study/primer/already-known/undo",
			url.Values{"language": {"de"}, "session": {"session-1"}, "card": {"card-1"}},
			"/de/study/checklist/coming-up/session?session=session-1",
		},
		{
			"old Primer form without a session", "/study/primer/reveals",
			url.Values{"language": {"de"}, "card": {"card-1"}},
			"/de/study/checklist/coming-up",
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		})
	}

	assert.Equal(t, before, retiredFixtureState(t, store), "retired form posts record nothing")
}

// TestStudyPrimerRevealActionUsesTheChecklistSession holds the shared Primitive
// reveal action points at a Primer session's canonical Checklist address.
func TestStudyPrimerRevealActionUsesTheChecklistSession(t *testing.T) {
	t.Parallel()
	view := studyPageView{Language: "de", PrimerSessionID: "session-1"}
	assert.Equal(t, studyChecklistComingUpSessionPath("de", "session-1"), studyRevealAction(view, ""))
}

// TestRetiredStudyFormEndpointsRefuseUnknownLanguage holds a retired form
// endpoint posted for a language Study does not serve: Study's form check
// refuses it and it records nothing.
func TestRetiredStudyFormEndpointsRefuseUnknownLanguage(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, func(services *Services) {
		services.StudyAvailable = func(language string) bool { return language == "de" }
	})
	before := retiredFixtureState(t, store)

	for _, path := range []string{"/study/screening", "/study/priming/start", "/study/primer/grades"} {
		response := readingTestRequest(t, h, path, url.Values{
			"csrf_token": {csrf}, "language": {"nl"}, "word": {"haus"}, "span": {"2500"},
		}, cookies)
		require.Equal(t, http.StatusNotFound, response.Code, path)
		assert.Empty(t, response.Header().Get("Location"), path)
	}
	assert.Equal(t, before, retiredFixtureState(t, store))
}

// TestRetiredStudyFormEndpointsRefuseForgedCSRF holds a missing CSRF token on
// an old form endpoint: it is refused and does not redirect or write.
func TestRetiredStudyFormEndpointsRefuseForgedCSRF(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := checklistFixtureSession(t, nil)
	before := retiredFixtureState(t, store)

	for _, path := range []string{"/study/screening", "/study/priming/start", "/study/primer/grades"} {
		response := readingTestRequest(t, h, path, url.Values{
			"csrf_token": {"forged"}, "language": {"de"}, "word": {"haus"},
		}, cookies)
		require.Equal(t, http.StatusForbidden, response.Code, path)
		assert.Empty(t, response.Header().Get("Location"), path)
	}
	assert.Equal(t, before, retiredFixtureState(t, store))
}
