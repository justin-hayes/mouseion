package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/stretchr/testify/require"
)

var (
	seedReviewCaseIDs     = []string{"de-sehen-fern", "it-palazzo", "el-tha"}
	missedParticleCaseIDs = []string{"de-ruft-an", "de-steht-auf", "de-kauft-ein"}
	lookalikeControlIDs   = []string{"de-liegt-fern", "de-fernsehen"}
)

func TestEmbeddedCaseSetCoversEveryReviewClassAndLanguage(t *testing.T) {
	cases, err := loadCaseSet(bytes.NewReader(glossReviewCases))
	require.NoError(t, err)

	t.Run("version is pinned", func(t *testing.T) {
		require.Equal(t, "gloss-review-v4", cases.Version)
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
	t.Run("every verdict class is present", func(t *testing.T) {
		seen := map[verdictClass]bool{}
		for _, reviewCase := range cases.Cases {
			seen[reviewCase.ExpectedVerdictClass] = true
		}
		for _, class := range reviewVerdictClasses {
			require.True(t, seen[class], "case set has no %s case", class)
		}
	})
	t.Run("seed cases are present", func(t *testing.T) {
		ids := caseIDs(cases)
		for _, group := range [][]string{seedReviewCaseIDs, missedParticleCaseIDs, lookalikeControlIDs} {
			for _, want := range group {
				t.Run(want, func(t *testing.T) {
					require.Contains(t, ids, want)
				})
			}
		}
	})
	t.Run("missed-particle cases expect a mismatch", func(t *testing.T) {
		byID := casesByID(cases)
		for _, id := range missedParticleCaseIDs {
			t.Run(id, func(t *testing.T) {
				require.Equal(t, verdictLemmaMismatch, byID[id].ExpectedVerdictClass)
				require.Empty(t, byID[id].ExpectedGloss, "a mismatch case has no expected Gloss")
			})
		}
	})
	t.Run("lookalike controls expect a Gloss", func(t *testing.T) {
		byID := casesByID(cases)
		for _, id := range lookalikeControlIDs {
			t.Run(id, func(t *testing.T) {
				require.NotEqual(t, verdictLemmaMismatch, byID[id].ExpectedVerdictClass)
				require.NotEmpty(t, byID[id].ExpectedGloss)
			})
		}
		t.Run("fernsehen gloss", func(t *testing.T) {
			require.Equal(t, "to watch television", byID["de-fernsehen"].ExpectedGloss)
		})
	})
	t.Run("the French cases cover pronominal senses and gender doublets", func(t *testing.T) {
		byID := casesByID(cases)
		for id, gloss := range map[string]string{
			"fr-se-douter":       "to suspect",
			"fr-s-apercevoir":    "to realize",
			"fr-s-attendre":      "to expect",
			"fr-livre-feminine":  "pound",
			"fr-tour-feminine":   "tower",
			"fr-mode-feminine":   "fashion",
			"fr-livre-masculine": "book",
			"fr-tour-masculine":  "trick",
			"fr-mode-masculine":  "method",
		} {
			t.Run(id, func(t *testing.T) {
				require.Equal(t, "fr", byID[id].Language)
				require.Equal(t, verdictProtectedWin, byID[id].ExpectedVerdictClass)
				require.Equal(t, gloss, byID[id].ExpectedGloss)
			})
		}
	})
	t.Run("the Greek cases cover doublets and mediopassive senses", func(t *testing.T) {
		byID := casesByID(cases)
		for id, gloss := range map[string]string{
			"el-milo-doublet":             "to speak; to talk",
			"el-agapo-doublet":            "to love",
			"el-vriskomai-mediopassive":   "to be located",
			"el-hanomai-mediopassive":     "to disappear",
			"el-pantrevomai-mediopassive": "to marry",
		} {
			t.Run(id, func(t *testing.T) {
				require.Equal(t, "el", byID[id].Language)
				require.Equal(t, verdictProtectedWin, byID[id].ExpectedVerdictClass)
				require.Equal(t, gloss, byID[id].ExpectedGloss)
			})
		}
	})
	t.Run("cases carry evidence and an expected Gloss", func(t *testing.T) {
		for _, reviewCase := range cases.Cases {
			t.Run(reviewCase.ID, func(t *testing.T) {
				require.NotEmpty(t, reviewCase.Evidence, "case has no frozen evidence")
				if reviewCase.ExpectedVerdictClass != verdictLemmaMismatch {
					require.NotEmpty(t, reviewCase.ExpectedGloss, "case has no expected Gloss")
				}
			})
		}
	})
}

// assertFrozenGlossCasesUnchanged checks that every case in a frozen snapshot
// still appears unchanged in the embedded set. The snapshots are decoded
// without the current coverage validation because an earlier set predates the
// languages and verdict classes a later set must cover.
func assertFrozenGlossCasesUnchanged(t *testing.T, version, file string, count int) {
	t.Helper()
	snapshotBytes, err := os.ReadFile(filepath.Join("testdata", file)) //nolint:gosec // the caller names one committed snapshot.
	require.NoError(t, err)
	var frozen reviewCaseSet
	require.NoError(t, json.Unmarshal(snapshotBytes, &frozen))
	require.Equal(t, version, frozen.Version)
	require.Len(t, frozen.Cases, count)
	current, err := loadCaseSet(bytes.NewReader(glossReviewCases))
	require.NoError(t, err)
	byID := casesByID(current)
	for _, frozenCase := range frozen.Cases {
		t.Run(frozenCase.ID, func(t *testing.T) {
			currentCase, ok := byID[frozenCase.ID]
			require.True(t, ok, "the current set dropped the %s case", version)
			require.Equal(t, frozenCase, currentCase)
		})
	}
}

func TestCaseSetKeepsEveryV1CaseUnchanged(t *testing.T) {
	assertFrozenGlossCasesUnchanged(t, "gloss-review-v1", "gloss_review_cases_v1.json", 20)
}

func TestCaseSetKeepsEveryV2CaseUnchanged(t *testing.T) {
	assertFrozenGlossCasesUnchanged(t, "gloss-review-v2", "gloss_review_cases_v2.json", 25)
}

func TestCaseSetKeepsEveryV3CaseUnchanged(t *testing.T) {
	assertFrozenGlossCasesUnchanged(t, "gloss-review-v3", "gloss_review_cases_v3.json", 34)
}

func TestReviewScoresFlaggedControlsAndMissedParticleCases(t *testing.T) {
	cases, err := loadCaseSet(bytes.NewReader(glossReviewCases))
	require.NoError(t, err)
	client := stubClientForCases(t, func(providerRequestPayload) (string, string) {
		// An empty Gloss makes the stub return unresolved_kind=lemma_mismatch.
		return "to see", ""
	})
	report := review(context.Background(), reviewOptions{
		Now:      time.Date(2026, 11, 7, 12, 0, 0, 0, time.UTC),
		Cases:    cases,
		Client:   client,
		Provider: reviewTestProviderMetadata(),
	})
	byID := resultsByCaseID(report.Cases)

	for _, id := range lookalikeControlIDs {
		t.Run("control "+id, func(t *testing.T) {
			result, ok := byID[id]
			require.True(t, ok)
			require.Equal(t, outcomeAbstained, result.Outcome)
			require.Equal(t, checkFail, automaticCheckStatus(result, checkNameLemmaMismatch))
		})
	}
	for _, id := range missedParticleCaseIDs {
		t.Run("mismatch "+id, func(t *testing.T) {
			result, ok := byID[id]
			require.True(t, ok)
			require.Equal(t, checkPass, automaticCheckStatus(result, checkNameLemmaMismatch))
		})
	}
}

func TestLoadCaseSetRejectsUnknownFieldsAndMissingCoverage(t *testing.T) {
	valid := `{"version":"v1","cases":[{"id":"de-kalt","language":"de","lemma":"kalt","upos":"ADJ","target_form":"kalt","sentence":"Es ist kalt.","evidence":[{"evidence_id":"e1","gloss":"cold"}],"expected_verdict_class":"plain_equivalent"}]}`
	for name, testCase := range map[string]struct {
		input string
		want  string
	}{
		"unknown field":    {input: strings.Replace(valid, `"lemma":"kalt"`, `"lemma":"kalt","unexpected":true`, 1), want: "unknown field"},
		"missing language": {input: valid, want: "no it case"},
		"no cases":         {input: `{"version":"v1","cases":[]}`, want: "no cases"},
	} {
		t.Run(name, func(t *testing.T) {
			_, err := loadCaseSet(strings.NewReader(testCase.input))
			require.ErrorContains(t, err, testCase.want)
		})
	}
}

func TestReviewWritesReportThroughStubbedProviderTransport(t *testing.T) {
	var calls int
	client := stubClientForCases(t, func(payload providerRequestPayload) (string, string) {
		calls++
		switch payload.CanonicalLemma {
		case "kalt":
			return "cold", "having a low temperature"
		case "palazzo":
			return "apartment building", "apartment building"
		default:
			return "to see", ""
		}
	})
	report := review(context.Background(), reviewOptions{
		Now:      time.Date(2026, 10, 29, 12, 0, 0, 0, time.UTC),
		Cases:    reviewTestCases(),
		Client:   client,
		Provider: reviewTestProviderMetadata(),
	})
	require.Len(t, report.Cases, 3)
	var providerErrors []error
	for _, result := range report.Cases {
		providerErrors = append(providerErrors, result.Err)
	}
	require.NoError(t, errors.Join(providerErrors...))

	t.Run("one provider request per case", func(t *testing.T) {
		require.Equal(t, 3, calls)
	})
	t.Run("resolved outcome", func(t *testing.T) {
		require.Equal(t, outcomeGlossed, report.Cases[0].Outcome)
	})
	t.Run("definition paraphrase fails equality", func(t *testing.T) {
		require.Equal(t, checkFail, automaticCheckStatus(report.Cases[0], checkNameGlossEqualsTranslation))
	})
	t.Run("protected win passes equality", func(t *testing.T) {
		require.Equal(t, checkPass, automaticCheckStatus(report.Cases[1], checkNameGlossEqualsTranslation))
	})
	t.Run("lemma mismatch is omitted, not glossed", func(t *testing.T) {
		require.Equal(t, outcomeAbstained, report.Cases[2].Outcome)
	})
	t.Run("lemma mismatch passes the mismatch check", func(t *testing.T) {
		require.Equal(t, checkPass, automaticCheckStatus(report.Cases[2], checkNameLemmaMismatch))
	})
	t.Run("ordinary case passes the mismatch check", func(t *testing.T) {
		require.Equal(t, checkPass, automaticCheckStatus(report.Cases[0], checkNameLemmaMismatch))
	})
	t.Run("summary", func(t *testing.T) {
		require.Equal(t, reviewSummary{Total: 3, Glossed: 2, Abstained: 1, EqualsPass: 1, EqualsFail: 1, EqualsNotApplicable: 1, ContainsTotal: 2, ContainsGloss: 1, MismatchStatus: checkPass}, report.Summary)
	})

	var output bytes.Buffer
	require.NoError(t, writeReport(&output, report))
	rendered := output.String()
	t.Run("report shape", func(t *testing.T) {
		for name, fragment := range map[string]string{
			"title":                 "# Contextual Gloss review — `translation-v16-citation-form-gloss`",
			"date":                  "- Date: 2026-10-29",
			"model":                 "- Model: `gpt-review`",
			"reasoning setting":     "- Reasoning setting: `low`",
			"prompt contract":       "- Prompt contract: `translation-v16-citation-form-gloss`",
			"case set":              "- Case set: `gloss-review-test` (3 cases)",
			"case heading":          "## `de-kalt` — de `kalt` (`ADJ`)",
			"sentence":              "- Representative sentence: `Das Wasser war kalt.`",
			"candidate senses":      "| candidate_senses | `e1 wikt:kalt:1: cold, chilly; having a low temperature` |",
			"raw gloss":             "- Raw Gloss: `having a low temperature`",
			"translation":           "- Translation: `cold`",
			"equality failure":      "| Gloss equals translation | **FAIL**",
			"mismatch check":        "| outcome is `lemma_mismatch` | **PASS** |",
			"unresolved kind":       "- Unresolved kind: `lemma_mismatch`",
			"summary mismatch":      "- Automatic check outcome is `lemma_mismatch`: **PASS**",
			"citation verdict":      "- [ ] Citation form — verdict: __________",
			"paraphrase verdict":    "- [ ] No definition paraphrase — verdict: __________",
			"inflection verdict":    "- [ ] No sentence inflection or arguments — verdict: __________",
			"protected win verdict": "- [ ] Protected win kept — verdict: __________",
			"contains rate":         "Full review-corpus \"Gloss contains translation\" rate: 1/2 (50.0%)",
		} {
			t.Run(name, func(t *testing.T) {
				require.Contains(t, rendered, fragment)
			})
		}
	})
	t.Run("no API key", func(t *testing.T) {
		require.NotContains(t, rendered, "test-key")
	})
}

func TestClassifyOutcomeSeparatesValidationAndTransportFailures(t *testing.T) {
	for name, testCase := range map[string]struct {
		result caseResult
		want   outcomeKind
	}{
		"invalid response": {result: caseResult{Err: enrichment.ErrInvalidTranslationResponse}, want: outcomeInvalid},
		"transport error":  {result: caseResult{Err: io.ErrUnexpectedEOF}, want: outcomeProviderError},
		"abstained":        {result: caseResult{Response: enrichment.TranslationResponse{ContextOnly: true}}, want: outcomeAbstained},
		"unresolved":       {result: caseResult{}, want: outcomeUnresolved},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, testCase.want, classifyOutcome(testCase.result))
		})
	}
}

