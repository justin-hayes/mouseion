package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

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
