package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestStudyPreScreenedIsAnAlreadyKnownAnswerWithNoProgress(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name  string
		facts StudyPreScreenedFacts
		want  bool
	}{
		{"an already-known answer alone pre-screens", StudyPreScreenedFacts{AlreadyKnownAnswer: true}, true},
		{"no answer is not pre-screened", StudyPreScreenedFacts{}, false},
		{"Study progress defeats the pre-screen", StudyPreScreenedFacts{AlreadyKnownAnswer: true, InStudy: true}, false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, test.want, StudyPreScreened(test.facts))
		})
	}
}
