package sentencequality_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"
	"unicode"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// frenchGoldenPath is the committed French golden corpus. The opt-in Python
// gate reads the same file through the pinned models; this test is the
// deterministic default-CI companion (no models required). It covers both
// sections: the older anchoring corpus and the #3898 learner-outcome section.
const frenchGoldenPath = "../../nlp/tests/testdata/french_golden_corpus.json"

func loadFrenchGolden(t *testing.T) goldenCorpus {
	t.Helper()
	return loadGoldenCorpus(t, frenchGoldenPath)
}

// frenchTokenAt returns the ordinal and token a target names. TokenMember names
// the word among the tokens that share the target's start (auquel is à +
// lequel), so selecting it never depends on the expected lemma, which the
// replay itself checks. A target inside one persisted token (dit-il) falls
// back to that token.
func frenchTokenAt(sentence analyzer.Sentence, target goldenTarget) (int, analyzer.Token, bool) {
	var candidates []int
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset == target.Span[0] {
			candidates = append(candidates, ordinal)
		}
	}
	if len(candidates) > 0 {
		member := 0
		if target.TokenMember != nil {
			member = *target.TokenMember
		}
		if member < 0 || member >= len(candidates) {
			return 0, analyzer.Token{}, false
		}
		ordinal := candidates[member]
		return ordinal, sentence.Tokens[ordinal], true
	}
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset <= target.Span[0] && target.Span[0] < token.Location.EndOffset {
			return ordinal, token, true
		}
	}
	return 0, analyzer.Token{}, false
}

// tokenContaining returns the one token that contains span.
func tokenContaining(sentence analyzer.Sentence, span [2]uint64) (analyzer.Token, bool) {
	for _, token := range sentence.Tokens {
		if token.Location.StartOffset <= span[0] && span[1] <= token.Location.EndOffset {
			return token, true
		}
	}
	return analyzer.Token{}, false
}

// multiwordContaining returns the one Multiword token that contains span.
func multiwordContaining(sentence analyzer.Sentence, span [2]uint64) (analyzer.MultiwordToken, bool) {
	for _, multiword := range sentence.MultiwordTokens {
		if multiword.Location.StartOffset <= span[0] && span[1] <= multiword.Location.EndOffset {
			return multiword, true
		}
	}
	return analyzer.MultiwordToken{}, false
}

// isWordRune mirrors textmatch.isWordRune: a word-bounded occurrence cannot
// start or end next to one of these.
func isWordRune(character rune) bool {
	return unicode.IsLetter(character) || unicode.IsNumber(character) ||
		unicode.IsMark(character) || strings.ContainsRune("'’‐‑-", character)
}

// foldedWordOccurrences counts the word-bounded, case-folded occurrences of
// target in text. A form repeated more than once cannot be located by
// AnchorSpan, which always takes the first occurrence.
func foldedWordOccurrences(text, target string) int {
	targetRunes := []rune(target)
	textRunes := []rune(text)
	if len(targetRunes) == 0 || len(targetRunes) > len(textRunes) {
		return 0
	}
	count := 0
	for index := 0; index+len(targetRunes) <= len(textRunes); index++ {
		end := index + len(targetRunes)
		if (index > 0 && isWordRune(textRunes[index-1])) || (end < len(textRunes) && isWordRune(textRunes[end])) {
			continue
		}
		if strings.EqualFold(string(textRunes[index:end]), target) {
			count++
		}
	}
	return count
}

// reviewedAnchor returns the text AnchorSpan should locate and the reviewed
// span it must land on. A target inside one persisted token (an inversion
// hyphen or clitic) anchors to that token, and one inside a Multiword token
// anchors to its written form: those are the explicit multiword exceptions.
func reviewedAnchor(sentence analyzer.Sentence, target goldenTarget) (string, [2]uint64) {
	if token, inside := tokenContaining(sentence, target.Span); inside {
		tokenSpan := [2]uint64{token.Location.StartOffset, token.Location.EndOffset}
		if multiword, inMultiword := multiwordContaining(sentence, tokenSpan); inMultiword &&
			(multiword.Location.StartOffset != target.Span[0] ||
				multiword.Location.EndOffset != target.Span[1]) {
			// A producer split gives each word its own span but keeps the
			// written Multiword token; AnchorSpan maps the word to the written
			// form, so the reviewed span is the Multiword's.
			return token.Surface, [2]uint64{multiword.Location.StartOffset, multiword.Location.EndOffset}
		}
		if tokenSpan != [2]uint64{target.Span[0], target.Span[1]} {
			return token.Surface, tokenSpan
		}
		return target.Form, [2]uint64{target.Span[0], target.Span[1]}
	}
	if multiword, inside := multiwordContaining(sentence, target.Span); inside &&
		(multiword.Location.StartOffset != target.Span[0] ||
			multiword.Location.EndOffset != target.Span[1]) {
		return multiword.WrittenForm, [2]uint64{multiword.Location.StartOffset, multiword.Location.EndOffset}
	}
	return target.Form, target.Span
}

