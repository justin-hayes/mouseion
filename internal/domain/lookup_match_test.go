package domain

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"
)

// spanText is the text a span selects from the original text, by rune offsets.
func spanText(text string, span LookupSpan) string {
	return string([]rune(text)[span.Start:span.End])
}

func TestMatchLookup(t *testing.T) {
	const german = "Er wollte nicht darauf eingehen. Eingehen auf Fragen war nicht sein Fall, und so bin ich klug als wie zuvor."
	tests := []struct {
		name                    string
		text                    string
		before, surface, after string
		want                    string // the matched text, or "" for no match
	}{
		{"exact match", german, "und so bin ich klug als", "wie", "zuvor.", "wie"},
		{"context cut short by the clip, ending on word boundaries", german, "bin ich klug als", "wie", "zuvor.", "wie"},
		{"selection that differs from the word", "Es ist schwer, darauf einzugehen und nicht zu schweigen.", "Es ist schwer, darauf", "einzugehen", "und nicht zu schweigen.", "einzugehen"},
		{"german capitalised nouns keep their case", "Das Haus am See und das haus am Berg.", "Das", "Haus", "am See und das haus am Berg.", "Haus"},
		{"a lower case surface does not match a capitalised noun", "Das Haus am See.", "Das", "haus", "am See.", ""},
		{"whitespace and line breaks are one space", "Das  alte\n\nHaus\r\n am\tSee.", "Das alte", "Haus", "am See.", "Haus"},
		{"the lookup's whitespace is one space too", "Das alte Haus am See.", "Das\n alte", "Haus", "am \t See.", "Haus"},
		{"context cut at the unit's start: nothing before", "Haus am See und mehr.", "", "Haus", "am See und mehr.", "Haus"},
		{"context cut at the unit's start: before runs past it", "Haus am See und mehr.", "Das Ende des letzten Kapitels. Das", "Haus", "am See und mehr.", "Haus"},
		{"context cut at the unit's end: nothing after", "Das Haus am See", "Das Haus am", "See", "", "See"},
		{"context cut at the unit's end: after runs past it", "Das Haus am See", "Das Haus am", "See", "und dann Kapitel zwei", "See"},
		{"empty context mid-unit is no match", "Das Haus am See.", "", "Haus", "am See.", ""},
		{"empty after mid-unit is no match", "Das Haus am See.", "Das", "Haus", "", ""},
		{"a phrase repeated in the unit is no match", "Das Haus am See. Das Haus am See.", "Das", "Haus", "am See.", ""},
		{"the same word in different contexts is told apart", "Das Haus am See. Ein Haus am Berg.", "Ein", "Haus", "am Berg.", "Haus"},
		{"context must be immediately around the surface", "Das alte Haus am See.", "Das", "Haus", "am See.", ""},
		{"context must start at a word", "Ein Haus am See.", "n Haus", "am", "See.", ""},
		{"italian elision keeps the apostrophe", "Il fascino dell'arte antica è grande.", "Il fascino", "dell'", "arte antica è grande.", "dell'"},
		{"a typographic apostrophe matches a straight one", "Il fascino dell’arte antica è grande.", "Il fascino", "dell'", "arte antica è grande.", "dell’"},
		{"polytonic greek", "ἐν ἀρχῇ ἦν ὁ λόγος, καὶ ὁ λόγος ἦν πρὸς τὸν θεόν.", "ἐν ἀρχῇ ἦν ὁ", "λόγος,", "καὶ ὁ λόγος ἦν πρὸς τὸν θεόν.", "λόγος,"},
		{"decomposed greek matches the composed text", "ἐν ἀρχῇ ἦν ὁ λόγος, καὶ ὁ", "ἐν ἀρχῇ ἦν ὁ", "λόγος,", "καὶ ὁ", "λόγος,"},
		{"composed context matches decomposed text", "ἐν ἀρχῇ ἦν ὁ λόγος, καὶ ὁ", "ἐν ἀρχῇ ἦν ὁ", "λόγος,", "καὶ ὁ", "λόγος,"},
		{"an empty surface is no match", "Das Haus.", "Das", "  ", ".", ""},
		{"a surface that is not in the text is no match", "Das Haus.", "Das", "Boot", ".", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := norm.NFC.String(tt.text)
			switch tt.name {
			case "decomposed greek matches the composed text":
				text = nfd(text)
			case "composed context matches decomposed text":
				tt.before, tt.surface, tt.after = nfd(tt.before), nfd(tt.surface), nfd(tt.after)
			}

			span, ok := MatchLookup(text, tt.before, tt.surface, tt.after)

			if tt.want == "" {
				assert.False(t, ok, "matched %q", spanText(text, span))
				return
			}
			require.True(t, ok)
			assert.Equal(t, norm.NFC.String(tt.want), norm.NFC.String(spanText(text, span)), "the span is in the original text, whatever its form")
		})
	}
}

func TestMatchLookupSpansAreRuneOffsetsIntoTheOriginalText(t *testing.T) {
	// A German umlaut and a Greek combining accent before the match, whitespace
	// that collapses, and a decomposed letter: offsets count the original runes.
	text := "Über  die Brücke\n\ngeht ἔν ὁ Mann zum Haus."
	span, ok := MatchLookup(text, "ὁ", "Mann", "zum Haus.")

	require.True(t, ok)
	assert.Equal(t, "Mann", spanText(text, span))
	assert.Equal(t, len([]rune(text[:strings.Index(text, "Mann")])), span.Start, "rune offset, not byte offset")
	assert.Equal(t, span.Start+4, span.End)
}

func TestLookupTextMatchesListsEveryMatch(t *testing.T) {
	text := NewLookupText("Das Haus am See. Das Haus am See.")

	matches := text.Matches("Das", "Haus", "am See.")

	assert.Len(t, matches, 2)
}

func TestLookupSurfaceIsTheSelectionElseTheWord(t *testing.T) {
	assert.Equal(t, "einzugehen", Lookup{Word: "Eingehen", Selection: "einzugehen"}.Surface())
	assert.Equal(t, "Eingehen", Lookup{Word: "Eingehen"}.Surface())
	assert.Equal(t, "Eingehen", Lookup{Word: "Eingehen", Selection: "  "}.Surface())
}

func nfd(s string) string { return norm.NFD.String(s) }
