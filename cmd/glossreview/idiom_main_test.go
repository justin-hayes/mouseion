package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/stretchr/testify/require"
)

func TestEmbeddedIdiomCaseSetCoversEveryKindAndLanguage(t *testing.T) {
	cases, err := loadIdiomCaseSet(bytes.NewReader(idiomReviewCases))
	require.NoError(t, err)

	t.Run("version is pinned", func(t *testing.T) {
		require.Equal(t, "idiom-review-v6", cases.Version)
	})
	t.Run("every supported language is present", func(t *testing.T) {
		seen := map[string]bool{}
		for _, reviewCase := range cases.Cases {
			seen[reviewCase.Language] = true
		}
		for _, language := range reviewLanguages {
			require.True(t, seen[language], "case set has no %s case", language)
		}
	})
	t.Run("every case kind is present", func(t *testing.T) {
		seen := map[idiomCaseKind]bool{}
		for _, reviewCase := range cases.Cases {
			seen[reviewCase.Kind] = true
		}
		for _, kind := range idiomCaseKinds {
			require.True(t, seen[kind], "case set has no %s case", kind)
		}
	})
	t.Run("the reviewed cases are present", func(t *testing.T) {
		ids := idiomCaseIDs(cases)
		for _, want := range []string{
			"it-in-gamba", "it-in-bocca-al-lupo", "it-macchina-da-scrivere",
			"el-kano-ta-strava-matia", "it-tagliare-la-corda-literal",
			"de-jemanden-auf-den-arm-nehmen-literal", "it-gamba-lemma-card", "de-arm-lemma-card",
			"it-di-fronte", "it-rispetto-a-comparative", "it-fare-bene-literal",
			"it-in-giro", "it-casa-isolata-remote",
			"de-loeffel-abgeben-verb-second", "de-besuch-abstatten-separable",
			"de-ruecken-fallen-filled-placeholder", "de-loeffel-cross-clause-negative",
			"de-mund-halten-literal", "fr-s-en-prendre-a",
			"fr-en-fait-clitic-en-faire", "fr-en-fait-en-tenir",
			"el-mou-ti-dinei", "el-sou-ti-dinei", "el-tin-patisa", "el-ta-ftiachno",
			"el-ta-ftiachno-literal", "el-ti-na-sou-po-literal",
		} {
			require.Contains(t, ids, want)
		}
	})
	t.Run("positive cases expect a Gloss", func(t *testing.T) {
		for _, reviewCase := range cases.Cases {
			if reviewCase.Kind != idiomCasePositive {
				continue
			}
			require.NotEmpty(t, reviewCase.ExpectedGloss, "%s has no expected Gloss", reviewCase.ID)
			require.NotEmpty(t, reviewCase.Evidence, "%s has no frozen evidence", reviewCase.ID)
		}
	})
	t.Run("the 2026-11-08 review failures carry their expected outcomes", func(t *testing.T) {
		byID := map[string]idiomReviewCase{}
		for _, reviewCase := range cases.Cases {
			byID[reviewCase.ID] = reviewCase
		}
		t.Run("di fronte", func(t *testing.T) {
			require.Equal(t, idiomCasePositive, byID["it-di-fronte"].Kind)
			require.Len(t, byID["it-di-fronte"].Evidence, 4, "di fronte carries the pooled adjective and adverb senses")
		})
		t.Run("rispetto a", func(t *testing.T) {
			require.Equal(t, idiomCaseAmbiguous, byID["it-rispetto-a-comparative"].Kind)
		})
		t.Run("fare bene", func(t *testing.T) {
			require.Equal(t, idiomCaseLiteralUse, byID["it-fare-bene-literal"].Kind)
			require.Len(t, byID["it-fare-bene-literal"].Evidence, 3, "fare bene keeps its literal-use marker sense")
		})
	})
	t.Run("the 2026-11-08 v2 re-run failures carry their expected outcomes", func(t *testing.T) {
		byID := map[string]idiomReviewCase{}
		for _, reviewCase := range cases.Cases {
			byID[reviewCase.ID] = reviewCase
		}
		t.Run("in giro leaves out the sentence verb", func(t *testing.T) {
			require.Equal(t, idiomCasePositive, byID["it-in-giro"].Kind)
			require.Subset(t, byID["it-in-giro"].GlossExcludes, []string{"go", "andare"})
		})
		t.Run("casa isolata has no fitting sense", func(t *testing.T) {
			require.Equal(t, idiomCaseAmbiguous, byID["it-casa-isolata-remote"].Kind)
			require.Len(t, byID["it-casa-isolata-remote"].Evidence, 2, "only the detached-house and homestead senses")
		})
	})
	t.Run("the French cases carry the reviewed outcomes", func(t *testing.T) {
		byID := map[string]idiomReviewCase{}
		for _, reviewCase := range cases.Cases {
			byID[reviewCase.ID] = reviewCase
		}
		t.Run("s'en prendre a is a positive", func(t *testing.T) {
			require.Equal(t, idiomCasePositive, byID["fr-s-en-prendre-a"].Kind)
			require.Equal(t, "to blame", byID["fr-s-en-prendre-a"].ExpectedGloss)
		})
		t.Run("en fait through a clitic has no fitting sense", func(t *testing.T) {
			require.Equal(t, idiomCaseAmbiguous, byID["fr-en-fait-clitic-en-faire"].Kind)
			require.Empty(t, byID["fr-en-fait-clitic-en-faire"].ExpectedGloss)
		})
		t.Run("en fait through literal facts is literal use", func(t *testing.T) {
			require.Equal(t, idiomCaseLiteralUse, byID["fr-en-fait-en-tenir"].Kind)
			require.Empty(t, byID["fr-en-fait-en-tenir"].ExpectedGloss)
		})
	})
	t.Run("the Greek cases carry the reviewed outcomes", func(t *testing.T) {
		byID := map[string]idiomReviewCase{}
		for _, reviewCase := range cases.Cases {
			byID[reviewCase.ID] = reviewCase
		}
		t.Run("the clitic idioms are positives", func(t *testing.T) {
			for id, gloss := range map[string]string{
				"el-mou-ti-dinei": "to get on someone's nerves",
				"el-sou-ti-dinei": "to get on someone's nerves",
				"el-tin-patisa":   "to get caught out",
				"el-ta-ftiachno":  "to make up",
			} {
				require.Equal(t, idiomCasePositive, byID[id].Kind, id)
				require.Equal(t, gloss, byID[id].ExpectedGloss, id)
			}
		})
		t.Run("the literal controls are omitted", func(t *testing.T) {
			for _, id := range []string{"el-ta-ftiachno-literal", "el-ti-na-sou-po-literal"} {
				require.Equal(t, idiomCaseLiteralUse, byID[id].Kind, id)
				require.Empty(t, byID[id].ExpectedGloss, id)
			}
		})
	})
	t.Run("literal-use and ambiguous controls expect no Gloss", func(t *testing.T) {
		for _, reviewCase := range cases.Cases {
			if reviewCase.Kind != idiomCaseLiteralUse && reviewCase.Kind != idiomCaseAmbiguous {
				continue
			}
			require.Empty(t, reviewCase.ExpectedGloss, "%s must not expect a Gloss", reviewCase.ID)
		}
	})
}

