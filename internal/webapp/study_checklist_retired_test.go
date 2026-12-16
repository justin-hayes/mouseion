package webapp

import (
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// checklistFixtureSession is a signed-in learner whose German fixture store has
// the Most-common Checklist scenario seeded.
func checklistFixtureSession(t *testing.T, configure func(*Services)) (http.Handler, []*http.Cookie, string, *fixtures.Store) {
	t.Helper()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	if configure == nil {
		configure = func(services *Services) { services.Dictionary = fixtures.Dictionary{} }
	}
	return fixtureSessionWithStore(t, store, configure)
}

// retiredStudyPageCases are the four retired Coming-up and Priming GET
// suffixes, prefixed and unprefixed, with old queries to drop.
func retiredStudyPageCases(destination string) []struct{ name, path, location string } {
	return []struct{ name, path, location string }{
		{"prefixed Coming-up picker", "/de/study/checklist/coming-up", destination},
		{"prefixed Coming-up session drops its query", "/de/study/checklist/coming-up/session?session=old&notice=no-words", destination},
		{"prefixed Priming", "/de/study/priming", destination},
		{"prefixed Priming session drops its session", "/de/study/priming/session?session=old&skipped=2", destination},
		{"unprefixed Coming-up uses the queried language", "/study/checklist/coming-up?language=de", destination},
		{"unprefixed Coming-up session drops its session", "/study/checklist/coming-up/session?session=old&language=de", destination},
		{"unprefixed Priming uses the queried language", "/study/priming?language=de", destination},
		{"unprefixed Primer session drops its session", "/study/priming/session?session=old&language=de", destination},
	}
}

// TestRetiredStudyPageAddressesRedirectToChecklist holds the retired Coming-up
// and Priming page addresses: each answers with one redirect to the Most-common
// Checklist page when the language offers it (ADR 0196 §6), resolving the
// language like any per-language page and dropping the old query. No request
// records anything.
func TestRetiredStudyPageAddressesRedirectToChecklist(t *testing.T) {
	t.Parallel()
	h, cookies, _, store := checklistFixtureSession(t, nil)
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "de"))
	before := retiredFixtureState(t, store)

	cases := retiredStudyPageCases("/de/study/checklist/most-common")
	cases = append(cases,
		struct{ name, path, location string }{"prefixed Screening", "/de/study/screening", "/de/study/checklist/most-common"},
		struct{ name, path, location string }{"prefixed Screening keeps its skipped notice", "/de/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		struct{ name, path, location string }{"unprefixed Screening uses the Last study language", "/study/screening?skipped=2", "/de/study/checklist/most-common?skipped=2"},
		struct{ name, path, location string }{"unavailable prefix falls back to the Last study language", "/nl/study/priming", "/de/study/checklist/most-common"},
		struct{ name, path, location string }{"unavailable prefix Coming-up falls back", "/nl/study/checklist/coming-up", "/de/study/checklist/most-common"},
	)
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			response := getAs(t, h, tc.path, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.path)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.path)
		})
	}

	assert.Equal(t, before, retiredFixtureState(t, store), "retired page redirects write nothing")
}

// TestRetiredStudyPageAddressesRedirectToStudyWithoutMostCommon holds the
// other destination branch: when Most common is not offered, every retired
// Coming-up and Priming page address goes to the language's Study page and
// records nothing.
func TestRetiredStudyPageAddressesRedirectToStudyWithoutMostCommon(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, time.Now()))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Dictionary = fixtures.Dictionary{} })
	require.NoError(t, store.SetActiveStudyLanguage(t.Context(), fixtures.OwnerID, "de"))
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyPageCases("/de/study") {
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
	active, err := store.GetStoredActiveStudyLanguage(ctx, fixtures.OwnerID)
	require.NoError(t, err)
	return fmt.Sprintf("progress=%+v\ndiscards=%+v\nevents=%+v\nrecords=%+v\nmaterial=%+v\nactive=%q", progress, discards, events, records, material, active)
}

