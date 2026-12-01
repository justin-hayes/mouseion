package sentencequality

import (
	"strings"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// AnchorSpan returns the document-absolute code-point span of the text a card
// bolds for target in sentence, under the same rule ScoreSentenceQuality
// applies: the first bounded case-folded word occurrence, else the first token
// whose clean surface matches, a word inside a Multiword token anchoring to the
// written form. It reports false when the target is not present as a word.
func AnchorSpan(sentence analyzer.Sentence, target string) (start, end uint64, ok bool) {
	startByte, endByte, ok := targetSpan(sentence.Text, textmatch.CleanLexicalSurface(target), sentence.Tokens, sentence.Location.StartOffset, sentence.MultiwordTokens)
	if !ok {
		return 0, 0, false
	}
	startRunes, startErr := checked.Uint64FromInt(utf8.RuneCountInString(sentence.Text[:startByte]))
	endRunes, endErr := checked.Uint64FromInt(utf8.RuneCountInString(sentence.Text[:endByte]))
	if startErr != nil || endErr != nil {
		return 0, 0, false
	}
	return sentence.Location.StartOffset + startRunes, sentence.Location.StartOffset + endRunes, true
}

func targetIndex(sentence, target string, tokens []analyzer.Token, sentenceStartOffset uint64, multiwords []analyzer.MultiwordToken) int {
	start, _, ok := targetSpan(sentence, textmatch.CleanLexicalSurface(target), tokens, sentenceStartOffset, multiwords)
	if ok {
		return start
	}
	return -1
}

func targetSpan(sentence, target string, tokens []analyzer.Token, sentenceStartOffset uint64, multiwords []analyzer.MultiwordToken) (int, int, bool) {
	if start, end, ok := textmatch.FoldedWordSpan(sentence, target); ok {
		return start, end, true
	}
	return tokenAnchorSpan(sentence, target, tokens, sentenceStartOffset, multiwords)
}

// tokenAnchorSpan anchors target on the first persisted token, in sentence
// order, whose cleaned surface case-folds equal to it. Token offsets are
// document-absolute Unicode code points; the span is taken relative to the
// sentence's persisted start offset and converted to byte offsets in the
// sentence text. An elided or inversion-hyphen target (l'homme, d'accord,
// va-t-il) has no word boundary for the word-bounded matcher, but its own token
// does carry the exact span (ADR 0102).
//
// The span is accepted only when the sentence text at that span, cleaned the
// same way, case-folds equal to the target. That check rejects stale or
// inconsistent offsets and a Multiword token's words, which all carry the
// written token's span. A word that sits inside one of the sentence's
// multiwords anchors to that written token's span instead, when the sentence
// text there is the written form: the target dire in dirglielo anchors to
// dirglielo.
func tokenAnchorSpan(sentence, target string, tokens []analyzer.Token, sentenceStartOffset uint64, multiwords []analyzer.MultiwordToken) (int, int, bool) {
	if target == "" || len(tokens) == 0 {
		return 0, 0, false
	}
	for ordinal, token := range tokens {
		if !strings.EqualFold(textmatch.CleanLexicalSurface(token.Surface), target) {
			continue
		}
		if multiword, inside := multiwordOf(multiwords, ordinal); inside {
			return writtenFormSpan(sentence, multiword, sentenceStartOffset)
		}
		start, end, ok := tokenSpanBytes(sentence, token.Location.StartOffset, token.Location.EndOffset, sentenceStartOffset)
		if !ok || !strings.EqualFold(textmatch.CleanLexicalSurface(sentence[start:end]), target) {
			return 0, 0, false
		}
		return start, end, true
	}
	return 0, 0, false
}

// multiwordOf is the Multiword token whose words include the token at ordinal.
func multiwordOf(multiwords []analyzer.MultiwordToken, ordinal int) (analyzer.MultiwordToken, bool) {
	for _, multiword := range multiwords {
		if ordinal >= 0 && uint64(ordinal) >= uint64(multiword.FirstWord) && uint64(ordinal) <= uint64(multiword.LastWord) {
			return multiword, true
		}
	}
	return analyzer.MultiwordToken{}, false
}

// writtenFormSpan is the byte span of a Multiword token's written form in the
// sentence, accepted only when the sentence text there is that written form.
func writtenFormSpan(sentence string, multiword analyzer.MultiwordToken, sentenceStartOffset uint64) (int, int, bool) {
	start, end, ok := tokenSpanBytes(sentence, multiword.Location.StartOffset, multiword.Location.EndOffset, sentenceStartOffset)
	if !ok || start == end || sentence[start:end] != multiword.WrittenForm {
		return 0, 0, false
	}
	return start, end, true
}

// WrittenFormOf is the written form of the Multiword token the word at ordinal
// belongs to, or "" when the word is an ordinary token.
func WrittenFormOf(multiwords []analyzer.MultiwordToken, ordinal int64) string {
	if ordinal < 0 {
		return ""
	}
	if multiword, inside := multiwordOf(multiwords, int(ordinal)); inside {
		return multiword.WrittenForm
	}
	return ""
}

// tokenSpanBytes converts a token's document-absolute code-point span to byte
// offsets within sentence, relative to sentenceStartOffset. It reports false
// when the offsets do not describe a span inside the sentence text.
func tokenSpanBytes(sentence string, start, end, sentenceStartOffset uint64) (int, int, bool) {
	if start < sentenceStartOffset || end < start {
		return 0, 0, false
	}
	byteOffsets := make([]int, 0, utf8.RuneCountInString(sentence)+1)
	for offset := range sentence {
		byteOffsets = append(byteOffsets, offset)
	}
	byteOffsets = append(byteOffsets, len(sentence))
	relativeStart, relativeEnd := start-sentenceStartOffset, end-sentenceStartOffset
	if relativeStart >= uint64(len(byteOffsets)) || relativeEnd >= uint64(len(byteOffsets)) {
		return 0, 0, false
	}
	return byteOffsets[relativeStart], byteOffsets[relativeEnd], true
}
