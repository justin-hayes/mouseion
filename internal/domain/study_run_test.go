package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNextStudyRunLanguage(t *testing.T) {
	active := func(code string) StudyPriorityLanguage {
		return StudyPriorityLanguage{Language: code, Name: code, Served: true}
	}
	paused := active("it")
	paused.Status = StudyStatusPaused
	unserved := active("la")
	unserved.Served = false
	ordered := []StudyPriorityLanguage{active("de"), active("el"), paused, unserved}

	cases := []struct {
		name     string
		workLeft map[string]bool
		want     string
		ok       bool
	}{
		{"the first language in priority order with work left", map[string]bool{"de": true, "el": true}, "de", true},
		{"a language with no work left is passed over", map[string]bool{"el": true}, "el", true},
		{"a Paused language is left out whatever it has", map[string]bool{"it": true}, "", false},
		{"a language Study does not serve is left out", map[string]bool{"la": true}, "", false},
		{"none left", map[string]bool{}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NextStudyRunLanguage(ordered, tc.workLeft)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.ok, ok)
		})
	}
}
