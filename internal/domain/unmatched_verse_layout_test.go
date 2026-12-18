package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// unmatchedVerseGroups joins already-trimmed line groups the way extracted
// unit text separates them.
func unmatchedVerseGroups(groups []string) string {
	return strings.Join(groups, "\n\n")
}

// repeatUnmatchedVerseGroup returns count copies of one line group.
func repeatUnmatchedVerseGroup(count int, group string) []string {
	groups := make([]string, count)
	for i := range groups {
		groups[i] = group
	}
	return groups
}

// selectedUnmatchedVerseUnit returns one selected unit holding groups.
func selectedUnmatchedVerseUnit(groups []string) UnmatchedVerseLayoutUnit {
	return UnmatchedVerseLayoutUnit{Selected: true, Text: unmatchedVerseGroups(groups)}
}

// longClosedProseGroup is a sentence-ended group longer than the median limit.
const longClosedProseGroup = "Dies ist ein langer Prosasatz mit deutlich mehr als fuenfundvierzig Zeichen."

// bareNumberForms are the Arabic, suffixed and Roman printed line numbers.
var bareNumberForms = []string{"12", "4615a", "XIV", "iv."}

// proseWithBareNumbers builds total closed long paragraphs with bare leading
// bare numbers.
func proseWithBareNumbers(total, bare int) []string {
	groups := make([]string, total)
	for i := range total {
		if i < bare {
			groups[i] = bareNumberForms[i%len(bareNumberForms)]
		} else {
			groups[i] = longClosedProseGroup
		}
	}
	return groups
}

func TestUnmatchedVerseLayoutNeedsAtLeast200LineGroups(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name  string
		count int
		want  bool
	}{
		{name: "199 groups are not judged", count: 199, want: false},
		{name: "200 groups are judged", count: 200, want: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
				selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(tt.count, "Kurze Zeile")),
			})
			assert.Equal(t, tt.want, result.Judged)
			if !tt.want {
				assert.Equal(t, UnmatchedVerseLayoutResult{}, result)
			}
		})
	}
}

func TestUnmatchedVerseLayoutSplitsTrimsAndDropsEmptyGroups(t *testing.T) {
	t.Parallel()
	groups := make([]string, 198)
	for i := range groups {
		groups[i] = "Zeile"
	}
	// Runs of blank lines and whitespace-only groups produce no line groups;
	// surrounding whitespace is trimmed before the group is judged.
	text := "  Zeile  \n\n\n   \n\n\tZeile\t\n\n" + unmatchedVerseGroups(groups)
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{{Text: text, Selected: true}})
	require.True(t, result.Judged)
	assert.Equal(t, 5, result.S2)
	assert.InDelta(t, 1.0, result.S1, 1e-9)
}

func TestUnmatchedVerseLayoutMedianLengthBoundary(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		length int
		fired  bool
	}{
		// The code points prove the length is counted in runes, not bytes.
		{name: "median 45 fires with open endings above threshold", length: 45, fired: true},
		{name: "median 46 does not fire", length: 46, fired: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			group := strings.Repeat("ä", tt.length)
			result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
				selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(200, group)),
			})
			require.True(t, result.Judged)
			assert.Equal(t, tt.length, result.S2)
			assert.InDelta(t, 1.0, result.S1, 0.0001)
			assert.Equal(t, tt.fired, result.Fired)
		})
	}
}

func TestUnmatchedVerseLayoutEvenMedianRoundsHalfUp(t *testing.T) {
	t.Parallel()
	groups := append(
		repeatUnmatchedVerseGroup(100, strings.Repeat("a", 10)),
		repeatUnmatchedVerseGroup(100, strings.Repeat("a", 11))...,
	)
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
	require.True(t, result.Judged)
	assert.Equal(t, 11, result.S2, "10.5 rounds half up to 11")
}

