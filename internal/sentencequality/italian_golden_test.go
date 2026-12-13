package sentencequality_test

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// italianGoldenPath is the committed Italian golden corpus. The opt-in Python
// gate reads the same file through the pinned models; this test is the
// deterministic default-CI companion (no models required).
const italianGoldenPath = "../../nlp/tests/testdata/italian_golden_corpus.json"

type italianGoldenToken struct {
	Surface        string            `json:"surface"`
	RawLemma       string            `json:"raw_lemma"`
	CanonicalLemma string            `json:"canonical_lemma"`
	Pos            string            `json:"pos"`
	Span           [2]uint64         `json:"span"`
	Morphology     map[string]string `json:"morphology"`
	Dependency     string            `json:"dependency"`
	Head           uint32            `json:"head"`
}

type italianGoldenTarget struct {
	Form       string    `json:"form"`
	Lemma      string    `json:"lemma"`
	Pos        string    `json:"pos"`
	Span       [2]uint64 `json:"span"`
	Vocabulary bool      `json:"vocabulary"`
	// Repaired marks a target whose canonical lemma a producer repair replaces
	// (clitic-host recovery, procomplementare recovery, lemma exception), so Go
	// normalization is compared with the reviewed lemma, not the analyzer's raw
	// lemma.
	Repaired bool `json:"repaired"`
}

type italianGoldenMultiword struct {
	WrittenForm string    `json:"written_form"`
	FirstWord   uint32    `json:"first_word_ordinal"`
	LastWord    uint32    `json:"last_word_ordinal"`
	Span        [2]uint64 `json:"span"`
}

type italianGoldenEntity struct {
	Type      string `json:"type"`
	FirstWord uint32 `json:"first_word_ordinal"`
	LastWord  uint32 `json:"last_word_ordinal"`
}

type italianGoldenSentence struct {
	Text            string                   `json:"text"`
	Tokens          []italianGoldenToken     `json:"tokens"`
	MultiwordTokens []italianGoldenMultiword `json:"multiword_tokens"`
	NamedEntities   []italianGoldenEntity    `json:"named_entities"`
	Targets         []italianGoldenTarget    `json:"targets"`
}

type italianGoldenEntry struct {
	ID        string                  `json:"id"`
	Category  string                  `json:"category"`
	Text      string                  `json:"text"`
	Sentences []italianGoldenSentence `json:"sentences"`
}

// italianGoldenException is one allowlist record: the exact failing invariant
// of one corpus object. Later tickets delete only the records they fix.
type italianGoldenException struct {
	Scope     string    `json:"scope"`
	ID        string    `json:"id"`
	Span      [2]uint64 `json:"span"`
	Check     string    `json:"check"`
	Invariant string    `json:"invariant"`
	Defect    string    `json:"defect"`
	Ticket    string    `json:"ticket"`
	Reason    string    `json:"reason"`
}

type italianGoldenCorpus struct {
	Strings   []italianGoldenEntry     `json:"strings"`
	Allowlist []italianGoldenException `json:"allowlist"`
}

func loadItalianGolden(t *testing.T) italianGoldenCorpus {
	t.Helper()
	data, err := os.ReadFile(italianGoldenPath)
	require.NoError(t, err)
	var corpus italianGoldenCorpus
	require.NoError(t, json.Unmarshal(data, &corpus))
	require.NotEmpty(t, corpus.Strings)
	return corpus
}

// runeIndex returns the code-point index of want in text at or after from.
func runeIndex(text []rune, want string, from int) int {
	offset := strings.Index(string(text[from:]), want)
	if offset < 0 {
		return -1
	}
	return from + len([]rune(string(text[from:])[:offset]))
}

