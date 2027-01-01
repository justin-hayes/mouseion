package domain

import (
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func heldWord(word StudyProgress) StudyProgress {
	word.Held = true
	return word
}

func TestAHeldWordIsNotDueAndNotPartOfTheFinishLine(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	cases := map[string]StudyProgress{
		"a review overdue":       reviewWord("a", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 21, 20, 0)),
		"a review due today":     reviewWord("b", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 22, 20, 0)),
		"a repeat that is due":   reviewWord("c", StudyStateRelearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40)),
		"a learning repeat":      reviewWord("d", StudyStateLearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40)),
		"a word just introduced": reviewWord("e", StudyStateNew, berlin(11, 25, 8, 0), time.Time{}),
	}
	for name, word := range cases {
		t.Run(name, func(t *testing.T) {
			held := heldWord(word)
			assert.False(t, StudyCardIsDue(held, now), "a held word gets no review")
			assert.False(t, StudyCountsToday(held, now), "and is not in the finish line")
			assert.False(t, StudyAwaitsMaterial(held, now))
			_, ok := NextStudyReview([]StudyProgress{held}, now)
			assert.False(t, ok)
		})
	}
}

func TestTodayFinishesWithAHeldWordOutstanding(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	held := heldWord(reviewWord("held", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 21, 20, 0)))
	answered := reviewWord("answered", StudyStateReview, berlin(11, 28, 9, 0), berlin(11, 25, 8, 0))
	assert.Equal(t, StudyToday{Finished: true}, StudyFinishLine([]StudyProgress{held, answered}, now))

	due := reviewWord("due", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 21, 20, 0))
	assert.Equal(t, StudyToday{Remaining: 1}, StudyFinishLine([]StudyProgress{held, due}, now), "a held word does not count in remaining reviews")
	next, ok := NextStudyReview([]StudyProgress{held, due}, now)
	assert.True(t, ok)
	assert.Equal(t, "due", next.ID, "the next card skips the held word")

	// Once the report ends the word is due again.
	held.Held = false
	assert.Equal(t, 2, StudyFinishLine([]StudyProgress{held, due}, now).Remaining)
}

func TestAHeldWordIsNotForecast(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	word := reviewWord("a", StudyStateReview, berlin(11, 26, 8, 0), berlin(11, 22, 8, 0))
	assert.Equal(t, 1, StudyForecast([]StudyProgress{word}, now))
	assert.Equal(t, 0, StudyForecast([]StudyProgress{heldWord(word)}, now))
}

func TestStudyHeldDueMovesLaterByTheTimeHeld(t *testing.T) {
	due := berlin(11, 24, 20, 0)
	reported := berlin(11, 25, 9, 0)
	now := reported.Add(50 * time.Hour)
	assert.True(t, due.Add(50*time.Hour).Equal(StudyHeldDue(due, reported, now)))
	assert.True(t, due.Equal(StudyHeldDue(due, reported, reported.Add(-time.Hour))), "a clock behind the report moves nothing")
}

func TestStudyReportKindsAndNotes(t *testing.T) {
	for _, name := range []string{"wrong_word", "unsuitable_context"} {
		kind, ok := ParseStudyReportKind(name)
		assert.True(t, ok, name)
		assert.Equal(t, StudyReportKind(name), kind)
	}
	_, ok := ParseStudyReportKind("flag")
	assert.False(t, ok)

	note, ok := CleanStudyReportNote("  kam … umhin \n")
	assert.True(t, ok)
	assert.Equal(t, "kam … umhin", note)
	_, ok = CleanStudyReportNote(strings.Repeat("ä", StudyReportNoteMax))
	assert.True(t, ok, "the bound counts characters, not bytes")
	_, ok = CleanStudyReportNote(strings.Repeat("ä", StudyReportNoteMax+1))
	assert.False(t, ok)

	assert.True(t, StudyReportRecord{}.ValidContext(), "an introducing card names no context")
	assert.False(t, StudyReportRecord{ReviewContextID: "context"}.ValidContext(), "a context without a kind is not a card")
}

