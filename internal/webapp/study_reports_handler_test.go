package webapp

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// seedStudyReport puts a German word in study with ready material and reports
// it through the fixture store, so a handler test can drive the report's own
// routes.
func seedStudyReport(t *testing.T, store *fixtures.Store, lemma string, kind domain.StudyReportKind) domain.StudyReport {
	t.Helper()
	at := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	identity := domain.WordItem("de", lemma, "NOUN", "")
	content := domain.StudyMaterialReadyContent{
		BookID: fixtures.BookID, AnalysisRunID: fixtures.ResultRunID, CorpusID: "fixture-corpus",
		SentenceOrdinal: 0, TokenOrdinal: 1, Sentence: "Der Weg führt zum Haus.", TargetWord: "Weg",
		Gloss: "way", SentenceTranslation: "The way leads to the house.", SentenceTranslationTargets: []string{"way"},
	}
	progressID := store.SeedMatureStudyWord(fixtures.OwnerID, identity, content, at)
	report, err := store.CreateStudyReport(t.Context(), fixtures.OwnerID, domain.StudyReportRecord{
		ProgressID: progressID, Kind: kind, ExpectedReps: 6, CreatedAt: at,
	})
	require.NoError(t, err)
	return report
}

// postReportForm posts a Study report form in the fixture session.
func postReportForm(t *testing.T, h http.Handler, path string, form url.Values, cookies []*http.Cookie) *httptest.ResponseRecorder {
	t.Helper()
	return performReadingRequest(t, h, http.MethodPost, path, form, cookies)
}

func TestStudyUndoRoutesRedirectAndEndTheOffer(t *testing.T) {
	t.Parallel()
	t.Run("a successful Undo returns the card's answer side", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
		report := seedStudyReport(t, store, "weg", domain.StudyReportUnsuitableContext)

		shown := getAs(t, h, "/de/study?reported="+report.ID, cookies).Body.String()
		require.Contains(t, shown, `id="study-reported-undo"`)
		require.Contains(t, shown, `action="/study/reports/`+report.ID+`/undo"`)
		require.Contains(t, shown, "comes back on the next Study day from another one.")

		response := postReportForm(t, h, "/study/reports/"+report.ID+"/undo", url.Values{
			"csrf_token": {token}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study?answer=1", response.Header().Get("Location"))

		ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndUndone, ended.EndReason)
		assert.NotContains(t, getAs(t, h, "/de/study?reported="+report.ID, cookies).Body.String(), `id="study-reported"`)
	})

	t.Run("a later report refuses the earlier Undo", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
		first := seedStudyReport(t, store, "weg", domain.StudyReportUnsuitableContext)
		seedStudyReport(t, store, "haus", domain.StudyReportUnsuitableContext)

		response := postReportForm(t, h, "/study/reports/"+first.ID+"/undo", url.Values{
			"csrf_token": {token}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"), "a refused Undo does not ask for the answer side")
		still, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, first.ID)
		require.NoError(t, err)
		assert.True(t, still.Open())
		assert.NotContains(t, getAs(t, h, "/de/study?reported="+first.ID, cookies).Body.String(), `id="study-reported-undo"`)
	})

	t.Run("another learner's report is not found", func(t *testing.T) {
		t.Parallel()
		h, cookies, token, _ := fixtureSessionWithStore(t, fixtures.NewStore(), nil)
		response := postReportForm(t, h, "/study/reports/00000000-0000-4000-8000-000000000000/undo", url.Values{
			"csrf_token": {token}, "language": {"de"},
		}, cookies)
		assert.Equal(t, http.StatusNotFound, response.Code)
	})

	t.Run("Next retires the report and ends the offer", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
		report := seedStudyReport(t, store, "weg", domain.StudyReportUnsuitableContext)
		require.Contains(t, getAs(t, h, "/de/study?reported="+report.ID, cookies).Body.String(), `id="study-reported-next"`)

		response := postReportForm(t, h, "/study/reports/"+report.ID+"/next", url.Values{
			"csrf_token": {token}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/study?finished=today&language=de", response.Header().Get("Location"), "moving on ends the offer on the overview with today's completion")
		ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndRetired, ended.EndReason)
		assert.NotContains(t, getAs(t, h, "/de/study?reported="+report.ID, cookies).Body.String(), `id="study-reported-undo"`)
	})

	t.Run("a failed plan read after Next falls back to Today", func(t *testing.T) {
		t.Parallel()
		store := fixtures.NewStore()
		report := seedStudyReport(t, store, "weg", domain.StudyReportUnsuitableContext)
		h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
			services.Store.Study = planReadFailure{StudyStore: services.Store.Study}
		})

		response := postReportForm(t, h, "/study/reports/"+report.ID+"/next", url.Values{
			"csrf_token": {token}, "language": {"de"},
		}, cookies)
		require.Equal(t, http.StatusSeeOther, response.Code)
		assert.Equal(t, "/de/study", response.Header().Get("Location"), "a failed plan read degrades to Today")
		ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
		require.NoError(t, err)
		assert.Equal(t, domain.StudyReportEndRetired, ended.EndReason, "the report still retires")
	})
}