func TestLoadIdiomCaseSetRejectsUnknownFieldsAndIncompleteCases(t *testing.T) {
	valid := `{"version":"v1","cases":[` +
		`{"id":"it-positive","language":"it","kind":"positive","headword":"in gamba","matched_forms":["in"],"sentence":"In gamba.","evidence":[{"evidence_id":"e1","gloss":"capable"}],"expected_gloss":"capable"},` +
		`{"id":"de-literal","language":"de","kind":"literal_use_control","headword":"auf den Arm nehmen","matched_forms":["Arm"],"sentence":"Auf den Arm.","evidence":[{"evidence_id":"e1","gloss":"leg"}]},` +
		`{"id":"el-lemma","language":"el","kind":"lemma_card_control","headword":"κάνω τα στραβά μάτια","anchor_lemma":"μάτι","anchor_upos":"NOUN","anchor_form":"μάτια","idiom_sentence":"Τα στραβά μάτια.","lemma_card_sentence":"Τα μάτια μου."}]}`
	for name, testCase := range map[string]struct {
		input string
		want  string
	}{
		"unknown field":          {input: strings.Replace(valid, `"headword":"in gamba"`, `"headword":"in gamba","unexpected":true`, 1), want: "unknown field"},
		"missing language":       {input: strings.Replace(valid, `"language":"el"`, `"language":"it"`, 1), want: "no el case"},
		"no cases":               {input: `{"version":"v1","cases":[]}`, want: "no cases"},
		"missing kind":           {input: strings.Replace(valid, `"kind":"positive"`, `"kind":"unexpected"`, 1), want: "unknown kind"},
		"positive without Gloss": {input: strings.Replace(valid, `,"expected_gloss":"capable"`, ``, 1), want: "needs an expected Gloss"},
		"duplicate case id":      {input: strings.Replace(valid, `"id":"de-literal"`, `"id":"it-positive"`, 1), want: "duplicate case id"},
		"evidence without an ID": {input: strings.Replace(valid, `{"evidence_id":"e1","gloss":"leg"}`, `{"gloss":"leg"}`, 1), want: "evidence id is required"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadIdiomCaseSet(strings.NewReader(testCase.input))
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestIdiomCaseValidationRejectsIncompleteControls(t *testing.T) {
	base := idiomReviewCase{
		ID: "it-positive", Language: "it", Kind: idiomCasePositive, Headword: "in gamba",
		MatchedForms: []string{"in", "gamba"}, Sentence: "È in gamba.", ExpectedGloss: "capable",
		Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "capable"}},
	}
	for name, mutate := range map[string]func(*idiomReviewCase){
		"empty id":               func(c *idiomReviewCase) { c.ID = "" },
		"unsupported language":   func(c *idiomReviewCase) { c.Language = "es" },
		"empty headword":         func(c *idiomReviewCase) { c.Headword = "" },
		"no matched forms":       func(c *idiomReviewCase) { c.MatchedForms = nil },
		"blank matched form":     func(c *idiomReviewCase) { c.MatchedForms = []string{" "} },
		"empty sentence":         func(c *idiomReviewCase) { c.Sentence = "" },
		"no evidence":            func(c *idiomReviewCase) { c.Evidence = nil },
		"missing evidence id":    func(c *idiomReviewCase) { c.Evidence[0].EvidenceID = "" },
		"missing evidence gloss": func(c *idiomReviewCase) { c.Evidence[0].Gloss = "" },
		"duplicate evidence":     func(c *idiomReviewCase) { c.Evidence = append(c.Evidence, c.Evidence[0]) },
		"missing expected Gloss": func(c *idiomReviewCase) { c.ExpectedGloss = "" },
	} {
		t.Run(name, func(t *testing.T) {
			reviewCase := base
			reviewCase.Evidence = append([]enrichment.LexicalSense(nil), base.Evidence...)
			mutate(&reviewCase)
			require.Error(t, reviewCase.validate())
		})
	}

	lemma := idiomReviewCase{
		ID: "it-lemma", Language: "it", Kind: idiomCaseLemmaCard, Headword: "in gamba",
		AnchorLemma: "gamba", AnchorUPOS: "NOUN", AnchorForm: "gamba",
		IdiomSentence: "È un ragazzo in gamba.", LemmaCardSentence: "Mi fa male la gamba.",
	}
	literal := idiomReviewCase{
		ID: "it-literal", Language: "it", Kind: idiomCaseLiteralUse, Headword: "tagliare la corda",
		MatchedForms: []string{"Tagliò", "la", "corda"}, Sentence: "Tagliò la corda del pacco.", ExpectedGloss: "to run away",
		Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "to run away"}},
	}
	require.ErrorContains(t, literal.validate(), "literal-use control has no expected Gloss")

	for name, mutate := range map[string]func(*idiomReviewCase){
		"no anchor lemma":        func(c *idiomReviewCase) { c.AnchorLemma = "" },
		"no anchor upos":         func(c *idiomReviewCase) { c.AnchorUPOS = "" },
		"no anchor form":         func(c *idiomReviewCase) { c.AnchorForm = "" },
		"no idiom sentence":      func(c *idiomReviewCase) { c.IdiomSentence = "" },
		"no lemma-card sentence": func(c *idiomReviewCase) { c.LemmaCardSentence = "" },
		"same sentence":          func(c *idiomReviewCase) { c.LemmaCardSentence = c.IdiomSentence },
		"missing anchor":         func(c *idiomReviewCase) { c.LemmaCardSentence = "Mi fa male la testa." },
	} {
		t.Run(name, func(t *testing.T) {
			reviewCase := lemma
			mutate(&reviewCase)
			require.Error(t, reviewCase.validate())
		})
	}
}

