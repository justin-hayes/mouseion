package sentencequality

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// tokenAt builds a persisted token whose document-absolute offsets are the
// given Unicode code-point rune indices.
func tokenAt(surface string, startRune, endRune uint64) analyzer.Token {
	return analyzer.Token{Surface: surface, Location: analyzer.SourceLocation{StartOffset: startRune, EndOffset: endRune}}
}

// anchoredSpan reports the sentence text targetSpan selects, or ok=false.
func anchoredSpan(t *testing.T, sentence, target string, tokens []analyzer.Token, sentenceStartOffset uint64) (string, int, int, bool) {
	t.Helper()
	start, end, ok := targetSpan(sentence, target, tokens, sentenceStartOffset, nil)
	if !ok {
		return "", 0, 0, false
	}
	return sentence[start:end], start, end, true
}

// TestTargetSpanAnchorsElidedAndInversionHyphenTargets pins the ADR 0102
// fallback: a target a word-bounded match cannot reach is anchored on its own
// persisted token span, in every apostrophe form and before an inversion
// hyphen.
func TestTargetSpanAnchorsElidedAndInversionHyphenTargets(t *testing.T) {
	for _, test := range []struct {
		name                string
		sentence, target    string
		tokens              []analyzer.Token
		sentenceStartOffset uint64
		want                string
		wantStart, wantEnd  int
	}{
		{
			name:     "french ascii elision",
			sentence: "Je vois l'homme qui marche vers la gare.",
			target:   "homme",
			tokens: []analyzer.Token{
				tokenAt("Je", 0, 2), tokenAt("vois", 3, 7), tokenAt("l'", 8, 10),
				tokenAt("homme", 10, 15), tokenAt("qui", 16, 19), tokenAt("marche", 20, 26),
				tokenAt("vers", 27, 31), tokenAt("la", 32, 34), tokenAt("gare", 35, 39), tokenAt(".", 39, 40),
			},
			want: "homme", wantStart: 10, wantEnd: 15,
		},
		{
			name:     "french curly elision",
			sentence: "Je vois l’homme qui marche vers la gare.",
			target:   "homme",
			tokens: []analyzer.Token{
				tokenAt("Je", 0, 2), tokenAt("vois", 3, 7), tokenAt("l’", 8, 10),
				tokenAt("homme", 10, 15), tokenAt("qui", 16, 19), tokenAt("marche", 20, 26),
				tokenAt("vers", 27, 31), tokenAt("la", 32, 34), tokenAt("gare", 35, 39), tokenAt(".", 39, 40),
			},
			want: "homme", wantStart: 12, wantEnd: 17,
		},
		{
			name:     "french d'accord",
			sentence: "Ils sont d'accord sur tout cela.",
			target:   "accord",
			tokens: []analyzer.Token{
				tokenAt("Ils", 0, 3), tokenAt("sont", 4, 8), tokenAt("d'", 9, 11),
				tokenAt("accord", 11, 17), tokenAt("sur", 18, 21), tokenAt("tout", 22, 26), tokenAt("cela", 27, 31), tokenAt(".", 31, 32),
			},
			want: "accord", wantStart: 11, wantEnd: 17,
		},
		{
			name:     "french qu'il clitic",
			sentence: "Je pense qu'il viendra ce soir.",
			target:   "il",
			tokens: []analyzer.Token{
				tokenAt("Je", 0, 2), tokenAt("pense", 3, 8), tokenAt("qu'", 9, 12),
				tokenAt("il", 12, 14), tokenAt("viendra", 15, 22), tokenAt("ce", 23, 25), tokenAt("soir", 26, 30), tokenAt(".", 30, 31),
			},
			want: "il", wantStart: 12, wantEnd: 14,
		},
		{
			name:     "italian elided article",
			sentence: "L'uomo cammina per la strada.",
			target:   "uomo",
			tokens: []analyzer.Token{
				tokenAt("L'", 0, 2), tokenAt("uomo", 2, 6), tokenAt("cammina", 7, 14),
				tokenAt("per", 15, 18), tokenAt("la", 19, 21), tokenAt("strada", 22, 28), tokenAt(".", 28, 29),
			},
			want: "uomo", wantStart: 2, wantEnd: 6,
		},
		{
			name:     "inversion hyphen after va",
			sentence: "Va-t-il au marché ce matin ?",
			target:   "va",
			tokens: []analyzer.Token{
				tokenAt("Va", 0, 2), tokenAt("-", 2, 3), tokenAt("t", 3, 4), tokenAt("-", 4, 5),
				tokenAt("il", 5, 7), tokenAt("au", 8, 10), tokenAt("marché", 11, 17),
				tokenAt("ce", 18, 20), tokenAt("matin", 21, 26), tokenAt("?", 27, 28),
			},
			want: "Va", wantStart: 0, wantEnd: 2,
		},
		{
			name:     "inversion hyphen before elle",
			sentence: "Dit-elle la vérité ce matin ?",
			target:   "elle",
			tokens: []analyzer.Token{
				tokenAt("Dit", 0, 3), tokenAt("-", 3, 4), tokenAt("elle", 4, 8),
				tokenAt("la", 9, 11), tokenAt("vérité", 12, 18), tokenAt("ce", 19, 21), tokenAt("matin", 22, 27), tokenAt("?", 28, 29),
			},
			want: "elle", wantStart: 4, wantEnd: 8,
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			span, start, end, ok := anchoredSpan(t, test.sentence, test.target, test.tokens, test.sentenceStartOffset)
			require.True(t, ok, "target %q was not anchored", test.target)
			assert.Equal(t, test.want, span)
			assert.Equal(t, test.wantStart, start)
			assert.Equal(t, test.wantEnd, end)
		})
	}
}

