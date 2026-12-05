package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/study"
	"github.com/stretchr/testify/require"
	_ "modernc.org/sqlite"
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

// inGamba makes the Italian control's idiom sentence a candidate: the entry
// matches "in" and "gamba" in order.
func inGamba() idiom.Entry {
	return idiom.Entry{Language: "it", Headword: "in gamba", UPOS: "ADJ", Words: []string{"in", "gamba"}, Source: "test", Version: "1"}
}

// armPlaceholder is the German entry as the index actually stores it: five
// words, including the placeholder "jemanden", so the matcher never indexes a
// candidate (ADR 0158, out of scope here).
func armPlaceholder() idiom.Entry {
	return idiom.Entry{
		Language: "de", Headword: "jemanden auf den Arm nehmen", UPOS: "PHRASE",
		Words: []string{"jemanden", "auf", "den", "arm", "nehmen"}, Source: "test", Version: "1",
	}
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

	require.Equal(t, checkNameIdiomLemmaCard, check.Name)
	require.Equal(t, checkPass, check.Status)
	require.Empty(t, check.Detail)
}

func TestLemmaCardControlFailsWhenStudyDoesNotPreferTheIdiomFreeSentence(t *testing.T) {
	t.Run("the lemma-card sentence is also a candidate", func(t *testing.T) {
		reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
		reviewCase.LemmaCardSentence = "Anche lui è un ragazzo in gamba."
		check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}))

		require.Equal(t, checkFail, check.Status)
		require.Contains(t, check.Detail, reviewCase.LemmaCardSentence, "the failure names the observed lemma-card sentence")
	})
	t.Run("neither sentence is a candidate", func(t *testing.T) {
		reviewCase := embeddedIdiomCase(t, "it-gamba-lemma-card")
		check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{}))

		require.Equal(t, checkFail, check.Status)
		require.Contains(t, check.Detail, reviewCase.IdiomSentence)
		require.Contains(t, check.Detail, reviewCase.LemmaCardSentence)
	})
}

// TestGermanLemmaCardControlIsVacuous records the ticket's honest outcome: the
// real German entry carries the placeholder "jemanden" and five words, so the
// current matcher never sees a candidate in either sentence. The control fails;
// ADR 0158's German matching is out of scope here.
func TestGermanLemmaCardControlIsVacuous(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-arm-lemma-card")
	check := lemmaCardControlCheck(t.Context(), reviewCase, switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{armPlaceholder()}}))

	require.Equal(t, checkFail, check.Status)
	require.Contains(t, check.Detail, reviewCase.IdiomSentence)
	require.Contains(t, check.Detail, reviewCase.LemmaCardSentence)
	require.Contains(t, check.Detail, "prefers neither")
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
	require.Zero(t, calls, "a lemma-card control needs no provider call")
	require.Equal(t, checkPass, idiomCheckStatus(report.Cases[0], checkNameIdiomLemmaCard))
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

// idiomReviewIndexSchema is the read-only schema of an index that carries the
// idiom lookup alongside the tables OpenIndex loads at startup. Format 5 is the
// first format with the idiom tables.
const idiomReviewIndexSchema = `
CREATE TABLE metadata (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE entries (language TEXT NOT NULL, lemma TEXT NOT NULL, upos TEXT NOT NULL, senses_json TEXT NOT NULL, gender TEXT NOT NULL, article TEXT NOT NULL, plural TEXT NOT NULL, ipa TEXT NOT NULL, principal_parts TEXT NOT NULL, PRIMARY KEY(language, lemma, upos));
CREATE TABLE greek_entries (headword TEXT NOT NULL, upos TEXT NOT NULL, etymology_number TEXT NOT NULL, senses_json TEXT NOT NULL, forms_json TEXT NOT NULL);
CREATE TABLE idiom_entries (language TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, words_json TEXT NOT NULL, senses_json TEXT NOT NULL, source TEXT NOT NULL, version TEXT NOT NULL, PRIMARY KEY(language, headword, upos, source));
CREATE TABLE idiom_words (language TEXT NOT NULL, word TEXT NOT NULL, headword TEXT NOT NULL, upos TEXT NOT NULL, source TEXT NOT NULL, PRIMARY KEY(language, word, headword, upos, source));
CREATE INDEX idiom_words_lookup ON idiom_words(language, word);`

// writeIdiomReviewIndex writes a minimal read-only dictionary index with the
// given idiom entries and its provider version.
func writeIdiomReviewIndex(t *testing.T, entries ...idiom.Entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), idiomReviewIndexSchema)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'), ('index_format', '5')`)
	require.NoError(t, err)
	for _, entry := range entries {
		wordsJSON, err := json.Marshal(entry.Words)
		require.NoError(t, err)
		sensesJSON, err := json.Marshal(entry.Senses)
		require.NoError(t, err)
		_, err = db.ExecContext(t.Context(),
			`INSERT INTO idiom_entries VALUES (?, ?, ?, ?, ?, ?, ?)`,
			entry.Language, entry.Headword, entry.UPOS, string(wordsJSON), string(sensesJSON), entry.Source, entry.Version)
		require.NoError(t, err)
		for _, word := range entry.Words {
			_, err = db.ExecContext(t.Context(),
				`INSERT INTO idiom_words VALUES (?, ?, ?, ?, ?)`,
				entry.Language, strings.ToLower(word), entry.Headword, entry.UPOS, entry.Source)
			require.NoError(t, err)
		}
	}
	require.NoError(t, db.Close())
	return path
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

// writeIndexWithoutIdioms writes a valid index that predates the idiom lookup,
// so a review cannot check its lemma-card controls against it.
func writeIndexWithoutIdioms(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "dictionary.sqlite")
	db, err := sql.Open("sqlite", path)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), idiomReviewIndexSchema+`
DROP TABLE idiom_entries;
DROP TABLE idiom_words;`)
	require.NoError(t, err)
	_, err = db.ExecContext(t.Context(), `INSERT INTO metadata VALUES ('provider_version', 'fixture-v1'), ('index_format', '5')`)
	require.NoError(t, err)
	require.NoError(t, db.Close())
	return path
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
// fails the vacuous German one honestly.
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
	require.Contains(t, report, "## `it-gamba-lemma-card` — it `in gamba` (lemma-card control)")
	require.Contains(t, report, "| lemma card moves off the idiom sentence | **PASS** |")
	require.Contains(t, report, "## `de-arm-lemma-card` — de `jemanden auf den Arm nehmen` (lemma-card control)")
	require.Contains(t, report, "| lemma card moves off the idiom sentence | **FAIL**")
}
