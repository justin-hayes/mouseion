//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/require"
)

// TestStudyTodayWithdrawnWordsSkipReadSpanEncounterHistory holds that Today's
// withdrawn-word notes read no Read-span encounter history. A withdrawn word
// whose lemma still has an occurrence in a Read span is listed as waiting for
// a sentence, and one with no occurrence is listed as withdrawn, while the
// Today render makes no ListReadSpanEncounterOccurrences or
// ListReadSpanEncounterPiecesForBooks call.
func TestStudyTodayWithdrawnWordsSkipReadSpanEncounterHistory(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	now := s.clock.Now()
	// seedBook gives the Book a counting Read span over its sentences, so Buch's
	// occurrence lies inside Read text.
	s.seedBook("withdrawn", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.seedStudyProgressWord(t, "buch", "review", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.seedStudyProgressWord(t, "baum", "learning", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.exec(`UPDATE study_progress SET withdrawn_at=$2 WHERE owner_id=$1 AND canonical_lemma IN ('buch', 'baum')`, s.owner.ID, now)

	// Settle the first open and its jobs, so the plan is already started and
	// the measured visit reserves no material and serves no card.
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Contains(t, []int{http.StatusOK, http.StatusSeeOther}, opened.Code)
	s.prepareKeepingPlan()
	require.NoError(t, s.store.SetNoNewWordsToday(s.ctx, s.owner.ID, "de", true, now))
	plan := s.dayPlan("de", domain.StudyDay(now))
	require.NotEmpty(t, plan.StartedAt, "the day's plan is started before measuring")
	require.True(t, plan.NoNewWordsToday)

	var statusCode int
	work := testutil.MeasureDatabaseWork(t, s.ctx, s.store.Pool(), func() {
		response := getAs(t, s.h, "/de/study?no-new-words-today=1", s.cookies)
		statusCode = response.Code
	})
	require.Equal(t, http.StatusOK, statusCode)
	require.Zero(t, statementCalls(work, "ListReadSpanEncounterOccurrences"),
		"Today's withdrawn-word notes read no Read-span Encounter occurrences")
	require.Zero(t, statementCalls(work, "ListReadSpanEncounterPiecesForBooks"),
		"Today's withdrawn-word notes read no Read-span Encounter pieces")

	// The notices are rendered by Study details (ADR 0195 §2): Buch still has
	// a library occurrence and waits for a sentence, Baum has none and is
	// withdrawn.
	page := s.detailsPage("de")
	list := func(id string) string {
		t.Helper()
		start := strings.Index(page, `<ul id="`+id+`"`)
		require.NotEqual(t, -1, start, "the details page renders %s", id)
		end := strings.Index(page[start:], `</ul>`)
		require.NotEqual(t, -1, end, "the %s list ends", id)
		return page[start : start+end]
	}
	waiting := list("study-waiting-sentence")
	require.Contains(t, waiting, `<li>Buch</li>`, "Buch is listed as waiting for a sentence")
	require.NotContains(t, waiting, `<li>Baum</li>`)
	withdrawn := list("study-withdrawn")
	require.Contains(t, withdrawn, `<li>Baum</li>`, "Baum is listed as withdrawn")
	require.NotContains(t, withdrawn, `<li>Buch</li>`)
}
