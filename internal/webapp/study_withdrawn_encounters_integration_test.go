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

// TestStudyTodayLooksUpNoWithdrawnWords holds that Today looks up no withdrawn
// words. A withdrawn word whose lemma still has an occurrence in a Read span
// is listed as waiting for a sentence, and one with no occurrence is listed as
// withdrawn, on Study details; the Today render makes no
// ListVocabularyConcordance, ListReadSpanEncounterOccurrences or
// ListReadSpanEncounterPiecesForBooks call.
func TestStudyTodayLooksUpNoWithdrawnWords(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	now := s.clock.Now()
	// seedBook gives the Book a counting Read span over its sentences, so Buch's
	// occurrence lies inside Read text.
	s.seedBook("withdrawn", testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 1})
	s.seedStudyProgressWord(t, "buch", "review", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.seedStudyProgressWord(t, "baum", "learning", now.Add(-48*time.Hour), now.Add(24*time.Hour))
	s.exec(`UPDATE study_progress SET withdrawn_at=$2 WHERE owner_id=$1 AND canonical_lemma IN ('buch', 'baum')`, s.owner.ID, now)

	// A due review gives the measured visit a non-redirecting ordinary Today
	// page kept by its discard Undo receipt, so no card is served while the
	// withdrawn words are present.
	s.seedReviewedWords(1)
	opened := getAs(t, s.h, "/de/study", s.cookies)
	require.Equal(t, http.StatusOK, opened.Code)
	s.prepareKeepingPlan()
	discard := s.post("/study/discards", s.discardForm(s.progressByLemma("see")))
	require.Equal(t, http.StatusSeeOther, discard.Code)
	receipt := discard.Header().Get("Location")
	require.True(t, strings.HasPrefix(receipt, "/de/study?discarded="), receipt)
	plan := s.dayPlan("de", domain.StudyDay(now))
	require.NotEmpty(t, plan.StartedAt, "the day's plan is started before measuring")
	require.True(t, plan.Finished(), "the discard leaves nothing to serve")

	var statusCode int
	work := testutil.MeasureDatabaseWork(t, s.ctx, s.store.Pool(), func() {
		response := getAs(t, s.h, receipt, s.cookies)
		statusCode = response.Code
	})
	require.Equal(t, http.StatusOK, statusCode)
	t.Run("Today looks up no withdrawn words", func(t *testing.T) {
		require.Zero(t, statementCalls(work, "ListVocabularyConcordance"))
	})
	t.Run("Today makes no discard read for new-word counts", func(t *testing.T) {
		require.Zero(t, statementCalls(work, "ListStudyDiscards"))
	})
	t.Run("Today reads no Read-span Encounter occurrences", func(t *testing.T) {
		require.Zero(t, statementCalls(work, "ListReadSpanEncounterOccurrences"))
	})
	t.Run("Today reads no Read-span Encounter pieces", func(t *testing.T) {
		require.Zero(t, statementCalls(work, "ListReadSpanEncounterPiecesForBooks"))
	})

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
