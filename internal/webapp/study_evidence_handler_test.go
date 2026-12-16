package webapp

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
	"github.com/stretchr/testify/require"
)

// evidenceStudyStore answers the evidence page's read with the facts the test
// states; the embedded interface panics on any other read.
type evidenceStudyStore struct {
	StudyStore
	facts domain.StudyEvidenceFacts
	err   error
}

func (s evidenceStudyStore) StudyEvidence(context.Context, string, string) (domain.StudyEvidenceFacts, error) {
	return s.facts, s.err
}

// The shell reads the Study chip on every page; it shows nothing here.
func (evidenceStudyStore) CountIncompleteStudyDayPlanItemsByLanguage(context.Context, string, time.Time) (map[string]int, error) {
	return map[string]int{}, nil
}

func (evidenceStudyStore) StudyLanguageStatuses(context.Context, string) (map[string]domain.StudyStatus, error) {
	return map[string]domain.StudyStatus{}, nil
}

// evidencePage opens the fixture session on the given evidence and returns the
// German evidence page's status and body.
func evidencePage(t *testing.T, facts domain.StudyEvidenceFacts, err error) (int, string) {
	t.Helper()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(string) bool { return true }
		services.Store.Study = evidenceStudyStore{facts: facts, err: err}
	})
	response := getAs(t, h, "/de/study/evidence", cookies)
	return response.Code, response.Body.String()
}

// evidenceRow cuts one rendered Lookups-table row out of the page by its data
// attribute, ending at the row's close so no other table's cells leak in.
func evidenceRow(t *testing.T, body, label string) string {
	t.Helper()
	return evidenceTableRow(t, body, `data-study-state="`+label+`"`, label)
}

// evidenceContextRow cuts one rendered Again-rate-table row out of the page.
func evidenceContextRow(t *testing.T, body, label string) string {
	t.Helper()
	return evidenceTableRow(t, body, `data-study-context="`+label+`"`, label)
}

func evidenceTableRow(t *testing.T, body, marker, label string) string {
	t.Helper()
	index := strings.Index(body, marker)
	require.GreaterOrEqual(t, index, 0, "the page lists %q", label)
	row := body[index:]
	if end := strings.Index(row, "</tr>"); end >= 0 {
		row = row[:end]
	}
	return row
}

// evidenceNumbers returns a rendered evidence row's number cells, in column
// order.
func evidenceNumbers(t *testing.T, row string) []string {
	t.Helper()
	const cell = `<td class="study-evidence__number">`
	var numbers []string
	for {
		start := strings.Index(row, cell)
		if start < 0 {
			return numbers
		}
		row = row[start+len(cell):]
		end := strings.Index(row, "</td>")
		require.GreaterOrEqual(t, end, 0, "a number cell is closed")
		numbers = append(numbers, row[:end])
		row = row[end:]
	}
}

// evidenceNow is the moment the seeded facts are stated against.
var evidenceNow = time.Date(2026, 11, 25, 12, 0, 0, 0, time.UTC)

