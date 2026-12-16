//go:build integration

package webapp

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/testutil"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// reportedHaus prepares a Book of two words, answers both once, and reports the
// due word "haus" as a wrong word on the next Study day. It returns the Book,
// the word as reported and the sentence it was reported in.
func (s *studyHarness) reportedHaus(occurrences int) (bookID string, word domain.StudyProgress, sentence int64) {
	s.t.Helper()
	bookID = s.preparedBook(testutil.CorpusWord{Lemma: "haus", UPOS: "NOUN", Occurrences: occurrences}, testutil.CorpusWord{Lemma: "buch", UPOS: "NOUN", Occurrences: 2})
	s.introduceAllGotIt()
	s.clock.Advance(24 * time.Hour)
	word = s.word("haus")
	require.Equal(s.t, http.StatusSeeOther, s.report(word, "wrong_word", "kam … umhin").Code)
	require.True(s.t, s.word("haus").Held)
	return bookID, word, s.material(word.MaterialID).SentenceOrdinal
}

func (s *studyHarness) reportOf(id string) domain.StudyReport {
	s.t.Helper()
	report, err := s.store.GetStudyReport(s.ctx, s.owner.ID, id)
	require.NoError(s.t, err)
	return report
}

// requireReleased checks a repaired word: its report ended for the reason, it is
// no longer held, and it is due at the start of the next Study day with the rest
// of its Study progress kept.
func (s *studyHarness) requireReleased(id string, before domain.StudyProgress, reason domain.StudyReportEnd) {
	s.t.Helper()
	report := s.reportOf(id)
	assert.Equal(s.t, reason, report.EndReason)
	assert.False(s.t, report.Open())
	released := s.word("haus")
	assert.False(s.t, released.Held)
	assert.True(s.t, domain.NextStudyDayStart(s.clock.Now()).Equal(released.Memory.Due), "due %v", released.Memory.Due)
	memory, was := released.Memory, before.Memory
	memory.Due, was.Due = time.Time{}, time.Time{}
	assert.Equal(s.t, was, memory, "the FSRS state is kept")
	assert.Len(s.t, s.reviewLog(before.ID), 1)
	assert.Empty(s.t, s.openReports())
}

func TestStudyLemmaCorrectionOfTheReportedOccurrenceEndsTheReportAndReintroducesTheWord(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	bookID, word, sentence := s.reportedHaus(3)
	id := s.openReports()[0].ID

	// The report links to its remediation screen, which shows its occurrence.
	remediation := "/study/reports/" + id + "/remediation"
	assert.Contains(t, getAs(t, s.h, "/de/study/reports", s.cookies).Body.String(), remediation, "the list links to the remediation screen")
	assert.NotContains(t, getAs(t, s.h, "/de/study/reports", s.cookies).Body.String(), "/lemma-review", "not to the Book's Lemma review")
	opened := getAs(t, s.h, remediation, s.cookies).Body.String()
	assert.Contains(t, opened, "kam … umhin")
	assert.Equal(t, 1, strings.Count(opened, "<strong>Observed form:</strong>"), "only the reported occurrence is shown")

	// A decision about another occurrence of the form leaves the report open.
	other := sentence + 1
	if other >= 3 {
		other = sentence - 1
	}
	s.decide(bookID, "haus", other, "keep", "")
	assert.True(t, s.reportOf(id).Open())

	location := s.remediate(id, "correct", "hof")
	assert.Equal(t, "/study?finished=reports&language=de", location,
		"repairing the last open report lands on the overview with the completion message")
	overview := completionOverview(t, s, location)
	assert.Contains(t, overview, `id="study-completion-notice"`)
	assert.Contains(t, overview, "German: no reported words left.")
	s.requireReleased(id, word, domain.StudyReportEndCorrected)
	assert.Equal(t, 1, s.today().Remaining, "only the other word is due today")

	// At the start of the next Study day it is re-introduced in new material.
	s.clock.Advance(24 * time.Hour)
	s.grade(s.word("buch"), "got-it")
	s.page()
	assert.True(t, s.word("haus").Reintroducing)
	s.prepare("de")
	s.page()
	reintroduced := s.word("haus")
	assert.True(t, reintroduced.Corrected())
	assert.Equal(t, s.material(reintroduced.MaterialID).Gloss, reintroduced.LearnedMeaning, "the learned meaning is re-anchored")
	assert.Equal(t, word.ID, reintroduced.ID, "the same Study progress")
	assert.Equal(t, word.ID, s.currentCard().ID)
}

