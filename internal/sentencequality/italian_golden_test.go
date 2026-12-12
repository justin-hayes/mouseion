package sentencequality_test

import (
	"encoding/json"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
)

// italianGoldenPath is the committed Italian golden corpus. The opt-in Python
// gate reads the same file through the pinned models; this test is the
// deterministic default-CI companion (no models required).
const italianGoldenPath = "../../nlp/tests/testdata/italian_golden_corpus.json"

type italianGoldenToken struct {
	Surface        string    `json:"surface"`
	RawLemma       string    `json:"raw_lemma"`
	CanonicalLemma string    `json:"canonical_lemma"`
	Pos            string    `json:"pos"`
	Span           [2]uint64 `json:"span"`
}

type italianGoldenTarget struct {
	Form         string    `json:"form"`
	Lemma        string    `json:"lemma"`
	Pos          string    `json:"pos"`
	Span         [2]uint64 `json:"span"`
	Vocabulary   bool      `json:"vocabulary"`
	PersonEntity bool      `json:"person_entity"`
}

type italianGoldenMultiword struct {
	WrittenForm string    `json:"written_form"`
	FirstWord   uint32    `json:"first_word_ordinal"`
	LastWord    uint32    `json:"last_word_ordinal"`
	Span        [2]uint64 `json:"span"`
}

type italianGoldenSentence struct {
	Text            string                   `json:"text"`
	Tokens          []italianGoldenToken     `json:"tokens"`
	MultiwordTokens []italianGoldenMultiword `json:"multiword_tokens"`
	Targets         []italianGoldenTarget    `json:"targets"`
}

type italianGoldenEntry struct {
	ID        string                  `json:"id"`
	Category  string                  `json:"category"`
	Text      string                  `json:"text"`
	Sentences []italianGoldenSentence `json:"sentences"`
}

type italianGoldenCorpus struct {
	Strings   []italianGoldenEntry `json:"strings"`
	Allowlist struct {
		Targets []struct {
			ID     string    `json:"id"`
			Form   string    `json:"form"`
			Span   [2]uint64 `json:"span"`
			Defect string    `json:"defect"`
			Checks []string  `json:"checks"`
		} `json:"targets"`
	} `json:"allowlist"`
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

func italianTargetKey(id, form string, start uint64) string {
	return id + "\x00" + form + "\x00" + strconv.FormatUint(start, 10)
}

// TestItalianGoldenCompanion pins the deterministic Go decisions over the
// committed corpus: every target's eligibility, Go/Python canonical parity and
// card anchoring. It runs in default CI, without models. The allowlist records
// today's failing targets by defect class; a target that starts passing while
// still allowlisted fails the test, so each repair must delete its own entry.
func TestItalianGoldenCompanion(t *testing.T) {
	corpus := loadItalianGolden(t)

	allowlisted := map[string]string{}
	for _, item := range corpus.Allowlist.Targets {
		if !slices.Contains(item.Checks, "go") {
			continue
		}
		key := italianTargetKey(item.ID, item.Form, item.Span[0])
		require.NotContains(t, allowlisted, key, "duplicate allowlist entry %s/%s", item.ID, item.Form)
		allowlisted[key] = item.Defect
	}

	seen := map[string]bool{}
	for _, entry := range corpus.Strings {
		entryText := []rune(entry.Text)
		cursor := 0
		for _, sentence := range entry.Sentences {
			start := runeIndex(entryText, sentence.Text, cursor)
			require.NotEqual(t, -1, start, "%s: sentence %q not found", entry.ID, sentence.Text)
			cursor = start + len([]rune(sentence.Text))
			parsed := italianSentence(t, start, sentence)

			for _, target := range sentence.Targets {
				key := italianTargetKey(entry.ID, target.Form, target.Span[0])
				primary, found := tokenAt(parsed, target.Span[0])
				require.True(t, found, "%s/%s: no token at %v", entry.ID, target.Form, target.Span)

				eligibility := domain.OccurrenceEligible("it", primary.CanonicalLemma, primary.UPOS, primary.Dependency)
				normalized, err := canonicalization.Normalize("it", primary.RawLemma)
				require.NoError(t, err)
				_, _, anchored := sentencequality.AnchorSpan(parsed, primary.Surface)

				counts := eligibility && !target.PersonEntity
				failures := make([]string, 0, 3)
				if counts != target.Vocabulary {
					failures = append(failures, "vocabulary decision")
				}
				if normalized.CanonicalLemma != primary.CanonicalLemma {
					failures = append(failures, "canonical parity")
				}
				if !anchored {
					failures = append(failures, "anchor missing")
				}

				defect, isAllowlisted := allowlisted[key]
				if isAllowlisted {
					seen[key] = true
					if len(failures) == 0 {
						t.Errorf("%s/%s now passes (%s): delete its allowlist entry", entry.ID, target.Form, defect)
					}
					continue
				}
				if len(failures) > 0 {
					t.Errorf("%s/%s (%s %s): %s", entry.ID, target.Form, target.Lemma, target.Pos, strings.Join(failures, ", "))
				}
			}
		}
	}
	for key := range allowlisted {
		if !seen[key] {
			t.Errorf("allowlisted target %q is not in the corpus", key)
		}
	}
}

func tokenAt(sentence analyzer.Sentence, start uint64) (analyzer.Token, bool) {
	for _, token := range sentence.Tokens {
		if token.Location.StartOffset == start {
			return token, true
		}
	}
	return analyzer.Token{}, false
}