// seededEvidence is one event of each of the six rows, with the review history
// the Again-rate table and readiness read. The page's mapping from these facts
// to its tables is the handler's job; the classification itself is the domain's
// (TestStudyEvidenceTalliesEachEventInItsRowAtTheMoment).
func seededEvidence() domain.StudyEvidenceFacts {
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	wind := domain.WordItem("de", "wind", "NOUN", "")
	tisch := domain.WordItem("de", "tisch", "NOUN", "")
	mature := domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: domain.MatureDays}
	learning := domain.StudyMemory{State: domain.StudyStateLearning, ScheduledDays: 5}
	reviewed := evidenceNow.Add(-time.Hour)
	return domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{
			// haus is met before it is in study.
			{Identity: haus, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-2 * time.Hour), Surface: "Haus"},
			{Identity: haus, Kind: domain.StudyEvidenceLookup, At: evidenceNow.Add(-2 * time.Hour), Surface: "Haus"},
			// tisch is met before it is in study, after its Primer card was
			// first answered.
			{Identity: tisch, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-2 * time.Hour), Surface: "Tisch"},
			// hund is in study, below the Mature interval.
			{Identity: hund, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-5 * time.Minute), Surface: "Hund"},
			{Identity: hund, Kind: domain.StudyEvidenceLookup, At: evidenceNow.Add(-5 * time.Minute), Surface: "Hund"},
			// buch is Mature and met in a form Study showed ("Buch") and in a
			// Distinct form it had not shown ("Bücher").
			{Identity: buch, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-10 * time.Minute), Surface: "Buch"},
			{Identity: buch, Kind: domain.StudyEvidenceLookup, At: evidenceNow.Add(-10 * time.Minute), Surface: "Buch"},
			{Identity: buch, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-10 * time.Minute), Surface: "Bücher"},
			// wind is Mature and met in a form Study never showed.
			{Identity: wind, Kind: domain.StudyEvidenceEncounter, At: evidenceNow.Add(-10 * time.Minute), Surface: "wind"},
		},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{
			hund: {Reviews: []domain.StudyEvidenceReview{
				{At: reviewed, Grade: domain.StudyGradeGotIt, Before: learning, After: learning},
			}},
			buch: {Reviews: []domain.StudyEvidenceReview{
				{At: reviewed, Grade: domain.StudyGradeGotIt, Before: mature, After: mature, ContextKind: domain.ReviewContextReview},
				{At: reviewed.Add(time.Minute), Grade: domain.StudyGradeGotIt, Before: mature, After: mature, ContextKind: domain.ReviewContextIntroducing},
			}},
			wind: {AlreadyKnown: []domain.StudyEvidenceAlreadyKnown{{At: reviewed}}},
		},
		Forms: domain.StudyEvidenceForms{
			buch: {"buch": reviewed},
			wind: {"winde": reviewed},
		},
		Primed: domain.StudyEvidencePrimed{
			tisch: {evidenceNow.Add(-3 * time.Hour)},
		},
	}
}

// TestStudyEvidencePageMapsTheFactsToItsRowsAndRates holds the handler's half of
// the page: one row per Study state in the page's order, its counts and rate,
// and the Again-rate rows and readiness from the review history.
func TestStudyEvidencePageMapsTheFactsToItsRowsAndRates(t *testing.T) {
	t.Parallel()
	status, body := evidencePage(t, seededEvidence(), nil)
	require.Equal(t, http.StatusOK, status)

	t.Run("the Lookups table lists one row per state in order", func(t *testing.T) {
		t.Parallel()
		positions := make([]int, 0, 6)
		for _, label := range []string{
			"Not in study, primed",
			"Not in study, not primed",
			"In study, not Mature",
			"Mature, in a form Study has shown",
			"Mature, in a Distinct form Study has not shown",
			"Mature, in another form Study has not shown",
		} {
			positions = append(positions, strings.Index(body, `<th scope="row">`+label+`</th>`))
		}
		for i, position := range positions {
			require.GreaterOrEqual(t, position, 0, "the page lists every state")
			if i > 0 {
				require.Greater(t, position, positions[i-1], "the rows keep the table's order")
			}
		}
	})

	t.Run("each row counts its Encounters, Lookups and rate", func(t *testing.T) {
		t.Parallel()
		for _, tc := range []struct {
			label string
			want  []string
		}{
			{"Not in study, primed", []string{"1", "0", "0.0"}},
			{"Not in study, not primed", []string{"1", "1", "100.0"}},
			{"In study, not Mature", []string{"1", "1", "100.0"}},
			{"Mature, in a form Study has shown", []string{"1", "1", "100.0"}},
			{"Mature, in a Distinct form Study has not shown", []string{"1", "0", "0.0"}},
			{"Mature, in another form Study has not shown", []string{"1", "0", "0.0"}},
		} {
			require.Equal(t, tc.want, evidenceNumbers(t, evidenceRow(t, body, tc.label)), tc.label)
		}
	})

	t.Run("the Again-rate table counts Mature reviews by their context", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, []string{"1", "0", "0.0"}, evidenceNumbers(t, evidenceContextRow(t, body, "With a Review context")))
		require.Equal(t, []string{"1", "0", "0.0"}, evidenceNumbers(t, evidenceContextRow(t, body, "With the introducing sentence")))
	})

	t.Run("readiness names its share and its counts", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, body, "Readiness: 50.0% (1 of 2 Mature reviews used a Review context)")
	})
}

