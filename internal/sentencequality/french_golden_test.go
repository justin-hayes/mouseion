package sentencequality_test

import (
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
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

// hasDependencyParse reports whether a corpus sentence records the dependency
// parse the GDEX overlays read. Section one of the corpus predates the parse and
// records only surfaces, lemmas, UPOS and spans, so its targets have no pinned
// Sentence quality outcome: production French analyses always carry a parse.
func hasDependencyParse(sentence goldenSentence) bool {
	for _, token := range sentence.Tokens {
		if strings.TrimSpace(token.Dependency) == "" {
			return false
		}
	}
	return len(sentence.Tokens) > 0
}

// frenchGoldenQualityRejections pins every corpus target the Sentence quality
// gate rejects after the French GDEX overlay is on. Only section two of the
// corpus (the #3898 learner-outcome entries) records the dependency parse the
// overlay reads; section one still records none, so its 116 targets have no
// pinned outcome. Every target not listed here is accepted. The keys are the
// entry id and the target's document-absolute start offset. The outcome is the
// whole gate, generic checks and overlay together, so the test does not tell
// their reasons apart: op-06, ng-02, ng-05, ng-07, sb-06, sb-07, sb-08 and or-05
// fail the generic length or boundary checks, and the imperative clauses in
// el-01, inv-03, mw-05 and op-08 are the overlay's own rejections, which the
// German knock-out makes too.
var frenchGoldenQualityRejections = map[string]struct{}{
	"el-01\x000":   {},
	"el-01\x0012":  {},
	"el-01\x0020":  {},
	"el-01\x0026":  {},
	"el-01\x0033":  {},
	"el-01\x0036":  {},
	"el-01\x0048":  {},
	"inv-03\x000":  {},
	"inv-03\x0015": {},
	"inv-03\x0023": {},
	"inv-03\x0028": {},
	"inv-03\x0035": {},
	"mw-05\x0017":  {},
	"mw-05\x0029":  {},
	"mw-05\x003":   {},
	"mw-05\x0032":  {},
	"mw-05\x0041":  {},
	"mw-05\x0060":  {},
	"mw-05\x0070":  {},
	"mw-05\x0081":  {},
	"ng-02\x0081":  {},
	"ng-05\x0012":  {},
	"ng-07\x0058":  {},
	"ng-07\x0074":  {},
	"op-06\x0025":  {},
	"op-06\x0038":  {},
	"op-08\x0016":  {},
	"op-08\x0035":  {},
	"op-08\x0044":  {},
	"op-08\x0057":  {},
	"op-08\x007":   {},
	"or-05\x0012":  {},
	"or-05\x002":   {},
	"or-05\x007":   {},
	"sb-06\x00104": {},
	"sb-06\x0088":  {},
	"sb-07\x0094":  {},
	"sb-08\x000":   {},
	"sb-08\x0021":  {},
	"sb-08\x0031":  {},
	"sb-08\x009":   {},
}

// frenchQualityKey identifies one target's pinned Sentence quality outcome.
func frenchQualityKey(id string, start uint64) string {
	return id + "\x00" + strconv.FormatUint(start, 10)
}

// TestFrenchGoldenCompanion pins the deterministic Go decisions over the
// committed corpus: every target's eligibility, Go/Python canonical parity and
// card anchoring, plus the recorded Multiword-token and Named-entity spans the
// vocabulary decision consumes. It runs in default CI, without models. The
// allowlist holds the accepted model limits; a target invariant that starts
// passing while still allowlisted fails the test, so a repair must delete its
// own record.
func TestFrenchGoldenCompanion(t *testing.T) {
	corpus := loadFrenchGolden(t)

	replay := &goldenReplay{
		allowlisted: map[string]goldenException{},
		evaluated:   map[string]bool{},
		failed:      map[string]bool{},
	}
	seenQuality := make(map[string]bool, len(frenchGoldenQualityRejections))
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
			parseRecorded := hasDependencyParse(sentence)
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

				anchorStart, anchorEnd, anchored := sentencequality.OccurrenceAnchorSpan(parsed, int64(ordinal), primary.Surface)
				expectedStart, expectedEnd := primary.Location.StartOffset, primary.Location.EndOffset
				detail := "anchor missing for " + primary.Surface
				if multiword, inside := multiwordOf(parsed, ordinal); inside {
					expectedStart, expectedEnd = multiword.Location.StartOffset, multiword.Location.EndOffset
					detail = "anchor is not the written span of " + multiword.WrittenForm
				} else if anchored && (anchorStart != expectedStart || anchorEnd != expectedEnd) {
					detail = "anchor is " + strconv.FormatUint(anchorStart, 10) + ":" +
						strconv.FormatUint(anchorEnd, 10) + ", not " + strconv.FormatUint(expectedStart, 10) +
						":" + strconv.FormatUint(expectedEnd, 10)
				}
				if anchored {
					anchored = anchorStart == expectedStart && anchorEnd == expectedEnd
				}
				replay.check(t, "target", entry.ID, target.Span, member, "anchor", detail, anchored)

				qualityKey := frenchQualityKey(entry.ID, target.Span[0])
				if !parseRecorded {
					continue
				}
				seenQuality[qualityKey] = true
				quality := sentencequality.ScoreSentenceQuality("fr", primary.Surface, 0, parsed, int64(ordinal))
				_, rejected := frenchGoldenQualityRejections[qualityKey]
				assert.Equal(t, !rejected, quality.Accepted, "%s/%s at %d: quality=%+v", entry.ID, target.Form, target.Span[0], quality.Reasons)
			}
		}
	}
	replay.finish(t)
	for key := range frenchGoldenQualityRejections {
		require.True(t, seenQuality[key], "pinned quality outcome %q is not in the corpus", key)
	}
}

