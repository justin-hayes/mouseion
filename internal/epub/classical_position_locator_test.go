package epub

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestClassicalTraceAcceptsTheEndOfItsSlice covers a Read span end xpointer at
// the last character's end: the trace offset one past the last character is the
// slice's exclusive end, not a miss.
func TestClassicalTraceAcceptsTheEndOfItsSlice(t *testing.T) {
	t.Parallel()
	trace := classicalTrace{
		groups: []classicalGroup{{start: 0, leading: 0, length: 3}},
		slice:  []int{0, 1, 2},
		end:    3,
	}
	mark := textMark{group: 0, offset: 3}

	traced, ok := trace.textOffset(mark)
	require.True(t, ok, "a mark just past the last character is in the trace")
	offset, ok := trace.sliceOffset(traced)
	require.True(t, ok, "the end of the trace maps to the slice's end")
	require.Equal(t, 3, offset, "the end of the last group is the slice's exclusive end")
}

// TestNFCUnitOffsetsMapANonComposingSegmentToItsSourceRunes covers a Greek
// vowel with an accent that has no precomposed form: the segment keeps two
// runes, and each maps to its own source rune rather than both to the vowel's.
func TestNFCUnitOffsetsMapANonComposingSegmentToItsSourceRunes(t *testing.T) {
	t.Parallel()
	text := "α\u0330"

	normalized, offsets := nfcRuneOffsets(text)

	require.Equal(t, text, normalized, "the accent has no precomposed form")
	assert.Equal(t, []int{0, 1}, offsets)
}

// TestNFCUnitOffsetsComposeASegmentIntoOneRune covers the other shape: two
// source runes that NFC composes into one, which maps to the first.
func TestNFCUnitOffsetsComposeASegmentIntoOneRune(t *testing.T) {
	t.Parallel()
	normalized, offsets := nfcRuneOffsets("e\u0301")

	require.Equal(t, "é", normalized)
	assert.Equal(t, []int{0}, offsets)
}
