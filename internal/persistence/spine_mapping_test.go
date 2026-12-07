package persistence

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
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

	cases := []struct {
		name string
		want domain.LibraryFileTextRange
	}{
		{"the first Constituent book's file", domain.LibraryFileTextRange{SpineIndex: 2, StartOffset: 0, EndOffset: 40}},
		{"the second Constituent book's file", domain.LibraryFileTextRange{SpineIndex: 3, StartOffset: 40, EndOffset: 100}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			got, ok := mapping.slice(spineMappingDigest, tc.want.SpineIndex)
			require.True(t, ok, "spine index %d holds unit text", tc.want.SpineIndex)
			require.Equal(t, tc.want, got)
		})
	}
}

func TestTheCurrentGeneratedDigestHasNoSliceForFrontOrBackMatter(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()
	require.True(t, mapping.current(spineMappingDigest))

	cases := []struct {
		name  string
		spine int
	}{
		{"the title page", 0},
		{"the imprint", 1},
		{"the colophon", colophonSpineIndex},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, ok := mapping.slice(spineMappingDigest, tc.spine)
			require.False(t, ok, "spine index %d holds no unit text", tc.spine)
		})
	}
}

func TestTheCurrentGeneratedDigestHasNoSlicePastTheLastSpineFile(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()
	require.True(t, mapping.current(spineMappingDigest))

	cases := []struct {
		name  string
		spine int
	}{
		{"one past the last spine file", 5},
		{"a spine file far beyond the end", 9},
		{"a spine index no file has", 1 << 40},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			t.Parallel()
			_, ok := mapping.slice(spineMappingDigest, tc.spine)
			require.False(t, ok, "spine index %d is not one of the file's", tc.spine)
		})
	}
}

// TestASupersededGeneratedDigestHasNoMapping covers the replacement in the same
// content revision: ADR 0163 decision 14 leaves the old digest in the revision's
// accepted set, but only the current file's digest selects its ranges.
func TestASupersededGeneratedDigestHasNoMapping(t *testing.T) {
	t.Parallel()
	mapping := generatedSpineMapping()

	t.Run("a superseded file's digest maps nothing, even for a text spine file", func(t *testing.T) {
		t.Parallel()
		_, ok := mapping.slice(supersededFileDigest, 2)
		require.False(t, ok)
	})
	t.Run("a superseded file's digest is not current", func(t *testing.T) {
		t.Parallel()
		require.False(t, mapping.current(supersededFileDigest))
	})
	t.Run("a Book with no current generated file maps nothing", func(t *testing.T) {
		t.Parallel()
		require.False(t, mapping.current(""))
	})
}

func TestASpineMappingWithoutRangesHasNoSlices(t *testing.T) {
	t.Parallel()
	mapping := spineMapping{digest: spineMappingDigest}

	require.True(t, mapping.current(spineMappingDigest))
	_, ok := mapping.slice(spineMappingDigest, 2)
	require.False(t, ok, "a file with no text ranges holds no unit text")
}