// planReadFailure is a Study store whose committed-plan read fails.
type planReadFailure struct{ StudyStore }

func (planReadFailure) GetStudyDayPlan(context.Context, string, string, string) (domain.StudyDayPlan, error) {
	return domain.StudyDayPlan{}, errors.New("plan unavailable")
}

// remediationMatchValues lists the ticks a remediation page offers or carries.
func remediationMatchValues(body string) []string {
	var values []string
	for _, found := range regexp.MustCompile(`name="match" value="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		values = append(values, found[1])
	}
	return values
}

// remediationMatchFingerprints lists the per-Book preview fingerprints a
// remediation preview carries.
func remediationMatchFingerprints(body string) []string {
	var values []string
	for _, found := range regexp.MustCompile(`name="match_fingerprint" value="([^"]+)"`).FindAllStringSubmatch(body, -1) {
		values = append(values, found[1])
	}
	return values
}

// remediationFingerprint reads the reported occurrence's preview fingerprint.
func remediationFingerprint(t *testing.T, body string) string {
	t.Helper()
	match := regexp.MustCompile(`name="fingerprint" value="([^"]+)"`).FindStringSubmatch(body)
	require.Len(t, match, 2, "preview body has no fingerprint: %s", body)
	return match[1]
}

func remediationPreviewForm(token, decision, lemma string, ticks ...string) url.Values {
	form := url.Values{"csrf_token": {token}, "stage": {"preview"}, "decision": {decision}, "lemma": {lemma}, "match": ticks}
	return form
}

func remediationConfirmForm(token, decision, lemma, fingerprint string, ticks, fingerprints []string) url.Values {
	return url.Values{
		"csrf_token": {token}, "stage": {"confirm"}, "decision": {decision}, "lemma": {lemma},
		"fingerprint": {fingerprint}, "match": ticks, "match_fingerprint": fingerprints,
	}
}

// occurrencesOf is the Book's occurrences of the form with the decisions the
// store now holds.
func occurrencesOf(t *testing.T, store *fixtures.Store, bookID string) []domain.LemmaReviewOccurrence {
	t.Helper()
	occurrences, err := store.ListLemmaReviewOccurrences(t.Context(), fixtures.OwnerID, bookID, "Weg")
	require.NoError(t, err)
	return occurrences
}

