package main

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/stretchr/testify/require"
)

// lemmaControlIndex serves the dictionary idiom entries a lemma-card control
// reads, matching a word by case-folded surface or lemma the way the real
// dictionary lookup does.
type lemmaControlIndex struct {
	entries []idiom.Entry
	err     error
}

func (f lemmaControlIndex) IdiomEntries(_ context.Context, language, word string) ([]idiom.Entry, error) {
	if f.err != nil {
		return nil, f.err
	}
	var found []idiom.Entry
	for _, entry := range f.entries {
		if entry.Language != "" && entry.Language != language {
			continue
		}
		for _, candidate := range entry.Words {
			if strings.EqualFold(candidate, word) {
				found = append(found, entry)
				break
			}
		}
	}
	return found, nil
}

// switchOnAvoidance is the avoidance rule the review runs with: the language's
// switch is on and the index is the one under test.
func switchOnAvoidance(index idiom.Index) *study.IdiomAvoidance {
	return &study.IdiomAvoidance{
		Index:      index,
		Enabled:    func(string) bool { return true },
		Parameters: idiom.DefaultParameters(),
	}
}

func TestLemmaCardControlPassesWhenStudyPrefersTheIdiomFreeSentence(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
	check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}))

	t.Run("it is the lemma-card check", func(t *testing.T) {
		require.Equal(t, checkNameIdiomLemmaCard, check.Name)
	})
	t.Run("it passes", func(t *testing.T) {
		require.Equal(t, checkPass, check.Status)
	})
	t.Run("it needs no explanation", func(t *testing.T) {
		require.Empty(t, check.Detail)
	})
}

func TestLemmaCardControlFailsWhenStudyDoesNotPreferTheIdiomFreeSentence(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
	reviewCase.LemmaCardSentence = "Anche lui è un ragazzo in gamba."
	check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}))

	require.Equal(t, checkFail, check.Status)
	require.Contains(t, check.Detail, reviewCase.LemmaCardSentence, "the failure names the observed lemma-card sentence")
}

// TestGermanLemmaCardControlIsInconclusive records the ticket's honest outcome:
// the real German entry carries the placeholder "jemanden" and five words, so
// the current matcher never sees a candidate in either sentence. The control is
// inconclusive rather than a failure, and ADR 0158's German matching is out of
// scope here.
func TestGermanLemmaCardControlIsInconclusive(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-arm-lemma-card")
	check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{armPlaceholder()}}))

	require.Equal(t, checkInconclusive, check.Status)
	require.Contains(t, check.Detail, "no Idiom candidate")
	require.Contains(t, check.Detail, reviewCase.IdiomSentence)
}

func TestLemmaCardControlMakesNoProviderCall(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
	var calls int
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		calls++
		return idiomStubAnswer{translation: "capable", gloss: "capable"}
	})
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Client: client, Provider: idiomTestProviderMetadata(),
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}),
	})
	t.Run("a lemma-card control needs no provider call", func(t *testing.T) {
		require.Zero(t, calls)
	})
	t.Run("it still passes", func(t *testing.T) {
		require.Equal(t, checkPass, idiomCheckStatus(report.Cases[0], checkNameIdiomLemmaCard))
	})
}

func TestIdiomReviewCountsPassingAndFailingLemmaCardControlsInTheGate(t *testing.T) {
	passing := embeddedIdiomCase(t, "it-gamba-lemma-card")
	failing := embeddedIdiomCase(t, "it-gamba-lemma-card")
	failing.ID = "it-gamba-lemma-card-failing"
	failing.LemmaCardSentence = "Anche lui è un ragazzo in gamba."

	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{passing, failing}},
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}),
	})

	require.Equal(t, 2, report.Summary.LemmaCardControls)
	require.Equal(t, 1, report.Summary.ChecksPass)
	require.Equal(t, 1, report.Summary.ChecksFail)
}

func TestLemmaCardControlReportKeepsTheOperatorVerdictBlank(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}),
	})
	var output bytes.Buffer
	require.NoError(t, writeIdiomReport(&output, report))
	require.Contains(t, output.String(), "- [ ] Anchor card moved to an idiom-free sentence — verdict: __________")
}

