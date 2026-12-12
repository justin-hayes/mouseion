package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
)

// letters is n code points of non-whitespace text.
func letters(n int) string { return strings.Repeat("a", n) }

func TestCoveredShare(t *testing.T) {
	t.Parallel()
	piece := func(start, end int64) ReadingSharePiece {
		return ReadingSharePiece{Start: start, End: end}
	}
	tests := []struct {
		name   string
		text   string
		pieces []ReadingSharePiece
		want   int
	}{
		{name: "no pieces is 0%", text: letters(100)},
		{name: "half the text is 50%", text: letters(100), pieces: []ReadingSharePiece{piece(0, 50)}, want: 50},
		{name: "rounds a share down", text: letters(3), pieces: []ReadingSharePiece{piece(0, 1)}, want: 33},
		{name: "rounds 66.6% down to 66%", text: letters(3), pieces: []ReadingSharePiece{piece(0, 2)}, want: 66},
		{
			name:   "overlapping pieces count the shared text once",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(0, 20), piece(15, 35)},
			want:   70,
		},
		{
			name:   "a piece read twice still counts once",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(0, 50), piece(0, 50)},
			want:   100,
		},
		{
			name:   "pieces in either order give the same share",
			text:   letters(100),
			pieces: []ReadingSharePiece{piece(70, 90), piece(10, 30)},
			want:   40,
		},
		{
			name:   "a piece past the text is clamped to it",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(40, 500)},
			want:   20,
		},
		{
			name:   "a piece before the text is clamped to it",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(-10, 10)},
			want:   20,
		},
		{
			name:   "a piece outside the text covers nothing",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(60, 90)},
		},
		{
			name:   "an empty piece covers nothing",
			text:   letters(50),
			pieces: []ReadingSharePiece{piece(10, 10)},
		},
		{name: "empty text is 0%", pieces: []ReadingSharePiece{piece(0, 10)}},
		{
			name:   "a page break between paragraphs counts the separator as read",
			text:   letters(48) + "\n\n" + letters(50),
			pieces: []ReadingSharePiece{piece(0, 48), piece(50, 100)},
			want:   100,
		},
		{
			name:   "a page break between sentences counts the space as read",
			text:   letters(49) + " " + letters(50),
			pieces: []ReadingSharePiece{piece(50, 100), piece(0, 49)},
			want:   100,
		},
		{
			name:   "whitespace before the first piece and after the last counts as read",
			text:   "\n\n" + letters(96) + " \n",
			pieces: []ReadingSharePiece{piece(2, 98)},
			want:   100,
		},
		{
			name:   "a gap with a word in it is not bridged",
			text:   letters(48) + " a " + letters(49),
			pieces: []ReadingSharePiece{piece(0, 48), piece(51, 100)},
			want:   97,
		},
		{
			name:   "a skipped page is not bridged",
			text:   letters(40) + "\n\n" + letters(18) + "\n\n" + letters(38),
			pieces: []ReadingSharePiece{piece(0, 40), piece(62, 100)},
			want:   78,
		},
		{
			name:   "unread text before the first piece and after the last is not bridged",
			text:   letters(10) + " " + letters(79) + " " + letters(9),
			pieces: []ReadingSharePiece{piece(11, 90)},
			want:   79,
		},
		{
			name: "whitespace between pieces is measured in code points",
			text: "äöü" + "\n\n" + "ßéè",
			// The pieces cover every letter; the "\n\n" at offsets 3–5 joins them.
			pieces: []ReadingSharePiece{piece(0, 3), piece(5, 8)},
			want:   100,
		},
		{
			name: "whitespace alone is not read without a piece",
			text: "\n\n \n",
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, CoveredShare(tt.text, tt.pieces))
		})
	}
}

func TestBookCoveredShare(t *testing.T) {
	t.Parallel()
	unit := func(text string, selected bool, pieces ...ReadingSharePiece) ReadingShareUnit {
		return ReadingShareUnit{Text: text, Selected: selected, Pieces: pieces}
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
			units: []ReadingShareUnit{unit(letters(100), false, piece(0, 100))},
		},
		{
			name: "selected units weigh by their text",
			units: []ReadingShareUnit{
				unit(letters(100), true, piece(0, 50)),
				unit(letters(300), true, piece(0, 150)),
			},
			want: 50,
		},
		{
			name: "a skipped unit does not dilute the total",
			units: []ReadingShareUnit{
				unit(letters(100), true, piece(0, 50)),
				unit(letters(900), false),
			},
			want: 50,
		},
		{
			name: "a partly read unit weighs by its whole text",
			units: []ReadingShareUnit{
				unit(letters(100), true, piece(0, 50)),
				unit(letters(100), true, piece(0, 25)),
				unit(letters(100), true, piece(50, 50)),
			},
			want: 25,
		},
		{
			name:  "the total rounds down",
			units: []ReadingShareUnit{unit(letters(3), true, piece(0, 1))},
			want:  33,
		},
		{
			name:  "overlapping and repeated pieces never exceed 100%",
			units: []ReadingShareUnit{unit(letters(50), true, piece(0, 50), piece(0, 50))},
			want:  100,
		},
		{
			name: "whitespace between pages counts as read in the total",
			units: []ReadingShareUnit{
				unit(letters(48)+"\n\n"+letters(50), true, piece(0, 48), piece(50, 100)),
				unit(letters(49)+" "+letters(50), true, piece(0, 49), piece(50, 100)),
			},
			want: 100,
		},
		{
			name: "a skipped page still lowers the total",
			units: []ReadingShareUnit{
				unit(letters(48)+"\n\n"+letters(50), true, piece(0, 48), piece(50, 100)),
				unit(letters(48)+" a "+letters(49), true, piece(0, 48), piece(51, 100)),
			},
			want: 98,
		},
		{
			name: "an unread unit's whitespace is not counted as read",
			units: []ReadingShareUnit{
				unit(letters(50), true, piece(0, 50)),
				unit(letters(24)+"\n\n"+letters(24), true),
			},
			want: 50,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tt.want, BookCoveredShare(tt.units))
		})
	}
}
