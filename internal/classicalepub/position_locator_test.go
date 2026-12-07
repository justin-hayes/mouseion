package classicalepub

import (
	"fmt"
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// generatedBook is one generated fixture: its bytes, the unit span each text
// spine file holds, and the unit text those spans divide.
type generatedBook struct {
	data     []byte
	ranges   []TextRange
	unitText string
}

// newGeneratedBook generates the fixture and takes the unit text its slices
// divide: the analysed sentences, which the generated body renders.
func newGeneratedBook(t *testing.T, in Input) generatedBook {
	t.Helper()
	data, ranges := generateWithRanges(t, in)
	texts := make([]string, len(in.Unit.Result.Sentences))
	for index, sentence := range in.Unit.Result.Sentences {
		texts[index] = sentence.Text
	}
	return generatedBook{data: data, ranges: ranges, unitText: strings.Join(texts, "\n")}
}

// slice is the unit text the text spine file holds.
func (b generatedBook) slice(t *testing.T, spineIndex int) string {
	t.Helper()
	for _, textRange := range b.ranges {
		if textRange.SpineIndex == spineIndex {
			return string([]rune(b.unitText)[textRange.StartOffset:textRange.EndOffset])
		}
	}
	t.Fatalf("spine index %d holds no unit text", spineIndex)
	return ""
}

// sentenceSpans are the analysed sentences, as the corpus stores them.
func (b generatedBook) sentenceSpans(in Input) []domain.SentenceSpan {
	spans := make([]domain.SentenceSpan, len(in.Unit.Result.Sentences))
	for index, sentence := range in.Unit.Result.Sentences {
		spans[index] = domain.SentenceSpan{
			Ordinal: int64(index),
			Text:    sentence.Text,
			Start:   int64(sentence.Location.StartOffset), //nolint:gosec // a fixture's rune offsets fit int64.
			End:     int64(sentence.Location.EndOffset),   //nolint:gosec // a fixture's rune offsets fit int64.
		}
	}
	return spans
}

// locateClassical locates an xpointer in a text spine file's slice.
func (b generatedBook) locateClassical(t *testing.T, spineIndex int, xpointer string) epub.PositionLocation {
	t.Helper()
	location, err := epub.LocateClassicalPosition(b.data, uint64(spineIndex), xpointer, b.slice(t, spineIndex)) //nolint:gosec // a fixture's small spine index
	require.NoError(t, err)
	return location
}

// placeClassical places an xpointer in the unit through its text spine file.
func (b generatedBook) placeClassical(t *testing.T, in Input, spineIndex int, xpointer string) domain.PositionPlace {
	t.Helper()
	start := int64(0)
	for _, textRange := range b.ranges {
		if textRange.SpineIndex == spineIndex {
			start = int64(textRange.StartOffset) //nolint:gosec // a fixture's rune offsets fit int64.
		}
	}
	place, err := epub.PlaceClassicalPosition(b.data, uint64(spineIndex), xpointer, b.slice(t, spineIndex), start, b.sentenceSpans(in)) //nolint:gosec // a fixture's small spine index
	require.NoError(t, err)
	return place
}

// TestLocatedClassicalPositionMapsToTheRightUnitOffset covers the hand-checked
// xpointers of the generated Greek and Latin editions: a paragraph's own text,
// the fallback after a heading, and a file that does not reproduce its slice.
func TestLocatedClassicalPositionMapsToTheRightUnitOffset(t *testing.T) {
	greek := newGeneratedBook(t, greekInput(t))
	greekFile, greekNext := greek.ranges[0].SpineIndex, greek.ranges[1].SpineIndex
	require.Equal(t, "λέγει Κῦρος· καὶ λέγουσι;\nλέγει Κῦρος λέλυκε λύειν\n", greek.slice(t, greekFile))

	latin := newGeneratedBook(t, latinInput(t))
	latinFile := latin.ranges[0].SpineIndex
	require.Equal(t, "Gallia est omnis diuisa.\nQuarum unam incolunt Belgae, Aquitani?", latin.slice(t, latinFile))

	cases := []struct {
		name      string
		book      generatedBook
		spine     int
		xpointer  string
		offset    int
		precision domain.PositionPrecision
	}{
		{"a paragraph starts its slice", greek, greekFile, "/body/DocFragment[3]/body/section[1]/p[1]/text().0", 0, domain.PositionPrecisionExact},
		{"six characters into that paragraph is the K of Κῦρος", greek, greekFile, "/body/DocFragment[3]/body/section[1]/p[1]/text().6", 6, domain.PositionPrecisionExact},
		{"the second paragraph starts after the first sentence's newline", greek, greekFile, "/body/DocFragment[3]/body/section[1]/p[2]/text().0", 26, domain.PositionPrecisionExact},
		{"a character inside a Chapter heading falls to the text after it", greek, greekFile, "/body/DocFragment[3]/body/section[1]/h3[1]/text().3", 0, domain.PositionPrecisionElement},
		{"a Book heading falls to the first sentence after it", greek, greekFile, "/body/DocFragment[3]/body/section[1]/h2[1]/text().0", 0, domain.PositionPrecisionElement},
		{"the second Book's file opens at its own sentence", greek, greekNext, "/body/DocFragment[4]/body/section[1]/p[1]/text().0", 0, domain.PositionPrecisionExact},
		{"a paragraph without its text() step falls to its start", latin, latinFile, "/body/DocFragment[3]/body/p[2]", 25, domain.PositionPrecisionElement},
		{"the second Latin paragraph starts with the second sentence", latin, latinFile, "/body/DocFragment[3]/body/p[2]/text()[1].0", 25, domain.PositionPrecisionExact},
		{"seven characters into the first Latin paragraph is the e of est", latin, latinFile, "/body/DocFragment[3]/body/p[1]/text().7", 7, domain.PositionPrecisionExact},
		{"a heading holds no text, so the next paragraph's start is the place", latin, latinFile, "/body/DocFragment[3]/body/h3[2]/text().0", 0, domain.PositionPrecisionElement},
		{"a crengine wrapper step is dropped and the path still matches", greek, greekFile, "/body/DocFragment[3]/body/section[1]/p[1]/autoboxing[1]/text().0", 0, domain.PositionPrecisionUnwrapped},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location := tc.book.locateClassical(t, tc.spine, tc.xpointer)
			require.Equal(t, tc.precision, location.Precision)
			assert.Equal(t, tc.offset, location.Offset)
		})
	}
}