func TestReviewIdiomScoresCasesThroughTheStubbedIdiomContract(t *testing.T) {
	var calls int
	client := stubIdiomClient(t, func(payload idiomProviderRequestPayload) idiomStubAnswer {
		calls++
		if payload.Headword == "tagliare la corda" {
			return idiomStubAnswer{translation: "to run away", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "The cord belongs to the parcel."}
		}
		return idiomStubAnswer{translation: "capable", gloss: "capable"}
	})
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:                    time.Date(2026, 11, 8, 12, 0, 0, 0, time.UTC),
		Cases:                  idiomReviewTestCases(),
		Client:                 client,
		Provider:               idiomTestProviderMetadata(),
		MatcherVersion:         "idiom-matcher/1",
		GapBound:               2,
		DictionaryIndexVersion: "fixture-v1",
		Idioms:                 switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}),
	})
	require.Len(t, report.Cases, 4)
	byID := idiomResultsByCaseID(report.Cases)

	t.Run("one provider request per provider case", func(t *testing.T) {
		require.Equal(t, 3, calls, "the lemma-card control needs no provider call")
	})
	t.Run("positive case is confirmed", func(t *testing.T) {
		require.Equal(t, idiomOutcomeConfirmed, byID["it-in-gamba"].Outcome)
		require.Equal(t, checkPass, idiomCheckStatus(byID["it-in-gamba"], checkNameIdiomConfirmed))
	})
	t.Run("literal-use control is rejected", func(t *testing.T) {
		require.Equal(t, idiomOutcomeLiteralUse, byID["it-tagliare-la-corda"].Outcome)
		require.Equal(t, checkPass, idiomCheckStatus(byID["it-tagliare-la-corda"], checkNameIdiomOmitted))
	})
	t.Run("lemma-card control passes through Study's avoidance rule", func(t *testing.T) {
		result := byID["it-gamba-lemma-card"]
		require.Equal(t, idiomOutcomeLemmaCardControl, result.Outcome)
		require.Equal(t, checkPass, idiomCheckStatus(result, checkNameIdiomLemmaCard))
		require.Len(t, result.Checks, 1)
	})
	t.Run("summary", func(t *testing.T) {
		require.Equal(t, idiomReviewSummary{Total: 4, Confirmed: 2, LiteralUse: 1, LemmaCardControls: 1, ChecksPass: 4}, report.Summary)
	})

	var output bytes.Buffer
	require.NoError(t, writeIdiomReport(&output, report))
	rendered := output.String()
	for name, fragment := range map[string]string{
		"title":            "# Idiom card review — `idiom-card-v3`",
		"date":             "- Date: 2026-11-08",
		"model":            "- Model: `gpt-review`",
		"reasoning":        "- Reasoning setting: `low`",
		"prompt contract":  "- Prompt contract: `idiom-card-v3`",
		"matcher version":  "- Matcher version: `idiom-matcher/1`",
		"gap bound":        "- Matcher gap bound: 2",
		"index version":    "- Dictionary index version: `fixture-v1`",
		"case set":         "- Case set: `idiom-review-test` (4 cases)",
		"sample absent":    "- Sample: not requested",
		"gate":             "- [ ] Gate evaluated and recorded: __________",
		"case heading":     "## `it-in-gamba` — it `in gamba` (positive)",
		"matched words":    "- Matched words: `in, gamba`",
		"request headword": "| headword | `in gamba` |",
		"outcome":          "- Outcome: `confirmed`",
		"gloss":            "- Raw Gloss: `capable`",
		"confirmed check":  "| outcome is `confirmed` | **PASS** |",
		"omitted check":    "| card is omitted (`literal_use` or `ambiguous`) | **PASS** |",
		"lemma check":      "| lemma card moves off the idiom sentence | **PASS** |",
		"citation verdict": "- [ ] Citation form — verdict: __________",
		"meaning verdict":  "- [ ] Meaning in context (correct, near-miss or misleading) — verdict: __________",
		"gate misleading":  "- no card, in a control or the sample, teaches a misleading meaning;",
		"gate near-miss":   "- at most 3 cards, across the controls and the sample, are near-misses.",
		"gate sample":      "- the sample contains 30 confirmed cards;",
		"gate grades":      "A control whose card is omitted, as `literal_use` or `ambiguous`, passes.",
		"gate confirmed":   "A control whose card is confirmed is graded like any other card.",
		"gate lemma":       "- every lemma-card control passes;",
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, rendered, fragment)
		})
	}
	t.Run("no API key", func(t *testing.T) {
		require.NotContains(t, rendered, "test-key")
	})
}

func TestReviewIdiomFailsAControlThatIsWronglyConfirmedOrRejected(t *testing.T) {
	t.Run("a confirmed literal-use control fails", func(t *testing.T) {
		client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
			return idiomStubAnswer{translation: "to run away", gloss: "to run away"}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{
			Now: time.Now(), Cases: idiomReviewTestCases(), Client: client, Provider: idiomTestProviderMetadata(),
		})
		result := idiomResultsByCaseID(report.Cases)["it-tagliare-la-corda"]
		require.Equal(t, idiomOutcomeConfirmed, result.Outcome)
		require.Equal(t, checkFail, idiomCheckStatus(result, checkNameIdiomOmitted))
	})
	t.Run("a rejected positive case fails", func(t *testing.T) {
		client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
			return idiomStubAnswer{translation: "capable", unresolvedKind: string(enrichment.ContextualGlossUnresolvedAmbiguous), reason: "Not enough evidence."}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{
			Now: time.Now(), Cases: idiomReviewTestCases(), Client: client, Provider: idiomTestProviderMetadata(),
		})
		result := idiomResultsByCaseID(report.Cases)["it-in-gamba"]
		require.Equal(t, idiomOutcomeAmbiguous, result.Outcome)
		require.Equal(t, checkFail, idiomCheckStatus(result, checkNameIdiomConfirmed))
	})
}

func TestClassifyIdiomOutcomeAppliesStudyAcceptance(t *testing.T) {
	t.Run("a Gloss citing a sense is confirmed", func(t *testing.T) {
		result := idiomCaseResult{Response: enrichment.TranslationResponse{
			Gloss: "capable", SentenceTranslation: "He is capable.", EvidenceIDs: []string{"e1"},
		}}
		require.Equal(t, idiomOutcomeConfirmed, classifyIdiomOutcome(result))
	})
	t.Run("an uncited Gloss is not confirmed", func(t *testing.T) {
		result := idiomCaseResult{Response: enrichment.TranslationResponse{
			Gloss: "capable", SentenceTranslation: "He is capable.", ContextOnly: true,
		}}
		require.Equal(t, idiomOutcomeUnresolved, classifyIdiomOutcome(result))
	})
	t.Run("a Gloss without a sentence translation is not confirmed", func(t *testing.T) {
		result := idiomCaseResult{Response: enrichment.TranslationResponse{
			Gloss: "capable", EvidenceIDs: []string{"e1"},
		}}
		require.Equal(t, idiomOutcomeUnresolved, classifyIdiomOutcome(result))
	})
}

