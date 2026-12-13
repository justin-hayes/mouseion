package sentencequality_test

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/text/unicode/norm"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/lemmadisplay"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
)

// greekGoldenPath is the committed Greek golden corpus. The opt-in Python gate
// reads the same file through the pinned models; this test is the deterministic
// default-CI companion (no models required).
const greekGoldenPath = "../../nlp/tests/testdata/greek_golden_corpus.json"

type greekGoldenToken struct {
	Surface                string            `json:"surface"`
	RawLemma               string            `json:"raw_lemma"`
	CanonicalLemma         string            `json:"canonical_lemma"`
	BaselineRawLemma       string            `json:"baseline_raw_lemma"`
	BaselineCanonicalLemma string            `json:"baseline_canonical_lemma"`
	Pos                    string            `json:"pos"`
	Repaired               bool              `json:"repaired"`
	Span                   [2]uint64         `json:"span"`
	Morphology             map[string]string `json:"morphology"`
	Dependency             string            `json:"dependency"`
	Head                   uint32            `json:"head"`
}

type greekGoldenTarget struct {
	Form          string    `json:"form"`
	Lemma         string    `json:"lemma"`
	Pos           string    `json:"pos"`
	BaselineLemma string    `json:"baseline_lemma"`
	BaselinePos   string    `json:"baseline_pos"`
	Span          [2]uint64 `json:"span"`
	Vocabulary    bool      `json:"vocabulary"`
	PendingPolicy bool      `json:"pending_policy"`
}

type greekGoldenMultiword struct {
	WrittenForm string    `json:"written_form"`
	FirstWord   uint32    `json:"first_word_ordinal"`
	LastWord    uint32    `json:"last_word_ordinal"`
	Span        [2]uint64 `json:"span"`
}

type greekGoldenSentence struct {
	Text            string                 `json:"text"`
	Tokens          []greekGoldenToken     `json:"tokens"`
	MultiwordTokens []greekGoldenMultiword `json:"multiword_tokens"`
	Targets         []greekGoldenTarget    `json:"targets"`
}

type greekGoldenEntry struct {
	ID        string                `json:"id"`
	Category  string                `json:"category"`
	Text      string                `json:"text"`
	Sentences []greekGoldenSentence `json:"sentences"`
	Idioms    []greekGoldenIdiom    `json:"idioms"`
}

// greekGoldenException is one allowlist record: the exact failing invariant of
// one corpus object. Later tickets delete only the records they fix.
type greekGoldenException struct {
	Scope     string    `json:"scope"`
	ID        string    `json:"id"`
	Span      [2]uint64 `json:"span"`
	Check     string    `json:"check"`
	Invariant string    `json:"invariant"`
	Defect    string    `json:"defect"`
	Ticket    string    `json:"ticket"`
	Reason    string    `json:"reason"`
}

type greekGoldenCorpus struct {
	Strings   []greekGoldenEntry     `json:"strings"`
	Allowlist []greekGoldenException `json:"allowlist"`
}

func loadGreekGolden(t *testing.T) greekGoldenCorpus {
	t.Helper()
	data, err := os.ReadFile(greekGoldenPath)
	require.NoError(t, err)
	var corpus greekGoldenCorpus
	require.NoError(t, json.Unmarshal(data, &corpus))
	require.NotEmpty(t, corpus.Strings)
	return corpus
}

// greekRuneIndex returns the code-point index of want in text at or after from.
func greekRuneIndex(text []rune, want string, from int) int {
	offset := strings.Index(string(text[from:]), want)
	if offset < 0 {
		return -1
	}
	return from + len([]rune(string(text[from:])[:offset]))
}