func TestStudyReportRecordPlanRemoval(t *testing.T) {
	t.Parallel()
	reps := int64(0)
	cases := []struct {
		name           string
		record         StudyReportRecord
		reason         StudyDayPlanRemovalReason
		productionOnly bool
		removes        bool
	}{
		{
			"a Wrong-word report holds every entry",
			StudyReportRecord{Kind: StudyReportWrongWord},
			StudyDayPlanRemovedHeld, false, true,
		},
		{
			"an Unsuitable-context report on a Production card's Review context removes only Production entries",
			StudyReportRecord{
				Kind: StudyReportUnsuitableContext, ContextKind: ReviewContextReview, ReviewContextID: "context",
				ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item", PlanKind: StudyDayPlanProductionReview,
			},
			StudyDayPlanRemovedReintroduced, true, true,
		},
		{
			"an Unsuitable-context report on a Production card's introducing material removes every entry",
			StudyReportRecord{
				Kind: StudyReportUnsuitableContext, ContextKind: ReviewContextIntroducing,
				ExpectedProductionReps: &reps, PlanID: "plan", PlanItemID: "item", PlanKind: StudyDayPlanFirstProduction,
			},
			StudyDayPlanRemovedReintroduced, false, true,
		},
		{
			"a recognition Unsuitable-context report on a Review context removes every entry",
			StudyReportRecord{Kind: StudyReportUnsuitableContext, ContextKind: ReviewContextReview, ReviewContextID: "context"},
			StudyDayPlanRemovedReintroduced, false, true,
		},
		{
			"an Unsuitable-context report with no cue and no Review context removes every entry",
			StudyReportRecord{Kind: StudyReportUnsuitableContext},
			StudyDayPlanRemovedReintroduced, false, true,
		},
		{"another kind removes nothing", StudyReportRecord{Kind: StudyReportKind("flag")}, "", false, false},
		{"no kind removes nothing", StudyReportRecord{}, "", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			require.True(t, tc.record.ValidContext(), "the record names a valid context")
			require.True(t, tc.record.ValidProductionCue(), "the record's Production cue is valid")
			reason, productionOnly, removes := tc.record.PlanRemoval()
			require.Equal(t, tc.reason, reason)
			require.Equal(t, tc.productionOnly, productionOnly)
			require.Equal(t, tc.removes, removes)
		})
	}
}

func TestOnlyAnOpenWrongWordReportHolds(t *testing.T) {
	assert.True(t, StudyReport{Kind: StudyReportWrongWord}.Held())
	assert.False(t, StudyReport{Kind: StudyReportUnsuitableContext}.Held())
	assert.False(t, StudyReport{Kind: StudyReportWrongWord, EndedAt: time.Now()}.Held())
	assert.True(t, StudyReportEndAnalysisUpdate.Repair())
	assert.False(t, StudyReportEndDismissed.Repair())
	assert.False(t, StudyReportEndUndone.Repair())
}

func TestOnlyAnUnsuitableReportNotUndoneRetiresItsSentence(t *testing.T) {
	t.Parallel()
	ended := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		report StudyReport
		want   bool
	}{
		{"a Wrong-word report", StudyReport{Kind: StudyReportWrongWord}, false},
		{"an open Unsuitable-context report", StudyReport{Kind: StudyReportUnsuitableContext}, true},
		{"a retired Unsuitable-context report", StudyReport{Kind: StudyReportUnsuitableContext, EndedAt: ended, EndReason: StudyReportEndRetired}, true},
		{"a repaired Unsuitable-context report", StudyReport{Kind: StudyReportUnsuitableContext, EndedAt: ended, EndReason: StudyReportEndCorrected}, true},
		{"an undone Unsuitable-context report", StudyReport{Kind: StudyReportUnsuitableContext, EndedAt: ended, EndReason: StudyReportEndUndone}, false},
		{"a dismissed Wrong-word report", StudyReport{Kind: StudyReportWrongWord, EndedAt: ended, EndReason: StudyReportEndDismissed}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, tt.report.Retires())
		})
	}
}

func replacedToday(word StudyProgress, reportedAt time.Time) StudyProgress {
	word.ContextReportedAt = reportedAt
	return word
}