// executeIdiomCommand runs the case set with no database and pins the index the
// lemma-card controls read. The Book sample is #3365.
func TestExecuteIdiomCommandWritesTheDatedCaseSetReport(t *testing.T) {
	t.Parallel()
	indexPath := writeIdiomReviewIndex(t, inGamba(), armPlaceholder(), spoonAbgeben())
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	path := filepath.Join(t.TempDir(), "idiom-review.md")
	options, err := parseReviewCommand([]string{"-review", "idiom", "-out", path, "-date", "2026-12-05"})
	require.NoError(t, err)
	options.DictionaryIndexPath = indexPath
	var output bytes.Buffer
	require.NoError(t, executeIdiomCommand(context.Background(), options, &output,
		func() (reviewEnvironment, error) {
			return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
		}, openNoIdiomSampleSource))

	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)
	for name, fragment := range map[string]string{
		"report title":  "# Idiom card review — `idiom-card-v3`",
		"report date":   "- Date: 2026-12-05",
		"full case set": "- Case set: `idiom-review-v6` (27 cases)",
		"matcher":       "- Matcher version: `idiom-matcher/2`",
		"index version": "- Dictionary index version: `fixture-v1`",
		"sample absent": "- Sample: not requested; the rollout gate cannot pass without one",
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Contains(t, string(rendered), fragment)
		})
	}
	t.Run("no sample requested", func(t *testing.T) {
		t.Parallel()
		require.Contains(t, string(rendered), "## Sample\n\nNo sample was requested. Run with `-book <id>` before evaluating the gate.")
		require.Contains(t, string(rendered), "the rollout gate cannot pass without one")
	})
	t.Run("stdout", func(t *testing.T) {
		t.Parallel()
		require.Equal(t, "idiom review report written: path="+path+" cases=27 sample=0\n", output.String())
	})
}

// A canceled run must not leave a report with every case recorded as a
// provider error.
func TestAnInterruptedIdiomReviewWritesNoReport(t *testing.T) {
	t.Parallel()
	indexPath := writeIdiomReviewIndex(t, inGamba())
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	path := filepath.Join(t.TempDir(), "idiom-review.md")
	options, err := parseReviewCommand([]string{"-review", "idiom", "-out", path})
	require.NoError(t, err)
	options.DictionaryIndexPath = indexPath

	err = executeIdiomCommand(ctx, options, io.Discard, func() (reviewEnvironment, error) {
		return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
	}, openNoIdiomSampleSource)
	require.ErrorIs(t, err, context.Canceled)
	require.NoFileExists(t, path)
}

func TestParseReviewCommandSelectsTheIdiomReviewAndDefaultsTheLanguage(t *testing.T) {
	options, err := parseReviewCommand([]string{"-review", "idiom", "-date", "2026-11-08"})
	require.NoError(t, err)
	require.Equal(t, reviewKindIdiom, options.Kind)
	require.Equal(t, "it", options.Language)

	_, err = parseReviewCommand([]string{"-review", "unexpected"})
	require.ErrorContains(t, err, "unknown review")
}

func TestRunRejectsAnUnconfiguredIdiomProvider(t *testing.T) {
	t.Setenv("MOUSEION_LLM_ENABLED", "false")
	t.Setenv("MOUSEION_LLM_API_KEY", "")
	t.Setenv("MOUSEION_LLM_MODEL", "")
	require.ErrorContains(t, run(context.Background(), []string{"-review", "idiom"}, io.Discard), "no provider is configured")
}

func TestOpenIdiomReviewEnvironmentRecordsTheIdiomCardReasoningEffort(t *testing.T) {
	t.Setenv("MOUSEION_LLM_ENABLED", "true")
	t.Setenv("MOUSEION_LLM_API_KEY", "test-key")
	t.Setenv("MOUSEION_LLM_MODEL", "gpt-review")
	t.Setenv("MOUSEION_LLM_BASE_URL", "https://stub.example/v1")
	t.Setenv("MOUSEION_LLM_SUPPORTS_REASONING_EFFORT", "true")
	t.Setenv("MOUSEION_LLM_REASONING_EFFORT", "low")
	t.Setenv("MOUSEION_LLM_IDIOM_REASONING_EFFORT", "medium")

	idiomEnvironment, err := openIdiomReviewEnvironment()
	require.NoError(t, err)
	require.Equal(t, "medium", idiomEnvironment.Provider.ReasoningEffort)
	require.Equal(t, "gpt-review/idiom-card-v3-reasoning-medium", idiomEnvironment.Provider.ProviderVersion)

	gloss, err := openReviewEnvironment()
	require.NoError(t, err)
	require.Equal(t, "low", gloss.Provider.ReasoningEffort, "the Gloss review keeps the global effort")
}

// assertFrozenIdiomCasesUnchanged checks that every case in a frozen snapshot
// still appears unchanged in the embedded set. The snapshots are decoded
// without the current coverage validation (v1 predates the ambiguous-control
// class; v2 and v3 predate the cross-clause negative), because validating them
// against today's kind list would reject a faithful snapshot.
func assertFrozenIdiomCasesUnchanged(t *testing.T, version, file string, count int) {
	t.Helper()
	snapshotBytes, err := os.ReadFile(filepath.Join("testdata", file)) //nolint:gosec // the caller names one committed snapshot.
	require.NoError(t, err)
	var frozen idiomReviewCaseSet
	require.NoError(t, json.Unmarshal(snapshotBytes, &frozen))
	require.Equal(t, version, frozen.Version)
	require.Len(t, frozen.Cases, count)
	current, err := loadIdiomCaseSet(bytes.NewReader(idiomReviewCases))
	require.NoError(t, err)
	byID := map[string]idiomReviewCase{}
	for _, reviewCase := range current.Cases {
		byID[reviewCase.ID] = reviewCase
	}
	for _, frozenCase := range frozen.Cases {
		t.Run(frozenCase.ID, func(t *testing.T) {
			currentCase, ok := byID[frozenCase.ID]
			require.True(t, ok, "the current set dropped the %s case", version)
			require.Equal(t, frozenCase, currentCase)
		})
	}
}

func TestIdiomCaseSetKeepsEveryV1CaseUnchanged(t *testing.T) {
	assertFrozenIdiomCasesUnchanged(t, "idiom-review-v1", "idiom_review_cases_v1.json", 8)
}

func TestIdiomCaseSetKeepsEveryV2CaseUnchanged(t *testing.T) {
	assertFrozenIdiomCasesUnchanged(t, "idiom-review-v2", "idiom_review_cases_v2.json", 11)
}

func TestIdiomCaseSetKeepsEveryV3CaseUnchanged(t *testing.T) {
	assertFrozenIdiomCasesUnchanged(t, "idiom-review-v3", "idiom_review_cases_v3.json", 13)
}

func TestIdiomCaseSetKeepsEveryV4CaseUnchanged(t *testing.T) {
	assertFrozenIdiomCasesUnchanged(t, "idiom-review-v4", "idiom_review_cases_v4.json", 18)
}

func TestIdiomCaseSetKeepsEveryV5CaseUnchanged(t *testing.T) {
	assertFrozenIdiomCasesUnchanged(t, "idiom-review-v5", "idiom_review_cases_v5.json", 21)
}

