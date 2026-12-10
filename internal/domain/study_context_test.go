package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func matureWord(id string, state StudyCardState, days int64) StudyProgress {
	return StudyProgress{ID: id, Language: "de", CanonicalLemma: id, UPOS: "VERB", Memory: StudyMemory{State: state, ScheduledDays: days}}
}

func TestIsStudyMature(t *testing.T) {
	cases := []struct {
		name string
		word StudyProgress
		want bool
	}{
		{"20 days", matureWord("a", StudyStateReview, 20), false},
		{"21 days", matureWord("a", StudyStateReview, 21), true},
		{"long interval", matureWord("a", StudyStateReview, 90), true},
		{"lapse puts it into relearning", matureWord("a", StudyStateRelearning, 0), false},
		{"relearning keeps no maturity whatever the old interval", matureWord("a", StudyStateRelearning, 40), false},
		{"learning", matureWord("a", StudyStateLearning, 30), false},
		{"re-graduated below the threshold", matureWord("a", StudyStateReview, 3), false},
	}
	for _, tc := range cases {
		if got := IsStudyMature(tc.word); got != tc.want {
			t.Errorf("%s: got %v, want %v", tc.name, got, tc.want)
		}
	}
	withdrawn := matureWord("a", StudyStateReview, 40)
	withdrawn.Withdrawn = true
	if IsStudyMature(withdrawn) {
		t.Error("a withdrawn word is never mature")
	}
}

func TestTodayDone(t *testing.T) {
	finished, open := StudyToday{Finished: true}, StudyToday{Remaining: 2}
	cases := []struct {
		name   string
		today  StudyToday
		ledger StudyBatchLedger
		offer  bool
		primer StudyPrimerToday
		want   bool
	}{
		{"reviews left", open, StudyBatchLedger{}, false, StudyPrimerToday{}, false},
		{"finished, nothing on offer", finished, StudyBatchLedger{}, false, StudyPrimerToday{}, true},
		{"finished, offered batch unanswered", finished, StudyBatchLedger{}, true, StudyPrimerToday{}, false},
		{"finished, first batch taken, the next still on offer", finished, StudyBatchLedger{Taken: 1}, true, StudyPrimerToday{}, false},
		{"finished, batch declined, the rest stays takeable", finished, StudyBatchLedger{Declined: 1}, true, StudyPrimerToday{}, true},
		{"finished, batch declined, nothing on offer", finished, StudyBatchLedger{Declined: 1}, false, StudyPrimerToday{}, true},
		{"finished, a Primer batch on offer", finished, StudyBatchLedger{}, false, StudyPrimerToday{OfferOnHand: true}, false},
		{"finished, a taken Primer batch's cards outstanding", finished, StudyBatchLedger{}, false, StudyPrimerToday{CardsOutstanding: true}, false},
		{"finished, the day's Primer batches decided", finished, StudyBatchLedger{}, false, StudyPrimerToday{}, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, TodayDone(tc.today, tc.ledger, tc.offer, tc.primer))
		})
	}
}

func TestLearnedMeaningReasonAgreesOnlyForTheSameMeaning(t *testing.T) {
	for name, want := range map[string]LearnedMeaningAgreement{
		"same-meaning": LearnedMeaningAgrees, "different-meaning": LearnedMeaningDisagrees, "idiomatic": LearnedMeaningDisagrees,
		"not-this-lemma": LearnedMeaningDisagrees, "undefendable": LearnedMeaningDisagrees,
	} {
		reason, ok := ParseLearnedMeaningReason(name)
		require.True(t, ok, name)
		require.Equal(t, want, reason.Agreement(), name)
	}
	_, ok := ParseLearnedMeaningReason("maybe")
	require.False(t, ok)
}