func TestRunRefusesAnUnconfiguredProviderAndInvalidDate(t *testing.T) {
	t.Setenv("MOUSEION_LLM_ENABLED", "false")
	t.Setenv("MOUSEION_LLM_API_KEY", "")
	t.Setenv("MOUSEION_LLM_MODEL", "")
	for name, testCase := range map[string]struct {
		args []string
		want string
	}{
		"invalid date":          {args: []string{"-date", "29-10-2026"}, want: "must be YYYY-MM-DD"},
		"unconfigured provider": {args: nil, want: "no provider is configured"},
		"extra argument":        {args: []string{"unexpected"}, want: usage},
	} {
		t.Run(name, func(t *testing.T) {
			require.ErrorContains(t, run(context.Background(), testCase.args, io.Discard), testCase.want)
		})
	}
}

func TestRunWithEnvironmentWritesTheDatedReportAndSummary(t *testing.T) {
	client := stubClientForCases(t, func(providerRequestPayload) (string, string) {
		return "review", "review"
	})
	path := filepath.Join(t.TempDir(), "report.md")
	var output bytes.Buffer
	environment := reviewEnvironment{Client: client, Provider: reviewTestProviderMetadata()}
	require.NoError(t, runWithEnvironment(context.Background(), []string{"-out", path, "-date", "2026-10-29"}, &output, func() (reviewEnvironment, error) {
		return environment, nil
	}))
	rendered, err := os.ReadFile(path) //nolint:gosec // path is inside t.TempDir().
	require.NoError(t, err)

	for name, fragment := range map[string]string{
		"report title":  "# Contextual Gloss review — `translation-v16-citation-form-gloss`",
		"report date":   "- Date: 2026-10-29",
		"full case set": "- Case set: `gloss-review-v4` (39 cases)",
		"contains rate": "Full review-corpus \"Gloss contains translation\" rate: 39/39 (100.0%)",
	} {
		t.Run(name, func(t *testing.T) {
			require.Contains(t, string(rendered), fragment)
		})
	}
	t.Run("stdout", func(t *testing.T) {
		require.Contains(t, output.String(), "gloss review report written: path="+path+" cases=39")
	})
}

