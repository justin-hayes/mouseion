package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyKeepsUnreadMaterial(t *testing.T) {
	own := EncounterOccurrenceKey{BookID: "b", UnitID: "u", Start: 100, End: 104}
	other := EncounterOccurrenceKey{BookID: "b", UnitID: "u", Start: 200, End: 204}
	tests := []struct {
		name string
		met  []EncounterOccurrenceKey
		want bool
	}{
		{"an unmet word keeps its material", nil, true},
		{"a word met at the material's own sentence keeps it", []EncounterOccurrenceKey{own}, true},
		{"a word met at another sentence prepares again", []EncounterOccurrenceKey{other}, false},
		{"a word met at its own and another sentence prepares again", []EncounterOccurrenceKey{own, other}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			assert.Equal(t, test.want, StudyKeepsUnreadMaterial(own, test.met))
		})
	}
}