// TestTargetSpanKeepsWordBoundedSpanFirst pins that a target the unchanged
// word-bounded matcher already anchors keeps that span, so the German and Greek
// results the ADR must not disturb are unchanged.
func TestTargetSpanKeepsWordBoundedSpanFirst(t *testing.T) {
	sentence := "Die U-Bahn und die Bahn fahren heute."
	tokens := []analyzer.Token{
		tokenAt("Die", 0, 3), tokenAt("U-Bahn", 4, 10), tokenAt("und", 11, 14),
		tokenAt("die", 15, 18), tokenAt("Bahn", 19, 23), tokenAt("fahren", 24, 30), tokenAt("heute", 31, 36), tokenAt(".", 36, 37),
	}
	span, start, end, ok := anchoredSpan(t, sentence, "Bahn", tokens, 0)
	require.True(t, ok)
	assert.Equal(t, "Bahn", span, "must not anchor inside U-Bahn")
	assert.Equal(t, 19, start)
	assert.Equal(t, 23, end)
}

// TestTargetSpanDoesNotAnchorInsideHyphenatedOrApostrophizedWord pins the
// rejected alternative: the token fallback must not see Bahn inside U-Bahn or
// Neill inside O'Neill, because neither is its own persisted token.
func TestTargetSpanDoesNotAnchorInsideHyphenatedOrApostrophizedWord(t *testing.T) {
	for _, test := range []struct {
		name, sentence, target string
		tokens                 []analyzer.Token
	}{
		{
			name: "german hyphenated compound", sentence: "Die U-Bahn fährt heute.",
			target: "Bahn", tokens: []analyzer.Token{tokenAt("Die", 0, 3), tokenAt("U-Bahn", 4, 10), tokenAt("fährt", 11, 16), tokenAt("heute", 17, 22), tokenAt(".", 22, 23)},
		},
		{
			name: "german apostrophized name", sentence: "O'Neill wartet heute dort.",
			target: "Neill", tokens: []analyzer.Token{tokenAt("O'Neill", 0, 7), tokenAt("wartet", 8, 14), tokenAt("heute", 15, 20), tokenAt("dort", 21, 25), tokenAt(".", 25, 26)},
		},
		{
			name: "greek hyphenated word", sentence: "Ο υπουργός-εξωτερικών μίλησε σήμερα.",
			target: "εξωτερικών", tokens: []analyzer.Token{tokenAt("Ο", 0, 1), tokenAt("υπουργός-εξωτερικών", 2, 21), tokenAt("μίλησε", 22, 28), tokenAt("σήμερα", 29, 35), tokenAt(".", 35, 36)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, _, ok := anchoredSpan(t, test.sentence, test.target, test.tokens, 0)
			assert.False(t, ok, "%q must stay unmatched", test.target)
		})
	}
}

