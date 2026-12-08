package domain

import (
	"math"
	"testing"

	"github.com/stretchr/testify/assert"
)

// A word with no reading evidence weighs exactly 1: its score is its expected
// memory gain per second. Each reading fact adds its own log-scaled term.
func TestKeepGoingReadingWeight(t *testing.T) {
	t.Parallel()
	item := WordItem("de", "haus", "NOUN", "")

	assert.InDelta(t, 1.0, KeepGoingReading{}.weight(item), 0, "no reading evidence weighs 1")

	word := KeepGoingReading{
		Signals: StudyReadingSignals{
			CurrentBookID:   "current",
			UpcomingCurrent: map[StudyItem]int{item: 2},
			UpcomingOther: []StudyBookUpcoming{
				{BookID: "other", Counts: map[StudyItem]int{item: 1}},
				{BookID: "current", Counts: map[StudyItem]int{item: 9}},
				{BookID: "third", Counts: map[StudyItem]int{item: 3}},
			},
			LookupCounts: map[StudyItem]int{item: 1},
		},
		Occurrences: map[StudyItem]int64{item: 3},
	}
	want := 1 +
		KeepGoingUpcomingCurrentCoefficient*math.Log1p(2) +
		KeepGoingUpcomingOtherCoefficient*math.Log1p(4) + // 1 + 3, the Current book's counts never count twice
		KeepGoingLookupCoefficient*math.Log1p(1) +
		KeepGoingOccurrenceCoefficient*math.Log1p(3)
	assert.InDelta(t, want, word.weight(item), 1e-9)

	onlyOccurrences := KeepGoingReading{Occurrences: map[StudyItem]int64{item: 3}}
	assert.InDelta(t, 1+KeepGoingOccurrenceCoefficient*math.Log1p(3), onlyOccurrences.weight(item), 1e-9,
		"a word with no reading evidence still scores, with weight 1 plus its frequency term")
}