// The remediation screen offers the other occurrences of the form in every
// Book, none ticked, and the decision is saved on the reported occurrence and
// each ticked one in its own Book, and nowhere else.
func TestStudyRemediationSavesTheReportedAndTickedOccurrencesEachInItsOwnBook(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	path := "/study/reports/" + report.ID + "/remediation"

	opened := getAs(t, h, path, cookies).Body.String()
	// The fixture's German Current reading is fixtures.BookID, so this also
	// checks that the Current reading's Book can be repaired from the report.
	require.Contains(t, opened, "Preview correction", "the report's Book can be corrected")
	assert.NotContains(t, opened, "End current reading")
	offered := remediationMatchValues(opened)
	assert.Len(t, offered, 5, "the other occurrences of the form in the three Books")
	assert.NotContains(t, opened, "checked")
	for _, book := range []string{fixtures.BookID, "fixture-route-match", fixtures.LemmaFlagBookID} {
		assert.Contains(t, strings.Join(offered, " "), book+"/")
	}

	reported := occurrencesOf(t, store, fixtures.BookID)[0]
	first := offered[0]
	second := offered[2]
	require.NotEqual(t, matchValue(fixtures.BookID, reported.ID()), first, "the reported occurrence is not offered again")
	preview := postReportForm(t, h, path, remediationPreviewForm(token, "correct", "hof", first, second), cookies)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	assert.ElementsMatch(t, []string{first, second}, remediationMatchValues(preview.Body.String()), "the preview carries what was ticked")
	assert.Len(t, remediationMatchFingerprints(preview.Body.String()), 2, "one fingerprint for each ticked Book")
	for _, occurrences := range [][]domain.LemmaReviewOccurrence{occurrencesOf(t, store, fixtures.BookID), occurrencesOf(t, store, "fixture-route-match"), occurrencesOf(t, store, fixtures.LemmaFlagBookID)} {
		for _, occurrence := range occurrences {
			assert.Empty(t, occurrence.CorrectedLemma, "a preview saves nothing")
		}
	}

	confirm := postReportForm(t, h, path, remediationConfirmForm(
		token, "correct", "hof", remediationFingerprint(t, preview.Body.String()),
		remediationMatchValues(preview.Body.String()), remediationMatchFingerprints(preview.Body.String()),
	), cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code, confirm.Body.String())
	assert.Equal(t, "/study?finished=reports&language=de", confirm.Header().Get("Location"),
		"repairing the last open report lands on the overview with the completion message")
	overview := getAs(t, h, confirm.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	assert.Contains(t, overview.Body.String(), `id="study-completion-notice"`)
	assert.Contains(t, overview.Body.String(), "German: no reported words left.")

	for _, occurrences := range [][]domain.LemmaReviewOccurrence{occurrencesOf(t, store, fixtures.BookID), occurrencesOf(t, store, "fixture-route-match"), occurrencesOf(t, store, fixtures.LemmaFlagBookID)} {
		for _, occurrence := range occurrences {
			value := matchValue(occurrence.BookID, occurrence.ID())
			want := ""
			switch value {
			case matchValue(fixtures.BookID, reported.ID()), first, second:
				want = "hof"
			}
			assert.Equal(t, want, occurrence.CorrectedLemma, "decision for %s", value)
		}
	}
	ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndCorrected, ended.EndReason)
}