func TestRunWithEnvironmentRejectsAnEnvironmentOpenFailure(t *testing.T) {
	openErr := errors.New("provider unavailable")
	err := runWithEnvironment(context.Background(), nil, io.Discard, func() (reviewEnvironment, error) {
		return reviewEnvironment{}, openErr
	})
	require.ErrorIs(t, err, openErr)
}

func TestLemmaMismatchCheckComparesExpectedAndObservedMismatch(t *testing.T) {
	mismatchCase := reviewCase{ID: "sehen", ExpectedVerdictClass: verdictLemmaMismatch}
	ordinaryCase := reviewCase{ID: "kalt", ExpectedVerdictClass: verdictPlainEquivalent}
	mismatchResult := caseResult{Outcome: outcomeAbstained, Response: enrichment.TranslationResponse{ContextOnly: true, UnresolvedKind: enrichment.ContextualGlossUnresolvedLemmaMismatch}}
	ambiguousResult := caseResult{Outcome: outcomeAbstained, Response: enrichment.TranslationResponse{ContextOnly: true, UnresolvedKind: enrichment.ContextualGlossUnresolvedAmbiguous}}
	erroredMismatch := mismatchResult
	erroredMismatch.Err = errors.New("provider unavailable")
	for name, testCase := range map[string]struct {
		reviewCase reviewCase
		result     caseResult
		want       checkStatus
	}{
		"expected mismatch passes when observed":  {reviewCase: mismatchCase, result: mismatchResult, want: checkPass},
		"expected mismatch fails when glossed":    {reviewCase: mismatchCase, result: caseResult{Outcome: outcomeGlossed}, want: checkFail},
		"expected mismatch fails when ambiguous":  {reviewCase: mismatchCase, result: ambiguousResult, want: checkFail},
		"provider error observes no mismatch":     {reviewCase: mismatchCase, result: erroredMismatch, want: checkFail},
		"ordinary case passes without a mismatch": {reviewCase: ordinaryCase, result: caseResult{Outcome: outcomeGlossed}, want: checkPass},
		"ordinary case fails on a mismatch":       {reviewCase: ordinaryCase, result: mismatchResult, want: checkFail},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, testCase.want, lemmaMismatchCheck(testCase.reviewCase, testCase.result).Status)
		})
	}
}

