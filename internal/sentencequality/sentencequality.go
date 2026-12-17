// Package sentencequality scores candidate sentences as representative
// vocabulary examples. It owns the accept/reject gate and the ranking the
// prepared deck and the Reading freeze share (ADR 0106 §2): the generic text
// criteria, each language's boundary rules and the German, Italian, Modern
// Greek and French GDEX overlays (ADR 0062).
package sentencequality

import (
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/gdex"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// GateVersion identifies the accept/reject rules this package applies. A
// Reading snapshot records the version that admitted each frozen identity, so a
// later gate change never rewrites an active or historical snapshot: a learner
// rereads a Book to adopt a corrected gate (ADR 0106 §3).
//
// Bump GateVersion whenever a change can alter whether a sentence is accepted:
// a knock-out criterion, the minimum score, a language's boundary rule, or a
// language's GDEX overlay. A change that only affects the ranking among accepted
// sentences, or only the recorded reasons, leaves every accept/reject outcome
// unchanged and must not bump it.
//
// Version 3 applies the list and page-marker checks to each source line, so an
// authorial LF alone no longer rejects an otherwise complete sentence.
// Version 4 adds the Italian GDEX overlay, whose pro-drop knock-out and
// deictic penalties can reject a sentence the generic rubric accepted.
// Version 5 makes the Greek question mark (U+003B and U+037E) a terminal
// boundary for Modern Greek, so a question can now be accepted.
// Version 6 adds the Modern Greek GDEX overlay, whose pro-drop knock-out and
// clitic-aware deictic penalties can reject or rank out a sentence the generic
// rubric accepted.
// Version 7 adds the French GDEX overlay, whose wider subject relations and
// deictic penalties can reject a sentence the generic rubric accepted.
const GateVersion = 7

const (
	minimumSentenceWords         = 6
	maximumSentenceWords         = 50
	maximumSentenceCharacters    = 400
	minimumSentenceScore         = 70
	reasonNoFiniteVerbAndSubject = "no finite verb and subject"
)

// SentenceQuality is the deterministic result of scoring one sentence. Score is
// in [0, 100]. A sentence that fails the gate has Accepted false; a rejected
// sentence scores zero. Reasons explains every award and rejection, and
// GDEXScore carries the German GDEX gradual score when a parse was available.
type SentenceQuality struct {
	Accepted  bool
	Score     int
	Reasons   []string
	GDEXScore float64
}

// ScoreSentenceQuality applies a deliberately small, explainable gate using only
// the sentence's text, tokens, source location and Multiword tokens, the
// selected target form and, for German, Italian, Modern Greek and French, the
// persisted dependency parse. A target that is a word inside a Multiword token
// anchors to its written form. The sentence's Named entities make those GDEX
// overlays count spans beside PROPN words (ADR 0148).
func ScoreSentenceQuality(language, target string, args ...any) SentenceQuality {
	firstEncounter, sentence, ordinal, ok := scoreCallArguments(target, args)
	if !ok {
		return SentenceQuality{Reasons: []string{"invalid scoring arguments"}}
	}
	var quality SentenceQuality
	if ordinal == nil {
		quality = ScoreGenericSentenceQuality(language, target, firstEncounter, sentence)
	} else {
		quality = ScoreGenericSentenceQuality(language, target, firstEncounter, sentence, *ordinal)
	}
	scoreGDEXQuality(language, &quality, strings.TrimSpace(sentence.Text), target, sentence.Tokens, sentence.Entities)
	quality.Accepted = quality.Score >= minimumSentenceScore && !containsRejection(quality.Reasons)
	return quality
}

// ScoreGenericSentenceQuality applies the rubric every language shares: the
// text, target, location and boundary criteria, with the language selecting
// only the boundary rule. ScoreSentenceQuality adds the language's GDEX overlay,
// if any. The GDEX measurement harness scores both sides explicitly so its
// before/after comparison stays reproducible after an overlay ships.
func ScoreGenericSentenceQuality(language, target string, args ...any) SentenceQuality {
	firstEncounter, sentence, ordinal, ok := scoreCallArguments(target, args)
	if !ok {
		return SentenceQuality{Reasons: []string{"invalid scoring arguments"}}
	}
	return scoreGenericSentenceQuality(language, target, firstEncounter, sentence, ordinal)
}

func scoreGenericSentenceQuality(language, target string, firstEncounter int64, sentence analyzer.Sentence, occurrenceTokenOrdinal *int64) SentenceQuality {
	text := strings.TrimSpace(sentence.Text)
	quality := SentenceQuality{Reasons: make([]string, 0, 8)}
	scoreLengthQuality(&quality, text)
	scoreTargetQuality(&quality, text, target, sentence, occurrenceTokenOrdinal)
	scoreSourceLocationQuality(&quality, firstEncounter)
	scoreBoundaryQuality(&quality, language, text)
	scoreStructuralNoiseQuality(&quality, text)
	quality.Accepted = quality.Score >= minimumSentenceScore && !containsRejection(quality.Reasons)
	return quality
}

// scoreCallArguments reads a scoring call's optional arguments. A caller
// supplies the first-encounter offset, the sentence and, when it knows its
// occurrence, the occurrence's token ordinal before or after the sentence. A
// call with no occurrence keeps the surface fallback.
func scoreCallArguments(target string, args []any) (int64, analyzer.Sentence, *int64, bool) {
	var integers []int64
	var sentence analyzer.Sentence
	hasSentence := false
	for _, arg := range args {
		switch value := arg.(type) {
		case int:
			integers = append(integers, int64(value))
		case int64:
			integers = append(integers, value)
		case analyzer.Sentence:
			sentence, hasSentence = value, true
		}
	}
	if !hasSentence || len(integers) == 0 || len(integers) > 2 {
		return 0, analyzer.Sentence{}, nil, false
	}
	if len(integers) == 1 {
		return integers[0], sentence, nil, true
	}
	ordinal := integers[1]
	firstEncounter := integers[0]
	if _, _, ok := OccurrenceAnchorSpan(sentence, ordinal, target); !ok {
		if _, _, fallbackOK := OccurrenceAnchorSpan(sentence, integers[0], target); fallbackOK {
			ordinal, firstEncounter = integers[0], integers[1]
		}
	}
	return firstEncounter, sentence, &ordinal, true
}

// award grants points and records the matching acceptance reason.
func (quality *SentenceQuality) award(points int, reason string) {
	quality.Score += points
	quality.Reasons = append(quality.Reasons, reason)
}

// reject records a rejection reason without changing the score.
func (quality *SentenceQuality) reject(reason string) {
	quality.Reasons = append(quality.Reasons, reason)
}

// scoreLengthQuality applies the length gate: a fragmented or over-long
// sentence is rejected, otherwise it earns the base score and a context bonus
// when its word count sits in the useful window.
func scoreLengthQuality(quality *SentenceQuality, text string) {
	words := strings.Fields(text)
	if !utf8.ValidString(text) || len(words) < minimumSentenceWords {
		quality.reject("too short or fragmented")
		return
	}
	if sentenceTooLong(text) {
		quality.reject("too long")
		return
	}
	quality.award(30, "usable length")
	if len(words) >= 8 && len(words) <= 30 {
		quality.award(10, "useful context window")
	}
}

// scoreTargetQuality requires the selected target to appear as a whole word.
// With an occurrence token ordinal the occurrence anchors on its own persisted
// span (ADR 0198 decision 6); a caller with no occurrence keeps the surface
// matcher as its fallback.
func scoreTargetQuality(quality *SentenceQuality, text, target string, sentence analyzer.Sentence, occurrenceTokenOrdinal *int64) {
	if occurrenceTokenOrdinal != nil {
		if _, _, ok := OccurrenceAnchorSpan(sentence, *occurrenceTokenOrdinal, target); !ok {
			quality.reject("target not present as a word")
			return
		}
	} else if targetIndex(text, strings.TrimSpace(target), sentence.Tokens, sentence.Location.StartOffset, sentence.MultiwordTokens) < 0 {
		quality.reject("target not present as a word")
		return
	}
	quality.award(25, "target present")
}

// scoreSourceLocationQuality requires a valid first-encounter offset.
func scoreSourceLocationQuality(quality *SentenceQuality, firstEncounter int64) {
	if firstEncounter < 0 || firstEncounter == math.MaxInt64 {
		quality.reject("invalid source location")
		return
	}
	quality.award(15, "valid source location")
}

// scoreBoundaryQuality requires a terminal sentence boundary and, for
// languages that capitalise sentences, a capitalised or quoted start.
func scoreBoundaryQuality(quality *SentenceQuality, language, text string) {
	if !hasCompleteBoundary(language, text) {
		quality.reject("incomplete sentence boundaries")
		return
	}
	quality.award(20, "complete sentence boundaries")
}

// scoreStructuralNoiseQuality rejects headings, boilerplate and extraction
// anomalies that pass the length gate.
func scoreStructuralNoiseQuality(quality *SentenceQuality, text string) {
	if structuralNoise(text) {
		quality.reject("structural noise or boilerplate")
		return
	}
	quality.award(10, "no obvious structural noise")
}

// scoreGDEXQuality overlays a language's GDEX grader. It contributes the
// grader score and merges its reasons, and a rejected grade zeroes the score.
// Other languages, and calls without a dependency parse, keep only the text
// criteria scored above.
func scoreGDEXQuality(language string, quality *SentenceQuality, text, target string, tokens []analyzer.Token, entities []analyzer.NamedEntity) {
	if tokens == nil {
		return
	}
	parsed := analyzer.Sentence{Text: text, Tokens: tokens, Entities: entities}
	targetIndices := gdexTargetIndices(target, tokens)
	var gdexQuality gdex.SentenceQuality
	switch {
	case isGerman(language):
		gdexQuality = gdex.ScoreSentenceQuality(parsed, targetIndices)
	case isItalian(language):
		gdexQuality = gdex.ScoreItalianSentenceQuality(parsed, targetIndices)
	case isModernGreek(language):
		gdexQuality = gdex.ScoreGreekSentenceQuality(parsed, targetIndices)
	case isFrench(language):
		gdexQuality = gdex.ScoreFrenchSentenceQuality(parsed, targetIndices)
	default:
		return
	}
	quality.GDEXScore = gdexQuality.Score
	for _, reason := range gdexQuality.Reasons {
		if !slices.Contains(quality.Reasons, reason) {
			quality.Reasons = append(quality.Reasons, reason)
		}
	}
	if !gdexQuality.Accepted {
		quality.Score = 0
		if !slices.Contains(quality.Reasons, reasonNoFiniteVerbAndSubject) {
			quality.Reasons = append(quality.Reasons, reasonNoFiniteVerbAndSubject)
		}
	}
}

// gdexTargetIndices reports the token ordinals whose lexical surface matches the
// selected target.
func gdexTargetIndices(target string, tokens []analyzer.Token) []int {
	targetIndices := make([]int, 0, 1)
	cleanTarget := textmatch.CleanLexicalSurface(target)
	for index, token := range tokens {
		if cleanTarget != "" && strings.EqualFold(textmatch.CleanLexicalSurface(token.Surface), cleanTarget) {
			targetIndices = append(targetIndices, index)
		}
	}
	return targetIndices
}

func isGerman(language string) bool {
	return canonicalization.NormalizeLanguage(language) == "de"
}

func isItalian(language string) bool {
	return canonicalization.NormalizeLanguage(language) == "it"
}

func isModernGreek(language string) bool {
	return canonicalization.NormalizeLanguage(language) == "el"
}

func isFrench(language string) bool {
	return canonicalization.NormalizeLanguage(language) == "fr"
}

func sentenceTooLong(text string) bool {
	text = strings.TrimSpace(text)
	return len(strings.Fields(text)) > maximumSentenceWords || utf8.RuneCountInString(text) > maximumSentenceCharacters
}

func containsRejection(reasons []string) bool {
	for _, reason := range reasons {
		switch reason {
		case "too short or fragmented", "too long", "target not present as a word", "invalid source location", "incomplete sentence boundaries", "structural noise or boilerplate", reasonNoFiniteVerbAndSubject:
			return true
		}
	}
	return false
}

func hasCompleteBoundary(language, text string) bool {
	if text == "" {
		return false
	}
	if cardpolicy.For(language).SentenceBoundary == cardpolicy.BoundaryTerminalMark {
		// Greek editions start sentences in lowercase, so only the terminal
		// boundary is required. The source terminators are the full stop, the
		// semicolon / Greek question mark (U+037E) and the raised dot / ano
		// teleia (U+00B7 / U+0387). The generic dialogue and closing-quote forms
		// are deliberately outside this rule.
		last, _ := utf8.DecodeLastRuneInString(text)
		return strings.ContainsRune(".;\u037e·\u0387", last)
	}
	marks := terminalMarks
	if isModernGreek(language) {
		// Modern Greek questions end in the ASCII semicolon (U+003B) or the
		// Greek question mark (U+037E). The ano teleia is not a terminal.
		marks = modernGreekTerminalMarks
	}
	if !hasCompleteEnding(text, marks) {
		return false
	}
	return acceptedSentenceStart(text)
}

const (
	dialogueDashes           = "—–―"
	dialogueSpaces           = " \u00a0\u202f"
	openingStarts            = "\"'“„«"
	closingQuotes            = "»”\"’"
	terminalMarks            = ".!?…"
	modernGreekTerminalMarks = ".!?…;\u037e"
)

// hasCompleteEnding reports whether text closes with one of marks, or a mark
// followed by one or more closing quotation marks that may be separated by
// dialogue spaces.
func hasCompleteEnding(text, marks string) bool {
	end := len(text)
	for end > 0 {
		quote, size := utf8.DecodeLastRuneInString(text[:end])
		if !strings.ContainsRune(closingQuotes, quote) {
			break
		}
		end -= size
		for end > 0 {
			space, spaceSize := utf8.DecodeLastRuneInString(text[:end])
			if !strings.ContainsRune(dialogueSpaces, space) {
				break
			}
			end -= spaceSize
		}
	}
	if end == 0 {
		return false
	}
	last, _ := utf8.DecodeLastRuneInString(text[:end])
	return strings.ContainsRune(marks, last)
}

// acceptedSentenceStart reports whether text starts with an accepted sentence
// opening: a capital, a digit or an opening quotation mark. A dialogue dash may
// precede it when a dialogue space separates the two.
func acceptedSentenceStart(text string) bool {
	first, size := utf8.DecodeRuneInString(text)
	if strings.ContainsRune(dialogueDashes, first) {
		space, spaceSize := utf8.DecodeRuneInString(text[size:])
		if !strings.ContainsRune(dialogueSpaces, space) {
			return false
		}
		first, _ = utf8.DecodeRuneInString(text[size+spaceSize:])
	}
	return unicode.IsUpper(first) || unicode.IsNumber(first) || strings.ContainsRune(openingStarts, first)
}

func structuralNoise(text string) bool {
	lower := strings.ToLower(strings.TrimSpace(text))
	for _, marker := range []string{"table of contents", "inhaltsverzeichnis", "bibliography", "bibliografie", "references", "literaturverzeichnis", "notes", "anmerkungen", "footnote", "endnote", "chapter", "kapitel", "section", "abschnitt"} {
		if structuralHeading(lower, marker) {
			return true
		}
	}
	return strings.Contains(lower, "all rights reserved") || strings.Contains(lower, "project gutenberg") ||
		strings.Contains(lower, ".....") || strings.Count(text, "\t") >= 2 ||
		listOrPageFragment(text) || citationDense(text) || extractionAnomaly(text)
}

// listOrPageFragment applies the list and page-marker content checks to every
// source line. A newline alone is not structural noise: a complete analyzer
// sentence may legitimately cross authorial line breaks (ADR 0103).
func listOrPageFragment(text string) bool {
	trimmed := strings.TrimSpace(text)
	if trimmed == "" {
		return true
	}
	for line := range strings.SplitSeq(trimmed, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if listOrPageMarker(line) {
			return true
		}
	}
	return false
}

// listOrPageMarker reports whether one trimmed source line is a bullet, a
// numbered item or a page fragment.
func listOrPageMarker(line string) bool {
	if strings.HasPrefix(line, "•") || strings.HasPrefix(line, "- ") || strings.HasPrefix(line, "* ") {
		return true
	}
	fields := strings.Fields(line)
	if len(fields) <= 12 && len(fields) > 0 {
		prefix := strings.TrimRight(fields[0], ".)")
		if _, err := fmt.Sscan(prefix, new(int)); err == nil {
			return true
		}
	}
	allDigits := true
	for _, r := range strings.Trim(line, "-–— ") {
		if !unicode.IsDigit(r) {
			allDigits = false
			break
		}
	}
	return allDigits
}

func citationDense(text string) bool {
	brackets := strings.Count(text, "[") + strings.Count(text, "]")
	years := 0
	for year := 1500; year <= 2099; year++ {
		if strings.Contains(text, strconv.Itoa(year)) {
			years++
		}
	}
	lower := strings.ToLower(text)
	citationMarkers := strings.Count(lower, " et al.") + strings.Count(lower, "doi:") + strings.Count(lower, " pp.") + strings.Count(lower, " vol.")
	return brackets >= 4 || years >= 2 || citationMarkers >= 2 || strings.Count(lower, "doi:") >= 1
}

func extractionAnomaly(text string) bool {
	controlOrReplacement := 0
	for _, r := range text {
		if r == unicode.ReplacementChar || (unicode.IsControl(r) && r != '\n' && r != '\t') {
			controlOrReplacement++
		}
	}
	words := strings.Fields(strings.ToLower(text))
	repeated := 0
	for i := 1; i < len(words); i++ {
		if strings.Trim(words[i], ".,;:!?") == strings.Trim(words[i-1], ".,;:!?") {
			repeated++
		}
	}
	return controlOrReplacement > 0 || repeated >= 3 || strings.Contains(text, "\u00ad \u00ad")
}

func structuralHeading(text, marker string) bool {
	if !strings.HasPrefix(text, marker) {
		return false
	}
	rest := strings.TrimSpace(strings.TrimPrefix(text, marker))
	return rest == "" || strings.ContainsRune(":.-–—0123456789", []rune(rest)[0])
}