func TestLemmaCardControlCheckRequiresADictionaryIndex(t *testing.T) {
	check := lemmaCardControlCheck(t.Context(), embeddedIdiomCase(t, "it-gamba-lemma-card"), nil)
	require.Equal(t, checkFail, check.Status)
	require.Contains(t, check.Detail, "MOUSEION_DICTIONARY_INDEX")
}

// embeddedIdiomCase loads one case from the frozen embedded set.
func embeddedIdiomCase(t *testing.T, id string) idiomReviewCase {
	t.Helper()
	cases, err := loadIdiomCaseSet(bytes.NewReader(idiomReviewCases))
	require.NoError(t, err)
	for _, reviewCase := range cases.Cases {
		if reviewCase.ID == id {
			return reviewCase
		}
	}
	t.Fatalf("embedded idiom case %q not found", id)
	return idiomReviewCase{}
}

func TestOpenIdiomDictionaryIndex(t *testing.T) {
	t.Run("no configured index", func(t *testing.T) {
		t.Setenv("MOUSEION_DICTIONARY_INDEX", "")
		_, err := openIdiomDictionaryIndex(t.Context())
		require.ErrorContains(t, err, "MOUSEION_DICTIONARY_INDEX")
	})
	t.Run("configured index", func(t *testing.T) {
		t.Setenv("MOUSEION_DICTIONARY_INDEX", writeIdiomReviewIndex(t, inGamba()))
		index, err := openIdiomDictionaryIndex(t.Context())
		require.NoError(t, err)
		require.Equal(t, "fixture-v1", index.Version())
		require.NoError(t, index.Close())
	})
	t.Run("missing index", func(t *testing.T) {
		t.Setenv("MOUSEION_DICTIONARY_INDEX", filepath.Join(t.TempDir(), "absent.sqlite"))
		_, err := openIdiomDictionaryIndex(t.Context())
		require.ErrorContains(t, err, "open dictionary index")
	})
	t.Run("index without idiom lookup", func(t *testing.T) {
		t.Setenv("MOUSEION_DICTIONARY_INDEX", writeIndexWithoutIdioms(t))
		_, err := openIdiomDictionaryIndex(t.Context())
		require.ErrorContains(t, err, "no idiom lookup")
	})
}

// The command's case-set report now needs a dictionary index: the lemma-card
// controls read Study's avoidance rule through it.
func TestExecuteIdiomCommandRequiresADictionaryIndex(t *testing.T) {
	t.Setenv("MOUSEION_DICTIONARY_INDEX", "")
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	options, err := parseReviewCommand([]string{"-review", "idiom", "-out", filepath.Join(t.TempDir(), "report.md")})
	require.NoError(t, err)
	err = executeIdiomCommand(context.Background(), options, new(bytes.Buffer), func() (reviewEnvironment, error) {
		return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
	}, openNoIdiomSampleSource)
	require.ErrorContains(t, err, "MOUSEION_DICTIONARY_INDEX")
}

// A case-set report with a real index passes the Italian lemma-card control and
// reports the one the current matcher cannot see as inconclusive.
func TestExecuteIdiomCommandScoresTheLemmaCardControls(t *testing.T) {
	t.Setenv("MOUSEION_DICTIONARY_INDEX", writeIdiomReviewIndex(t, inGamba(), armPlaceholder()))
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	path := filepath.Join(t.TempDir(), "idiom-review.md")
	options, err := parseReviewCommand([]string{"-review", "idiom", "-out", path, "-date", "2026-12-05"})
	require.NoError(t, err)
	require.NoError(t, executeIdiomCommand(context.Background(), options, new(bytes.Buffer), func() (reviewEnvironment, error) {
		return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
	}, openNoIdiomSampleSource))
	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)
	report := string(rendered)
	require.Contains(t, report, "- Dictionary index version: `fixture-v1`")
	require.Contains(t, report, "- Idiom index version: `idiom-matcher/2|fixture-v1|")
	require.Contains(t, report, "## `it-gamba-lemma-card` — it `in gamba` (lemma-card control)")
	require.Contains(t, report, "| lemma card moves off the idiom sentence | **PASS** |")
	require.Contains(t, report, "## `de-arm-lemma-card` — de `jemanden auf den Arm nehmen` (lemma-card control)")
	require.Contains(t, report, "| lemma card moves off the idiom sentence | **INCONCLUSIVE**")
}
