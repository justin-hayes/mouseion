package sentencequality

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// AnchorSpan returns the document-absolute code-point span of the text a card
// bolds in sentence. It accepts either a surface target, using the ADR 0102
// surface matcher for a caller with no occurrence, or an occurrence token
// ordinal with an optional target surface, using OccurrenceAnchorSpan.
func AnchorSpan(sentence analyzer.Sentence, args ...any) (start, end uint64, ok bool) {
	ordinal := int64(-1)
	hasOrdinal, hasTarget := false, false
	target := ""
	for _, arg := range args {
		switch value := arg.(type) {
		case string:
			target, hasTarget = value, true
		case int:
			ordinal, hasOrdinal = int64(value), true
		case int64:
			ordinal, hasOrdinal = value, true
		}
	}
	if hasOrdinal {
		return occurrenceAnchorSpan(sentence, ordinal, target)
	}
	if !hasTarget {
		return 0, 0, false
	}
	return fallbackAnchorSpan(sentence, textmatch.CleanLexicalSurface(target))
}

// OccurrenceAnchorSpan returns the document-absolute code-point span a card
// bolds for the occurrence at tokenOrdinal in sentence (ADR 0198 decisions 1–5).
// The occurrence anchors on its own persisted token span, verified against the
// sentence text with CleanLexicalSurface. A word inside a Multiword token
// anchors to the token's written form (ADR 0150). When the occurrence has no
// persisted offsets — a sentence with no tokens, a token whose offsets are
// unknown, an ordinal outside the sentence — the ADR 0102 surface matcher is
// the fallback. Offsets that are present but fail verification are not
// replaced by surface matching: the function reports false, so Study rejects
// the occurrence and a card renders without a bold target.
func OccurrenceAnchorSpan(sentence analyzer.Sentence, tokenOrdinal int64, target string) (start, end uint64, ok bool) {
	return occurrenceAnchorSpan(sentence, tokenOrdinal, target)
}

func occurrenceAnchorSpan(sentence analyzer.Sentence, tokenOrdinal int64, target string) (start, end uint64, ok bool) {
	surface := textmatch.CleanLexicalSurface(target)
	if surface == "" && tokenOrdinal >= 0 && tokenOrdinal < int64(len(sentence.Tokens)) {
		surface = textmatch.CleanLexicalSurface(sentence.Tokens[tokenOrdinal].Surface)
	}
	if tokenOrdinal < 0 || tokenOrdinal >= int64(len(sentence.Tokens)) {
		return AnchorSpan(sentence, surface)
	}
	token := sentence.Tokens[tokenOrdinal]
	if isUnknownLocation(token.Location) {
		return AnchorSpan(sentence, surface)
	}
	if multiword, inside := multiwordOf(sentence.MultiwordTokens, int(tokenOrdinal)); inside {
		if isUnknownLocation(multiword.Location) {
			return AnchorSpan(sentence, surface)
		}
		startByte, endByte, anchored := writtenFormSpan(sentence.Text, multiword, sentence.Location.StartOffset)
		if !anchored {
			return 0, 0, false
		}
		return documentSpanFromBytes(sentence, startByte, endByte)
	}
	startByte, endByte, anchored := tokenSpanBytes(sentence.Text, token.Location.StartOffset, token.Location.EndOffset, sentence.Location.StartOffset)
	if !anchored || surface == "" ||
		!strings.EqualFold(textmatch.CleanLexicalSurface(sentence.Text[startByte:endByte]), surface) {
		return 0, 0, false
	}
	return documentSpanFromBytes(sentence, startByte, endByte)
}

// OccurrenceHasPersistedOffsets reports whether the occurrence at tokenOrdinal
// has offsets to verify: its token is present with a known location and, when
// it is a word inside a Multiword token, that token's written-form location is
// known too. An occurrence without persisted offsets uses the surface
// fallback. An occurrence whose offsets are present but fail verification is
// not a fallback case.
func OccurrenceHasPersistedOffsets(sentence analyzer.Sentence, tokenOrdinal int64) bool {
	if tokenOrdinal < 0 || tokenOrdinal >= int64(len(sentence.Tokens)) {
		return false
	}
	token := sentence.Tokens[tokenOrdinal]
	if isUnknownLocation(token.Location) {
		return false
	}
	if multiword, inside := multiwordOf(sentence.MultiwordTokens, int(tokenOrdinal)); inside {
		return !isUnknownLocation(multiword.Location)
	}
	return true
}

// TrimmedByteSpan converts a document-absolute code-point span to byte offsets
// within strings.TrimSpace(sentence.Text). The card shows the trimmed source
// sentence, so the conversion removes any leading whitespace trimming dropped
// from the offsets and checks the span lies inside the trimmed text.
func TrimmedByteSpan(sentence analyzer.Sentence, start, end uint64) (int, int, bool) {
	if start < sentence.Location.StartOffset || end < start {
		return 0, 0, false
	}
	trimmed := strings.TrimSpace(sentence.Text)
	leading, err := checked.Uint64FromInt(utf8.RuneCountInString(sentence.Text) - utf8.RuneCountInString(strings.TrimLeftFunc(sentence.Text, unicode.IsSpace)))
	if err != nil {
		return 0, 0, false
	}
	relativeStart := start - sentence.Location.StartOffset
	relativeEnd := end - sentence.Location.StartOffset
	if relativeStart < leading {
		return 0, 0, false
	}
	trimmedStart := relativeStart - leading
	trimmedEnd := relativeEnd - leading
	length, err := checked.Uint64FromInt(utf8.RuneCountInString(trimmed))
	if err != nil || trimmedEnd > length {
		return 0, 0, false
	}
	return runeOffsetsToBytes(trimmed, trimmedStart, trimmedEnd)
}

func runeOffsetsToBytes(text string, startRune, endRune uint64) (int, int, bool) {
	if endRune < startRune {
		return 0, 0, false
	}
	startByte, endByte := -1, -1
	index := uint64(0)
	for offset := range text {
		if index == startRune {
			startByte = offset
		}
		if index == endRune {
			endByte = offset
		}
		index++
	}
	if index == startRune {
		startByte = len(text)
	}
	if index == endRune {
		endByte = len(text)
	}
	if startByte < 0 || endByte < 0 {
		return 0, 0, false
	}
	return startByte, endByte, true
}

func isUnknownLocation(location analyzer.SourceLocation) bool {
	return location.StartOffset == 0 && location.EndOffset == 0
}

func fallbackAnchorSpan(sentence analyzer.Sentence, cleanTarget string) (start, end uint64, ok bool) {
	if cleanTarget == "" {
		return 0, 0, false
	}
	startByte, endByte, ok := targetSpan(sentence.Text, cleanTarget, sentence.Tokens, sentence.Location.StartOffset, sentence.MultiwordTokens)
	if !ok {
		return 0, 0, false
	}
	return documentSpanFromBytes(sentence, startByte, endByte)
}

func documentSpanFromBytes(sentence analyzer.Sentence, startByte, endByte int) (start, end uint64, ok bool) {
	if startByte < 0 || endByte < startByte || endByte > len(sentence.Text) {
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