// removeOccurrence deletes the token the material was prepared from, as if its
// Book's analysis no longer held it.
func (s *studyHarness) removeOccurrence(source domain.StudyMaterial) {
	s.t.Helper()
	_, err := s.store.Pool().Exec(s.ctx, `DELETE FROM corpus_tokens WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=$3 AND token_ordinal=$4`,
		s.owner.ID, source.AnalysisRunID, source.SentenceOrdinal, source.TokenOrdinal)
	require.NoError(s.t, err)
}

// The planning job reconciles reports too, and can end one before the page
// request does: the word it releases is due at the start of the Study day after
// the app's clock, not the wall clock's (#2786).
func TestStudyReportEndedFirstByPlanningReleasesTheWordForTheNextStudyDay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	_, word, _ := s.reportedHaus(3)
	id := s.openReports()[0].ID
	if domain.NextStudyDayStart(time.Now()).Equal(domain.NextStudyDayStart(s.clock.Now())) {
		// The wall clock is in the harness's Study day; move the harness to
		// another, so a plan by the wall clock is caught.
		s.clock.Advance(24 * time.Hour)
	}
	source := s.material(word.MaterialID)

	s.removeOccurrence(source)
	require.NoError(t, s.planner.PlanPreparation(s.ctx, s.owner.ID, "de"))
	s.requireReleased(id, word, domain.StudyReportEndOccurrenceGone)
}

// remediate previews and confirms a decision on the report's occurrence through
// its remediation screen, as the learner does, and returns the confirmation's
// redirect location.
func (s *studyHarness) remediate(reportID, decision, lemma string) string {
	s.t.Helper()
	path := "/study/reports/" + reportID + "/remediation"
	csrf := s.cookies[0].Value
	preview := perform(s.t, s.h, "POST", path, url.Values{"csrf_token": {csrf}, "stage": {"preview"}, "decision": {decision}, "lemma": {lemma}}, s.cookies)
	require.Equal(s.t, http.StatusOK, preview.Code, preview.Body.String())
	assert.Contains(s.t, preview.Body.String(), "This is a preview only. Nothing changes until you confirm.")
	assert.True(s.t, s.reportOf(reportID).Open(), "a preview changes nothing")
	confirm := perform(s.t, s.h, "POST", path, url.Values{
		"csrf_token": {csrf}, "stage": {"confirm"}, "decision": {decision}, "lemma": {lemma},
		"fingerprint": {previewFingerprint(s.t, preview.Body.String())},
	}, s.cookies)
	require.Equal(s.t, http.StatusSeeOther, confirm.Code, confirm.Body.String())
	return confirm.Header().Get("Location")
}

// TestStudyReportRepairLeavesReportedWordsUntilTheLastIsRepaired holds that a
// remediation confirmation returns to Reported words while another Wrong-word
// report is still open, and reaches the overview with the completion message
// only when no open report is left (ADR 0194 §1).
func TestStudyReportRepairLeavesReportedWordsUntilTheLastIsRepaired(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	_, haus, _ := s.reportedHaus(3)
	buch := s.word("buch")
	require.Equal(t, http.StatusSeeOther, s.report(buch, "wrong_word", "").Code)
	reports := s.openReports()
	require.Len(t, reports, 2)
	reportFor := func(item domain.StudyItem) domain.StudyReport {
		t.Helper()
		for _, report := range reports {
			if report.StudyItem == item {
				return report
			}
		}
		require.FailNow(t, "no open report for "+item.CanonicalLemma)
		return domain.StudyReport{}
	}
	hausReport, buchReport := reportFor(haus.StudyItem), reportFor(buch.StudyItem)

	first := s.remediate(hausReport.ID, "exclude", "")
	assert.Equal(t, "/de/study/reports", first, "another open report keeps Reported words")
	assert.Len(t, s.openReports(), 1)

	last := s.remediate(buchReport.ID, "exclude", "")
	assert.Equal(t, "/study?finished=reports&language=de", last, "the last report repaired lands on the overview")
	overview := completionOverview(t, s, last)
	assert.Contains(t, overview, `id="study-completion-notice"`)
	assert.Contains(t, overview, "German: no reported words left.")
	assert.Empty(t, s.openReports())
}