// Without ticks the reported occurrence alone is decided, every other
// occurrence stays as it was, and a tick the Corpus does not offer is refused.
func TestStudyRemediationWithoutTicksDecidesNothingElse(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	path := "/study/reports/" + report.ID + "/remediation"

	invalid := postReportForm(t, h, path, remediationPreviewForm(token, "exclude", "", fixtures.BookID+"/unknown"), cookies)
	assert.Equal(t, http.StatusBadRequest, invalid.Code)
	stored, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
	require.NoError(t, err)
	assert.True(t, stored.Open(), "a refused tick saves nothing")

	// A form naming another occurrence the old workflow accepted still decides
	// only the report's own occurrence.
	reported := occurrencesOf(t, store, fixtures.BookID)[0]
	other := occurrencesOf(t, store, fixtures.BookID)[1]
	previewForm := remediationPreviewForm(token, "exclude", "")
	previewForm.Set("target", other.ID())
	previewForm.Set("also", other.ID())
	preview := postReportForm(t, h, path, previewForm, cookies)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	confirm := postReportForm(t, h, path, remediationConfirmForm(
		token, "exclude", "", remediationFingerprint(t, preview.Body.String()), nil, nil,
	), cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code, confirm.Body.String())
	assert.Equal(t, "/study?finished=reports&language=de", confirm.Header().Get("Location"))
	assert.Equal(t, http.StatusNotFound, getAs(t, h, path, cookies).Code, "an ended report has no remediation screen")
	assert.Equal(t, http.StatusNotFound, getAs(t, h, "/study/reports/unknown/remediation", cookies).Code)

	for _, occurrences := range [][]domain.LemmaReviewOccurrence{occurrencesOf(t, store, fixtures.BookID), occurrencesOf(t, store, "fixture-route-match"), occurrencesOf(t, store, fixtures.LemmaFlagBookID)} {
		for _, occurrence := range occurrences {
			assert.Equal(t, occurrence.SentenceOrdinal == reported.SentenceOrdinal && occurrence.BookID == fixtures.BookID, occurrence.Excluded, "only the reported occurrence is decided")
		}
	}
}

// A Book that changed after the preview saves nothing: the reported occurrence
// is not decided either.
func TestStudyRemediationSavesNothingWhenATickedBookChangedAfterThePreview(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	path := "/study/reports/" + report.ID + "/remediation"
	routeMatches := occurrencesOf(t, store, "fixture-route-match")
	require.Len(t, routeMatches, 2)

	preview := postReportForm(t, h, path, remediationPreviewForm(token, "exclude", "", matchValue("fixture-route-match", routeMatches[0].ID())), cookies)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())

	// The learner decides the other occurrence of the form in that Book
	// elsewhere, so the ticked Book no longer matches the preview.
	require.NoError(t, store.PutLemmaDecisions(t.Context(), []domain.LemmaReviewDecision{{
		Occurrence: routeMatches[1], Excluded: true,
	}}))

	confirm := postReportForm(t, h, path, remediationConfirmForm(
		token, "exclude", "", remediationFingerprint(t, preview.Body.String()),
		remediationMatchValues(preview.Body.String()), remediationMatchFingerprints(preview.Body.String()),
	), cookies)
	assert.Equal(t, http.StatusConflict, confirm.Code, confirm.Body.String())
	still, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
	require.NoError(t, err)
	assert.True(t, still.Open(), "the reported occurrence is not decided either")
	reported := occurrencesOf(t, store, fixtures.BookID)[0]
	assert.False(t, reported.Excluded)
	assert.False(t, routeMatches[0].Excluded)
}

// dismissReportForm posts the Dismiss control of a report as the fixture
// session.
func dismissReportForm(t *testing.T, h http.Handler, cookies []*http.Cookie, token, id string) *httptest.ResponseRecorder {
	t.Helper()
	return postReportForm(t, h, "/study/reports/"+id+"/dismiss", url.Values{
		"csrf_token": {token}, "language": {"de"},
	}, cookies)
}