// TestFrenchGoldenCompanion pins the deterministic Go decisions over the
// committed corpus: every target's eligibility, Go/Python canonical parity and
// card anchoring, plus the recorded Multiword-token and Named-entity spans the
// vocabulary decision consumes. It runs in default CI, without models. The
// allowlist records today's failing invariant per target by defect class; a
// target invariant that starts passing while still allowlisted fails the test,
// so each repair must delete its own record.
func TestFrenchGoldenCompanion(t *testing.T) {
	corpus := loadFrenchGolden(t)

	replay := &goldenReplay{
		allowlisted: map[string]goldenException{},
		evaluated:   map[string]bool{},
		failed:      map[string]bool{},
	}
	for _, item := range corpus.Allowlist {
		if item.Check == "go" {
			key := goldenTargetKey(item.Scope, item.ID, item.Span, exceptionMember(item), item.Invariant)
			require.NotContains(t, replay.allowlisted, key, "duplicate allowlist record %s/%s %s", item.ID, item.Invariant, item.Defect)
			replay.allowlisted[key] = item
		}
	}

	for _, entry := range corpus.Strings {
		entryText := []rune(entry.Text)
		cursor := 0
		for _, sentence := range entry.Sentences {
			start := runeIndex(entryText, sentence.Text, cursor)
			require.NotEqual(t, -1, start, "%s: sentence %q not found", entry.ID, sentence.Text)
			cursor = start + len([]rune(sentence.Text))
			parsed := buildGoldenSentence(t, start, sentence)

			multiwordMembers := map[[2]uint64]int{}
			for _, multiword := range sentence.MultiwordTokens {
				valid := int(multiword.FirstWord) <= int(multiword.LastWord) &&
					int(multiword.LastWord) < len(sentence.Tokens) &&
					parsed.Tokens[multiword.FirstWord].Location.StartOffset == multiword.Span[0] &&
					parsed.Tokens[multiword.LastWord].Location.EndOffset == multiword.Span[1]
				detail := "written span does not match its words"
				if valid {
					written := string(entryText[multiword.Span[0]:multiword.Span[1]])
					valid = written == multiword.WrittenForm
					detail = "written form " + written + " is not " + multiword.WrittenForm
				}
				member := multiwordMembers[multiword.Span]
				multiwordMembers[multiword.Span] = member + 1
				replay.check(t, "multiword", entry.ID, multiword.Span, member, "multiword", detail, valid)
			}
			entityMembers := map[[2]uint64]int{}
			for _, entity := range sentence.NamedEntities {
				valid := slices.Contains([]string{"person", "place", "organisation", "other"}, entity.Type) &&
					int(entity.FirstWord) <= int(entity.LastWord) &&
					int(entity.LastWord) < len(sentence.Tokens)
				span := [2]uint64{}
				if int(entity.LastWord) < len(sentence.Tokens) {
					span[0] = parsed.Tokens[entity.FirstWord].Location.StartOffset
					span[1] = parsed.Tokens[entity.LastWord].Location.EndOffset
				}
				member := entityMembers[span]
				entityMembers[span] = member + 1
				replay.check(t, "entity", entry.ID, span, member, "entity", "invalid named-entity span", valid)
			}

			targetMembers := map[[2]uint64]int{}
			for _, target := range sentence.Targets {
				member := targetMembers[target.Span]
				targetMembers[target.Span] = member + 1
				ordinal, primary, found := frenchTokenAt(parsed, target)
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)

				if target.Vocabulary != nil {
					person := personEntityAt(sentence, ordinal)
					eligibility := domain.OccurrenceEligible("fr", primary.CanonicalLemma, primary.UPOS, primary.Dependency)
					replay.check(
						t, "target", entry.ID, target.Span, member, "eligibility",
						"eligibility "+strconv.FormatBool(eligibility)+" disagrees with vocabulary decision "+strconv.FormatBool(*target.Vocabulary),
						person || eligibility == *target.Vocabulary,
					)
					if person && *target.Vocabulary {
						replay.check(t, "target", entry.ID, target.Span, member, "entity", "a person entity still counts as vocabulary", false)
					} else {
						replay.check(t, "target", entry.ID, target.Span, member, "entity", "person entity decision", true)
					}
				}

				// A producer repair replaces the analyzer lemma, so the
				// canonical lemma is the normalization of the reviewed identity
				// the target records, not of the raw lemma. Unrepaired targets
				// still compare the raw lemma, so a Go/Python normalization
				// divergence cannot hide.
				lemmaSource := primary.RawLemma
				if target.Repaired {
					lemmaSource = target.Lemma
				}
				normalized, err := canonicalization.Normalize("fr", lemmaSource)
				require.NoError(t, err)
				replay.check(
					t, "target", entry.ID, target.Span, member, "parity",
					"Go lemma "+normalized.CanonicalLemma+" is not "+primary.CanonicalLemma,
					normalized.CanonicalLemma == primary.CanonicalLemma,
				)

				subject, reviewed := reviewedAnchor(parsed, target)
				anchorStart, anchorEnd, anchored := sentencequality.AnchorSpan(parsed, subject)
				cleaned := textmatch.CleanLexicalSurface(subject)
				detail := "anchor missing for " + subject
				if anchored {
					switch {
					case cleaned != subject:
						// The reviewed span carries edge punctuation the anchor
						// cleaner strips (M., etc.), so its cleaned word anchors
						// inside the reviewed span.
						anchored = reviewed[0] <= anchorStart && anchorEnd <= reviewed[1] &&
							anchorStart < anchorEnd
						detail = "anchor is not inside the punctuated reviewed span"
					case foldedWordOccurrences(sentence.Text, cleaned) <= 1:
						// AnchorSpan takes the first occurrence, so a form
						// repeated in the sentence cannot locate this word.
						// Leave that case unverifiable rather than accepting any
						// landing spot.
						anchored = anchorStart == reviewed[0] && anchorEnd == reviewed[1]
						detail = "anchor is " + strconv.FormatUint(anchorStart, 10) + ":" +
							strconv.FormatUint(anchorEnd, 10) + ", not " + strconv.FormatUint(reviewed[0], 10) +
							":" + strconv.FormatUint(reviewed[1], 10)
					}
				}
				replay.check(t, "target", entry.ID, target.Span, member, "anchor", detail, anchored)
			}
		}
	}
	replay.finish(t)
}