// TestFrenchGoldenIdiomGapBoundMatchesTheMatcher keeps Python's ordered Idiom
// check in step with the Go matcher it mirrors.
func TestFrenchGoldenIdiomGapBoundMatchesTheMatcher(t *testing.T) {
	require.Equal(t, 2, idiom.DefaultGapBound, "update IDIOM_GAP_BOUND in test_french_golden.py")
}

// frenchIdiomMatchingWords mirrors the derivation's French headword
// normalisation (a documented Go/Python golden mirror): a contraction expands
// and an elision splits at its apostrophe, as the analysis tokenizes them.
func frenchIdiomMatchingWords(headword string) []string {
	contractions := map[string][]string{
		"au":  {"à", "le"},
		"aux": {"à", "les"},
		"du":  {"de", "le"},
		"des": {"de", "les"},
	}
	words := make([]string, 0, len(strings.Fields(headword)))
	for word := range strings.FieldsSeq(headword) {
		folded := strings.ToLower(strings.ReplaceAll(word, "’", "'"))
		if expansion, ok := contractions[folded]; ok {
			words = append(words, expansion...)
			continue
		}
		apostrophe := strings.Index(folded, "'")
		if apostrophe <= 0 || apostrophe >= len(folded)-1 {
			words = append(words, folded)
			continue
		}
		prefix, rest := folded[:apostrophe+1], folded[apostrophe+1:]
		if expansion, ok := contractions[prefix]; ok {
			words = append(words, expansion...)
			words = append(words, rest)
			continue
		}
		if expansion, ok := contractions[rest]; ok {
			words = append(words, prefix)
			words = append(words, expansion...)
			continue
		}
		words = append(words, prefix, rest)
	}
	return words
}

// frenchIdiomReflexivePositions mirrors the derivation's recording of the
// French reflexive word class (ADR 0187 §2): a standalone se/s' matching word is
// a required class word, not a German-style placeholder.
func frenchIdiomReflexivePositions(words []string) []int {
	positions := make([]int, 0, len(words))
	for index, word := range words {
		switch strings.ToLower(strings.ReplaceAll(word, "\u2019", "'")) {
		case "se", "s'":
			positions = append(positions, index)
		}
	}
	return positions
}

// TestFrenchGoldenIdiomExpectationsMatchTheProductionMatcher runs every
// reviewed corpus Idiom through the production matcher, so the derivation's
// word-count gate and the matcher's bounds cannot hide behind Python's ordered
// check. It covers the shapes the corpus pins: a one-written-word *d'accord*
// (two analyzed words) and the five-written-word *au fur et à mesure* (six).
func TestFrenchGoldenIdiomExpectationsMatchTheProductionMatcher(t *testing.T) {
	corpus := loadFrenchGolden(t)
	checked := 0
	for _, entry := range corpus.Strings {
		for _, sentence := range entry.Sentences {
			parsed := buildGoldenSentence(t, 0, sentence)
			tokens := make([]idiom.Token, 0, len(parsed.Tokens))
			for ordinal, token := range parsed.Tokens {
				tokens = append(tokens, idiom.Token{
					Ordinal:        ordinal,
					Surface:        token.Surface,
					CanonicalLemma: token.CanonicalLemma,
					UPOS:           token.UPOS,
					Dependency:     token.Dependency,
					Head:           token.Head,
				})
			}
			for _, target := range sentence.Targets {
				if target.Idiom == "" {
					continue
				}
				checked++
				words := frenchIdiomMatchingWords(target.Idiom)
				reviewed := idiom.Entry{
					Language:   "fr",
					Headword:   target.Idiom,
					UPOS:       "ADV",
					Words:      words,
					Reflexives: frenchIdiomReflexivePositions(words),
					Source:     "wiktionary",
					Version:    "golden",
				}
				candidates := idiom.MatchUnanchored(idiom.ParametersForLanguage("fr"), tokens, []idiom.Entry{reviewed})
				require.Len(t, candidates, 1, "%s/%s: %q does not match through the production matcher",
					entry.ID, target.Form, target.Idiom)
			}
		}
	}
	require.NotZero(t, checked, "the corpus records reviewed Idiom expectations")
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