// TestTargetSpanRejectsUnverifiableTokenSpans pins the acceptance check: a
// multiword-token part carrying a whole contraction's span with no Multiword
// data to anchor it, a stale offset and
// an out-of-sentence offset are each rejected rather than mis-anchored.
func TestTargetSpanRejectsUnverifiableTokenSpans(t *testing.T) {
	for _, test := range []struct {
		name, sentence, target string
		tokens                 []analyzer.Token
	}{
		{
			name: "contraction part carries whole span", sentence: "Il boit du café le matin.",
			target: "de", tokens: []analyzer.Token{tokenAt("Il", 0, 2), tokenAt("boit", 3, 7), tokenAt("de", 8, 10), tokenAt("café", 11, 15), tokenAt("le", 16, 18), tokenAt("matin", 19, 24), tokenAt(".", 24, 25)},
		},
		{
			name: "stale offset points at other text", sentence: "Je vois l'homme qui marche vers la gare.",
			target: "homme", tokens: []analyzer.Token{tokenAt("homme", 0, 5)},
		},
		{
			name: "offset past end of sentence", sentence: "Je vois l'homme.",
			target: "homme", tokens: []analyzer.Token{tokenAt("homme", 40, 45)},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, _, ok := anchoredSpan(t, test.sentence, test.target, test.tokens, 0)
			assert.False(t, ok)
		})
	}
}

// TestTargetSpanWithoutTokensKeepsWordBoundedResult pins that a sentence with
// no persisted tokens keeps today's result rather than inventing an anchor.
func TestTargetSpanWithoutTokensKeepsWordBoundedResult(t *testing.T) {
	_, _, ok := targetSpan("Je vois l'homme qui marche.", "homme", nil, 0, nil)
	assert.False(t, ok)
	_, _, ok = targetSpan("Je vois l'homme qui marche.", "", []analyzer.Token{tokenAt("homme", 10, 15)}, 0, nil)
	assert.False(t, ok, "an empty target never anchors")
	start, end, ok := targetSpan("Das Haus steht dort.", "Haus", nil, 0, nil)
	require.True(t, ok)
	assert.Equal(t, "Haus", "Das Haus steht dort."[start:end])
}

// TestTokenSpanBytesRejectsOutOfRangeOffsets pins the offset guards, including
// the code-point-to-byte conversion for a multi-byte sentence.
func TestTokenSpanBytesRejectsOutOfRangeOffsets(t *testing.T) {
	for _, test := range []struct {
		name                   string
		sentence               string
		start, end, sentenceAt uint64
	}{
		{name: "start before sentence start", sentence: "homme", start: 5, end: 10, sentenceAt: 6},
		{name: "end before start", sentence: "homme", start: 4, end: 2, sentenceAt: 0},
		{name: "start past end of sentence", sentence: "homme", start: 6, end: 10, sentenceAt: 0},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, ok := tokenSpanBytes(test.sentence, test.start, test.end, test.sentenceAt)
			assert.False(t, ok)
		})
	}

	start, end, ok := tokenSpanBytes("à homme", 2, 7, 0)
	require.True(t, ok)
	assert.Equal(t, "homme", "à homme"[start:end], "code points convert to byte offsets")
	assert.Equal(t, 3, start)
	assert.Equal(t, 8, end)
}