// italianSentence rebuilds the analyzer sentence the corpus records, with
// document-absolute code-point offsets, so the product's anchor and
// eligibility functions can judge it.
func italianSentence(t *testing.T, start int, sentence italianGoldenSentence) analyzer.Sentence {
	t.Helper()
	startOffset, err := checked.Uint64FromInt(start)
	require.NoError(t, err)
	endOffset, err := checked.Uint64FromInt(start + len([]rune(sentence.Text)))
	require.NoError(t, err)
	out := analyzer.Sentence{
		Text:     sentence.Text,
		Location: analyzer.SourceLocation{StartOffset: startOffset, EndOffset: endOffset},
	}
	for _, token := range sentence.Tokens {
		out.Tokens = append(out.Tokens, analyzer.Token{
			Surface:        token.Surface,
			RawLemma:       token.RawLemma,
			CanonicalLemma: token.CanonicalLemma,
			UPOS:           domain.UPOS(token.Pos),
			Dependency:     token.Dependency,
			Head:           token.Head,
			Morphology:     token.Morphology,
			Location:       analyzer.SourceLocation{StartOffset: token.Span[0], EndOffset: token.Span[1]},
		})
	}
	for _, multiword := range sentence.MultiwordTokens {
		out.MultiwordTokens = append(out.MultiwordTokens, analyzer.MultiwordToken{
			FirstWord:   multiword.FirstWord,
			LastWord:    multiword.LastWord,
			WrittenForm: multiword.WrittenForm,
			Location:    analyzer.SourceLocation{StartOffset: multiword.Span[0], EndOffset: multiword.Span[1]},
		})
	}
	return out
}

// italianTargetKey identifies one allowlist record: the object's scope and
// start offset plus the exact invariant that fails.
func italianTargetKey(scope, id string, start uint64, invariant string) string {
	return scope + "\x00" + id + "\x00" + strconv.FormatUint(start, 10) + "\x00" + invariant
}

type italianGoldenReplay struct {
	allowlisted map[string]italianGoldenException
	evaluated   map[string]bool
	failed      map[string]bool
}

func (replay *italianGoldenReplay) check(t *testing.T, scope, id string, start uint64, invariant, detail string, passed bool) {
	t.Helper()
	key := italianTargetKey(scope, id, start, invariant)
	replay.evaluated[key] = true
	if passed {
		return
	}
	replay.failed[key] = true
	if _, ok := replay.allowlisted[key]; !ok {
		t.Errorf("%s %s %s at %d: %s", scope, id, invariant, start, detail)
	}
}

func (replay *italianGoldenReplay) finish(t *testing.T) {
	t.Helper()
	for key, item := range replay.allowlisted {
		switch {
		case !replay.evaluated[key]:
			t.Errorf("allowlisted %q is not in the corpus", key)
		case !replay.failed[key]:
			t.Errorf("allowlisted %q now passes (%s): delete its allowlist entry", key, item.Defect)
		}
	}
}

// tokenOrdinalAt returns the ordinal of the first token at start (a Multiword
// token's words share their written token's start; the first is the word the
// target names).
func tokenOrdinalAt(sentence analyzer.Sentence, start uint64) (int, analyzer.Token, bool) {
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset == start {
			return ordinal, token, true
		}
	}
	return 0, analyzer.Token{}, false
}

func personEntityAt(corpusSentence italianGoldenSentence, ordinal int) bool {
	for _, entity := range corpusSentence.NamedEntities {
		if entity.Type == "person" && ordinal >= int(entity.FirstWord) && ordinal <= int(entity.LastWord) {
			return true
		}
	}
	return false
}

func multiwordOf(sentence analyzer.Sentence, ordinal int) (analyzer.MultiwordToken, bool) {
	for _, multiword := range sentence.MultiwordTokens {
		if ordinal >= int(multiword.FirstWord) && ordinal <= int(multiword.LastWord) {
			return multiword, true
		}
	}
	return analyzer.MultiwordToken{}, false
}

func uniqueSurface(sentence analyzer.Sentence, target string) bool {
	count := 0
	for _, token := range sentence.Tokens {
		if strings.EqualFold(textmatch.CleanLexicalSurface(token.Surface), target) {
			count++
		}
	}
	return count == 1
}

// italianGoldenQualityRejections pins every corpus target the Sentence quality
// gate rejects after the Italian GDEX overlay is on. Every other target is
// accepted. The keys are the entry id and the target's document-absolute start
// offset. The outcome is the whole gate, generic checks and overlay together, so
// the test does not tell their reasons apart; the two mwe-01 entries are the
// overlay's own rejections (a verbless idiom), and the rest fail the generic
// checks.
var italianGoldenQualityRejections = map[string]struct{}{
	"proc-04\x004":  {},
	"proc-04\x0017": {},
	"proc-04\x0027": {},
	"proc-07\x0010": {},
	"proc-07\x0018": {},
	"acc-06\x000":   {},
	"acc-07\x0010":  {},
	"acc-07\x0021":  {},
	"acc-07\x0027":  {},
	"acc-07\x0037":  {},
	"acc-07\x0042":  {},
	"acc-07\x0050":  {},
	"apoc-03\x005":  {},
	"apoc-03\x0010": {},
	"sent-01\x0018": {},
	"sent-01\x0037": {},
	"sent-01\x0048": {},
	"sent-02\x0054": {},
	"sent-02\x0058": {},
	"sent-02\x0064": {},
	"sent-03\x0011": {},
	"sent-04\x0032": {},
	"sent-07\x007":  {},
	"sent-07\x0015": {},
	"sent-07\x0029": {},
	"sent-07\x0038": {},
	"mwe-01\x003":   {},
	"mwe-01\x0012":  {},
	"mwe-07\x0057":  {},
}

