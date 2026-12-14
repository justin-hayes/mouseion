package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var primerTestTime = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

// TestParseStudyPrimerBatchOutcomeKeepsOldRows pins the outcomes an existing
// ledger row may hold: Today no longer writes offered or declined, but the rows
// are kept and stay parseable (ADR 0190 §10, spec #4025 Out of Scope).
func TestParseStudyPrimerBatchOutcomeKeepsOldRows(t *testing.T) {
	t.Parallel()
	for _, outcome := range []StudyPrimerBatchOutcome{StudyPrimerBatchOffered, StudyPrimerBatchTaken, StudyPrimerBatchDeclined} {
		parsed, ok := ParseStudyPrimerBatchOutcome(string(outcome))
		require.True(t, ok, "%q is a stored outcome", outcome)
		assert.Equal(t, outcome, parsed)
	}
	_, ok := ParseStudyPrimerBatchOutcome("bogus")
	assert.False(t, ok, "an unknown outcome is refused")
}

func TestNextStudyPrimerCardShowsUnseenWordsBeforeAnAgain(t *testing.T) {
	t.Parallel()
	again := StudyPrimerCard{ID: "a", Position: 0, FirstAnswer: StudyGradeAgain}
	unseen := StudyPrimerCard{ID: "b", Position: 1}
	gotIt := StudyPrimerCard{ID: "c", Position: 2, FirstAnswer: StudyGradeGotIt, GotItAt: primerTestTime}
	cards := []StudyPrimerCard{again, unseen, gotIt}

	next, ok := NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "b", next.ID, "the word the learner has not seen comes before the Again")

	cards[1].FirstAnswer = StudyGradeGotIt
	cards[1].GotItAt = primerTestTime
	next, ok = NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "a", next.ID, "an Again comes back later in the batch")

	cards[0].GotItAt = primerTestTime
	_, ok = NextStudyPrimerCard(cards)
	assert.False(t, ok, "no card is left when every card is complete")
}

func TestNextStudyPrimerCardRotatesRepeatedAgains(t *testing.T) {
	t.Parallel()
	// A later Again moves a card to the batch's end, behind its other repeats;
	// the store returns the cards in that position order.
	cards := []StudyPrimerCard{
		{ID: "b", Position: 1, FirstAnswer: StudyGradeAgain},
		{ID: "a", Position: 2, FirstAnswer: StudyGradeAgain},
	}
	next, ok := NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "b", next.ID, "the card whose Again was later moves behind the other repeat")
}

func TestNextStudyPrimerCardShowsTheFirstUnanswered(t *testing.T) {
	t.Parallel()
	cards := []StudyPrimerCard{{ID: "a", Position: 0}, {ID: "b", Position: 1}}
	next, ok := NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "a", next.ID)
}

func TestStudyPrimerCardsWithoutDiscards(t *testing.T) {
	t.Parallel()
	haus := StudyPrimerCard{ID: "haus", StudyItem: WordItem("de", "haus", "NOUN", "")}
	hund := StudyPrimerCard{ID: "hund", StudyItem: WordItem("de", "hund", "NOUN", "")}
	discard := StudyDiscard{StudyItem: haus.StudyItem}

	t.Run("a discarded word leaves the rest of its batch", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []StudyPrimerCard{hund}, StudyPrimerCardsWithoutDiscards([]StudyPrimerCard{haus, hund}, []StudyDiscard{discard}))
	})
	t.Run("undo, with the discard gone, returns the card where it was", func(t *testing.T) {
		t.Parallel()
		assert.Equal(t, []StudyPrimerCard{haus, hund}, StudyPrimerCardsWithoutDiscards([]StudyPrimerCard{haus, hund}, nil))
	})
	t.Run("a discard of another identity leaves every card", func(t *testing.T) {
		t.Parallel()
		other := StudyDiscard{StudyItem: WordItem("de", "baum", "NOUN", "")}
		assert.Equal(t, []StudyPrimerCard{haus, hund}, StudyPrimerCardsWithoutDiscards([]StudyPrimerCard{haus, hund}, []StudyDiscard{other}))
	})
}

func TestStudyPrimerBatchProgress(t *testing.T) {
	t.Parallel()
	cards := []StudyPrimerCard{
		{ID: "a"},
		{ID: "b", GotItAt: primerTestTime},
		{ID: "c"},
	}
	total, answered, current := StudyPrimerBatchProgress(cards, "c")
	assert.Equal(t, 3, total)
	assert.Equal(t, 1, answered)
	assert.True(t, current)
}