func TestAWordWhoseContextWasReportedWaitsForTheNextStudyDay(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	cases := map[string]StudyProgress{
		"a review due today":     reviewWord("a", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 22, 20, 0)),
		"a review overdue":       reviewWord("b", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 21, 20, 0)),
		"a repeat that is due":   reviewWord("c", StudyStateRelearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40)),
		"a word just introduced": reviewWord("d", StudyStateNew, berlin(11, 25, 8, 0), time.Time{}),
	}
	for name, word := range cases {
		t.Run(name, func(t *testing.T) {
			reported := replacedToday(word, berlin(11, 25, 8, 55))
			assert.False(t, StudyCardIsDue(reported, now), "the reported review is not shown again today")
			assert.False(t, StudyCountsToday(reported, now), "and Today can finish without it")
			assert.False(t, StudyAwaitsMaterial(reported, now))
			_, ok := NextStudyReview([]StudyProgress{reported}, now)
			assert.False(t, ok)
		})
	}
}

func TestAWordWhoseContextWasReportedIsDueAgainOnTheNextStudyDay(t *testing.T) {
	reportedAt := berlin(11, 25, 8, 55)
	word := replacedToday(reviewWord("a", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 22, 20, 0)), reportedAt)
	tomorrow := berlin(11, 26, 5, 30)
	assert.True(t, StudyCardIsDue(word, tomorrow), "the report defers its word by a Study day, no more")
	assert.Equal(t, 1, StudyFinishLine([]StudyProgress{word}, tomorrow).Remaining)
	assert.Equal(t, 1, StudyForecast([]StudyProgress{word}, berlin(11, 25, 9, 0)), "it is forecast for the next Study day")
}

// A Wrong-word report ends for what current evidence says of its own
// occurrence: an exclusion or a correction the learner made, an occurrence an
// Analysis update no longer resolves to the word, or one that is gone. The
// report of an occurrence that still resolves and is undecided ends only because
// an Analysis update changed its identity.
func TestStudyOccurrenceStateSaysWhyAReportEnds(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		state StudyOccurrenceState
		want  StudyReportEnd
	}{
		{"untouched, so the update changed its identity", StudyOccurrenceState{Present: true}, StudyReportEndAnalysisUpdate},
		{"excluded", StudyOccurrenceState{Present: true, Excluded: true}, StudyReportEndExcluded},
		{"corrected", StudyOccurrenceState{Present: true, Corrected: true}, StudyReportEndCorrected},
		{"excluded and corrected ends as excluded", StudyOccurrenceState{Present: true, Excluded: true, Corrected: true}, StudyReportEndExcluded},
		{"gone wins over a decision", StudyOccurrenceState{Excluded: true, Corrected: true}, StudyReportEndOccurrenceGone},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, test.state.EndReason())
			assert.True(t, test.state.EndReason().Repair(), "every former occurrence state is a repair")
		})
	}
}

func TestRetiredStudyOccurrenceRetiresTheWholeSentence(t *testing.T) {
	reported := StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-1", CorpusID: "c1", SentenceOrdinal: 4, TokenOrdinal: 2}
	relocated := StudyOccurrenceRef{BookID: "b", AnalysisRunID: "run-2", CorpusID: "c2", SentenceOrdinal: 14, TokenOrdinal: 2}
	retired := []StudyOccurrenceRef{reported, relocated}
	otherToken := reported
	otherToken.TokenOrdinal = 7
	otherTokenMoved := relocated
	otherTokenMoved.TokenOrdinal = 7
	otherSentence := reported
	otherSentence.SentenceOrdinal = 5
	otherBook := reported
	otherBook.BookID = "other"
	assert.True(t, RetiredStudyOccurrence(retired, reported))
	assert.True(t, RetiredStudyOccurrence(retired, otherToken), "another token of the word in the sentence is retired too")
	assert.True(t, RetiredStudyOccurrence(retired, relocated), "the sentence in the Book's current run")
	assert.True(t, RetiredStudyOccurrence(retired, otherTokenMoved))
	assert.False(t, RetiredStudyOccurrence(retired, otherSentence), "another sentence is not retired")
	assert.False(t, RetiredStudyOccurrence(retired, otherBook))
	assert.False(t, RetiredStudyOccurrence(nil, reported))
}