func TestSummarizeCountsEveryOutcomeAndReportsAFailedMismatchCheck(t *testing.T) {
	cases := []caseResult{
		{Outcome: outcomeGlossed, Response: enrichment.TranslationResponse{Translation: "cold", Gloss: "cold"}, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkPass}, {Name: checkNameLemmaMismatch, Status: checkPass}}},
		{Outcome: outcomeGlossed, Response: enrichment.TranslationResponse{Translation: "car", Gloss: "vehicles"}, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkFail}, {Name: checkNameLemmaMismatch, Status: checkFail}}},
		{Outcome: outcomeAbstained, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkNotApplicable}, {Name: checkNameLemmaMismatch, Status: checkPass}}},
		{Outcome: outcomeUnresolved, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkNotApplicable}, {Name: checkNameLemmaMismatch, Status: checkPass}}},
		{Outcome: outcomeInvalid, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkNotApplicable}, {Name: checkNameLemmaMismatch, Status: checkPass}}},
		{Outcome: outcomeProviderError, Checks: []automaticCheck{{Name: checkNameGlossEqualsTranslation, Status: checkNotApplicable}, {Name: checkNameLemmaMismatch, Status: checkPass}}},
	}
	require.Equal(t, reviewSummary{
		Total: 6, Glossed: 2, Abstained: 1, Unresolved: 1, InvalidResponse: 1, ProviderError: 1,
		EqualsPass: 1, EqualsFail: 1, EqualsNotApplicable: 4,
		ContainsGloss: 1, ContainsTotal: 2,
		MismatchStatus: checkFail,
	}, summarize(cases))
}

