package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestStudyKeepsUnreadMaterial(t *testing.T) {
	own := EncounterOccurrenceKey{BookID: "b", UnitID: "u", Start: 100, End: 104}
	other := EncounterOccurrenceKey{BookID: "b", UnitID: "u", Start: 200, End: 204}
	earlier := time.Date(2026, 12, 9, 8, 0, 0, 0, time.UTC)
	later := earlier.Add(time.Hour)
	tests := []struct {
		name string
		met  map[EncounterOccurrenceKey]time.Time
		want bool
	}{
		{"an unmet word keeps its material", nil, true},
		{"a word met at the material's own sentence keeps it", map[EncounterOccurrenceKey]time.Time{own: later}, true},
		{"a word met at another sentence prepares again", map[EncounterOccurrenceKey]time.Time{other: later}, false},
		{"a word met at its own and another sentence prepares again", map[EncounterOccurrenceKey]time.Time{own: earlier, other: later}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, StudyKeepsUnreadMaterial(own, test.met))
		})
	}
}