// greekSentence rebuilds the analyzer sentence the corpus records, with
// document-absolute code-point offsets, so the product's eligibility and
// boundary rules can judge it.
//
//nolint:dupl // the Greek and Italian corpora are separate types with the same analyzer-sentence shape.
func greekSentence(t *testing.T, start int, sentence greekGoldenSentence) analyzer.Sentence {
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

// greekTargetKey identifies one allowlist record: the object's scope and start
// offset plus the exact invariant that fails.
func greekTargetKey(scope, id string, start uint64, invariant string) string {
	return scope + "\x00" + id + "\x00" + strconv.FormatUint(start, 10) + "\x00" + invariant
}

type greekGoldenReplay struct {
	allowlisted map[string]greekGoldenException
	evaluated   map[string]bool
	failed      map[string]bool
}

func (replay *greekGoldenReplay) check(t *testing.T, scope, id string, start uint64, invariant, detail string, passed bool) {
	t.Helper()
	key := greekTargetKey(scope, id, start, invariant)
	replay.evaluated[key] = true
	if passed {
		return
	}
	replay.failed[key] = true
	if _, ok := replay.allowlisted[key]; !ok {
		t.Errorf("%s %s %s at %d: %s", scope, id, invariant, start, detail)
	}
}

func (replay *greekGoldenReplay) finish(t *testing.T) {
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
func greekTokenOrdinalAt(sentence analyzer.Sentence, start uint64) (int, analyzer.Token, bool) {
	for ordinal, token := range sentence.Tokens {
		if token.Location.StartOffset == start {
			return ordinal, token, true
		}
	}
	return 0, analyzer.Token{}, false
}

// greekGoldenBoundaryControl is one negative or positive control for the Greek
// boundary rule. A fragment that ends in an ano teleia and a sentence that
// starts in lowercase must stay incomplete, so the corpus-wide "every reviewed
// sentence is complete" assertion cannot silently accept either.
type greekGoldenBoundaryControl struct {
	Text           string
	WantIncomplete bool
}

var greekGoldenBoundaryControls = []greekGoldenBoundaryControl{
	{Text: "Η θάλασσα ήταν άγρια\u00b7", WantIncomplete: true},
	{Text: "Η θάλασσα ήταν άγρια\u0387", WantIncomplete: true},
	{Text: "η θάλασσα ήταν ήσυχη.", WantIncomplete: true},
	{Text: "Η θάλασσα ήταν ήσυχη.", WantIncomplete: false},
}

// greekGoldenDisplayControl pins an exact headword display so a folded final
// sigma cannot pass for any string that merely ends in ς.
type greekGoldenDisplayControl struct {
	Lemma string
	UPOS  domain.UPOS
	Want  string
}

var greekGoldenDisplayControls = []greekGoldenDisplayControl{
	{Lemma: "δάσκαλοσ", UPOS: domain.UPOSNoun, Want: "δάσκαλος"},
	{Lemma: "λάθοσ", UPOS: domain.UPOSNoun, Want: "λάθος"},
	{Lemma: "σύσταση", UPOS: domain.UPOSNoun, Want: "σύσταση"},
	{Lemma: "συμβουλή", UPOS: domain.UPOSNoun, Want: "συμβουλή"},
}

// greekGoldenIdiom is one reviewed idiom candidate. Words are the dictionary
// derivation's matching forms, recorded in the corpus and recomputed by the
// Python self-consistency test, so a derivation change (#3944) changes the
// index entry the matcher sees and retires its allowlist record.
type greekGoldenIdiom struct {
	Headword string    `json:"headword"`
	Words    []string  `json:"words"`
	Span     [2]uint64 `json:"span"`
}

// expectedGreekDisplay is the exact learner display of a canonical lemma: NFC
// first, then a word-final folded sigma becomes ς and nothing else changes.
func expectedGreekDisplay(lemma string) string {
	lemma = norm.NFC.String(lemma)
	if base, ok := strings.CutSuffix(lemma, "σ"); ok {
		return base + "ς"
	}
	return lemma
}

// checkBoundaryControls asserts the Greek boundary rule rejects an ano-teleia
// fragment and a lowercase start, and still accepts a complete sentence.
func checkBoundaryControls(t *testing.T) {
	t.Helper()
	for _, control := range greekGoldenBoundaryControls {
		fields := strings.Fields(control.Text)
		require.NotEmpty(t, fields, control.Text)
		sentence := analyzer.Sentence{
			Text:   control.Text,
			Tokens: []analyzer.Token{{Surface: fields[0], CanonicalLemma: fields[0]}},
		}
		quality := sentencequality.ScoreGenericSentenceQuality("el", fields[0], 0, sentence)
		incomplete := slices.Contains(quality.Reasons, "incomplete sentence boundaries")
		if incomplete != control.WantIncomplete {
			t.Errorf("boundary control %q: incomplete=%v, want %v (%v)", control.Text, incomplete, control.WantIncomplete, quality.Reasons)
		}
	}
}

// checkDisplayControls asserts exact display strings, including a lemma with an
// internal sigma that must not be unfolded.
func checkDisplayControls(t *testing.T) {
	t.Helper()
	for _, control := range greekGoldenDisplayControls {
		got := lemmadisplay.Format("el", control.Lemma, control.UPOS)
		if got != control.Want {
			t.Errorf("display control %q: got %q, want %q", control.Lemma, got, control.Want)
		}
	}
}

// checkIdioms asserts the reviewed idiom candidates match. A candidate the
// current derivation cannot match is allowlisted by its own repair ticket.
func checkIdioms(t *testing.T, replay *greekGoldenReplay, entry greekGoldenEntry, parsed analyzer.Sentence) {
	t.Helper()
	for _, candidate := range entry.Idioms {
		tokens := make([]idiom.Token, len(parsed.Tokens))
		for ordinal, token := range parsed.Tokens {
			tokens[ordinal] = idiom.Token{
				Ordinal:        ordinal,
				Surface:        token.Surface,
				CanonicalLemma: token.CanonicalLemma,
				UPOS:           token.UPOS,
				Dependency:     token.Dependency,
				Head:           token.Head,
			}
		}
		entries := []idiom.Entry{{
			Language: "el",
			Headword: candidate.Headword,
			Words:    candidate.Words,
			Source:   "reviewed-idioms",
		}}
		matched := false
		for _, match := range idiom.MatchUnanchored(idiom.ParametersForLanguage("el"), tokens, entries) {
			if match.Entry.Headword == candidate.Headword {
				matched = true
			}
		}
		replay.check(
			t, "idiom", entry.ID, candidate.Span[0], "match",
			"idiom "+strconv.Quote(candidate.Headword)+" does not match",
			matched,
		)
	}
}

// TestGreekGoldenCompanion pins the deterministic Go decisions over the
// committed corpus: every target's eligibility, Go/Python canonical parity and
// learner-visible headword display, plus every sentence's boundary outcome. It
// runs in default CI, without models. The allowlist records today's failing
// invariant per target by defect class; an invariant that starts passing while
// still allowlisted fails the test, so each repair must delete its own record.
func TestGreekGoldenCompanion(t *testing.T) {
	corpus := loadGreekGolden(t)
	checkBoundaryControls(t)
	checkDisplayControls(t)

	replay := &greekGoldenReplay{
		allowlisted: map[string]greekGoldenException{},
		evaluated:   map[string]bool{},
		failed:      map[string]bool{},
	}
	for _, item := range corpus.Allowlist {
		if item.Check != "go" {
			continue
		}
		key := greekTargetKey(item.Scope, item.ID, item.Span[0], item.Invariant)
		require.NotContains(t, replay.allowlisted, key, "duplicate allowlist record %s/%s %s", item.ID, item.Invariant, item.Defect)
		replay.allowlisted[key] = item
	}

	for _, entry := range corpus.Strings {
		entryText := []rune(entry.Text)
		cursor := 0
		for _, sentence := range entry.Sentences {
			start := greekRuneIndex(entryText, sentence.Text, cursor)
			require.NotEqual(t, -1, start, "%s: sentence %q not found", entry.ID, sentence.Text)
			cursor = start + len([]rune(sentence.Text))
			parsed := greekSentence(t, start, sentence)

			checkIdioms(t, replay, entry, parsed)

			// The boundary rule: every reviewed sentence is complete.
			require.NotEmpty(t, sentence.Tokens, "%s: sentence %q has no tokens", entry.ID, sentence.Text)
			quality := sentencequality.ScoreGenericSentenceQuality("el", sentence.Tokens[0].Surface, 0, parsed)
			incomplete := slices.Contains(quality.Reasons, "incomplete sentence boundaries")
			replay.check(
				t, "sentence", entry.ID, sentence.Tokens[0].Span[0], "boundary",
				"reviewed sentence ending "+strconv.Quote(string([]rune(sentence.Text)[len([]rune(sentence.Text))-1:]))+" is not a complete boundary",
				!incomplete,
			)

			for _, target := range sentence.Targets {
				ordinal, primary, found := greekTokenOrdinalAt(parsed, target.Span[0])
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)
				corpusToken := sentence.Tokens[ordinal]

				eligibility := domain.OccurrenceEligible("el", primary.CanonicalLemma, primary.UPOS, primary.Dependency)
				replay.check(
					t, "target", entry.ID, target.Span[0], "eligibility",
					"eligibility "+strconv.FormatBool(eligibility)+" disagrees with vocabulary decision "+strconv.FormatBool(target.Vocabulary),
					eligibility == target.Vocabulary,
				)

				// Parity compares Go's canonicalization of the producer's raw
				// lemma with the producer's canonical lemma. A repaired token
				// keeps that baseline input, so #3930's edge cleaning is still
				// the invariant a glued ano teleia fails.
				rawLemma := primary.RawLemma
				canonicalLemma := primary.CanonicalLemma
				if corpusToken.BaselineRawLemma != "" {
					rawLemma = corpusToken.BaselineRawLemma
					canonicalLemma = corpusToken.BaselineCanonicalLemma
				}
				normalized, err := canonicalization.Normalize("el", rawLemma)
				require.NoError(t, err)
				replay.check(
					t, "target", entry.ID, target.Span[0], "parity",
					"Go lemma "+normalized.CanonicalLemma+" is not "+canonicalLemma,
					normalized.CanonicalLemma == canonicalLemma,
				)

				if target.Vocabulary {
					display := lemmadisplay.Format("el", primary.CanonicalLemma, primary.UPOS)
					want := expectedGreekDisplay(primary.CanonicalLemma)
					replay.check(
						t, "target", entry.ID, target.Span[0], "display",
						"headword display "+strconv.Quote(display)+" is not "+strconv.Quote(want),
						display == want,
					)
				}
			}
		}
	}
	replay.finish(t)
}