// retiredStudyFormCases are the ten retired Coming-up, Priming and Primer form
// endpoints. Every obsolete field is ignored, never a 400.
func retiredStudyFormCases(language, destination string) []struct {
	name, path string
	form       url.Values
	location   string
} {
	form := func(extra url.Values) url.Values {
		values := url.Values{
			"language": {language}, "session": {"old-session"}, "card": {"old-card"},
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
		{"Coming-up start", "/study/checklist/coming-up/start", form(nil), destination},
		{"Coming-up confirm", "/study/checklist/coming-up/confirm", form(nil), destination},
		{"Coming-up card grade", "/study/checklist/coming-up/cards/grades", form(nil), destination},
		{"Coming-up card reveal", "/study/checklist/coming-up/cards/reveals", form(nil), destination},
		{"Coming-up card discard", "/study/checklist/coming-up/cards/discards", form(nil), destination},
		{"old Priming start ignores an invalid span", "/study/priming/start", form(url.Values{"span": {"5000"}}), destination},
		{"old Primer grade", "/study/primer/grades", form(nil), destination},
		{"old Primer Already-known grade", "/study/primer/grades", form(url.Values{"grade": {"already-known"}}), destination},
		{"old Primer reveal without a session", "/study/primer/reveals", form(url.Values{"card": {"old-card"}}), destination},
		{"old Primer Already-known undo", "/study/primer/already-known/undo", form(url.Values{"session": {"old-session"}}), destination},
		{"old Primer discard", "/study/primer/discards", form(nil), destination},
	}
}

// TestRetiredStudyFormEndpointsRedirectAndRecordNothing holds every retired
// Coming-up, Priming and Primer form endpoint with a valid session and CSRF
// token: each redirects to the language's destination and changes nothing
// stored (ADR 0196 §6).
func TestRetiredStudyFormEndpointsRedirectAndRecordNothing(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyFormCases("de", "/de/study/checklist/most-common") {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		})
	}

	assert.Equal(t, before, retiredFixtureState(t, store), "retired form posts record nothing")
}

// TestRetiredStudyFormEndpointsRedirectToStudyWithoutMostCommon holds the
// unoffered destination branch for every retired form endpoint.
func TestRetiredStudyFormEndpointsRedirectToStudyWithoutMostCommon(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, time.Now()))
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Dictionary = fixtures.Dictionary{} })
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyFormCases("de", "/de/study") {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusSeeOther, response.Code, tc.name)
			assert.Equal(t, tc.location, response.Header().Get("Location"), tc.name)
		})
	}

	assert.Equal(t, before, retiredFixtureState(t, store), "retired form posts record nothing")
}

// TestRetiredStudyPageWithoutAShellViewGoesToReading covers a retired prefixed
// page reached without a loaded shell view: it resolves no language and goes
// to Reading.
func TestRetiredStudyPageWithoutAShellViewGoesToReading(t *testing.T) {
	t.Parallel()
	h := &Handler{}
	r := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/de/study/priming", nil)
	r.SetPathValue("lang", "de")
	w := httptest.NewRecorder()
	h.retiredStudyPrefixedPageRedirect(w, r)
	assert.Equal(t, http.StatusSeeOther, w.Code)
	assert.Equal(t, "/reading", w.Header().Get("Location"))
}

// TestRetiredStudyPageFailsWhenTheStatusReadFails holds a failed status read
// on a retired address answers 500 without a redirect or a write.
func TestRetiredStudyPageFailsWhenTheStatusReadFails(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.Store.Study = screeningStatusFailure{StudyStore: services.Store.Study}
	})
	before := retiredFixtureState(t, store)

	get := getAs(t, h, "/de/study/priming", cookies)
	require.Equal(t, http.StatusInternalServerError, get.Code)
	assert.Empty(t, get.Header().Get("Location"))

	post := readingTestRequest(t, h, "/study/priming/start", url.Values{
		"csrf_token": {csrf}, "language": {"de"},
	}, cookies)
	require.Equal(t, http.StatusInternalServerError, post.Code)
	assert.Empty(t, post.Header().Get("Location"))
	assert.Equal(t, before, retiredFixtureState(t, store))
}

// TestRetiredStudyScreeningFormRedirectsToMostCommon holds the older
// Screening form endpoint stays as it is: it redirects to Most common when the
// language is served and records nothing.
func TestRetiredStudyScreeningFormRedirectsToMostCommon(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	require.NoError(t, store.SetStudyLanguageStatus(t.Context(), fixtures.OwnerID, "de", domain.StudyStatusMaintaining, time.Now()))
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Dictionary = fixtures.Dictionary{} })
	before := retiredFixtureState(t, store)

	form := url.Values{"csrf_token": {csrf}, "language": {"de"}, "word": {"not-a-word"}}
	response := readingTestRequest(t, h, "/study/screening", form, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))
	assert.Equal(t, before, retiredFixtureState(t, store), "old Screening post records nothing")
}

// TestRetiredStudyFormEndpointsRefuseUnknownLanguage holds a retired form
// endpoint posted for a language Study does not serve: Study's form check
// refuses it and it records nothing.
func TestRetiredStudyFormEndpointsRefuseUnknownLanguage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Dictionary = fixtures.Dictionary{}
		services.StudyAvailable = func(language string) bool { return language == "de" }
	})
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyFormCases("nl", "") {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusNotFound, response.Code, tc.path)
			assert.Empty(t, response.Header().Get("Location"), tc.path)
		})
	}
	screening := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {csrf}, "language": {"nl"}, "word": {"haus"},
	}, cookies)
	require.Equal(t, http.StatusNotFound, screening.Code)
	assert.Equal(t, before, retiredFixtureState(t, store))
}

