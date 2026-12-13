package sentencequality_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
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

// frenchTokenAt returns the ordinal and token a target names. A Multiword
// token's words share its written span, and a contraction target names the
// second word (auquel is à + lequel), so an exact-start candidate whose
// canonical lemma matches wins. An inversion-hyphen token (dit-il) carries the
// preceding hyphen in its span, so a target inside the token falls back to it.
func frenchTokenAt(sentence analyzer.Sentence, target goldenTarget) (int, analyzer.Token, bool) {
	var candidates []int
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset == target.Span[0] {
			candidates = append(candidates, ordinal)
		}
	}
	if len(candidates) > 0 {
		for _, ordinal := range candidates {
			if sentence.Tokens[ordinal].CanonicalLemma == target.Lemma {
				return ordinal, sentence.Tokens[ordinal], true
			}
		}
		return candidates[0], sentence.Tokens[candidates[0]], true
	}
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset <= target.Span[0] && target.Span[0] < token.Location.EndOffset {
			return ordinal, token, true
		}
	}
	return 0, analyzer.Token{}, false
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
			key := goldenTargetKey(item.Scope, item.ID, item.Span[0], item.Invariant)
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
				replay.check(t, "multiword", entry.ID, multiword.Span[0], "multiword", detail, valid)
			}
			for _, entity := range sentence.NamedEntities {
				valid := slices.Contains([]string{"person", "place", "organisation", "other"}, entity.Type) &&
					int(entity.FirstWord) <= int(entity.LastWord) &&
					int(entity.LastWord) < len(sentence.Tokens)
				spanStart := uint64(0)
				if int(entity.FirstWord) < len(sentence.Tokens) {
					spanStart = parsed.Tokens[entity.FirstWord].Location.StartOffset
				}
				replay.check(t, "entity", entry.ID, spanStart, "entity", "invalid named-entity span", valid)
			}

			for _, target := range sentence.Targets {
				ordinal, primary, found := frenchTokenAt(parsed, target)
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)

				if target.Vocabulary != nil {
					person := personEntityAt(sentence, ordinal)
					eligibility := domain.OccurrenceEligible("fr", primary.CanonicalLemma, primary.UPOS, primary.Dependency)
					replay.check(
						t, "target", entry.ID, target.Span[0], "eligibility",
						"eligibility "+strconv.FormatBool(eligibility)+" disagrees with vocabulary decision "+strconv.FormatBool(*target.Vocabulary),
						person || eligibility == *target.Vocabulary,
					)
					if person && *target.Vocabulary {
						replay.check(t, "target", entry.ID, target.Span[0], "entity", "a person entity still counts as vocabulary", false)
					} else {
						replay.check(t, "target", entry.ID, target.Span[0], "entity", "person entity decision", true)
					}
				}

				normalized, err := canonicalization.Normalize("fr", primary.RawLemma)
				require.NoError(t, err)
				replay.check(
					t, "target", entry.ID, target.Span[0], "parity",
					"Go lemma "+normalized.CanonicalLemma+" is not "+primary.CanonicalLemma,
					normalized.CanonicalLemma == primary.CanonicalLemma,
				)

				anchorStart, anchorEnd, anchored := sentencequality.AnchorSpan(parsed, primary.Surface)
				detail := "anchor missing"
				if anchored {
					if multiword, inside := multiwordOf(parsed, ordinal); inside {
						// AnchorSpan takes the first occurrence, so a surface repeated
						// in the sentence cannot locate this word. Accept that anchor
						// as unverifiable, as the non-unique ordinary-target branch
						// below does; a unique contraction still must anchor on its
						// whole written span.
						anchored = (anchorStart == multiword.Location.StartOffset &&
							anchorEnd == multiword.Location.EndOffset) ||
							!uniqueSurface(parsed, textmatch.CleanLexicalSurface(primary.Surface))
						detail = "anchor is not the written span of " + multiword.WrittenForm
					} else if uniqueSurface(parsed, textmatch.CleanLexicalSurface(primary.Surface)) {
						sentenceStart := parsed.Location.StartOffset
						observed := string([]rune(sentence.Text)[anchorStart-sentenceStart : anchorEnd-sentenceStart])
						anchored = strings.EqualFold(
							textmatch.CleanLexicalSurface(observed),
							textmatch.CleanLexicalSurface(primary.Surface),
						)
						detail = "anchor lands on " + observed
					}
				}
				replay.check(t, "target", entry.ID, target.Span[0], "anchor", detail, anchored)
			}
		}
	}
	replay.finish(t)
}
