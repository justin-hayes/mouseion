package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestPositionFromPercentage(t *testing.T) {
	accepted := []struct {
		input    string
		fraction float64
	}{
		{"0", 0},
		{"35", 0.35},
		{"29", 0.29},
		{"99.6", 0.996},
		{"12.5", 0.125},
		{"100", 1},
		{"100.0", 1},
		{" 42 ", 0.42},
		{"42%", 0.42},
		{"007", 0.07},
		{"35.50", 0.355},
		{"-0", 0},
	}
	for _, tc := range accepted {
		t.Run("accepts "+tc.input, func(t *testing.T) {
			fraction, err := PositionFromPercentage(tc.input)
			require.NoError(t, err)
			assert.InDelta(t, tc.fraction, fraction, 1e-12)
		})
	}

	refused := []struct {
		input  string
		reason PositionRefusalError
	}{
		{"", ErrPositionMissing},
		{"   ", ErrPositionMissing},
		{"abc", ErrPositionNotANumber},
		{"1e2", ErrPositionNotANumber},
		{"35.", ErrPositionNotANumber},
		{".5", ErrPositionNotANumber},
		{"12.34", ErrPositionNotANumber},
		{"35 %%", ErrPositionNotANumber},
		{"100.1", ErrPositionOutOfRange},
		{"101", ErrPositionOutOfRange},
		{"-1", ErrPositionOutOfRange},
		{"-0.1", ErrPositionOutOfRange},
		{"99999999999999999999", ErrPositionOutOfRange},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.input, func(t *testing.T) {
			_, err := PositionFromPercentage(tc.input)
			require.ErrorIs(t, err, tc.reason)
		})
	}
}

func TestReadingPositionDisplayPercent(t *testing.T) {
	cases := []struct {
		name     string
		fraction float64
		percent  int
	}{
		{"zero", 0, 0},
		{"a whole percentage", 0.35, 35},
		{"0.29 does not lose a percent to float error", 0.29, 29},
		{"0.57 does not lose a percent to float error", 0.57, 57},
		{"99.6% is not 100%", 0.996, 99},
		{"just under the end", 0.999999, 99},
		{"the end", 1, 100},
		{"the fraction is floored", 0.3529411, 35},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			position := ReadingPosition{Fraction: tc.fraction}
			assert.Equal(t, tc.percent, position.Percent())
		})
	}
}

func TestPositionFromEntryByPage(t *testing.T) {
	accepted := []struct {
		name, page, count, percent string
		fraction                   float64
		place                      *PagePlace
	}{
		{"a page of a count", "120", "340", "", 120.0 / 340, &PagePlace{Page: 120, Count: 340}},
		{"page 0 is allowed", "0", "340", "", 0, &PagePlace{Page: 0, Count: 340}},
		{"the last page is allowed", "340", "340", "", 1, &PagePlace{Page: 340, Count: 340}},
		{"a count of 1", "1", "1", "", 1, &PagePlace{Page: 1, Count: 1}},
		{"spaces are trimmed", " 10 ", " 40 ", "", 0.25, &PagePlace{Page: 10, Count: 40}},
		{"the page wins over a percentage", "50", "200", "90", 0.25, &PagePlace{Page: 50, Count: 200}},
		{"a page count alone does not stop a percentage", "", "340", "35.5", 0.355, nil},
		{"a percentage without a page", "", "", "35", 0.35, nil},
	}
	for _, tc := range accepted {
		t.Run(tc.name, func(t *testing.T) {
			entry, err := PositionFromEntry(tc.page, tc.count, tc.percent)
			require.NoError(t, err)
			assert.InDelta(t, tc.fraction, entry.Fraction, 1e-6)
			assert.Equal(t, tc.place, entry.Place)
		})
	}

	t.Run("the fraction truncates to millionths so it never rounds up a whole percent", func(t *testing.T) {
		entry, err := PositionFromEntry("99999", "100000", "")
		require.NoError(t, err)
		assert.Equal(t, 99, ReadingPosition{Fraction: entry.Fraction}.Percent())
		entry, err = PositionFromEntry("1", "3", "")
		require.NoError(t, err)
		assert.InDelta(t, 0.333333, entry.Fraction, 1e-12)
	})

	refused := []struct {
		name, page, count, percent string
		reason                     PositionRefusalError
	}{
		{"nothing entered", "", "", "", ErrPositionMissing},
		{"a page count alone", "", "340", "", ErrPositionMissing},
		{"a page past the count", "341", "340", "", ErrPositionPageOutOfRange},
		{"a negative page", "-1", "340", "", ErrPositionPageOutOfRange},
		{"a page that is not a whole number", "12.5", "340", "", ErrPositionPageNotANumber},
		{"a page that is text", "abc", "340", "", ErrPositionPageNotANumber},
		{"a page without a count", "10", "", "", ErrPositionPageCountNotANumber},
		{"a count that is text", "10", "x", "", ErrPositionPageCountNotANumber},
		{"a count with a decimal", "10", "3.5", "", ErrPositionPageCountNotANumber},
		{"a count of zero", "0", "0", "", ErrPositionPageCountTooSmall},
		{"a negative count", "0", "-5", "", ErrPositionPageCountTooSmall},
		{"an enormous page", "99999999999999999999", "340", "", ErrPositionPageOutOfRange},
		{"an enormous count", "1", "99999999999999999999", "", ErrPositionPageCountTooLarge},
		{"a refused page is not rescued by a valid percentage", "500", "340", "10", ErrPositionPageOutOfRange},
		{"a percentage refusal stands without a page", "", "340", "101", ErrPositionOutOfRange},
	}
	for _, tc := range refused {
		t.Run("refuses "+tc.name, func(t *testing.T) {
			_, err := PositionFromEntry(tc.page, tc.count, tc.percent)
			require.ErrorIs(t, err, tc.reason)
		})
	}
}