// A cross-clause negative is checked by the matcher alone: it makes no provider
// call and passes only when the headword's words stay in their own clauses
// (ADR 0158 §2).
func TestCrossClauseNegativeMakesNoProviderCall(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-loeffel-cross-clause-negative")
	var calls int
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		calls++
		return idiomStubAnswer{translation: "joined", gloss: "joined"}
	})
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Client: client, Provider: idiomTestProviderMetadata(),
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{spoonAbgeben()}}),
	})

	result := report.Cases[0]
	check, found := idiomCheck(result, checkNameIdiomCrossClause)
	t.Run("a cross-clause negative needs no provider call", func(t *testing.T) {
		require.Zero(t, calls)
	})
	t.Run("it is classified and passes", func(t *testing.T) {
		require.Equal(t, idiomOutcomeCrossClause, result.Outcome)
		require.True(t, found)
		require.Equal(t, checkPass, check.Status)
	})
}

// A cross-clause negative proves nothing when the index does not carry its
// headword: no candidate could appear for a reason unrelated to clause
// boundaries.
func TestCrossClauseNegativeIsInconclusiveWithoutTheHeadwordEntry(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-loeffel-cross-clause-negative")
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba()}}),
	})

	check, ok := idiomCheck(report.Cases[0], checkNameIdiomCrossClause)
	require.True(t, ok)
	require.Equal(t, checkInconclusive, check.Status)
	require.Contains(t, check.Detail, "no entry for")
	require.Contains(t, check.Detail, reviewCase.Headword)
}

// A cross-clause negative also proves nothing when the analysis does not carry
// one of the headword's matching words: the words can never meet, in one clause
// or two.
func TestCrossClauseNegativeIsInconclusiveWhenTheAnalysisLacksAWord(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-loeffel-cross-clause-negative")
	for index, token := range reviewCase.Analysis {
		if token.Lemma == "löffel" {
			reviewCase.Analysis[index].Surface = "Löffelchen"
			reviewCase.Analysis[index].Lemma = "löffelchen"
		}
	}
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{spoonAbgeben()}}),
	})

	check, ok := idiomCheck(report.Cases[0], checkNameIdiomCrossClause)
	require.True(t, ok)
	require.Equal(t, checkInconclusive, check.Status)
	require.Contains(t, check.Detail, "does not carry")
}

func TestCrossClauseNegativeFailsWhenTheMatcherJoinsClauses(t *testing.T) {
	reviewCase := embeddedIdiomCase(t, "de-loeffel-cross-clause-negative")
	// Pointing the second clause's object at the first clause's verb is the
	// dependency a token window would use to join the words.
	for index, token := range reviewCase.Analysis {
		if token.Lemma == "löffel" {
			reviewCase.Analysis[index].Head = 1
		}
	}
	report := reviewIdiom(context.Background(), idiomReviewOptions{
		Now:    time.Now(),
		Cases:  idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{reviewCase}},
		Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{spoonAbgeben()}}),
	})

	check, ok := idiomCheck(report.Cases[0], checkNameIdiomCrossClause)
	require.True(t, ok)
	require.Equal(t, checkFail, check.Status)
	require.Contains(t, check.Detail, "joined words from different clauses")
}

func TestIdiomCaseValidationRejectsAnIncompleteCrossClauseNegative(t *testing.T) {
	valid := embeddedIdiomCase(t, "de-loeffel-cross-clause-negative")
	require.NoError(t, valid.validate())

	t.Run("a cross-clause negative without analyzed tokens", func(t *testing.T) {
		missingTokens := valid
		missingTokens.Analysis = nil
		require.ErrorContains(t, missingTokens.validate(), "analyzed tokens are required")
	})
	t.Run("a cross-clause negative with an expected Gloss", func(t *testing.T) {
		withGloss := valid
		withGloss.ExpectedGloss = "to visit"
		require.ErrorContains(t, withGloss.validate(), "no expected Gloss")
	})
	t.Run("a cross-clause negative with evidence", func(t *testing.T) {
		withEvidence := valid
		withEvidence.Evidence = []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "to visit"}}
		require.ErrorContains(t, withEvidence.validate(), "carries no evidence")
	})
}

// A German report pins the German matching rules, so the operator approves the
// rules a German run used (ADR 0158 §5).
func TestExecuteIdiomCommandPinsTheGermanMatcherVersion(t *testing.T) {
	t.Parallel()
	indexPath := writeIdiomReviewIndex(t, inGamba(), armPlaceholder(), spoonAbgeben())
	client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
		return idiomStubAnswer{translation: "review", gloss: "review"}
	})
	path := filepath.Join(t.TempDir(), "idiom-review.md")
	options, err := parseReviewCommand([]string{"-review", "idiom", "-language", "de", "-out", path, "-date", "2026-12-05"})
	require.NoError(t, err)
	options.DictionaryIndexPath = indexPath
	require.NoError(t, executeIdiomCommand(context.Background(), options, new(bytes.Buffer), func() (reviewEnvironment, error) {
		return reviewEnvironment{Client: client, Provider: idiomTestProviderMetadata()}, nil
	}, openNoIdiomSampleSource))

	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)
	require.Contains(t, string(rendered), "- Matcher version: `"+idiom.GermanMatcherVersion+"`")
}

func TestIdiomCaseValidationRejectsAnAmbiguousControlWithAnExpectedGloss(t *testing.T) {
	ambiguous := idiomReviewCase{
		ID: "it-rispetto-a", Language: "it", Kind: idiomCaseAmbiguous, Headword: "rispetto a",
		MatchedForms: []string{"rispetto", "a"}, Sentence: "È più alto rispetto a me.",
		Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "with respect to"}},
	}
	require.NoError(t, ambiguous.validate())
	ambiguous.ExpectedGloss = "compared with"
	require.ErrorContains(t, ambiguous.validate(), "ambiguous control has no expected Gloss")
	require.Equal(t, "ambiguous control", idiomCaseAmbiguous.label())
}