// TestStudyReportDismissReturnsToReportedWordsWhileAnotherRemains holds that
// dismissing a report lands on the overview only when it was the last open
// Wrong-word report: another open report keeps Reported words, and a repeat
// dismiss carries no completion message (ADR 0195 §1).
func TestStudyReportDismissReturnsToReportedWordsWhileAnotherRemains(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	h, cookies, token, _ := fixtureSessionWithStore(t, store, nil)
	first := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	second := seedStudyReport(t, store, "haus", domain.StudyReportWrongWord)

	held := dismissReportForm(t, h, cookies, token, first.ID)
	require.Equal(t, http.StatusSeeOther, held.Code)
	assert.Equal(t, "/de/study/reports", held.Header().Get("Location"), "another report remains open")

	repeat := dismissReportForm(t, h, cookies, token, first.ID)
	require.Equal(t, http.StatusSeeOther, repeat.Code)
	assert.Equal(t, "/de/study/reports", repeat.Header().Get("Location"), "a repeat dismiss is a no-op")

	last := dismissReportForm(t, h, cookies, token, second.ID)
	require.Equal(t, http.StatusSeeOther, last.Code)
	assert.Equal(t, "/study?finished=reports&language=de", last.Header().Get("Location"))
	overview := getAs(t, h, last.Header().Get("Location"), cookies)
	require.Equal(t, http.StatusOK, overview.Code)
	assert.Contains(t, overview.Body.String(), `id="study-completion-notice"`)
	assert.Contains(t, overview.Body.String(), "German: no reported words left.")

	after := dismissReportForm(t, h, cookies, token, second.ID)
	require.Equal(t, http.StatusSeeOther, after.Code)
	assert.Equal(t, "/de/study/reports", after.Header().Get("Location"), "a repeat after the last report carries no completion message")
}

// TestStudyReportDismissFallsBackToReportedWordsWhenTheOpenReadFails holds a
// failed post-dismiss open-report read: the dismissal stands and the learner
// goes to Reported words without a completion message.
func TestStudyReportDismissFallsBackToReportedWordsWhenTheOpenReadFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = openReportsFailure{StudyStore: services.Store.Study}
	})

	response := dismissReportForm(t, h, cookies, token, report.ID)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Equal(t, "/de/study/reports", response.Header().Get("Location"))
	ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
	require.NoError(t, err)
	assert.False(t, ended.Open(), "the dismissal still stands")
}

// TestStudyReportDismissFailsWhenTheDismissWriteFails holds that an unexpected
// store failure is a 500, not a redirect.
func TestStudyReportDismissFailsWhenTheDismissWriteFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = dismissStudyReportFailure{StudyStore: services.Store.Study}
	})

	response := dismissReportForm(t, h, cookies, token, report.ID)
	assert.Equal(t, http.StatusInternalServerError, response.Code)
}

type dismissStudyReportFailure struct{ StudyStore }

func (dismissStudyReportFailure) DismissStudyReport(context.Context, string, string, time.Time) error {
	return assert.AnError
}

// openReportsFailure fails the open-report read.
type openReportsFailure struct{ StudyStore }

func (openReportsFailure) ListOpenStudyReports(context.Context, string, string, domain.StudyReportKind) ([]domain.StudyReport, error) {
	return nil, errors.New("reports unavailable")
}

// TestStudyRemediationFallsBackToReportedWordsWhenTheOpenReadFails holds a
// failed post-repair open-report read: the repair stands and the learner goes
// to Reported words without a completion message.
func TestStudyRemediationFallsBackToReportedWordsWhenTheOpenReadFails(t *testing.T) {
	t.Parallel()
	store := fixtures.NewStore()
	report := seedStudyReport(t, store, "weg", domain.StudyReportWrongWord)
	h, cookies, token, _ := fixtureSessionWithStore(t, store, func(services *Services) {
		services.Store.Study = openReportsFailure{StudyStore: services.Store.Study}
	})
	path := "/study/reports/" + report.ID + "/remediation"

	preview := postReportForm(t, h, path, remediationPreviewForm(token, "exclude", ""), cookies)
	require.Equal(t, http.StatusOK, preview.Code, preview.Body.String())
	confirm := postReportForm(t, h, path, remediationConfirmForm(
		token, "exclude", "", remediationFingerprint(t, preview.Body.String()), nil, nil,
	), cookies)
	require.Equal(t, http.StatusSeeOther, confirm.Code, confirm.Body.String())
	assert.Equal(t, "/de/study/reports", confirm.Header().Get("Location"))
	ended, err := store.GetStudyReport(t.Context(), fixtures.OwnerID, report.ID)
	require.NoError(t, err)
	assert.False(t, ended.Open(), "the repair still stands")
}