func TestUnmatchedVerseLayoutOpenEndingsBoundary(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name      string
		openCount int
		wantS1    float64
		fired     bool
	}{
		{name: "S1 at 0.40 fires with median at or below 45", openCount: 80, wantS1: 0.40, fired: true},
		{name: "S1 at 0.39 does not fire", openCount: 78, wantS1: 0.39, fired: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			groups := make([]string, 200)
			for i := range groups {
				if i < tt.openCount {
					groups[i] = "Zeile"
				} else {
					groups[i] = "Satz."
				}
			}
			result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
			require.True(t, result.Judged)
			assert.InDelta(t, tt.wantS1, result.S1, 1e-9)
			require.LessOrEqual(t, result.S2, 45)
			assert.Equal(t, tt.fired, result.Fired)
		})
	}
}

func TestUnmatchedVerseLayoutBareNumbersBoundary(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name   string
		bare   int
		wantS3 float64
		fired  bool
	}{
		{name: "S3 at 0.02 fires alone", bare: 20, wantS3: 0.02, fired: true},
		{name: "S3 at 0.019 does not fire", bare: 19, wantS3: 0.019, fired: false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
				selectedUnmatchedVerseUnit(proseWithBareNumbers(1000, tt.bare)),
			})
			require.True(t, result.Judged)
			assert.InDelta(t, tt.wantS3, result.S3, 1e-9)
			assert.Greater(t, result.S2, 45)
			assert.Less(t, result.S1, 0.40)
			assert.Equal(t, tt.fired, result.Fired)
		})
	}
}

func TestUnmatchedVerseLayoutStripsClosingQuotesAndBrackets(t *testing.T) {
	t.Parallel()
	groups := append(
		repeatUnmatchedVerseGroup(100, "Er sagte: Geh.»"),
		repeatUnmatchedVerseGroup(100, `Er sagte: "Geh.")`)...,
	)
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
	require.True(t, result.Judged)
	assert.InDelta(t, 0.0, result.S1, 1e-9, "closing guillemet, quote and bracket are stripped before the full stop")
	assert.False(t, result.Fired)
}

func TestUnmatchedVerseLayoutGroupOfOnlyClosingMarksIsAnOpenEnding(t *testing.T) {
	t.Parallel()
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
		selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(200, "»")),
	})
	require.True(t, result.Judged)
	assert.InDelta(t, 1.0, result.S1, 1e-9, "an empty remainder after stripping closing marks ends no sentence")
	assert.Equal(t, 1, result.S2)
	assert.True(t, result.Fired)
}

func TestUnmatchedVerseLayoutCountsGreekSentenceEnds(t *testing.T) {
	t.Parallel()
	t.Run("ASCII look-alikes end sentences", func(t *testing.T) {
		t.Parallel()
		groups := append(
			repeatUnmatchedVerseGroup(100, "Τι κάνεις;"),
			repeatUnmatchedVerseGroup(100, "λόγος ·")...,
		)
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
		require.True(t, result.Judged)
		assert.InDelta(t, 0.0, result.S1, 1e-9, "the ASCII semicolon and middle dot end sentences")
		assert.False(t, result.Fired)
	})
	t.Run("Greek question mark U+037E ends sentences", func(t *testing.T) {
		t.Parallel()
		groups := append(
			repeatUnmatchedVerseGroup(100, "Τι κάνεις\u037e"),
			repeatUnmatchedVerseGroup(100, "Zeile")...,
		)
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
		require.True(t, result.Judged)
		assert.InDelta(t, 0.5, result.S1, 1e-9, "only the unmarked groups are open endings")
	})
	t.Run("Greek ano teleia U+0387 ends sentences", func(t *testing.T) {
		t.Parallel()
		groups := append(
			repeatUnmatchedVerseGroup(100, "λόγος\u0387"),
			repeatUnmatchedVerseGroup(100, "Zeile")...,
		)
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
		require.True(t, result.Judged)
		assert.InDelta(t, 0.5, result.S1, 1e-9, "only the unmarked groups are open endings")
	})
}

