package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
)

func TestHighlightSpineIndex(t *testing.T) {
	tests := []struct {
		name       string
		pos0, pos1 string
		index      uint64
		reason     HighlightUnresolvedReason
	}{
		{"fragments are 1-based", "/body/DocFragment[1]/body/p[1]/text().0", "/body/DocFragment[1]/body/p[1]/text().9", 0, ""},
		{"a later fragment", "/body/DocFragment[7]/body/p/text().0", "/body/DocFragment[7]/body/p/text().3", 6, ""},
		{"different fragments cross chapters", "/body/DocFragment[2]/body/p/text().0", "/body/DocFragment[3]/body/p/text().3", 0, HighlightCrossesChapters},
		{"a malformed start is not found", "/body/p/text().0", "/body/DocFragment[1]/body/p/text().3", 0, HighlightNotFound},
		{"a malformed end is not found", "/body/DocFragment[1]/body/p/text().0", "DocFragment[1]", 0, HighlightNotFound},
		{"fragment zero is not found", "/body/DocFragment[0]/body/p", "/body/DocFragment[0]/body/p", 0, HighlightNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			index, reason := HighlightSpineIndex(tt.pos0, tt.pos1)
			assert.Equal(t, tt.reason, reason)
			if reason == "" {
				assert.Equal(t, tt.index, index)
			}
		})
	}
}

func TestMatchHighlight(t *testing.T) {
	const german = "Über die Brücke ging er nicht darauf ein. Das Haus am See ist alt. Berlin liegt weit entfernt."
	tests := []struct {
		name, unit, text string
		want             string
		reason           HighlightUnresolvedReason
	}{
		{"a German passage", german, "Das Haus am See", "Das Haus am See", ""},
		{"whitespace and line breaks are one space", "Das Haus\n  am   See ist alt.", "Das Haus am\nSee", "Das Haus\n  am   See", ""},
		{"soft hyphens in the text are ignored", "Die Brü­cke ist alt.", "Brücke", "Brü­cke", ""},
		{"soft hyphens in the highlight are ignored", "Die Brücke ist alt.", "Brü­cke", "Brücke", ""},
		{"case is kept", "Das Haus", "das haus", "", HighlightNotFound},
		{"an Italian elision", "Sentì l'odore dell'anima inquieta.", "dell'anima", "dell'anima", ""},
		{"a typographic apostrophe", "Sentì l'odore dell’anima inquieta.", "dell'anima", "dell’anima", ""},
		{"polytonic Greek, decomposed in the highlight", greekComposed, "ἐν ἀρχῇ ἦν", "ἐν ἀρχῇ ἦν", ""},
		{"polytonic Greek, decomposed in the text", greekDecomposed, "ἐν ἀρχῇ", "ἐν ἀρχῇ", ""},
		{"a passage starting and ending mid-sentence", german, "ging er nicht darauf ein. Das Haus am", "ging er nicht darauf ein. Das Haus am", ""},
		{"a repeated passage is ambiguous", "Das Haus am See. Später: Das Haus am See.", "Das Haus am See", "", HighlightAmbiguous},
		{"a missing passage is not found", german, "Das Boot", "", HighlightNotFound},
		{"an empty highlight is not found", german, "  ", "", HighlightNotFound},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			span, reason := MatchHighlight(tt.unit, tt.text)
			assert.Equal(t, tt.reason, reason)
			if reason == "" {
				assert.Equal(t, tt.want, spanText(tt.unit, span))
			}
		})
	}
}

func TestCoveredSentences(t *testing.T) {
	sentences := []HighlightSentenceSpan{{0, 0, 10}, {1, 11, 25}, {2, 26, 40}, {3, 41, 50}}
	tests := []struct {
		name string
		span LookupSpan
		want []int64
	}{
		{"inside one sentence", LookupSpan{12, 20}, []int64{1}},
		{"across sentences, mid-sentence start and end", LookupSpan{5, 30}, []int64{0, 1, 2}},
		{"a span ending where a sentence starts does not cover it", LookupSpan{0, 11}, []int64{0}},
		{"a span starting at the end of a sentence does not cover it", LookupSpan{10, 15}, []int64{1}},
		{"outside every sentence", LookupSpan{60, 70}, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, CoveredSentences(tt.span, sentences))
		})
	}
}

func TestLookupTextRemovesSoftHyphensAndKeepsOriginalOffsets(t *testing.T) {
	text := "Die Brü­cke ist alt."
	span, found := matchLookup(text, "Die", "Brücke", "ist")
	assert.True(t, found)
	assert.Equal(t, "Brü­cke", spanText(text, span))
}

func TestSortBookHighlightsResolvedBeforeUnresolved(t *testing.T) {
	at := func(n int) time.Time { return time.Date(2026, 1, n, 0, 0, 0, 0, time.UTC) }
	resolved := func(key, pos string, start, day int) BookHighlight {
		return BookHighlight{Highlight: Highlight{Key: key, Pos0: pos, CreatedAt: at(day)},
			Resolution: HighlightResolution{Tried: true, Resolved: true, Span: LookupSpan{Start: start, End: start + 1}}}
	}
	unresolved := func(key string, day int) BookHighlight {
		return BookHighlight{Highlight: Highlight{Key: key, Pos0: "/body/DocFragment[1]/x", CreatedAt: at(day)},
			Resolution: HighlightResolution{Tried: true, Reason: HighlightNotFound}}
	}
	all := []BookHighlight{
		unresolved("late-unresolved", 9),
		resolved("ch2", "/body/DocFragment[2]/x", 0, 5),
		unresolved("early-unresolved", 1),
		resolved("ch1-b", "/body/DocFragment[1]/x", 40, 3),
		resolved("ch1-a", "/body/DocFragment[1]/x", 10, 8),
	}
	SortBookHighlights(all)
	var keys []string
	for _, h := range all {
		keys = append(keys, h.Key)
	}
	assert.Equal(t, []string{"ch1-a", "ch1-b", "ch2", "early-unresolved", "late-unresolved"}, keys)
}