// TestRetiredStudyFormEndpointsRefuseMissingLanguage holds a retired form
// endpoint with no language: Study's form check refuses it and records
// nothing.
func TestRetiredStudyFormEndpointsRefuseMissingLanguage(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	h, cookies, csrf, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Dictionary = fixtures.Dictionary{} })
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyFormCases("de", "") {
		t.Run(tc.name, func(t *testing.T) {
			tc.form.Set("csrf_token", csrf)
			tc.form.Del("language")
			response := readingTestRequest(t, h, tc.path, tc.form, cookies)
			require.Equal(t, http.StatusNotFound, response.Code, tc.path)
			assert.Empty(t, response.Header().Get("Location"), tc.path)
		})
	}
	assert.Equal(t, before, retiredFixtureState(t, store))
}

// TestRetiredStudyFormEndpointsRefuseForgedCSRF holds a missing or forged
// CSRF token on every retired form endpoint: it is refused and does not
// redirect or write.
func TestRetiredStudyFormEndpointsRefuseForgedCSRF(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	require.NoError(t, store.SeedChecklistScenario(fixtures.OwnerID))
	h, cookies, _, _ := fixtureSessionWithStore(t, store, func(services *Services) { services.Dictionary = fixtures.Dictionary{} })
	before := retiredFixtureState(t, store)

	for _, tc := range retiredStudyFormCases("de", "") {
		for name, token := range map[string]string{"missing": "", "forged": "forged"} {
			t.Run(tc.name+" "+name, func(t *testing.T) {
				tc.form.Set("csrf_token", token)
				response := readingTestRequest(t, h, tc.path, tc.form, cookies)
				require.Equal(t, http.StatusForbidden, response.Code, tc.path)
				assert.Empty(t, response.Header().Get("Location"), tc.path)
			})
		}
	}
	forgedScreening := readingTestRequest(t, h, "/study/screening", url.Values{
		"csrf_token": {"forged"}, "language": {"de"}, "word": {"haus"},
	}, cookies)
	require.Equal(t, http.StatusForbidden, forgedScreening.Code)
	assert.Equal(t, before, retiredFixtureState(t, store))
}

// TestMarkedRetiredComingUpUndoLeavesAUnitDiscardIntact holds the shared
// Discard Undo route: an old Coming-up card's Undo carried a hidden session
// field and is treated as a retired form, redirecting without touching a real,
// otherwise-undoable discard (ADR 0196 §6).
func TestMarkedRetiredComingUpUndoLeavesAUnitDiscardIntact(t *testing.T) {
	t.Parallel()
	h, cookies, csrf, store := checklistFixtureSession(t, nil)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	word := domain.WordItem("de", "baum", "NOUN", "")
	progressID := store.SeedMatureStudyWord(fixtures.OwnerID, word, domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, Sentence: "Hier steht der Baum.", TargetWord: "Baum",
		Gloss: "tree", SentenceTranslation: "Here stands the tree.",
	}, now)
	progress, err := store.ListStudyProgress(t.Context(), fixtures.OwnerID, "de")
	require.NoError(t, err)
	var mature domain.StudyProgress
	for _, item := range progress {
		if item.ID == progressID {
			mature = item
		}
	}
	require.NotEmpty(t, mature.ID)
	discard, err := store.DiscardStudyItem(t.Context(), fixtures.OwnerID, domain.StudyDiscardRecord{
		ProgressID: mature.ID, MaterialID: mature.MaterialID, ExpectedReps: mature.Memory.Reps, DiscardedAt: now,
	})
	require.NoError(t, err)
	_, undoable, err := store.StudyDiscardUndoable(t.Context(), fixtures.OwnerID, discard.ID)
	require.NoError(t, err)
	require.True(t, undoable, "the discard is otherwise undoable")
	before := retiredFixtureState(t, store)

	for name, token := range map[string]string{"forged": "forged", "missing": ""} {
		form := url.Values{"language": {"de"}, "session": {"old-session"}}
		if token != "" {
			form.Set("csrf_token", token)
		}
		refused := readingTestRequest(t, h, "/study/discards/"+discard.ID+"/undo", form, cookies)
		require.Equal(t, http.StatusForbidden, refused.Code, name)
		assert.Empty(t, refused.Header().Get("Location"), name)
	}
	assert.Equal(t, before, retiredFixtureState(t, store), "refused CSRF changes nothing")

	response := readingTestRequest(t, h, "/study/discards/"+discard.ID+"/undo", url.Values{
		"csrf_token": {csrf}, "language": {"de"}, "session": {"old-session"},
	}, cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/checklist/most-common", response.Header().Get("Location"))
	assert.Equal(t, before, retiredFixtureState(t, store), "the marked old form claims nothing")
	_, undoable, err = store.StudyDiscardUndoable(t.Context(), fixtures.OwnerID, discard.ID)
	require.NoError(t, err)
	assert.True(t, undoable, "the discard stays intact and undoable")
}