func TestUnmatchedVerseLayoutRecognisesBareNumbers(t *testing.T) {
	t.Parallel()
	t.Run("Arabic, suffixed, Roman and full-stopped line numbers", func(t *testing.T) {
		t.Parallel()
		groups := make([]string, 0, 200)
		for _, form := range bareNumberForms {
			groups = append(groups, repeatUnmatchedVerseGroup(50, form)...)
		}
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
		require.True(t, result.Judged)
		assert.InDelta(t, 1.0, result.S3, 1e-9)
		assert.True(t, result.Fired)
	})
	t.Run("12 Uhr is not a bare number", func(t *testing.T) {
		t.Parallel()
		groups := proseWithBareNumbers(1000, 0)
		groups[0], groups[1], groups[2], groups[3], groups[4] = "12", "4615a", "XIV", "iv.", "12 Uhr"
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
		require.True(t, result.Judged)
		assert.InDelta(t, 4.0/1000.0, result.S3, 1e-9)
		assert.False(t, result.Fired)
	})
}

func TestUnmatchedVerseLayoutIgnoresUnselectedUnits(t *testing.T) {
	t.Parallel()
	t.Run("unselected verse does not make a short selected unit judged", func(t *testing.T) {
		t.Parallel()
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
			selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(199, "Kurze Zeile")),
			{Text: unmatchedVerseGroups(repeatUnmatchedVerseGroup(500, "Kurze Zeile")), Selected: false},
		})
		assert.Equal(t, UnmatchedVerseLayoutResult{}, result)
	})
	t.Run("unselected prose does not change a selected verse result", func(t *testing.T) {
		t.Parallel()
		result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
			{Text: unmatchedVerseGroups(repeatUnmatchedVerseGroup(500, longClosedProseGroup)), Selected: false},
			selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(200, "Kurze Zeile")),
		})
		require.True(t, result.Judged)
		assert.InDelta(t, 1.0, result.S1, 1e-9)
		assert.Equal(t, len("Kurze Zeile"), result.S2)
		assert.InDelta(t, 0.0, result.S3, 1e-9)
		assert.True(t, result.Fired)
	})
}

func TestUnmatchedVerseLayoutCombinesSelectedUnitsInOrder(t *testing.T) {
	t.Parallel()
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
		selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(100, "Erste Zeile")),
		selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(100, "Zweite Zeile")),
	})
	require.True(t, result.Judged)
	assert.InDelta(t, 1.0, result.S1, 1e-9)
	assert.Equal(t, 12, result.S2, "the two middle lengths 11 and 12 average to 11.5, rounded half up to 12")
	assert.True(t, result.Fired)
}

func TestUnmatchedVerseLayoutVersePerBlockFiresOnOpenEndingsAndMedian(t *testing.T) {
	t.Parallel()
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
		selectedUnmatchedVerseUnit(repeatUnmatchedVerseGroup(210, "Und als der Tag beginnt")),
	})
	require.True(t, result.Judged)
	assert.InDelta(t, 1.0, result.S1, 1e-9)
	assert.LessOrEqual(t, result.S2, 45)
	assert.Less(t, result.S3, 0.02)
	assert.True(t, result.Fired)
}

func TestUnmatchedVerseLayoutInterleavedBareNumbersFiresOnS3Alone(t *testing.T) {
	t.Parallel()
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{
		selectedUnmatchedVerseUnit(proseWithBareNumbers(500, 15)),
	})
	require.True(t, result.Judged)
	assert.Greater(t, result.S2, 45)
	assert.Less(t, result.S1, 0.40)
	assert.InDelta(t, 0.03, result.S3, 1e-9)
	assert.True(t, result.Fired)
}

func TestUnmatchedVerseLayoutDoesNotFireOnDialogueHeavyProse(t *testing.T) {
	t.Parallel()
	groups := append(
		repeatUnmatchedVerseGroup(100, `Er sagte: "Ich habe lange genug gewartet und gehe jetzt.")`),
		repeatUnmatchedVerseGroup(100, `Sie fragte: Warum hast du so lange gewartet und nichts gesagt.»`)...,
	)
	groups = append(groups, repeatUnmatchedVerseGroup(100, longClosedProseGroup)...)
	result := UnmatchedVerseLayout([]UnmatchedVerseLayoutUnit{selectedUnmatchedVerseUnit(groups)})
	require.True(t, result.Judged)
	assert.InDelta(t, 0.0, result.S1, 1e-9)
	assert.Greater(t, result.S2, 45)
	assert.InDelta(t, 0.0, result.S3, 1e-9)
	assert.False(t, result.Fired)
}
