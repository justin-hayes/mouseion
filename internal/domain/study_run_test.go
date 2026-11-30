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
		skips    []string
		want     string
		ok       bool
	}{
		{"the first language in priority order with work left", map[string]bool{"de": true, "el": true}, nil, "de", true},
		{"a language with no work left is passed over", map[string]bool{"el": true}, nil, "el", true},
		{"a Paused language is left out whatever it has", map[string]bool{"it": true}, nil, "", false},
		{"a language Study does not serve is left out", map[string]bool{"la": true}, nil, "", false},
		{"none left", map[string]bool{}, nil, "", false},
		{"a skipped language is passed over", map[string]bool{"de": true, "el": true}, []string{"de"}, "el", true},
		{"skips build up", map[string]bool{"de": true, "el": true}, []string{"de", "el"}, "", false},
		{"every language with work left skipped", map[string]bool{"de": true}, []string{"de"}, "", false},
		{"a skip for a language not in the list changes nothing", map[string]bool{"de": true}, []string{"fr"}, "de", true},
		{"a skip does not bring back a Paused language", map[string]bool{"it": true, "de": true}, []string{"de"}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := NextStudyRunLanguage(ordered, tc.workLeft, tc.skips)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.ok, ok)
		})
	}
}
