package domain

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// What waits beyond today is the offerable ready items less what today's
// batches will take, words before Idioms, never below zero.
func TestStudyWaitingBeyondToday(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		offerable   StudyWaitingCounts
		batchesLeft int
		want        StudyWaitingCounts
	}{
		"batches left take ten words each":  {StudyWaitingCounts{Words: 35}, 3, StudyWaitingCounts{Words: 5}},
		"fewer words than the batches take": {StudyWaitingCounts{Words: 12}, 3, StudyWaitingCounts{}},
		"no batch left leaves all waiting":  {StudyWaitingCounts{Words: 7, Idioms: 2}, 0, StudyWaitingCounts{Words: 7, Idioms: 2}},
		"idioms follow the words":           {StudyWaitingCounts{Words: 8, Idioms: 6}, 1, StudyWaitingCounts{Idioms: 4}},
		"never below zero":                  {StudyWaitingCounts{Words: 1, Idioms: 1}, 5, StudyWaitingCounts{}},
		"a negative batch count is none":    {StudyWaitingCounts{Words: 3}, -1, StudyWaitingCounts{Words: 3}},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, StudyWaitingBeyondToday(tc.offerable, tc.batchesLeft))
		})
	}
}