// TestStudyEvidencePageNamesTheEvidenceEachTableLacks holds that the two tables
// are available independently: Device reading can exist without review history,
// and review history without Device reading.
func TestStudyEvidencePageNamesTheEvidenceEachTableLacks(t *testing.T) {
	t.Parallel()
	facts := seededEvidence()
	facts.Events = nil

	t.Run("with reviews but no Device events only the Again table shows", func(t *testing.T) {
		t.Parallel()
		_, body := evidencePage(t, facts, nil)
		require.Contains(t, body, `data-study-evidence-events`)
		require.NotContains(t, body, `data-study-state="`)
		require.Contains(t, body, `data-study-context="With a Review context"`)
		require.NotContains(t, body, `data-study-evidence-reviews`)
	})

	t.Run("with Device events but no reviews only the Lookups table shows", func(t *testing.T) {
		t.Parallel()
		noReviews := seededEvidence()
		noReviews.Histories = map[domain.StudyItem]domain.StudyEvidenceHistory{}
		_, body := evidencePage(t, noReviews, nil)
		require.NotContains(t, body, `data-study-evidence-events`)
		require.Contains(t, body, `data-study-state="Not in study, not primed"`)
		require.Contains(t, body, `data-study-evidence-reviews`)
		require.NotContains(t, body, `data-study-context="`)
	})
}

// TestStudyEvidencePageIsTheEmptyStateWithoutFeedback holds that a learner with
// no reading signal and a language Study does not serve both show the empty
// state, never an empty table or an error.
func TestStudyEvidencePageIsTheEmptyStateWithoutFeedback(t *testing.T) {
	t.Parallel()

	t.Run("no evidence at all", func(t *testing.T) {
		t.Parallel()
		status, body := evidencePage(t, domain.StudyEvidenceFacts{}, nil)
		require.Equal(t, http.StatusOK, status)
		require.Contains(t, body, "No Device reading yet")
		require.Contains(t, body, `href="/devices"`)
		require.NotContains(t, body, "<table>")
	})

	t.Run("a language Study does not serve", func(t *testing.T) {
		t.Parallel()
		h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
			services.StudyAvailable = func(string) bool { return false }
			services.Store.Study = evidenceStudyStore{facts: seededEvidence()}
		})
		page := getAs(t, h, "/de/study/evidence", cookies)
		require.Equal(t, http.StatusOK, page.Code)
		require.Contains(t, page.Body.String(), "No Device reading yet")
		require.NotContains(t, page.Body.String(), `data-study-state="`, "an unserved language reads no evidence")
	})
}

// TestStudyEvidencePageExplainsAFailedRead holds that the page never shows the
// internal error text, and leads the learner back.
func TestStudyEvidencePageExplainsAFailedRead(t *testing.T) {
	t.Parallel()
	status, body := evidencePage(t, domain.StudyEvidenceFacts{}, errors.New("database unavailable"))
	require.Equal(t, http.StatusInternalServerError, status)
	require.Contains(t, body, `role="alert"`)
	require.Contains(t, body, "Study evidence could not be loaded.")
	require.Contains(t, body, `href="/de/study"`)
	require.NotContains(t, body, "database unavailable")
}

// TestStudyEvidencePageRedirectsToTheLanguagesPage holds the unprefixed route's
// redirect to the page under the learner's last study language.
func TestStudyEvidencePageRedirectsToTheLanguagesPage(t *testing.T) {
	t.Parallel()
	h, cookies, _, _ := fixtureSessionWithStore(t, fixtures.NewStore(), func(services *Services) {
		services.StudyAvailable = func(string) bool { return true }
	})
	response := getAs(t, h, "/study/evidence", cookies)
	require.Equal(t, http.StatusSeeOther, response.Code)
	require.Equal(t, "/de/study/evidence", response.Header().Get("Location"))
}