// TestTargetSpanHonorsSentenceStartOffset pins that code-point offsets are made
// relative to the persisted sentence start rather than used as raw sentence
// indices.
func TestTargetSpanHonorsSentenceStartOffset(t *testing.T) {
	// The sentence begins at document code point 1000; its first token starts
	// there and homme begins 10 code points later.
	sentence := "Je vois l'homme qui marche."
	tokens := []analyzer.Token{
		tokenAt("Je", 1000, 1002), tokenAt("vois", 1003, 1007), tokenAt("l'", 1008, 1010),
		tokenAt("homme", 1010, 1015), tokenAt("qui", 1016, 1019), tokenAt("marche", 1020, 1026), tokenAt(".", 1026, 1027),
	}
	span, start, end, ok := anchoredSpan(t, sentence, "homme", tokens, 1000)
	require.True(t, ok)
	assert.Equal(t, "homme", span)
	assert.Equal(t, 10, start)
	assert.Equal(t, 15, end)
}

// TestTargetSpanAnchorsAWordInsideAMultiwordTokenToItsWrittenForm pins that a
// target that is a word of a Multiword token anchors to the written token's
// span, while a word with no Multiword data, or a stale written form, does not.
func TestTargetSpanAnchorsAWordInsideAMultiwordTokenToItsWrittenForm(t *testing.T) {
	const sentence = "Mario non vuole dirglielo domani mattina presto."
	whole := analyzer.SourceLocation{StartOffset: 16, EndOffset: 25}
	word := func(surface string) analyzer.Token { return analyzer.Token{Surface: surface, Location: whole} }
	tokens := []analyzer.Token{
		tokenAt("Mario", 0, 5), tokenAt("non", 6, 9), tokenAt("vuole", 10, 15),
		word("dire"), word("gli"), word("lo"),
		tokenAt("domani", 26, 32), tokenAt("mattina", 33, 40), tokenAt("presto", 41, 47), tokenAt(".", 47, 48),
	}
	tokens[2].UPOS = "VERB"
	tokens[2].Dependency = "root"
	tokens[2].Head = 2
	tokens[2].Morphology = map[string]string{"VerbForm": "Fin", "Person": "3"}
	multiwords := []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo", Location: whole}}

	for _, target := range []string{"dire", "gli", "lo"} {
		t.Run("the word "+target+" anchors to the written form", func(t *testing.T) {
			start, end, ok := targetSpan(sentence, target, tokens, 0, multiwords)
			require.True(t, ok)
			assert.Equal(t, "dirglielo", sentence[start:end])
		})
	}

	t.Run("a target outside a Multiword token anchors as before", func(t *testing.T) {
		start, end, ok := targetSpan(sentence, "domani", tokens, 0, multiwords)
		require.True(t, ok)
		assert.Equal(t, "domani", sentence[start:end])
	})

	t.Run("without Multiword data the shared span is still rejected", func(t *testing.T) {
		_, _, ok := targetSpan(sentence, "dire", tokens, 0, nil)
		assert.False(t, ok)
	})

	t.Run("a written form the sentence text does not carry is rejected", func(t *testing.T) {
		_, _, ok := targetSpan(sentence, "dire", tokens, 0, []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirgliela", Location: whole}})
		assert.False(t, ok)
	})

	t.Run("an out-of-sentence written span is rejected", func(t *testing.T) {
		_, _, ok := targetSpan(sentence, "dire", tokens, 0, []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo", Location: analyzer.SourceLocation{StartOffset: 90, EndOffset: 99}}})
		assert.False(t, ok)
	})

	t.Run("a sentence with the word inside a Multiword token passes the quality gate", func(t *testing.T) {
		quality := ScoreSentenceQuality("it", "dire", 10, analyzer.Sentence{Text: sentence, Tokens: tokens, MultiwordTokens: multiwords})
		assert.True(t, quality.Accepted, quality.Reasons)
	})

	t.Run("WrittenFormOf names the token holding a word", func(t *testing.T) {
		assert.Equal(t, "dirglielo", WrittenFormOf(multiwords, 3))
		assert.Empty(t, WrittenFormOf(multiwords, 6))
		assert.Empty(t, WrittenFormOf(multiwords, -1))
	})
}

// spaceTokens builds persisted tokens for a space-separated sentence with
// document-absolute code-point spans.
func spaceTokens(t *testing.T, sentence string) []analyzer.Token {
	t.Helper()
	var tokens []analyzer.Token
	runes := []rune(sentence)
	add := func(surface string, start, end int) {
		startOffset, err := checked.Uint64FromInt(start)
		require.NoError(t, err)
		endOffset, err := checked.Uint64FromInt(end)
		require.NoError(t, err)
		tokens = append(tokens, tokenAt(surface, startOffset, endOffset))
	}
	start := -1
	for index, r := range runes {
		if r == ' ' {
			if start >= 0 {
				add(string(runes[start:index]), start, index)
				start = -1
			}
			continue
		}
		if start < 0 {
			start = index
		}
	}
	if start >= 0 {
		add(string(runes[start:]), start, len(runes))
	}
	return tokens
}

// TestOccurrenceAnchorSpanAnchorsTheScoredOccurrenceRepeatedSurface pins ADR
// 0198 decisions 1–2: when a target's surface recurs, the anchor is the scored
// occurrence's own persisted token span in every language, not the first
// match.
func TestOccurrenceAnchorSpanAnchorsTheScoredOccurrenceRepeatedSurface(t *testing.T) {
	for _, test := range []struct {
		name          string
		sentence      string
		target        string
		first, second int64
		firstWant     string
		secondWant    string
		language      string
	}{
		{
			name: "italian posto", sentence: "Il problema è stato posto prima e il tuo posto è dopo .",
			target: "posto", first: 4, second: 9, firstWant: "posto", secondWant: "posto", language: "it",
		},
		{
			name: "french livre", sentence: "Elle a acheté un livre et une livre de cerises .",
			target: "livre", first: 4, second: 7, firstWant: "livre", secondWant: "livre", language: "fr",
		},
		{
			name: "french tour", sentence: "Après avoir fait le tour de la vieille tour .",
			target: "tour", first: 4, second: 8, firstWant: "tour", secondWant: "tour", language: "fr",
		},
		{
			name: "german repeated noun", sentence: "Die Bank liegt an der Bank .",
			target: "Bank", first: 1, second: 5, firstWant: "Bank", secondWant: "Bank", language: "de",
		},
		{
			name: "greek repeated noun", sentence: "Η πόρτα έχει μια πόρτα .",
			target: "πόρτα", first: 1, second: 4, firstWant: "πόρτα", secondWant: "πόρτα", language: "el",
		},
		{
			name: "italian common noun after name", sentence: "Rosa aveva raccolto una rosa .",
			target: "rosa", first: 0, second: 4, firstWant: "Rosa", secondWant: "rosa", language: "it",
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			sentence := analyzer.Sentence{Text: test.sentence, Tokens: spaceTokens(t, test.sentence)}
			ordinal := test.second
			start, end, ok := OccurrenceAnchorSpan(sentence, ordinal, test.target)
			require.True(t, ok)
			assert.Equal(t, test.secondWant, string([]rune(test.sentence)[start:end]))
			assert.Equal(t, sentence.Tokens[ordinal].Location.StartOffset, start, "the anchor is the scored occurrence's own span")
			assert.Equal(t, sentence.Tokens[ordinal].Location.EndOffset, end)
			start, end, ok = OccurrenceAnchorSpan(sentence, test.first, test.target)
			require.True(t, ok)
			assert.Equal(t, test.firstWant, string([]rune(test.sentence)[start:end]))
			assert.Equal(t, sentence.Tokens[test.first].Location.StartOffset, start)
			assert.Equal(t, sentence.Tokens[test.first].Location.EndOffset, end)
			assert.NotEqual(t, sentence.Tokens[test.first].Location.StartOffset, sentence.Tokens[ordinal].Location.StartOffset)
			quality := ScoreSentenceQuality(test.language, test.target, 0, sentence, ordinal)
			assert.Contains(t, quality.Reasons, "target present")
			staleOrdinal := 0
			if strings.EqualFold(sentence.Tokens[staleOrdinal].Surface, test.target) {
				staleOrdinal++
			}
			stale := ScoreSentenceQuality(test.language, test.target, 0, sentence, int64(staleOrdinal))
			assert.NotContains(t, stale.Reasons, "target present", "an occurrence whose offset points at another token must not fall back")
		})
	}
}

// TestOccurrenceAnchorSpanUsesOwnMultiwordWrittenForm pins ADR 0198 decision 3:
// a word inside a Multiword token anchors to its written form, and its words
// share one anchor.
func TestOccurrenceAnchorSpanUsesOwnMultiwordWrittenForm(t *testing.T) {
	const sentence = "Mario non vuole dirglielo domani ."
	whole := analyzer.SourceLocation{StartOffset: 16, EndOffset: 25}
	word := func(surface string) analyzer.Token { return analyzer.Token{Surface: surface, Location: whole} }
	tokens := []analyzer.Token{
		tokenAt("Mario", 0, 5), tokenAt("non", 6, 9), tokenAt("vuole", 10, 15),
		word("dire"), word("gli"), word("lo"), tokenAt("domani", 26, 32), tokenAt(".", 33, 34),
	}
	multiwords := []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo", Location: whole}}
	sentenceValue := analyzer.Sentence{Text: sentence, Tokens: tokens, MultiwordTokens: multiwords}
	for _, ordinal := range []int64{3, 4, 5} {
		start, end, ok := OccurrenceAnchorSpan(sentenceValue, ordinal, tokens[ordinal].Surface)
		require.True(t, ok)
		assert.Equal(t, "dirglielo", string([]rune(sentence)[start:end]))
	}

	t.Run("italian della", func(t *testing.T) {
		const dellaSentence = "Il libro della ragazza è qui ."
		whole := analyzer.SourceLocation{StartOffset: 9, EndOffset: 14}
		word := func(surface string) analyzer.Token { return analyzer.Token{Surface: surface, Location: whole} }
		dellaTokens := []analyzer.Token{
			tokenAt("Il", 0, 2), tokenAt("libro", 3, 8), word("di"), word("la"),
			tokenAt("ragazza", 15, 22), tokenAt("è", 23, 24), tokenAt("qui", 25, 28), tokenAt(".", 29, 30),
		}
		value := analyzer.Sentence{
			Text: dellaSentence, Tokens: dellaTokens,
			MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "della", Location: whole}},
		}
		for _, ordinal := range []int64{2, 3} {
			start, end, ok := OccurrenceAnchorSpan(value, ordinal, dellaTokens[ordinal].Surface)
			require.True(t, ok)
			assert.Equal(t, "della", string([]rune(dellaSentence)[start:end]))
		}
	})
	t.Run("greek στο", func(t *testing.T) {
		const greekSentence = "Το βιβλίο στο τραπέζι ."
		runes := []rune(greekSentence)
		startRune := strings.Index(greekSentence, "στο")
		require.NotEqual(t, -1, startRune)
		startIndex := len([]rune(greekSentence[:startRune]))
		whole := analyzer.SourceLocation{StartOffset: uint64(startIndex), EndOffset: uint64(startIndex + 3)}
		greekTokens := []analyzer.Token{
			tokenAt("Το", 0, 2), tokenAt("βιβλίο", 3, 10),
			{Surface: "σ", Location: whole},
			{Surface: "το", Location: whole},
			tokenAt("τραπέζι", uint64(startIndex+4), uint64(len(runes))),
		}
		value := analyzer.Sentence{
			Text: greekSentence, Tokens: greekTokens,
			MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 2, LastWord: 3, WrittenForm: "στο", Location: whole}},
		}
		for _, ordinal := range []int64{2, 3} {
			start, end, ok := OccurrenceAnchorSpan(value, ordinal, greekTokens[ordinal].Surface)
			require.True(t, ok)
			assert.Equal(t, "στο", string([]rune(greekSentence)[start:end]))
		}
	})
}

