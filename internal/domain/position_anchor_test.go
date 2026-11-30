package domain

import (
	"strings"
	"testing"
	"unicode/utf8"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// spansOf lays sentences out in a unit the way analysis does, two code points
// apart (a space and the start of the next), in code points.
func spansOf(sentences ...string) []SentenceSpan {
	spans := make([]SentenceSpan, len(sentences))
	offset := int64(0)
	for i, sentence := range sentences {
		length := int64(utf8.RuneCountInString(sentence))
		spans[i] = SentenceSpan{Ordinal: int64(i), Text: sentence, Start: offset, End: offset + length}
		offset += length + 1
	}
	return spans
}

// groupedSpans lays sentences out as analysis does across two groups: a blank
// line (two code points) separates the groups, one space the sentences in one.
func groupedSpans() []SentenceSpan {
	first, second, third := "Wer reitet so spät?", "Es ist der Vater.", "Er hält ihn warm."
	one := int64(utf8.RuneCountInString(first))
	two := one + 1 + int64(utf8.RuneCountInString(second))
	start := two + 2
	return []SentenceSpan{
		{Ordinal: 0, Text: first, Start: 0, End: one},
		{Ordinal: 1, Text: second, Start: one + 1, End: two},
		{Ordinal: 2, Text: third, Start: start, End: start + int64(utf8.RuneCountInString(third))},
	}
}

func TestChooseSentenceAtAGroupSeparator(t *testing.T) {
	spans := groupedSpans()
	for name, tc := range map[string]struct {
		point   int64
		ordinal int64
	}{
		"the first character of the separator goes to the next group":   {spans[1].End, 2},
		"the second character of the separator goes to the next group":  {spans[1].End + 1, 2},
		"the last character before the separator stays in its sentence": {spans[1].End - 1, 1},
		"the start of the next group is its first sentence":             {spans[2].Start, 2},
	} {
		t.Run(name, func(t *testing.T) {
			sentence, found := ChooseSentence(spans, tc.point)
			require.True(t, found)
			assert.Equal(t, tc.ordinal, sentence.Ordinal)
		})
	}
}

func TestChooseSentence(t *testing.T) {
	german := spansOf("Wer reitet so spät?", "Es ist der Vater.", "Er hält ihn warm.")
	italian := spansOf("L'amico dell'altro è partito.", "Dell'ultimo giorno parlò poco.")
	greek := spansOf("Μῆνιν ἄειδε θεὰ Πηληϊάδεω Ἀχιλῆος.", "οὐλομένην, ἣ μυρί᾽ Ἀχαιοῖς ἄλγε᾽ ἔθηκε.")
	tests := []struct {
		name      string
		sentences []SentenceSpan
		point     int64
		ordinal   int64
		found     bool
	}{
		{"the point is in the first sentence", german, 0, 0, true},
		{"the point is in the middle of a later sentence", german, 25, 1, true},
		{"the last character of a sentence belongs to it", german, 18, 0, true},
		{"the gap after a sentence goes to the next", german, 19, 1, true},
		{"a point past every sentence is the last", german, 500, 2, true},
		{"the end of the last sentence is the last", german, german[2].End, 2, true},
		{"an Italian elision does not split the sentence", italian, 5, 0, true},
		{"after dell' the point is still in its sentence", italian, 21, 0, true},
		{"the next Italian sentence starts with dell'", italian, italian[1].Start, 1, true},
		{"a polytonic Greek point is counted in code points", greek, 20, 0, true},
		{"the gap between Greek sentences goes to the next", greek, greek[0].End, 1, true},
		{"a unit with no sentences names none", nil, 3, 0, false},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			sentence, found := ChooseSentence(tc.sentences, tc.point)
			require.Equal(t, tc.found, found)
			assert.Equal(t, tc.ordinal, sentence.Ordinal)
		})
	}
}

func TestQuoteSentence(t *testing.T) {
	t.Run("a short sentence is whole", func(t *testing.T) {
		assert.Equal(t, "Es ist der Vater.", QuoteSentence("Es ist der Vater.", 40))
	})
	t.Run("whitespace and line breaks collapse", func(t *testing.T) {
		assert.Equal(t, "Wer reitet so spät?", QuoteSentence("Wer  reitet\nso spät?", 40))
	})
	t.Run("a long sentence is cut at a word boundary with an ellipsis", func(t *testing.T) {
		quote := QuoteSentence("Mein Vater, mein Vater, und siehst du nicht dort Erlkönigs Töchter am düstern Ort?", 40)
		assert.Equal(t, "Mein Vater, mein Vater, und siehst du…", quote)
		assert.LessOrEqual(t, utf8.RuneCountInString(quote), 40)
	})
	t.Run("a polytonic Greek sentence is cut in code points", func(t *testing.T) {
		quote := QuoteSentence("Μῆνιν ἄειδε θεὰ Πηληϊάδεω Ἀχιλῆος οὐλομένην", 20)
		assert.True(t, strings.HasSuffix(quote, "…"))
		assert.LessOrEqual(t, utf8.RuneCountInString(quote), 20)
		assert.Equal(t, "Μῆνιν ἄειδε θεὰ…", quote)
	})
	t.Run("a single word longer than the limit is cut inside it", func(t *testing.T) {
		assert.Equal(t, "Donaudampf…", QuoteSentence("Donaudampfschifffahrt", 11))
	})
	t.Run("a sentence exactly at the limit is whole", func(t *testing.T) {
		assert.Equal(t, "abc def", QuoteSentence("abc def", 7))
	})
}