// italianQualityKey identifies one target's pinned Sentence quality outcome.
func italianQualityKey(id string, start uint64) string {
	return id + "\x00" + strconv.FormatUint(start, 10)
}

// TestItalianGoldenCompanion pins the deterministic Go decisions over the
// committed corpus: every target's eligibility, Go/Python canonical parity and
// card anchoring, plus the recorded Multiword-token and person Named-entity
// spans the decisions consume. It runs in default CI, without models. The
// allowlist records today's failing invariant per target by defect class; a
// target invariant that starts passing while still allowlisted fails the test,
// so each repair must delete its own record.
func TestItalianGoldenCompanion(t *testing.T) {
	corpus := loadItalianGolden(t)

	replay := &italianGoldenReplay{
		allowlisted: map[string]italianGoldenException{},
		evaluated:   map[string]bool{},
		failed:      map[string]bool{},
	}
	seenQuality := make(map[string]bool, len(italianGoldenQualityRejections))
	for _, item := range corpus.Allowlist {
		if item.Check == "go" {
			key := italianTargetKey(item.Scope, item.ID, item.Span[0], item.Invariant)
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
			parsed := italianSentence(t, start, sentence)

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
				ordinal, primary, found := tokenOrdinalAt(parsed, target.Span[0])
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)

				person := personEntityAt(sentence, ordinal)
				eligibility := domain.OccurrenceEligible("it", primary.CanonicalLemma, primary.UPOS, primary.Dependency)
				// A producer repair replaces the analyzer lemma, so the canonical
				// lemma is the normalization of the reviewed identity the target
				// records, not of the raw lemma. Unrepaired targets still compare
				// the raw lemma, so a Go/Python normalization divergence cannot hide.
				lemmaSource := primary.RawLemma
				if target.Repaired {
					lemmaSource = target.Lemma
				}
				normalized, err := canonicalization.Normalize("it", lemmaSource)
				require.NoError(t, err)

				replay.check(
					t, "target", entry.ID, target.Span[0], "eligibility",
					"eligibility "+strconv.FormatBool(eligibility)+" disagrees with vocabulary decision "+strconv.FormatBool(target.Vocabulary),
					person || eligibility == target.Vocabulary,
				)
				if person && target.Vocabulary {
					replay.check(t, "target", entry.ID, target.Span[0], "entity", "a person entity still counts as vocabulary", false)
				} else {
					replay.check(t, "target", entry.ID, target.Span[0], "entity", "person entity decision", true)
				}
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
						// in the sentence (two *pel*) cannot locate this word. Accept
						// that anchor as unverifiable, as the non-unique ordinary-target
						// branch below does; a unique contraction still must anchor on
						// its whole written span.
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

				qualityKey := italianQualityKey(entry.ID, target.Span[0])
				seenQuality[qualityKey] = true
				quality := sentencequality.ScoreSentenceQuality("it", primary.Surface, 0, parsed)
				_, rejected := italianGoldenQualityRejections[qualityKey]
				assert.Equal(t, !rejected, quality.Accepted, "%s/%s at %d: quality=%+v", entry.ID, target.Form, target.Span[0], quality.Reasons)
			}
		}
	}
	replay.finish(t)
	for key := range italianGoldenQualityRejections {
		require.True(t, seenQuality[key], "pinned quality outcome %q is not in the corpus", key)
	}
}