// TestTheSecondHalfOfASplitSentenceMapsIntoThatSentence covers a Constituent
// book break inside a sentence: the second file's first character is the second
// half of the sentence, so the position anchors to that sentence.
func TestTheSecondHalfOfASplitSentenceMapsIntoThatSentence(t *testing.T) {
	in := fusedSentenceInput(t)
	book := newGeneratedBook(t, in)
	require.Len(t, book.ranges, 2)
	second := book.ranges[1]
	require.NotZero(t, second.StartOffset, "the split is inside the sentence")
	require.Equal(t, "λέγει", book.slice(t, second.SpineIndex))

	place := book.placeClassical(t, in, second.SpineIndex, "/body/DocFragment[4]/body/section[1]/p[1]/text().0")
	require.Equal(t, domain.PositionPrecisionExact, place.Precision)
	assert.EqualValues(t, second.StartOffset, place.Offset)
	assert.EqualValues(t, 0, place.Ordinal, "the split sentence is the unit's only sentence")
}

// TestAFileThatDoesNotReproduceItsSlicePlacesNothing covers the guard: a file
// whose traced sentence text differs from its slice is never guessed at.
func TestAFileThatDoesNotReproduceItsSlicePlacesNothing(t *testing.T) {
	book := newGeneratedBook(t, greekInput(t))
	spine := book.ranges[0].SpineIndex
	slice := book.slice(t, spine)

	cases := []struct {
		name  string
		wrong string
	}{
		{"an extra suffix", slice + " extra"},
		{"without its first character", slice[1:]},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			location, err := epub.LocateClassicalPosition(book.data, uint64(spine), "/body/DocFragment[3]/body/section[1]/p[1]/text().0", tc.wrong) //nolint:gosec // a fixture's small spine index
			require.NoError(t, err)
			require.Equal(t, domain.PositionPrecisionUnit, location.Precision)
		})
	}
}

// TestAnXPointerAtTheEndOfASpineFileMapsToTheSlicesEnd covers a Read span's
// end: an xpointer just past the last character of the file's slice is a valid
// exclusive endpoint, not a miss.
func TestAnXPointerAtTheEndOfASpineFileMapsToTheSlicesEnd(t *testing.T) {
	in := greekInput(t)
	book := newGeneratedBook(t, in)
	spine := book.ranges[0].SpineIndex
	slice := book.slice(t, spine)
	secondSentence := in.Unit.Result.Sentences[1].Text

	location := book.locateClassical(t, spine, fmt.Sprintf("/body/DocFragment[3]/body/section[1]/p[2]/text().%d", utf8.RuneCountInString(secondSentence)))

	require.Equal(t, domain.PositionPrecisionExact, location.Precision)
	require.Equal(t, utf8.RuneCountInString(slice), location.Offset, "the end of the paragraph is the slice's exclusive end")
}

// TestTheSentenceChoiceSelectsTheSentenceAtTheShiftedOffset covers the unit
// offset: the slice's start shifts the located offset into the unit, and the
// sentence there is the one the position names.
func TestTheSentenceChoiceSelectsTheSentenceAtTheShiftedOffset(t *testing.T) {
	in := greekInput(t)
	book := newGeneratedBook(t, in)
	spine := book.ranges[0].SpineIndex

	cases := []struct {
		name     string
		spine    int
		xpointer string
		ordinal  int64
	}{
		{"the first paragraph's sixth character is the first sentence", spine, "/body/DocFragment[3]/body/section[1]/p[1]/text().6", 0},
		{"the second paragraph is the second sentence", spine, "/body/DocFragment[3]/body/section[1]/p[2]/text().0", 1},
		{"the next file's first character is the last sentence", book.ranges[1].SpineIndex, "/body/DocFragment[4]/body/section[1]/p[1]/text().0", 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			place := book.placeClassical(t, in, tc.spine, tc.xpointer)
			require.Equal(t, domain.PositionPrecisionExact, place.Precision)
			require.Equal(t, tc.ordinal, place.Ordinal)
		})
	}
}