// TestOccurrenceAnchorSpanFallbackAndInvalidOffsets pins ADR 0198 decision 5:
// an occurrence without persisted offsets anchors by the ADR 0102 surface
// fallback; persisted offsets that fail verification never fall back to another
// occurrence.
func TestOccurrenceAnchorSpanFallbackAndInvalidOffsets(t *testing.T) {
	const sentence = "Das Haus ist ein Haus ."
	t.Run("unknown token offsets use the surface fallback", func(t *testing.T) {
		tokens := []analyzer.Token{{Surface: "Das"}, {Surface: "Haus"}, {Surface: "ist"}, {Surface: "ein"}, {Surface: "Haus"}, {Surface: "."}}
		value := analyzer.Sentence{Text: sentence, Tokens: tokens}
		assert.False(t, OccurrenceHasPersistedOffsets(value, 4))
		start, end, ok := OccurrenceAnchorSpan(value, 4, "Haus")
		require.True(t, ok)
		assert.Equal(t, "Haus", string([]rune(sentence)[start:end]))
	})
	t.Run("stale offsets reject without falling back to another occurrence", func(t *testing.T) {
		tokens := spaceTokens(t, sentence)
		tokens[4] = tokenAt("Haus", 0, 4)
		value := analyzer.Sentence{Text: sentence, Tokens: tokens}
		assert.True(t, OccurrenceHasPersistedOffsets(value, 4))
		_, _, ok := OccurrenceAnchorSpan(value, 4, "Haus")
		assert.False(t, ok, "a stale occurrence must not bold the earlier Haus")
	})
}

