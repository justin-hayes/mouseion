package sentencequality_test

// Shared schema and replay helpers for the per-language golden companions.
// Italian (italian_golden_test.go) and French (french_golden_test.go) record
// the same corpus shape, so the JSON types, the analyzer-sentence rebuild and
// the shrinking-allowlist replay live here once. Later tickets copy these
// helpers rather than their own copy.

import (
	"encoding/json"
	"os"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

type goldenToken struct {
	Surface        string            `json:"surface"`
	RawLemma       string            `json:"raw_lemma"`
	CanonicalLemma string            `json:"canonical_lemma"`
	Pos            string            `json:"pos"`
	Span           [2]uint64         `json:"span"`
	Morphology     map[string]string `json:"morphology"`
	Dependency     string            `json:"dependency"`
	Head           uint32            `json:"head"`
}

type goldenTarget struct {
	Form       string    `json:"form"`
	Lemma      string    `json:"lemma"`
	Pos        string    `json:"pos"`
	Span       [2]uint64 `json:"span"`
	Vocabulary *bool     `json:"vocabulary"`
	// Repaired marks a target whose canonical lemma a producer repair replaces,
	// so Go normalization is compared with the reviewed lemma, not the
	// analyzer's raw lemma.
	Repaired bool `json:"repaired"`
	// PendingPolicy marks a target whose identity waits on #3899. It is
	// metadata, never a waiver: the target still records today's base form.
	PendingPolicy *bool  `json:"pending_policy"`
	Idiom         string `json:"idiom"`
	// TokenMember names the word among the tokens that share Span[0] (auquel
	// is à + lequel), so selecting it never depends on the expected lemma.
	TokenMember *int `json:"token_member"`
}

type goldenMultiword struct {
	WrittenForm string    `json:"written_form"`
	FirstWord   uint32    `json:"first_word_ordinal"`
	LastWord    uint32    `json:"last_word_ordinal"`
	Span        [2]uint64 `json:"span"`
}

type goldenEntity struct {
	Type      string `json:"type"`
	FirstWord uint32 `json:"first_word_ordinal"`
	LastWord  uint32 `json:"last_word_ordinal"`
}

type goldenSentence struct {
	Text            string            `json:"text"`
	Tokens          []goldenToken     `json:"tokens"`
	MultiwordTokens []goldenMultiword `json:"multiword_tokens"`
	NamedEntities   []goldenEntity    `json:"named_entities"`
	Targets         []goldenTarget    `json:"targets"`
}

type goldenEntry struct {
	ID        string           `json:"id"`
	Category  string           `json:"category"`
	Text      string           `json:"text"`
	Sentences []goldenSentence `json:"sentences"`
}

// goldenException is one allowlist record: the exact failing invariant of one
// corpus object. Later tickets delete only the records they fix.
type goldenException struct {
	Scope     string    `json:"scope"`
	ID        string    `json:"id"`
	Span      [2]uint64 `json:"span"`
	Member    *int      `json:"member"`
	Check     string    `json:"check"`
	Invariant string    `json:"invariant"`
	Defect    string    `json:"defect"`
	Ticket    string    `json:"ticket"`
	Reason    string    `json:"reason"`
}

type goldenCorpus struct {
	Strings   []goldenEntry     `json:"strings"`
	Allowlist []goldenException `json:"allowlist"`
}

func loadGoldenCorpus(t *testing.T, path string) goldenCorpus {
	t.Helper()
	data, err := os.ReadFile(path) //nolint:gosec // a repository testdata fixture the test names.
	require.NoError(t, err)
	var corpus goldenCorpus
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

// buildGoldenSentence rebuilds the analyzer sentence the corpus records, with
// document-absolute code-point offsets, so the product's anchor and
// eligibility functions can judge it.
//
//nolint:dupl // the Greek corpus keeps its own types with the same analyzer-sentence shape.
func buildGoldenSentence(t *testing.T, start int, sentence goldenSentence) analyzer.Sentence {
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

// goldenTargetKey identifies one allowlist record: the object's scope, full
// span and member plus the exact invariant that fails. Two words of one
// Multiword token share a span, so the member is what tells them apart.
func goldenTargetKey(scope, id string, span [2]uint64, member int, invariant string) string {
	return scope + "\x00" + id + "\x00" + strconv.FormatUint(span[0], 10) + ":" +
		strconv.FormatUint(span[1], 10) + "\x00" + strconv.Itoa(member) + "\x00" + invariant
}

// exceptionMember returns a record's member, defaulting to zero.
func exceptionMember(item goldenException) int {
	if item.Member == nil {
		return 0
	}
	return *item.Member
}

type goldenReplay struct {
	allowlisted map[string]goldenException
	evaluated   map[string]bool
	failed      map[string]bool
}

func (replay *goldenReplay) check(t *testing.T, scope, id string, span [2]uint64, member int, invariant, detail string, passed bool) {
	t.Helper()
	key := goldenTargetKey(scope, id, span, member, invariant)
	replay.evaluated[key] = true
	if passed {
		return
	}
	replay.failed[key] = true
	if _, ok := replay.allowlisted[key]; !ok {
		t.Errorf("%s %s %s at %d:%d member %d: %s", scope, id, invariant, span[0], span[1], member, detail)
	}
}

func (replay *goldenReplay) finish(t *testing.T) {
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

func personEntityAt(corpusSentence goldenSentence, ordinal int) bool {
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
