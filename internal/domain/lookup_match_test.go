package domain

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/canonicalization"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The same Greek, composed (NFC) and written as base letters and combining
// accents (NFD): the analysed text and KOReader's selection may differ so.
const (
	greekComposed   = "ἐν ἀρχῇ ἦν ὁ λόγος, καὶ ὁ λόγος ἦν πρὸς τὸν θεόν."
	greekDecomposed = "ε\u0313ν α\u0313ρχη\u0342\u0345 η\u0313\u0342ν ο\u0314 λο\u0301γος, κα\u03b9\u0300 ο\u0314 λο\u0301γος η\u0313\u0342ν προ\u0301ς το\u0300ν θεο\u0301ν."
)

// greekDecomposedBefore is the decomposed text before "λόγος,".
const greekDecomposedBefore = "ε\u0313ν α\u0313ρχη\u0342\u0345 η\u0313\u0342ν ο\u0314"

// spanText is the text a span selects from the original text, by rune offsets.
func spanText(text string, span LookupSpan) string {
	return string([]rune(text)[span.Start:span.End])
}

// matchLookup is the one place a Lookup's context sits in text, or no match when
// it is found nowhere or more than once.
func matchLookup(text, before, surface, after string) (LookupSpan, bool) {
	span, found := NewLookupText(text).Find(before, surface, after)
	return span, found == LookupOneMatch
}

func TestMatchLookup(t *testing.T) {
	const german = "Er wollte nicht darauf eingehen. Eingehen auf Fragen war nicht sein Fall, und so bin ich klug als wie zuvor."
	tests := []struct {
		name                   string
		text                   string
		before, surface, after string
		want                   string // the matched text, or "" for no match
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
		{"context may start after punctuation", "Er sah (Das Haus am See) dort.", "Das", "Haus", "am See)", "Haus"},
		{"context may start after an opening quote", "Er sagte: „Das Haus am See.“", "Das", "Haus", "am See.“", "Haus"},
		{"the joins may have no space where punctuation sits", "Er sah (Das) Haus am See.", "sah (Das)", "Haus", "am See.", "Haus"},
		{"a context that splits a word is no match", "foobarbaz", "foo", "bar", "baz", ""},
		{"a context joined without a space inside a word is no match before", "Ein altesHaus am See.", "Ein altes", "Haus", "am See.", ""},
		{"a context joined without a space inside a word is no match after", "Das Hausmeister kommt.", "Das", "Haus", "meister kommt.", ""},
		{"elision joins with no space", "Il fascino dell'anima antica.", "Il fascino", "dell'", "anima antica.", "dell'"},
		{"elision in the context joins the surface", "Er sagte dell'anima ist schön.", "Er sagte dell'", "anima", "ist schön.", "anima"},
		{"the context after must end on a word boundary", "Das Haus am Seeufer.", "Das", "Haus", "am See", ""},
		{"italian elision keeps the apostrophe", "Il fascino dell'arte antica è grande.", "Il fascino", "dell'", "arte antica è grande.", "dell'"},
		{"a typographic apostrophe matches a straight one", "Il fascino dell’arte antica è grande.", "Il fascino", "dell'", "arte antica è grande.", "dell’"},
		{"polytonic greek", greekComposed, "ἐν ἀρχῇ ἦν ὁ", "λόγος,", "καὶ ὁ λόγος ἦν πρὸς τὸν θεόν.", "λόγος,"},
		{"decomposed greek matches the composed text", greekDecomposed, "ἐν ἀρχῇ ἦν ὁ", "λόγος,", "καὶ ὁ", "λόγος,"},
		{"composed text matches a decomposed selection", greekComposed, greekDecomposedBefore, "λο\u0301γος,", "κα\u03b9\u0300 ο\u0314", "λόγος,"},
		{"an empty surface is no match", "Das Haus.", "Das", "  ", ".", ""},
		{"a surface that is not in the text is no match", "Das Haus.", "Das", "Boot", ".", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			text := tt.text

			span, ok := matchLookup(text, tt.before, tt.surface, tt.after)

			if tt.want == "" {
				assert.False(t, ok, "matched %q", spanText(text, span))
				return
			}
			require.True(t, ok)
			assert.Equal(t, canonicalization.NFC(tt.want), canonicalization.NFC(spanText(text, span)), "the span is in the original text, whatever its form")
		})
	}
}

func TestMatchLookupSpansAreRuneOffsetsIntoTheOriginalText(t *testing.T) {
	// A German umlaut, whitespace that collapses and a Greek letter written as a
	// base and a combining accent come before the match: offsets count the
	// original runes, not bytes and not the normalised text.
	text := "Über  die Brücke\n\ngeht ε\u0301ν ὁ Mann zum Haus."
	byteOffset := strings.Index(text, "Mann")
	require.Positive(t, byteOffset)
	runeOffset := len([]rune(text[:byteOffset]))
	require.Greater(t, byteOffset, runeOffset, "the text has multi-byte runes before the match")

	span, ok := matchLookup(text, "ὁ", "Mann", "zum Haus.")

	require.True(t, ok)
	assert.Equal(t, "Mann", spanText(text, span))
	assert.Equal(t, LookupSpan{Start: runeOffset, End: runeOffset + 4}, span)
}

// A Latin enclitic joins its host in the rebuilt text (#3393), so the analysed
// tokens minime and que read as one surface. Lookup resolution picks the
// occurrence whose token span contains the matched span's start, so a Lookup of
// minimeque resolves to the host token. Find the host through the same matcher
// rather than restating its offset.
func TestLookupOfAJoinedEncliticStartsAtItsHostToken(t *testing.T) {
	const text = "ut minimeque deceat"
	host, found := NewLookupText(text).FindSurface("minime")
	require.Equal(t, LookupOneMatch, found)

	joined, found := NewLookupText(text).Find("ut", "minimeque", "deceat")
	require.Equal(t, LookupOneMatch, found)

	runes := []rune(text)
	require.Equal(t, "minime", string(runes[host.Start:host.End]))
	require.Equal(t, "minimeque", string(runes[joined.Start:joined.End]))
	require.Equal(t, host.Start, joined.Start, "the joined span starts at the host token")
}

func TestLookupTextFindsNoSpanWhenTheContextIsFoundTwice(t *testing.T) {
	text := NewLookupText("Das Haus am See. Das Haus am See.")

	span, found := text.Find("Das", "Haus", "am See.")

	assert.Equal(t, LookupManyMatches, found)
	assert.Zero(t, span, "no place is the one selected")
}

func TestLookupSurfaceIsTheSelectionElseTheWord(t *testing.T) {
	assert.Equal(t, "einzugehen", Lookup{Word: "Eingehen", Selection: "einzugehen"}.Surface())
	assert.Equal(t, "Eingehen", Lookup{Word: "Eingehen"}.Surface())
	assert.Equal(t, "Eingehen", Lookup{Word: "Eingehen", Selection: "  "}.Surface())
}
