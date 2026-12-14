package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var primerTestTime = time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

func TestStudyPrimerBatchOfferable(t *testing.T) {
	t.Parallel()
	// No case passes a forecast review load or a New-word ledger: the rule has
	// neither input, so the backlog brake and the New-word cap never limit a
	// Primer batch (ADR 0178 §4).
	cases := []struct {
		name   string
		ledger StudyPrimerBatchLedger
		status StudyStatus
		want   bool
	}{
		{"an Acquiring language is offered the first batch", StudyPrimerBatchLedger{}, StudyStatusAcquiring, true},
		{"an Acquiring language is offered the second batch", StudyPrimerBatchLedger{Taken: 1}, StudyStatusAcquiring, true},
		{"the day's cap stops a third batch", StudyPrimerBatchLedger{Taken: 2}, StudyStatusAcquiring, false},
		{"the cap counts declined batches too", StudyPrimerBatchLedger{Taken: 1, Declined: 1}, StudyStatusAcquiring, false},
		{"a declined batch leaves the day's next offer", StudyPrimerBatchLedger{Declined: 1}, StudyStatusAcquiring, true},
		{"a Maintaining language is offered none", StudyPrimerBatchLedger{}, StudyStatusMaintaining, false},
		{"a Paused language is offered none", StudyPrimerBatchLedger{}, StudyStatusPaused, false},
		{"a taken batch under Maintaining is still the day's", StudyPrimerBatchLedger{Taken: 1}, StudyStatusMaintaining, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, StudyPrimerBatchOfferable(tc.ledger, tc.status))
		})
	}
}

func TestStudyPrimerBatchesLeft(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 2, StudyPrimerBatchesLeft(StudyPrimerBatchLedger{}))
	assert.Equal(t, 1, StudyPrimerBatchesLeft(StudyPrimerBatchLedger{Taken: 1}))
	assert.Equal(t, 0, StudyPrimerBatchesLeft(StudyPrimerBatchLedger{Taken: 1, Declined: 1}))
	assert.Equal(t, 0, StudyPrimerBatchesLeft(StudyPrimerBatchLedger{Taken: 3}), "never below zero")
}

func TestNextStudyPrimerCardShowsUnseenWordsBeforeAnAgain(t *testing.T) {
	t.Parallel()
	again := StudyPrimerCard{ID: "a", Position: 0, FirstAnswer: StudyPrimerAnswerAgain}
	unseen := StudyPrimerCard{ID: "b", Position: 1}
	gotIt := StudyPrimerCard{ID: "c", Position: 2, FirstAnswer: StudyPrimerAnswerGotIt, GotItAt: primerTestTime}
	cards := []StudyPrimerCard{again, unseen, gotIt}

	next, ok := NextStudyPrimerCard(cards)
	require.True(t, ok)
	assert.Equal(t, "b", next.ID, "the word the learner has not seen comes before the Again")

	cards[1].FirstAnswer = StudyPrimerAnswerGotIt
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
		{ID: "b", Position: 1, FirstAnswer: StudyPrimerAnswerAgain},
		{ID: "a", Position: 2, FirstAnswer: StudyPrimerAnswerAgain},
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

// TestStudyPrimerCardAlreadyKnownCompletesWithoutGotIt holds ADR 0190 §5-§10:
// Already known is a card's first answer, completes the card for selection and
// progress without setting GotItAt, and never comes back as a repeat.
func TestStudyPrimerCardAlreadyKnownCompletesWithoutGotIt(t *testing.T) {
	t.Parallel()
	alreadyKnown := StudyPrimerCard{ID: "a", Position: 0, FirstAnswer: StudyPrimerAnswerAlreadyKnown}
	unseen := StudyPrimerCard{ID: "b", Position: 1}

	assert.True(t, alreadyKnown.Complete(), "Already known completes the card without GotItAt")
	assert.True(t, alreadyKnown.GotItAt.IsZero())
	next, ok := NextStudyPrimerCard([]StudyPrimerCard{alreadyKnown, unseen})
	require.True(t, ok)
	assert.Equal(t, "b", next.ID, "a pre-screened card is never shown as a repeat")

	_, ok = NextStudyPrimerCard([]StudyPrimerCard{alreadyKnown})
	assert.False(t, ok, "a pre-screened card leaves no card to answer")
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

func TestStudyPrimerTodayAwaiting(t *testing.T) {
	t.Parallel()
	assert.False(t, StudyPrimerToday{}.Awaiting())
	assert.True(t, StudyPrimerToday{OfferOnHand: true}.Awaiting())
	assert.True(t, StudyPrimerToday{CardsOutstanding: true}.Awaiting())
}