// The embedded set's v2 cases come from the failed 2026-11-08 Italian review,
// its v3 cases from the failed v2 re-run, its v4 cases from the German matcher
// rules, its v5 cases from the French repairs and its v6 cases from the Greek
// identity decisions. A provider that confirms every idiom must fail the
// rispetto a, fare bene and casa isolata controls and the in giro exclusion;
// one that answers as the frozen set asks passes them.
func TestReviewIdiomScoresTheFailedReviewCards(t *testing.T) {
	cases, err := loadIdiomCaseSet(bytes.NewReader(idiomReviewCases))
	require.NoError(t, err)

	t.Run("a provider that confirms every idiom fails the controls", func(t *testing.T) {
		confirmAll := stubIdiomClient(t, func(payload idiomProviderRequestPayload) idiomStubAnswer {
			if payload.Headword == "in giro" {
				return idiomStubAnswer{translation: "to go around", gloss: "to go around"}
			}
			return idiomStubAnswer{translation: "with respect to", gloss: "with respect to"}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{
			Now: time.Now(), Cases: cases, Client: confirmAll, Provider: idiomTestProviderMetadata(),
			Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba(), armPlaceholder(), spoonAbgeben()}}),
		})
		byID := idiomResultsByCaseID(report.Cases)
		t.Run("rispetto a", func(t *testing.T) {
			require.Equal(t, checkFail, idiomCheckStatus(byID["it-rispetto-a-comparative"], checkNameIdiomOmitted))
		})
		t.Run("fare bene", func(t *testing.T) {
			require.Equal(t, checkFail, idiomCheckStatus(byID["it-fare-bene-literal"], checkNameIdiomOmitted))
		})
		t.Run("the German literal-use control", func(t *testing.T) {
			require.Equal(t, checkFail, idiomCheckStatus(byID["de-mund-halten-literal"], checkNameIdiomOmitted))
		})
		t.Run("di fronte", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["it-di-fronte"], checkNameIdiomConfirmed))
		})
		t.Run("casa isolata", func(t *testing.T) {
			require.Equal(t, checkFail, idiomCheckStatus(byID["it-casa-isolata-remote"], checkNameIdiomOmitted))
		})
		t.Run("in giro", func(t *testing.T) {
			require.Equal(t, checkFail, idiomCheckStatus(byID["it-in-giro"], checkNameIdiomGlossExcludes))
		})
	})

	t.Run("a provider that answers as the frozen set asks passes every case", func(t *testing.T) {
		answerAsV4 := stubIdiomClient(t, func(payload idiomProviderRequestPayload) idiomStubAnswer {
			switch payload.Headword {
			case "in giro":
				return idiomStubAnswer{translation: "around", gloss: "around, about"}
			case "casa isolata":
				return idiomStubAnswer{translation: "remote house", unresolvedKind: string(enrichment.ContextualGlossUnresolvedAmbiguous), reason: "No candidate sense means a remote house."}
			case "rispetto a":
				return idiomStubAnswer{translation: "compared with", unresolvedKind: string(enrichment.ContextualGlossUnresolvedAmbiguous), reason: "No candidate sense is comparative."}
			case "fare bene", "tagliare la corda", "jemanden auf den Arm nehmen", "den Mund halten":
				return idiomStubAnswer{translation: "to do properly", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "The words are literal here."}
			case "den Löffel abgeben":
				return idiomStubAnswer{translation: "to kick the bucket", gloss: "to kick the bucket"}
			case "einen Besuch abstatten":
				return idiomStubAnswer{translation: "to pay a visit", gloss: "to pay a visit"}
			case "jemandem in den Rücken fallen":
				return idiomStubAnswer{translation: "to stab in the back", gloss: "to stab in the back"}
			case "s'en prendre à":
				return idiomStubAnswer{translation: "to blame", gloss: "to blame"}
			case "en fait":
				if strings.Contains(payload.ExampleSentence, "s'en fait") {
					return idiomStubAnswer{translation: "to worry", unresolvedKind: string(enrichment.ContextualGlossUnresolvedAmbiguous), reason: "No candidate sense means to worry."}
				}
				return idiomStubAnswer{translation: "the facts", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "The word facts is literal here."}
			case "μου τη δίνει":
				return idiomStubAnswer{translation: "to get on someone's nerves", gloss: "to get on someone's nerves"}
			case "την πάτησα":
				return idiomStubAnswer{translation: "to get caught out", gloss: "to get caught out"}
			case "τα φτιάχνω":
				if strings.Contains(payload.ExampleSentence, "Τα έφτιαξα") {
					return idiomStubAnswer{translation: "to fix", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "The pronoun is literal here."}
				}
				return idiomStubAnswer{translation: "to make up", gloss: "to make up"}
			case "τι να σου πω":
				return idiomStubAnswer{translation: "what I have to tell you", unresolvedKind: string(enrichment.ContextualGlossUnresolvedLiteralUse), reason: "The words are literal here."}
			default:
				return idiomStubAnswer{translation: "in front", gloss: "in front"}
			}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{
			Now: time.Now(), Cases: cases, Client: answerAsV4, Provider: idiomTestProviderMetadata(),
			Idioms: switchOnAvoidance(lemmaControlIndex{entries: []idiom.Entry{inGamba(), armPlaceholder(), spoonAbgeben()}}),
		})
		byID := idiomResultsByCaseID(report.Cases)
		t.Run("rispetto a is ambiguous", func(t *testing.T) {
			require.Equal(t, idiomOutcomeAmbiguous, byID["it-rispetto-a-comparative"].Outcome)
			require.Equal(t, checkPass, idiomCheckStatus(byID["it-rispetto-a-comparative"], checkNameIdiomOmitted))
		})
		t.Run("fare bene is literal use", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["it-fare-bene-literal"], checkNameIdiomOmitted))
		})
		t.Run("the German positives are confirmed", func(t *testing.T) {
			for _, id := range []string{
				"de-loeffel-abgeben-verb-second", "de-besuch-abstatten-separable",
				"de-ruecken-fallen-filled-placeholder",
			} {
				require.Equal(t, checkPass, idiomCheckStatus(byID[id], checkNameIdiomConfirmed), id)
			}
		})
		t.Run("the German literal-use control is omitted", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["de-mund-halten-literal"], checkNameIdiomOmitted))
		})
		t.Run("the cross-clause negative stays negative", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["de-loeffel-cross-clause-negative"], checkNameIdiomCrossClause))
		})
		t.Run("the French positive is confirmed", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["fr-s-en-prendre-a"], checkNameIdiomConfirmed))
		})
		t.Run("the French en fait controls are omitted", func(t *testing.T) {
			for _, id := range []string{"fr-en-fait-clitic-en-faire", "fr-en-fait-en-tenir"} {
				require.Equal(t, checkPass, idiomCheckStatus(byID[id], checkNameIdiomOmitted), id)
			}
		})
		t.Run("every case passes", func(t *testing.T) {
			require.Equal(t, checkPass, idiomCheckStatus(byID["it-gamba-lemma-card"], checkNameIdiomLemmaCard))
			require.Equal(t, report.Summary.Total+1, report.Summary.ChecksPass, "in giro adds its exclusion check and every case passes")
			require.Zero(t, report.Summary.ChecksFail)
		})
		t.Run("the German lemma control passes", func(t *testing.T) {
			require.Zero(t, report.Summary.ChecksInconclusive)
			require.Equal(t, checkPass, idiomCheckStatus(byID["de-arm-lemma-card"], checkNameIdiomLemmaCard))
		})

		var output bytes.Buffer
		require.NoError(t, writeIdiomReport(&output, report))
		for name, fragment := range map[string]string{
			"case heading": "## `it-rispetto-a-comparative` — it `rispetto a` (ambiguous control)",
			"check row":    "| card is omitted (`literal_use` or `ambiguous`) | **PASS** |",
		} {
			t.Run("report "+name, func(t *testing.T) {
				require.Contains(t, output.String(), fragment)
			})
		}
	})
}

