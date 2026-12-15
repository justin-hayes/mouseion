package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyNewWordsPerDayOptionsAreTheAllowedValues(t *testing.T) {
	t.Parallel()
	assert.Equal(t, [5]StudyNewWordsPerDay{0, 5, 10, 20, 30}, StudyNewWordsPerDayOptions())
	for _, option := range StudyNewWordsPerDayOptions() {
		assert.True(t, option.Valid(), "%d is an allowed value", option)
	}
}

func TestParseStudyNewWordsPerDayReadsOnlyAllowedValues(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		value StudyNewWordsPerDay
		ok    bool
	}{
		"0":    {0, true},
		"5":    {5, true},
		"10":   {10, true},
		"20":   {20, true},
		"30":   {30, true},
		"":     {0, false},
		"-5":   {0, false},
		"1":    {0, false},
		"15":   {0, false},
		"31":   {0, false},
		"word": {0, false},
	}
	for text, want := range cases {
		t.Run(text, func(t *testing.T) {
			t.Parallel()
			got, ok := ParseStudyNewWordsPerDay(text)
			require.Equal(t, want.ok, ok)
			if want.ok {
				assert.Equal(t, want.value, got)
			}
		})
	}
	assert.False(t, StudyNewWordsPerDay(7).Valid())
	assert.False(t, StudyNewWordsPerDay(-1).Valid())
	assert.Equal(t, DefaultStudyNewWordsPerDay, StudyNewWordsPerDay(10))
}