func TestCaseValidationRejectsIncompleteCases(t *testing.T) {
	base := reviewCase{
		ID: "de-kalt", Language: "de", Lemma: "kalt", UPOS: "ADJ", TargetForm: "kalt",
		Sentence: "Es ist kalt.", ExpectedVerdictClass: verdictPlainEquivalent,
		Evidence: []enrichment.LexicalSense{{EvidenceID: "e1", Gloss: "cold"}},
	}
	for name, mutate := range map[string]func(*reviewCase){
		"empty id":               func(c *reviewCase) { c.ID = "" },
		"unsupported language":   func(c *reviewCase) { c.Language = "es" },
		"empty lemma":            func(c *reviewCase) { c.Lemma = "" },
		"empty upos":             func(c *reviewCase) { c.UPOS = "" },
		"empty target form":      func(c *reviewCase) { c.TargetForm = "" },
		"empty sentence":         func(c *reviewCase) { c.Sentence = "" },
		"no evidence":            func(c *reviewCase) { c.Evidence = nil },
		"unknown verdict":        func(c *reviewCase) { c.ExpectedVerdictClass = "unexpected" },
		"missing evidence id":    func(c *reviewCase) { c.Evidence[0].EvidenceID = "" },
		"missing evidence gloss": func(c *reviewCase) { c.Evidence[0].Gloss = "" },
		"duplicate evidence":     func(c *reviewCase) { c.Evidence = append(c.Evidence, c.Evidence[0]) },
	} {
		t.Run(name, func(t *testing.T) {
			reviewCase := base
			reviewCase.Evidence = append([]enrichment.LexicalSense(nil), base.Evidence...)
			mutate(&reviewCase)
			require.Error(t, reviewCase.validate())
		})
	}
}

