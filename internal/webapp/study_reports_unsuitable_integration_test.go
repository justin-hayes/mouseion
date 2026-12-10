//go:build integration

package webapp

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unsuitableReports are the learner's open Unsuitable-context reports.
func (s *studyHarness) unsuitableReports() []domain.StudyReport {
	s.t.Helper()
	reports, err := s.store.ListOpenStudyReports(s.ctx, s.owner.ID, "de", domain.StudyReportUnsuitableContext)
	require.NoError(s.t, err)
	return reports
}

// retiredReportID is the ID of the word's Unsuitable-context report.
func (s *studyHarness) retiredReportID(progressID string) string {
	s.t.Helper()
	var id string
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `SELECT id::text FROM study_report WHERE owner_id=$1 AND progress_id=$2 AND kind='unsuitable_context'`, s.owner.ID, progressID).Scan(&id))
	return id
}

// waitForNewMaterial prepares Study until the word is moved onto material
// other than the one it was reported in.
func (s *studyHarness) waitForNewMaterial(lemma, oldMaterialID string) domain.StudyProgress {
	s.t.Helper()
	s.prepare("de")
	s.page()
	word := s.word(lemma)
	require.NotEqual(s.t, oldMaterialID, word.MaterialID, "the word is still waiting for new material")
	return word
}

func TestStudyUnsuitableContextReplacesTheSentenceAndReintroducesTheWordNextDay(t *testing.T) {
	t.Parallel()
	s := newStudyHarness(t)
	s.prepared()
	s.twoReviewsDue()
	card := s.currentCard()
	lemma := card.CanonicalLemma
	original := s.material(card.MaterialID)
	before := s.reviewLog(card.ID)

	response := s.report(card, "unsuitable_context", "part of an Idiom")
	require.Equal(t, http.StatusSeeOther, response.Code)
	location := response.Header().Get("Location")
	require.True(t, strings.HasPrefix(location, "/de/study?reported="), location)

	reports := s.unsuitableReports()
	require.Len(t, reports, 1)
	assert.Equal(t, "part of an Idiom", reports[0].Note)
	assert.Equal(t, original.Source(), reports[0].Source)
	assert.Equal(t, original.Gloss, reports[0].Gloss, "the rejected Gloss is kept as evidence")
	assert.Equal(t, original.SentenceTranslation, reports[0].SentenceTranslation)
	reported := s.progressByID(card.ID)
	assert.False(t, reported.Held, "an Unsuitable-context report does not hold the word")
	assert.Equal(t, card.Memory, reported.Memory, "the review is ungraded and the schedule does not move")
	assert.Len(t, s.reviewLog(card.ID), len(before), "no review-log row is written")
	assert.True(t, reported.Reintroducing, "the material is replaced")
	assert.Empty(t, s.openReports(), "it is not a Wrong-word report")

	// The reported card is shown once more with its answer side and a Next
	// control.
	shown := getAs(t, s.h, location, s.cookies).Body.String()
	assert.Contains(t, shown, `id="study-reported"`)
	assert.Contains(t, shown, original.Gloss)
	assert.Contains(t, shown, original.SentenceTranslation)
	assert.Contains(t, shown, `id="study-reported-next"`)
	assert.NotContains(t, shown, `name="kind"`, "the reported card offers no second report")
	other := getAs(t, s.h, "/de/study?reported=00000000-0000-4000-8000-000000000000", s.cookies).Body.String()
	assert.NotContains(t, other, `id="study-reported"`, "an unknown report shows nothing")

	// Next: the other word is the next card, and Today can finish without the
	// reported word.
	assert.Equal(t, 1, s.today().Remaining)
	next := s.currentCard()
	require.NotEqual(t, card.ID, next.ID)
	s.grade(next, "got-it")
	assert.True(t, s.today().Finished)

	// The study job prepares the replacement from another sentence. The word
	// is moved onto it but is not due again on the Study day it was reported.
	replaced := s.waitForNewMaterial(lemma, card.MaterialID)
	replacement := s.material(replaced.MaterialID)
	assert.NotEqual(t, original.SentenceOrdinal, replacement.SentenceOrdinal, "the new material is another sentence")
	assert.Equal(t, replacement.Gloss, replaced.LearnedMeaning, "the Learned meaning is re-anchored")
	assert.Equal(t, card.Memory, replaced.Memory, "the progress is kept")
	assert.True(t, s.today().Finished, "the word is not due again today")
	assert.Equal(t, original.Sentence, s.material(card.MaterialID).Sentence, "the rejected material stays stored")

	s.clock.Advance(24 * time.Hour)
	assert.Equal(t, 1, s.today().Remaining, "due at the start of the next Study day")
	assert.Equal(t, card.ID, s.currentCard().ID)
	page := s.page()
	assert.Contains(t, page, replacement.TargetWord)
	assert.NotContains(t, page, original.Sentence, "the retired sentence is never shown again")
	assert.Zero(t, s.counts().Preparing)
	retired, err := s.store.ListRetiredStudyOccurrences(s.ctx, s.owner.ID, card.ID)
	require.NoError(t, err)
	assert.Len(t, retired, 1, "the retirement stands, though the report ended once the learner moved on")
	assert.Empty(t, s.unsuitableReports(), "and the Undo window is over")
	ended, err := s.store.GetStudyReport(s.ctx, s.owner.ID, s.retiredReportID(card.ID))
	require.NoError(t, err)
	assert.Equal(t, domain.StudyReportEndRetired, ended.EndReason)
}
