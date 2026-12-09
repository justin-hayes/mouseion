//go:build integration

package webapp

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// matureHausBelowRecallFloor makes "haus" a Mature word whose review is not due
// today and whose recall at now is the FSRS curve for elapsed = stability:
// exactly 0.90, below KeepGoingRecallFloor. Maturity alone leaves recall near 1,
// which Keep going never offers.
func (s *studyHarness) matureHausBelowRecallFloor() domain.StudyProgress {
	s.t.Helper()
	word := s.matureHaus()
	s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND id=$4`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 30), s.clock.Now().AddDate(0, 0, -30), word.ID)
	return s.progressByID(word.ID)
}

// keepGoingEntry is the first pull of a Keep going session: the start marker is
// what makes the page plan Review contexts, and no form carries it.
const keepGoingEntry = "/de/study/keep-going?keep-going-start=1"

func TestStudyKeepGoingServesAMatureWordInAReadyReviewContext(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	word := s.matureHausBelowRecallFloor()
	context := s.seedReviewContext(word)
	require.NoError(t, s.client.Stop(s.ctx))

	page := getAs(t, s.h, keepGoingEntry, s.cookies).Body.String()
	assert.Contains(t, page, `id="study-card-heading"`, "the Mature review is served")
	marked := context.Sentence
	if index := strings.Index(marked, context.TargetWord); index >= 0 {
		marked = marked[:index] + `<mark class="study-card__target">` + context.TargetWord + `</mark>` + marked[index+len(context.TargetWord):]
	}
	assert.Contains(t, page, marked, "the card shows the Review context's sentence")
	assert.Contains(t, page, context.Gloss, "the card shows the context's own Gloss")
	t.Run("the card emphasises the Review context's own English target alignment", func(t *testing.T) {
		require.Contains(t, page, "A <mark>translation</mark>.")
	})
	assert.Contains(t, page, "From <em lang=\"de\">Study reading</em>", "the answer names the context's Book")

	form := s.keepGoingForm(word)
	form.Set("grade", "got-it")
	form.Set("context_kind", string(domain.ReviewContextReview))
	form.Set("context_id", context.ID)
	response := s.post("/study/grades", form)
	require.Equal(t, http.StatusSeeOther, response.Code)
	assert.Contains(t, response.Header().Get("Location"), "/de/study/keep-going")

	assert.True(t, s.reviewedContext(context.ID).Used, "the context is used, as a Today review's is")
	logs := s.reviewLog(word.ID)
	require.NotEmpty(t, logs)
	last := logs[len(logs)-1]
	assert.Equal(t, domain.ReviewContextReview, last.ContextKind, "the review records the context it showed")
	assert.Equal(t, context.ID, last.ReviewContextID)
}

func TestStudyKeepGoingLeavesAnUnusableEnglishTargetAlignmentUnemphasised(t *testing.T) {
	t.Parallel()
	answer := "/de/study/keep-going?answer=1&keep-going=1"
	cases := []struct {
		name    string
		targets string
	}{
		{"no alignment", `[]`},
		{"an alignment missing from the translation", `["missing"]`},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			s := newReviewContextHarness(t)
			word := s.matureHausBelowRecallFloor()
			context := s.seedReviewContext(word)
			s.exec(`UPDATE study_review_context SET sentence_translation_targets=$2 WHERE owner_id=$1 AND id=$3`,
				s.owner.ID, tc.targets, context.ID)
			require.NoError(t, s.client.Stop(s.ctx))

			page := getAs(t, s.h, answer, s.cookies).Body.String()
			assert.Contains(t, page, "A translation.", "the translation is shown plain")
			assert.NotContains(t, page, "<mark>translation</mark>", "an unusable alignment is never guessed")
		})
	}
}

func TestStudyKeepGoingDoesNotOfferAnEarlyReviewWithoutAReadyContext(t *testing.T) {
	t.Parallel()
	s := newReviewContextHarness(t)
	s.matureHausBelowRecallFloor()
	require.Empty(t, s.reviewContexts(), "the word has no Review context")
	require.NoError(t, s.client.Stop(s.ctx))

	page := getAs(t, s.h, keepGoingEntry, s.cookies).Body.String()
	assert.NotContains(t, page, `id="study-card-heading"`, "a Mature word without a ready context is no Early review")
	assert.Contains(t, page, `id="study-production-heading"`, "its Production card needs no Review context")
}

func TestStudyKeepGoingPlansReviewContextsForLeadingMatureCandidates(t *testing.T) {
	t.Parallel()
	s := newStudyHarnessWith(t, studyHarnessOptions{capabilities: readyGerman(), reviewContexts: true})
	s.clock.Set(berlinTime(t, 25, 9, 0))
	for i := range domain.KeepGoingContextPlanLimit + 2 {
		s.seedMatureWord("de", fmt.Sprintf("wort%02d", i))
	}
	// A Mature word whose review is far in the future and whose recall is 0.90:
	// worth reviewing early, but with no context yet.
	s.exec(`UPDATE study_progress SET due=$2, last_review=$3 WHERE owner_id=$1 AND language='de'`,
		s.owner.ID, s.clock.Now().AddDate(0, 0, 30), s.clock.Now().AddDate(0, 0, -30))
	require.NoError(t, s.client.Stop(s.ctx))

	require.Equal(t, http.StatusOK, getAs(t, s.h, keepGoingEntry, s.cookies).Code)
	assert.Equal(t, domain.KeepGoingContextPlanLimit, s.reviewContextJobs(), "the first pull plans at most ten candidates")

	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/keep-going", s.cookies).Code)
	assert.Equal(t, domain.KeepGoingContextPlanLimit, s.reviewContextJobs(), "a later pull plans nothing")

	require.Equal(t, http.StatusOK, getAs(t, s.h, keepGoingEntry, s.cookies).Code)
	assert.Equal(t, domain.KeepGoingContextPlanLimit, s.reviewContextJobs(), "a repeated first pull does not enqueue the same words again")

	// Clear the jobs so a reveal that planned would enqueue them again: a Show
	// answer GET carries the forms' keep-going marker, but it is not a first pull.
	s.exec(`DELETE FROM river_job WHERE kind='study_prepare_review_context'`)
	require.Zero(t, s.reviewContextJobs())
	require.Equal(t, http.StatusOK, getAs(t, s.h, "/de/study/keep-going?answer=1&keep-going=1", s.cookies).Code)
	assert.Zero(t, s.reviewContextJobs(), "a Show answer pull plans nothing")
}
