package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const (
	spineMappingDigest   = "current-generated-digest"
	supersededFileDigest = "superseded-generated-digest"
	colophonSpineIndex   = 4
)

// generatedSpineMapping is a generated file with five spine files, as the
// classical generator lays one out: the title page (0), the imprint (1), the
// two Constituent books' text files (2 and 3) and the colophon (4).
func generatedSpineMapping() spineMapping {
	return spineMapping{
		digest: spineMappingDigest,
		slices: map[int]domain.LibraryFileTextRange{
			2: {SpineIndex: 2, StartOffset: 0, EndOffset: 40},
			3: {SpineIndex: 3, StartOffset: 40, EndOffset: 100},
		},
	}
}

func TestTheCurrentGeneratedDigestMapsItsTextSpineFileToItsSlice(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()
	require.True(t, mapping.current(spineMappingDigest))

	for _, want := range []domain.LibraryFileTextRange{
		{SpineIndex: 2, StartOffset: 0, EndOffset: 40},
		{SpineIndex: 3, StartOffset: 40, EndOffset: 100},
	} {
		got, ok := mapping.slice(spineMappingDigest, want.SpineIndex)
		require.True(t, ok, "spine index %d holds unit text", want.SpineIndex)
		assert.Equal(t, want, got)
	}
}

func TestTheCurrentGeneratedDigestHasNoSliceForFrontOrBackMatter(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()
	require.True(t, mapping.current(spineMappingDigest))

	for _, spine := range []int{0, 1, colophonSpineIndex} {
		_, ok := mapping.slice(spineMappingDigest, spine)
		assert.False(t, ok, "spine index %d holds no unit text", spine)
	}
}

func TestTheCurrentGeneratedDigestHasNoSlicePastTheLastSpineFile(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()
	require.True(t, mapping.current(spineMappingDigest))

	for _, spine := range []int{5, 9, 1 << 40} {
		_, ok := mapping.slice(spineMappingDigest, spine)
		assert.False(t, ok, "spine index %d is not one of the file's", spine)
	}
}

// TestASupersededGeneratedDigestHasNoMapping covers the replacement in the same
// content revision: ADR 0163 decision 14 leaves the old digest in the revision's
// accepted set, but only the current file's digest selects its ranges.
func TestASupersededGeneratedDigestHasNoMapping(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()

	_, ok := mapping.slice(supersededFileDigest, 2)
	assert.False(t, ok, "a superseded file's digest maps nothing, even for a text spine file")
	assert.False(t, mapping.current(supersededFileDigest))
	assert.False(t, mapping.current(""), "a Book with no current generated file maps nothing")
}

func TestASpineMappingWithoutRangesHasNoSlices(t *testing.T) {
	t.Parallel()
	mapping := spineMapping{digest: spineMappingDigest}

	require.True(t, mapping.current(spineMappingDigest))
	_, ok := mapping.slice(spineMappingDigest, 2)
	assert.False(t, ok, "a file with no text ranges holds no unit text")
}