// A positive case may list sentence words its Gloss must leave out, so a
// sentence verb carried into the Gloss (andare in giro as "to go around")
// fails automatically (#2389).
func TestReviewIdiomFailsAGlossThatAddsAnExcludedSentenceWord(t *testing.T) {
	cases := idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{{
		ID: "it-in-giro", Language: "it", Kind: idiomCasePositive, Headword: "in giro",
		MatchedForms: []string{"in", "giro"}, Sentence: "Andiamo in giro per la città.", ExpectedGloss: "around, about",
		GlossExcludes: []string{"go", "andare"},
		Evidence:      []enrichment.LexicalSense{{EvidenceID: "wikt:in giro:1", Gloss: "here and there, about, around"}},
	}}}
	for name, test := range map[string]struct {
		gloss string
		want  checkStatus
	}{
		"the sentence verb":        {gloss: "to go around", want: checkFail},
		"the sentence verb, cased": {gloss: "Go around", want: checkFail},
		"the idiom alone":          {gloss: "around, about", want: checkPass},
		"a word containing go":     {gloss: "ago, gone by", want: checkPass},
	} {
		t.Run(name, func(t *testing.T) {
			client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
				return idiomStubAnswer{translation: test.gloss, gloss: test.gloss}
			})
			report := reviewIdiom(context.Background(), idiomReviewOptions{Now: time.Now(), Cases: cases, Client: client, Provider: idiomTestProviderMetadata()})
			result := report.Cases[0]
			require.Equal(t, checkPass, idiomCheckStatus(result, checkNameIdiomConfirmed))
			require.Equal(t, test.want, idiomCheckStatus(result, checkNameIdiomGlossExcludes))
		})
	}

	t.Run("an unconfirmed case is not applicable", func(t *testing.T) {
		client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
			return idiomStubAnswer{unresolvedKind: string(enrichment.ContextualGlossUnresolvedAmbiguous), reason: "unclear"}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{Now: time.Now(), Cases: cases, Client: client, Provider: idiomTestProviderMetadata()})
		require.Equal(t, checkNotApplicable, idiomCheckStatus(report.Cases[0], checkNameIdiomGlossExcludes))
		require.Equal(t, 1, report.Summary.ChecksFail, "only the confirmation check fails")
	})
	t.Run("the report names the check", func(t *testing.T) {
		client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
			return idiomStubAnswer{translation: "to go around", gloss: "to go around"}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{Now: time.Now(), Cases: cases, Client: client, Provider: idiomTestProviderMetadata()})
		var output bytes.Buffer
		require.NoError(t, writeIdiomReport(&output, report))
		require.Contains(t, output.String(), "- Gloss must leave out: `go, andare`")
		require.Contains(t, output.String(), "| Gloss leaves out the excluded sentence words | **FAIL** — Gloss `to go around` contains `go` |")
	})
}

func TestIdiomCaseValidationAllowsGlossExclusionsOnPositiveCasesOnly(t *testing.T) {
	positive := idiomReviewCase{
		ID: "it-in-giro", Language: "it", Kind: idiomCasePositive, Headword: "in giro",
		MatchedForms: []string{"in", "giro"}, Sentence: "Andiamo in giro.", ExpectedGloss: "around",
		GlossExcludes: []string{"go"},
		Evidence:      []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "around"}},
	}
	require.NoError(t, positive.validate())

	blank := positive
	blank.GlossExcludes = []string{" "}
	require.ErrorContains(t, blank.validate(), "Gloss exclusions cannot be blank")

	control := positive
	control.Kind, control.ExpectedGloss = idiomCaseAmbiguous, ""
	require.ErrorContains(t, control.validate(), "only a positive case lists Gloss exclusions")
}

// A control passes whenever its card is omitted: literal_use and ambiguous both
// keep the card out of the deck, so the label the provider picks does not
// matter to the learner (#2389).
func TestReviewIdiomControlPassesWithEitherOmissionKind(t *testing.T) {
	cases := idiomReviewCaseSet{Version: "idiom-review-test", Cases: []idiomReviewCase{
		{
			ID: "it-tagliare-la-corda", Language: "it", Kind: idiomCaseLiteralUse, Headword: "tagliare la corda",
			MatchedForms: []string{"tagliò", "la", "corda"}, Sentence: "Tagliò la corda del pacco.",
			Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "to run away"}},
		},
		{
			ID: "it-rispetto-a", Language: "it", Kind: idiomCaseAmbiguous, Headword: "rispetto a",
			MatchedForms: []string{"rispetto", "a"}, Sentence: "È più alto rispetto a lui.",
			Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "with respect to"}},
		},
	}}
	for name, kind := range map[string]enrichment.ContextualGlossUnresolvedKind{
		"literal_use": enrichment.ContextualGlossUnresolvedLiteralUse,
		"ambiguous":   enrichment.ContextualGlossUnresolvedAmbiguous,
	} {
		t.Run(name, func(t *testing.T) {
			client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
				return idiomStubAnswer{unresolvedKind: string(kind), reason: "no card"}
			})
			report := reviewIdiom(context.Background(), idiomReviewOptions{Now: time.Now(), Cases: cases, Client: client, Provider: idiomTestProviderMetadata()})
			byID := idiomResultsByCaseID(report.Cases)
			t.Run("literal-use control", func(t *testing.T) {
				require.Equal(t, checkPass, idiomCheckStatus(byID["it-tagliare-la-corda"], checkNameIdiomOmitted))
			})
			t.Run("ambiguous control", func(t *testing.T) {
				require.Equal(t, checkPass, idiomCheckStatus(byID["it-rispetto-a"], checkNameIdiomOmitted))
			})
		})
	}
	t.Run("an unresolved answer without a kind fails", func(t *testing.T) {
		client := stubIdiomClient(t, func(idiomProviderRequestPayload) idiomStubAnswer {
			return idiomStubAnswer{unresolvedKind: "", reason: ""}
		})
		report := reviewIdiom(context.Background(), idiomReviewOptions{Now: time.Now(), Cases: cases, Client: client, Provider: idiomTestProviderMetadata()})
		require.Equal(t, checkFail, idiomCheckStatus(idiomResultsByCaseID(report.Cases)["it-rispetto-a"], checkNameIdiomOmitted))
	})
}

func idiomTestProviderMetadata() providerMetadata {
	return providerMetadata{
		Model:           "gpt-review",
		ReasoningEffort: "low",
		ProviderName:    "openai-compatible",
		ProviderVersion: "gpt-review/idiom-card-v3-reasoning-low",
		PromptContract:  "idiom-card-v3",
	}
}

