package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
)

func TestCoveredShare(t *testing.T) {
	t.Parallel()
	piece := func(start, end int64) ReadingSharePiece {
		return ReadingSharePiece{Start: start, End: end}
	}
	tests := []struct {
		name       string
		textLength int64
		pieces     []ReadingSharePiece
		want       int
	}{
		{name: "no pieces is 0%", textLength: 100},
		{name: "half the text is 50%", textLength: 100, pieces: []ReadingSharePiece{piece(0, 50)}, want: 50},
		{name: "rounds a share down", textLength: 3, pieces: []ReadingSharePiece{piece(0, 1)}, want: 33},
		{name: "rounds 66.6% down to 66%", textLength: 3, pieces: []ReadingSharePiece{piece(0, 2)}, want: 66},
		{
			name:       "overlapping pieces count the shared text once",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(0, 20), piece(15, 35)},
			want:       70,
		},
		{
			name:       "a piece read twice still counts once",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(0, 50), piece(0, 50)},
			want:       100,
		},
		{
			name:       "pieces in either order give the same share",
			textLength: 100,
			pieces:     []ReadingSharePiece{piece(70, 90), piece(10, 30)},
			want:       40,
		},
		{
			name:       "a piece past the text is clamped to it",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(40, 500)},
			want:       20,
		},
		{
			name:       "a piece before the text is clamped to it",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(-10, 10)},
			want:       20,
		},
		{
			name:       "a piece outside the text covers nothing",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(60, 90)},
		},
		{
			name:       "an empty piece covers nothing",
			textLength: 50,
			pieces:     []ReadingSharePiece{piece(10, 10)},
		},
		{name: "empty text is 0%", textLength: 0, pieces: []ReadingSharePiece{piece(0, 10)}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, CoveredShare(tt.textLength, tt.pieces))
		})
	}
}

func TestBookCoveredShare(t *testing.T) {
	t.Parallel()
	unit := func(textLength int64, selected bool, pieces ...ReadingSharePiece) ReadingShareUnit {
		return ReadingShareUnit{TextLength: textLength, Selected: selected, Pieces: pieces}
	}
	piece := func(start, end int64) ReadingSharePiece {
		return ReadingSharePiece{Start: start, End: end}
	}
	tests := []struct {
		name  string
		units []ReadingShareUnit
		want  int
	}{
		{name: "no units is 0%"},
		{
			name:  "a skipped unit covers nothing",
			units: []ReadingShareUnit{unit(100, false, piece(0, 100))},
		},
		{
			name: "selected units weigh by their text",
			units: []ReadingShareUnit{
				unit(100, true, piece(0, 50)),
				unit(300, true, piece(0, 150)),
			},
			want: 50,
		},
		{
			name: "a skipped unit does not dilute the total",
			units: []ReadingShareUnit{
				unit(100, true, piece(0, 50)),
				unit(900, false),
			},
			want: 50,
		},
		{
			name: "a partly read unit weighs by its whole text",
			units: []ReadingShareUnit{
				unit(100, true, piece(0, 50)),
				unit(100, true, piece(0, 25)),
				unit(100, true, piece(50, 50)),
			},
			want: 25,
		},
		{
			name:  "the total rounds down",
			units: []ReadingShareUnit{unit(3, true, piece(0, 1))},
			want:  33,
		},
		{
			name:  "overlapping and repeated pieces never exceed 100%",
			units: []ReadingShareUnit{unit(50, true, piece(0, 50), piece(0, 50))},
			want:  100,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, BookCoveredShare(tt.units))
		})
	}
}