// TestFrenchGoldenIdiomGapBoundMatchesTheMatcher keeps Python's ordered Idiom
// check in step with the Go matcher it mirrors.
func TestFrenchGoldenIdiomGapBoundMatchesTheMatcher(t *testing.T) {
	require.Equal(t, 2, idiom.DefaultGapBound, "update IDIOM_GAP_BOUND in test_french_golden.py")
}

// TestFrenchGoldenContractionMemberIsSelectedByAddress pins finding 2's
// selection rule: the reviewed auquel target must resolve to lequel, the second
// word at [16, 22], without consulting the expected lemma.
func TestFrenchGoldenContractionMemberIsSelectedByAddress(t *testing.T) {
	corpus := loadFrenchGolden(t)
	for _, entry := range corpus.Strings {
		if entry.ID != "ct-04" {
			continue
		}
		sentence := buildGoldenSentence(t, 0, entry.Sentences[0])
		for _, target := range entry.Sentences[0].Targets {
			if target.Form != "auquel" {
				continue
			}
			_, token, found := frenchTokenAt(sentence, target)
			require.True(t, found)
			require.Equal(t, "lequel", token.Surface)
			require.Equal(t, "lequel", token.CanonicalLemma)
			return
		}
	}
	t.Fatal("ct-04/auquel target is missing")
}