func TestVerdictClassLabels(t *testing.T) {
	for name, testCase := range map[string]struct {
		class verdictClass
		want  string
	}{
		"plain equivalent":       {class: verdictPlainEquivalent, want: "plain equivalent"},
		"drop sentence material": {class: verdictDropSentenceMaterial, want: "drop sentence material"},
		"protected win":          {class: verdictProtectedWin, want: "protected contextual win"},
		"lemma mismatch":         {class: verdictLemmaMismatch, want: "lemma mismatch"},
		"spot check":             {class: verdictSpotCheck, want: "spot check"},
		"unknown":                {class: "unknown", want: "unknown"},
	} {
		t.Run(name, func(t *testing.T) {
			require.Equal(t, testCase.want, testCase.class.label())
		})
	}
}

func reviewTestProviderMetadata() providerMetadata {
	return providerMetadata{
		Model:           "gpt-review",
		ReasoningEffort: "low",
		ProviderName:    "openai-compatible",
		ProviderVersion: "gpt-review/translation-v16-citation-form-gloss-reasoning-low",
		PromptContract:  "translation-v16-citation-form-gloss",
	}
}

func reviewTestCases() reviewCaseSet {
	return reviewCaseSet{
		Version: "gloss-review-test",
		Cases: []reviewCase{
			{
				ID: "de-kalt", Language: "de", Lemma: "kalt", UPOS: "ADJ", TargetForm: "kalt",
				Sentence: "Das Wasser war kalt.", ExpectedVerdictClass: verdictPlainEquivalent, ExpectedGloss: "cold",
				Evidence: []enrichment.LexicalSense{{EvidenceID: "wikt:kalt:1", Gloss: "cold, chilly; having a low temperature"}},
			},
			{
				ID: "it-palazzo", Language: "it", Lemma: "palazzo", UPOS: "NOUN", TargetForm: "palazzo",
				Sentence: "Abitano in un palazzo del centro.", ExpectedVerdictClass: verdictProtectedWin, ExpectedGloss: "apartment building",
				Evidence: []enrichment.LexicalSense{{EvidenceID: "wikt:palazzo:1", Gloss: "apartment building, block of flats"}},
			},
			{
				ID: "de-sehen-fern", Language: "de", Lemma: "sehen", UPOS: "VERB", TargetForm: "sieht",
				Sentence: "Großmutter sieht im Wohnzimmer fern ohne Bild und Ton.", ExpectedVerdictClass: verdictLemmaMismatch,
				Evidence: []enrichment.LexicalSense{{EvidenceID: "wikt:sehen:1", Gloss: "to see, to look"}},
			},
		},
	}
}

func caseIDs(cases reviewCaseSet) []string {
	ids := make([]string, 0, len(cases.Cases))
	for _, reviewCase := range cases.Cases {
		ids = append(ids, reviewCase.ID)
	}
	return ids
}

func casesByID(cases reviewCaseSet) map[string]reviewCase {
	byID := make(map[string]reviewCase, len(cases.Cases))
	for _, reviewCase := range cases.Cases {
		byID[reviewCase.ID] = reviewCase
	}
	return byID
}

