package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestNextStudyLanguage(t *testing.T) {
	t.Parallel()
	served := func(code string, cards int) StudyOverviewLanguage {
		return StudyOverviewLanguage{Language: code, Name: code, Served: true, CardsLeft: cards}
	}
	paused := served("it", 2)
	paused.Status = StudyStatusPaused
	unserved := served("la", 2)
	unserved.Served = false

	cases := []struct {
		name    string
		ordered []StudyOverviewLanguage
		want    string
		ok      bool
	}{
		{"the first served language with cards left", []StudyOverviewLanguage{served("de", 1), served("el", 2)}, "de", true},
		{"a language with no cards left is passed over", []StudyOverviewLanguage{served("de", 0), served("el", 2)}, "el", true},
		{"a Paused language is chosen when no non-Paused language has cards left", []StudyOverviewLanguage{served("de", 0), paused}, "it", true},
		{"a language Study does not serve is left out", []StudyOverviewLanguage{unserved, served("de", 0)}, "", false},
		{"none has cards left", []StudyOverviewLanguage{served("de", 0)}, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := NextStudyLanguage(tc.ordered)
			assert.Equal(t, tc.want, got)
			assert.Equal(t, tc.ok, ok)
		})
	}
}