// TestTrimmedByteSpanAccountsForLeadingWhitespace pins ADR 0198 decision 1's
// conversion from the persisted source sentence to the card's trimmed text.
func TestTrimmedByteSpanAccountsForLeadingWhitespace(t *testing.T) {
	value := analyzer.Sentence{
		Text:     "  Das Haus steht dort.",
		Location: analyzer.SourceLocation{StartOffset: 100, EndOffset: 122},
		Tokens:   []analyzer.Token{tokenAt("Haus", 106, 110)},
	}
	start, end, ok := OccurrenceAnchorSpan(value, 0, "Haus")
	require.True(t, ok)
	assert.Equal(t, uint64(106), start)
	assert.Equal(t, uint64(110), end)
	trimmedStart, trimmedEnd, ok := TrimmedByteSpan(value, start, end)
	require.True(t, ok)
	assert.Equal(t, "Haus", strings.TrimSpace(value.Text)[trimmedStart:trimmedEnd])
}

// TestOccurrenceAnchorSpanEdgeCases pins the empty-target, unknown
// Multiword-offset and unverifiable written-form branches.
func TestOccurrenceAnchorSpanEdgeCases(t *testing.T) {
	const sentence = "Mario non vuole dirglielo domani ."
	whole := analyzer.SourceLocation{StartOffset: 16, EndOffset: 25}
	word := func(surface string) analyzer.Token { return analyzer.Token{Surface: surface, Location: whole} }
	tokens := []analyzer.Token{
		tokenAt("Mario", 0, 5), tokenAt("non", 6, 9), tokenAt("vuole", 10, 15),
		word("dire"), word("gli"), word("lo"), tokenAt("domani", 26, 32), tokenAt(".", 33, 34),
	}
	t.Run("an empty target uses the occurrence surface", func(t *testing.T) {
		value := analyzer.Sentence{Text: sentence, Tokens: tokens}
		start, end, ok := OccurrenceAnchorSpan(value, 6, "")
		require.True(t, ok)
		assert.Equal(t, "domani", string([]rune(sentence)[start:end]))
		assert.False(t, OccurrenceHasPersistedOffsets(value, -1))
		assert.False(t, OccurrenceHasPersistedOffsets(value, 99))
	})
	t.Run("a Multiword with unknown offsets falls back", func(t *testing.T) {
		value := analyzer.Sentence{
			Text: sentence, Tokens: tokens,
			MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirglielo"}},
		}
		assert.False(t, OccurrenceHasPersistedOffsets(value, 3))
		_, _, ok := OccurrenceAnchorSpan(value, 3, "dire")
		assert.False(t, ok)
	})
	t.Run("a written form the sentence text does not carry is rejected", func(t *testing.T) {
		value := analyzer.Sentence{
			Text: sentence, Tokens: tokens,
			MultiwordTokens: []analyzer.MultiwordToken{{FirstWord: 3, LastWord: 5, WrittenForm: "dirgliela", Location: whole}},
		}
		_, _, ok := OccurrenceAnchorSpan(value, 3, "dire")
		assert.False(t, ok)
	})
	t.Run("empty targets never fall back", func(t *testing.T) {
		value := analyzer.Sentence{Text: sentence}
		_, _, ok := OccurrenceAnchorSpan(value, 0, "")
		assert.False(t, ok)
	})
	t.Run("out-of-bounds document spans are rejected", func(t *testing.T) {
		_, _, ok := documentSpanFromBytes(analyzer.Sentence{Text: sentence}, -1, 2)
		assert.False(t, ok)
	})
}