func resultsByCaseID(results []caseResult) map[string]caseResult {
	byID := make(map[string]caseResult, len(results))
	for _, result := range results {
		byID[result.Case.ID] = result
	}
	return byID
}

type providerRequestPayload struct {
	Language        string `json:"language"`
	CanonicalLemma  string `json:"canonical_lemma"`
	TargetWord      string `json:"target_word"`
	ExampleSentence string `json:"example_sentence"`
}

func decodeProviderRequest(t *testing.T, request *http.Request) providerRequestPayload {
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
	require.Contains(t, envelope.Messages[0].Content, "complete representative sentence")
	var payload providerRequestPayload
	require.NoError(t, json.Unmarshal([]byte(envelope.Messages[1].Content), &payload))
	require.NotEmpty(t, payload.ExampleSentence, "the request carries the representative sentence")
	return payload
}

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(request *http.Request) (*http.Response, error) { return f(request) }

func stubClientForCases(t *testing.T, answer func(providerRequestPayload) (string, string)) *enrichment.OpenAITranslationClient {
	t.Helper()
	transport := roundTripFunc(func(request *http.Request) (*http.Response, error) {
		payload := decodeProviderRequest(t, request)
		translation, gloss := answer(payload)
		// An empty gloss answers with the v16 lemma_mismatch outcome.
		evidenceIDs, unresolvedKind, unresolvedReason := []string{"e1"}, "", ""
		if gloss == "" {
			evidenceIDs, unresolvedKind, unresolvedReason = []string{}, string(enrichment.ContextualGlossUnresolvedLemmaMismatch), "The sentence uses a different verb."
		}
		content, err := json.Marshal(map[string]any{
			"item_id":                      enrichment.ContextualGlossItemHandle,
			"source_language":              payload.Language,
			"target_language":              "en",
			"translation":                  translation,
			"sentence_translation":         "A sentence translation.",
			"sentence_translation_targets": []string{},
			"gloss":                        gloss,
			"evidence_ids":                 evidenceIDs,
			"context_only":                 gloss == "",
			"unresolved_kind":              unresolvedKind,
			"unresolved_reason":            unresolvedReason,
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

// A blank translation is accepted on a lemma_mismatch omission (#2354); a
// rejected answer is shown in the report so the reviewer can judge it.
func TestReviewReportsTheRejectedAnswerAndAcceptsABlankTranslationOnAnOmission(t *testing.T) {
	client := stubClientForCases(t, func(payload providerRequestPayload) (string, string) {
		switch payload.CanonicalLemma {
		case "kalt":
			return "", "cold"
		case "palazzo":
			return "apartment building", "apartment building"
		default:
			return "", ""
		}
	})
	report := review(context.Background(), reviewOptions{
		Now:      time.Date(2026, 11, 9, 12, 0, 0, 0, time.UTC),
		Cases:    reviewTestCases(),
		Client:   client,
		Provider: reviewTestProviderMetadata(),
	})
	require.Len(t, report.Cases, 3)
	require.Equal(t, outcomeInvalid, report.Cases[0].Outcome, "a resolved Gloss still needs a translation")
	require.Equal(t, outcomeAbstained, report.Cases[2].Outcome)
	require.Equal(t, enrichment.ContextualGlossUnresolvedLemmaMismatch, report.Cases[2].Response.UnresolvedKind)

	var output bytes.Buffer
	require.NoError(t, writeReport(&output, report))
	rendered := output.String()
	require.Contains(t, rendered, "- Error: `enrichment: invalid translation response: decode LLM translation: translation is empty`")
	require.Contains(t, rendered, "- Rejected answer: `{")
	require.Contains(t, rendered, `"gloss":"cold"`)
	require.Equal(t, 1, strings.Count(rendered, "- Rejected answer:"), "only the rejected case shows its answer")
}

// runWithEnvironment is run for the contextual Gloss review with an injectable
// environment for tests.
func runWithEnvironment(ctx context.Context, args []string, output io.Writer, open reviewEnvironmentOpener) error {
	options, err := parseReviewCommand(args)
	if err != nil {
		return err
	}
	return executeGlossCommand(ctx, options, output, open)
}