// TestItalianProcomplementareCliticsAreNotEligible pins ADR 0186 §2's
// selection exclusion: every clitic dependent of a recovered procomplementare
// is PRON, so OccurrenceEligible never counts it, exactly as it never counts a
// German separable particle. Each recovered target must expose at least one
// clitic, and no clitic may be Eligible.
func TestItalianProcomplementareCliticsAreNotEligible(t *testing.T) {
	corpus := loadItalianGolden(t)
	fullLemmas := map[string]bool{
		"farcela": true, "prendersela": true, "cavarsela": true, "avercela": true,
		"sentirsela": true, "metterci": true, "volerci": true, "entrarci": true, "starci": true,
	}
	clitics := 0
	for _, entry := range corpus.Strings {
		if entry.Category != "procomplementare" {
			continue
		}
		entryText := []rune(entry.Text)
		cursor := 0
		for _, sentence := range entry.Sentences {
			start := runeIndex(entryText, sentence.Text, cursor)
			require.NotEqual(t, -1, start, "%s: sentence %q not found", entry.ID, sentence.Text)
			cursor = start + len([]rune(sentence.Text))
			parsed := italianSentence(t, start, sentence)
			for _, target := range sentence.Targets {
				if !fullLemmas[target.Lemma] {
					continue
				}
				ordinal, _, found := tokenOrdinalAt(parsed, target.Span[0])
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)
				entryClitics := 0
				for _, token := range parsed.Tokens {
					if int(token.Head) != ordinal || token.UPOS != "PRON" {
						continue
					}
					entryClitics++
					clitics++
					assert.False(t, domain.OccurrenceEligible("it", token.CanonicalLemma, token.UPOS, token.Dependency),
						"%s/%s: recovered clitic %q is Eligible", entry.ID, target.Form, token.Surface)
				}
				assert.Positive(t, entryClitics, "%s/%s: recovered expression exposes no clitic", entry.ID, target.Form)
			}
		}
	}
	assert.Positive(t, clitics, "the corpus holds no recovered procomplementare clitic")
}

// TestItalianFullLemmaComponentsAnchor pins ADR 0186 §7's component marking on
// the corpus's recovered Full lemmas. Each clitic dependent of the verb is a
// component the card marks: one written apart from the verb anchors to its own
// token (*ce l'ho fatta*, *c'entra*), and one written on the verb anchors to
// the Multiword token's written form (*prendertela*). Every recovered target
// must expose at least one component, and the corpus must exercise both
// spellings.
func TestItalianFullLemmaComponentsAnchor(t *testing.T) {
	corpus := loadItalianGolden(t)
	separate, written := 0, 0
	for _, entry := range corpus.Strings {
		entryText := []rune(entry.Text)
		cursor := 0
		for _, sentence := range entry.Sentences {
			start := runeIndex(entryText, sentence.Text, cursor)
			require.NotEqual(t, -1, start, "%s: sentence %q not found", entry.ID, sentence.Text)
			cursor = start + len([]rune(sentence.Text))
			parsed := italianSentence(t, start, sentence)
			for _, target := range sentence.Targets {
				if !domain.IsItalianFullLemma("it", target.Lemma) {
					continue
				}
				ordinal, _, found := tokenOrdinalAt(parsed, target.Span[0])
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)
				for index, component := range parsed.Tokens {
					if index == ordinal || int(component.Head) != ordinal || component.UPOS != domain.UPOSPronoun {
						continue
					}
					switch component.Dependency {
					case "expl", "obj", "iobj":
					default:
						continue
					}
					componentStart, componentEnd, anchored := sentencequality.AnchorSpan(parsed, component.Surface)
					detail := "anchor missing"
					if anchored {
						if multiword, inside := multiwordOf(parsed, index); inside {
							// The written form is the card's whole mark for a clitic
							// written on the verb.
							anchored = (componentStart == multiword.Location.StartOffset &&
								componentEnd == multiword.Location.EndOffset) ||
								!uniqueSurface(parsed, textmatch.CleanLexicalSurface(component.Surface))
							detail = "anchor is not the written span of " + multiword.WrittenForm
							written++
						} else {
							anchored = (componentStart == component.Location.StartOffset &&
								componentEnd == component.Location.EndOffset) ||
								!uniqueSurface(parsed, textmatch.CleanLexicalSurface(component.Surface))
							detail = "anchor does not land on " + component.Surface
							separate++
						}
					}
					assert.True(t, anchored, "%s/%s: clitic %q: %s", entry.ID, target.Form, component.Surface, detail)
				}
			}
		}
	}
	assert.Positive(t, separate, "the corpus holds no clitic written apart from its verb")
	assert.Positive(t, written, "the corpus holds no clitic written on its verb")
}