// TestTrimmedByteSpanRejectsInvalidSpans pins the conversion guards.
func TestTrimmedByteSpanRejectsInvalidSpans(t *testing.T) {
	sentence := analyzer.Sentence{Text: "  Das Haus steht dort.", Location: analyzer.SourceLocation{StartOffset: 100, EndOffset: 122}}
	for _, test := range []struct {
		name       string
		start, end uint64
	}{
		{name: "start before sentence", start: 99, end: 110},
		{name: "end before start", start: 112, end: 110},
		{name: "inside leading whitespace", start: 100, end: 101},
		{name: "end past trimmed text", start: 106, end: 200},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, _, ok := TrimmedByteSpan(sentence, test.start, test.end)
			assert.False(t, ok)
		})
	}
	t.Run("a span at the end of the trimmed text is bytes at its end", func(t *testing.T) {
		trimmed := strings.TrimSpace(sentence.Text)
		start, end, ok := TrimmedByteSpan(sentence, 100+uint64(len([]rune(sentence.Text)))-1, 100+uint64(len([]rune(sentence.Text))))
		require.True(t, ok)
		assert.Equal(t, len(trimmed)-1, start)
		assert.Equal(t, len(trimmed), end)
	})
	t.Run("an empty span at the end is allowed", func(t *testing.T) {
		length := uint64(len([]rune(sentence.Text)))
		atEnd := 100 + length - 1
		start, end, ok := TrimmedByteSpan(sentence, atEnd, atEnd)
		require.True(t, ok)
		assert.Equal(t, start, end)
	})
	t.Run("reversed rune offsets are rejected", func(t *testing.T) {
		_, _, ok := runeOffsetsToBytes("abc", 2, 1)
		assert.False(t, ok)
	})
	t.Run("a start outside the text is rejected", func(t *testing.T) {
		_, _, ok := runeOffsetsToBytes("abc", 4, 4)
		assert.False(t, ok)
	})
}