func idiomReviewTestCases() idiomReviewCaseSet {
	return idiomReviewCaseSet{
		Version: "idiom-review-test",
		Cases: []idiomReviewCase{
			{
				ID: "it-in-gamba", Language: "it", Kind: idiomCasePositive, Headword: "in gamba",
				MatchedForms: []string{"in", "gamba"}, Sentence: "È un ragazzo in gamba.", ExpectedGloss: "capable",
				Evidence: []enrichment.LexicalSense{{EvidenceID: "wikt:in gamba:1", Gloss: "capable, on the ball"}},
			},
			{
				ID: "el-kano", Language: "el", Kind: idiomCasePositive, Headword: "κάνω τα στραβά μάτια",
				MatchedForms: []string{"κάνω", "τα", "στραβά", "μάτια"}, Sentence: "Κάνω τα στραβά μάτια.", ExpectedGloss: "to turn a blind eye",
				Evidence: []enrichment.LexicalSense{{EvidenceID: "reviewed:kano:1", Gloss: "to turn a blind eye"}},
			},
			{
				ID: "it-tagliare-la-corda", Language: "it", Kind: idiomCaseLiteralUse, Headword: "tagliare la corda",
				MatchedForms: []string{"Tagliò", "la", "corda"}, Sentence: "Tagliò la corda del pacco.",
				Evidence: []enrichment.LexicalSense{{EvidenceID: "wikt:tagliare la corda:1", Gloss: "to run away"}},
			},
			{
				ID: "it-gamba-lemma-card", Language: "it", Kind: idiomCaseLemmaCard, Headword: "in gamba",
				AnchorLemma: "gamba", AnchorUPOS: "NOUN", AnchorForm: "gamba",
				IdiomSentence: "È un ragazzo in gamba.", LemmaCardSentence: "Mi fa male la gamba.",
			},
		},
	}
}

func idiomCaseIDs(cases idiomReviewCaseSet) []string {
	ids := make([]string, 0, len(cases.Cases))
	for _, reviewCase := range cases.Cases {
		ids = append(ids, reviewCase.ID)
	}
	return ids
}

func idiomResultsByCaseID(results []idiomCaseResult) map[string]idiomCaseResult {
	byID := make(map[string]idiomCaseResult, len(results))
	for _, result := range results {
		byID[result.Case.ID] = result
	}
	return byID
}

type idiomProviderRequestPayload struct {
	Language        string   `json:"language"`
	Headword        string   `json:"headword"`
	MatchedForms    []string `json:"matched_forms"`
	ExampleSentence string   `json:"example_sentence"`
}

type idiomStubAnswer struct {
	translation    string
	gloss          string
	unresolvedKind string
	reason         string
}

func stubIdiomClient(t *testing.T, answer func(idiomProviderRequestPayload) idiomStubAnswer) *enrichment.OpenAITranslationClient {
	t.Helper()
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		payload := decodeIdiomProviderRequest(t, request)
		reply := answer(payload)
		evidenceIDs, contextOnly := []string{"e1"}, false
		if reply.gloss == "" {
			evidenceIDs, contextOnly = []string{}, true
		}
		content, err := json.Marshal(map[string]any{
			"item_id":                      enrichment.IdiomCardItemHandle,
			"source_language":              payload.Language,
			"target_language":              "en",
			"translation":                  reply.translation,
			"sentence_translation":         "A sentence translation.",
			"sentence_translation_targets": []string{},
			"gloss":                        reply.gloss,
			"evidence_ids":                 evidenceIDs,
			"context_only":                 contextOnly,
			"unresolved_kind":              reply.unresolvedKind,
			"unresolved_reason":            reply.reason,
		})
		require.NoError(t, err)
		envelope, err := json.Marshal(map[string]any{
			"choices": []any{map[string]any{"message": map[string]string{"content": string(content)}}},
			"usage":   map[string]int{"prompt_tokens": 10, "completion_tokens": 5, "total_tokens": 15},
		})
		require.NoError(t, err)
		return &http.Response{StatusCode: http.StatusOK, Header: make(http.Header), Body: io.NopCloser(bytes.NewReader(envelope))}, nil
	})
	client, err := enrichment.NewOpenAITranslationClient(enrichment.LLMConfig{
		Enabled: true, APIKey: "test-key", Model: "gpt-review", BaseURL: "https://stub.example/v1",
		Timeout: time.Second, ReasoningEffort: "low", SupportsReasoningEffort: true,
	}, &http.Client{Transport: transport})
	require.NoError(t, err)
	return client
}

func decodeIdiomProviderRequest(t *testing.T, request *http.Request) idiomProviderRequestPayload {
	t.Helper()
	body, err := io.ReadAll(request.Body)
	require.NoError(t, err)
	var envelope struct {
		Messages []struct {
			Role    string `json:"role"`
			Content string `json:"content"`
		} `json:"messages"`
	}
	require.NoError(t, json.Unmarshal(body, &envelope))
	require.Len(t, envelope.Messages, 2)
	require.Equal(t, "system", envelope.Messages[0].Role)
	require.Contains(t, envelope.Messages[0].Content, "Confirm and translate the supplied idiom")
	var payload idiomProviderRequestPayload
	require.NoError(t, json.Unmarshal([]byte(envelope.Messages[1].Content), &payload))
	require.NotEmpty(t, payload.ExampleSentence, "the request carries the representative sentence")
	require.NotEmpty(t, payload.MatchedForms, "the request carries the matched forms")
	return payload
}

// TestClassifyIdiomOutcomeMapsEveryUnresolvedKind pins the omission kinds:
// literal use and ambiguity are named, lemma mismatch and an unknown kind stay
// unresolved.
func TestClassifyIdiomOutcomeMapsEveryUnresolvedKind(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		kind enrichment.ContextualGlossUnresolvedKind
		want idiomOutcomeKind
	}{
		{kind: enrichment.ContextualGlossUnresolvedLiteralUse, want: idiomOutcomeLiteralUse},
		{kind: enrichment.ContextualGlossUnresolvedAmbiguous, want: idiomOutcomeAmbiguous},
		{kind: enrichment.ContextualGlossUnresolvedLemmaMismatch, want: idiomOutcomeUnresolved},
		{kind: "", want: idiomOutcomeUnresolved},
		{kind: enrichment.ContextualGlossUnresolvedKind("unknown"), want: idiomOutcomeUnresolved},
	} {
		t.Run(string(tt.kind), func(t *testing.T) {
			t.Parallel()
			result := idiomCaseResult{Response: enrichment.TranslationResponse{UnresolvedKind: tt.kind}}
			require.Equal(t, tt.want, classifyIdiomOutcome(result))
		})
	}
}
