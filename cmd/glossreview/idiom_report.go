package main

import (
	"io"
	"strings"

	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/study"
)

// writeIdiomReport renders one idiom review as the dated Markdown report the
// operator keeps under doc/reviews/. Every judgement-based verdict stays blank.
func writeIdiomReport(output io.Writer, report idiomReviewReport) error {
	var builder strings.Builder
	writef(&builder, "# Idiom card review — %s\n\n", codeSpan(report.Provider.PromptContract))
	builder.WriteString("Status: **Operator review required**\n\n")
	writef(&builder, "- Date: %s\n", report.Now.Format("2006-01-02"))
	writef(&builder, "- Model: %s\n", codeSpan(report.Provider.Model))
	writef(&builder, "- Reasoning setting: %s\n", codeSpan(report.Provider.ReasoningEffort))
	writef(&builder, "- Prompt contract: %s\n", codeSpan(report.Provider.PromptContract))
	writef(&builder, "- Provider: %s (%s)\n", codeSpan(report.Provider.ProviderName), codeSpan(report.Provider.ProviderVersion))
	writef(&builder, "- Case set: %s (%d cases)\n", codeSpan(report.CaseSetVersion), len(report.Cases))
	writef(&builder, "- Matcher version: %s\n", codeSpan(report.MatcherVersion))
	writef(&builder, "- Matcher gap bound: %d\n", report.GapBound)
	writef(&builder, "- Dictionary index version: %s\n", codeSpan(report.DictionaryIndexVersion))
	writef(&builder, "- Idiom index version: %s\n", codeSpan(report.IdiomIndexVersion))
	writeIdiomSampleHeader(&builder, report.Sample)
	builder.WriteString("- Rubric: [doc/reviews/README.md](README.md)\n\n")
	writeIdiomSummary(&builder, report)
	writeIdiomGate(&builder)
	for _, result := range report.Cases {
		writeIdiomCaseReport(&builder, result)
	}
	writeIdiomSampleCards(&builder, report.Sample)
	_, err := io.WriteString(output, builder.String())
	return err
}

func writeIdiomSampleHeader(builder *strings.Builder, sample idiomSampleReport) {
	if !sample.Requested {
		builder.WriteString("- Sample: not requested; the rollout gate cannot pass without one\n")
		return
	}
	writef(builder, "- Sample: %d confirmed idiom cards requested from Book %s in %s (seed %s); %d Idiom candidates found, %d sent, %d confirmed\n",
		sample.Limit, codeSpan(sample.BookID), codeSpan(sample.Language), codeSpan(sample.Seed), sample.Found, sample.Sent(), len(sample.Cards))
}

func writeIdiomSummary(builder *strings.Builder, report idiomReviewReport) {
	summary := report.Summary
	builder.WriteString("## Summary\n\n")
	writef(builder, "- Cases run: %d\n", summary.Total)
	writef(builder, "- Outcomes: confirmed=%d, literal_use=%d, ambiguous=%d, unresolved=%d, invalid response=%d, provider error=%d, lemma-card controls=%d, cross-clause negatives=%d\n",
		summary.Confirmed, summary.LiteralUse, summary.Ambiguous, summary.Unresolved, summary.InvalidResponse, summary.ProviderError, summary.LemmaCardControls, summary.CrossClauseNegatives)
	writef(builder, "- Automatic checks: %d passed, %d failed, %d inconclusive\n\n", summary.ChecksPass, summary.ChecksFail, summary.ChecksInconclusive)
}

func writeIdiomGate(builder *strings.Builder) {
	builder.WriteString("## Gate\n\n")
	builder.WriteString("The gate passes only when every item below is true:\n\n")
	builder.WriteString("- every positive case is confirmed with a citation-form Gloss;\n")
	builder.WriteString("- every lemma-card control passes;\n")
	builder.WriteString("- the sample contains 30 confirmed cards;\n")
	builder.WriteString("- no card, in a control or the sample, teaches a misleading meaning;\n")
	builder.WriteString("- at most 3 cards, across the controls and the sample, are near-misses.\n\n")
	builder.WriteString("A control whose card is omitted, as `literal_use` or `ambiguous`, passes. A control whose card is confirmed is graded like any other card. ")
	builder.WriteString("Grade each card's meaning in context as correct, near-miss (close, and would not mislead a learner) or misleading (ADR 0115).\n\n")
	builder.WriteString("- [ ] Gate evaluated and recorded: __________\n\n")
}

func writeIdiomCaseReport(builder *strings.Builder, result idiomCaseResult) {
	testCase := result.Case
	writef(builder, "## %s — %s %s (%s)\n\n", codeSpan(testCase.ID), testCase.Language, codeSpan(testCase.Headword), testCase.Kind.label())
	if len(testCase.MatchedForms) > 0 {
		writef(builder, "- Matched words: %s\n", codeSpan(strings.Join(testCase.MatchedForms, ", ")))
	}
	if strings.TrimSpace(testCase.Sentence) != "" {
		writef(builder, "- Representative sentence: %s\n", codeSpan(testCase.Sentence))
	}
	if strings.TrimSpace(testCase.ExpectedGloss) != "" {
		writef(builder, "- Expected Gloss: %s\n", codeSpan(testCase.ExpectedGloss))
	}
	if len(testCase.GlossExcludes) > 0 {
		writef(builder, "- Gloss must leave out: %s\n", codeSpan(strings.Join(testCase.GlossExcludes, ", ")))
	}
	if strings.TrimSpace(testCase.Notes) != "" {
		writef(builder, "- Notes: %s\n", testCase.Notes)
	}
	if testCase.Kind == idiomCaseLemmaCard {
		writeIdiomLemmaControl(builder, testCase, result)
		return
	}
	if testCase.Kind == idiomCaseCrossClause {
		writeIdiomChecks(builder, result)
		return
	}
	writeIdiomRequest(builder, testCase, result)
	writeIdiomProviderResult(builder, result)
	writeIdiomChecks(builder, result)
	builder.WriteString("\n### Reviewer verdicts\n\n")
	builder.WriteString("Leave these blank for the operator; the command cannot judge them.\n\n")
	builder.WriteString("- [ ] Citation form — verdict: __________\n")
	builder.WriteString("- [ ] No definition paraphrase — verdict: __________\n")
	builder.WriteString("- [ ] No sentence inflection or arguments — verdict: __________\n")
	builder.WriteString("- [ ] Meaning in context (correct, near-miss or misleading) — verdict: __________\n\n")
}

func writeIdiomLemmaControl(builder *strings.Builder, testCase idiomReviewCase, result idiomCaseResult) {
	writef(builder, "- Anchor: %s (%s)\n", codeSpan(testCase.AnchorLemma), codeSpan(string(testCase.AnchorUPOS)))
	writef(builder, "- Idiom sentence: %s\n", codeSpan(testCase.IdiomSentence))
	writef(builder, "- Expected lemma-card sentence: %s\n", codeSpan(testCase.LemmaCardSentence))
	if check, ok := idiomCheck(result, checkNameIdiomLemmaCard); ok && check.Status == checkFail {
		writef(builder, "- Observed: %s\n", check.Detail)
	}
	writeIdiomChecks(builder, result)
	builder.WriteString("\n### Reviewer verdicts\n\n")
	builder.WriteString("- [ ] Anchor card moved to an idiom-free sentence — verdict: __________\n\n")
}

func writeIdiomRequest(builder *strings.Builder, testCase idiomReviewCase, result idiomCaseResult) {
	builder.WriteString("\n### Request summary\n\n")
	builder.WriteString("| Field | Value |\n| --- | --- |\n")
	writef(builder, "| item_id | %s |\n", codeSpan(enrichment.IdiomCardItemHandle))
	writef(builder, "| language | %s |\n", codeSpan(result.Request.Language))
	writef(builder, "| target_language | %s |\n", codeSpan(result.Request.TargetLanguage))
	writef(builder, "| headword | %s |\n", codeSpan(result.Request.IdiomHeadword))
	writef(builder, "| matched_forms | %s |\n", codeSpan(strings.Join(result.Request.IdiomMatchedForms, ", ")))
	writef(builder, "| example_sentence | %s |\n", codeSpan(result.Request.ExampleSentence))
	writef(builder, "| candidate_senses | %s |\n", codeSpan(evidenceSummary(testCase.Evidence)))
}

func writeIdiomProviderResult(builder *strings.Builder, result idiomCaseResult) {
	builder.WriteString("\n### Provider result\n\n")
	writef(builder, "- Outcome: %s\n", codeSpan(string(result.Outcome)))
	writeProviderError(builder, result.Err)
	writef(builder, "- Translation: %s\n", codeSpan(result.Response.Translation))
	writef(builder, "- Raw Gloss: %s\n", codeSpan(result.Response.Gloss))
	writef(builder, "- Evidence IDs: %s\n", codeSpan(strings.Join(result.Response.EvidenceIDs, ", ")))
	writef(builder, "- Context only: %t\n", result.Response.ContextOnly)
	writef(builder, "- Unresolved kind: %s\n", codeSpan(string(result.Response.UnresolvedKind)))
	writef(builder, "- Unresolved reason: %s\n", codeSpan(result.Response.UnresolvedReason))
}

func writeIdiomChecks(builder *strings.Builder, result idiomCaseResult) {
	builder.WriteString("\n### Automatic checks\n\n")
	builder.WriteString("| Check | Result |\n| --- | --- |\n")
	for _, check := range result.Checks {
		writef(builder, "| %s | %s |\n", checkDisplayName(check.Name), checkResult(check))
	}
}

func writeIdiomSampleCards(builder *strings.Builder, sample idiomSampleReport) {
	builder.WriteString("## Sample\n\n")
	if !sample.Requested {
		builder.WriteString("No sample was requested. Run with `-book <id>` before evaluating the gate.\n\n")
		return
	}
	builder.WriteString("The sample reads the Book's Idiom candidate counts at the current idiom index version in one read-only transaction that is always rolled back. ")
	builder.WriteString("It orders the headwords by SHA-256 of the Book ID, seed and headword, then confirms each through Study's own sentence choice and provider request until enough are confirmed. Nothing is written and no assessment is recorded.\n\n")
	if sample.Found == 0 {
		builder.WriteString("The Book's stored counts list no Idiom candidates at this index version. The gate cannot pass.\n\n")
		return
	}
	if len(sample.Cards) < sample.Limit {
		writef(builder, "Only %d idiom items were confirmed; the gate requires %d.\n\n", len(sample.Cards), sample.Limit)
	}
	if len(sample.Cards) > 0 {
		builder.WriteString("### Confirmed\n\n")
	}
	for i, card := range sample.Cards {
		writeIdiomSampleItemHeading(builder, i+1, card)
		writef(builder, "- Gloss: %s\n", codeSpan(card.Confirmation.Meaning.Gloss))
		writef(builder, "- Translation: %s\n", codeSpan(card.Confirmation.Meaning.Translation))
		writef(builder, "- Sentence translation: %s\n", codeSpan(card.Confirmation.Meaning.SentenceTranslation))
		builder.WriteString("\n#### Reviewer verdicts\n\n")
		builder.WriteString("- [ ] Meaning in context (correct, near-miss or misleading) — verdict: __________\n\n")
	}
	writeIdiomSampleUnconfirmed(builder, sample.Unconfirmed)
}

// writeIdiomSampleUnconfirmed lists the sampled items Study did not confirm.
// They are not cards, but a reviewer still sees why each was left out.
func writeIdiomSampleUnconfirmed(builder *strings.Builder, unconfirmed []idiomSampleResult) {
	if len(unconfirmed) == 0 {
		return
	}
	builder.WriteString("### Not confirmed\n\n")
	writef(builder, "The sample did not confirm %d items, so Study would not introduce them as Idioms.\n\n", len(unconfirmed))
	for i, result := range unconfirmed {
		writeIdiomSampleItemHeading(builder, i+1, result)
		writef(builder, "- Outcome: %s\n", codeSpan(string(result.Outcome)))
		writeProviderError(builder, result.Err)
		if failure := strings.TrimSpace(result.Confirmation.Failure); failure != "" {
			writef(builder, "- Validation error: %s\n", codeSpan(failure))
		}
		writef(builder, "- Reason: %s\n\n", codeSpan(idiomSampleReason(result)))
	}
}

func writeIdiomSampleItemHeading(builder *strings.Builder, number int, result idiomSampleResult) {
	writef(builder, "#### %d. %s\n\n", number, codeSpan(result.Headword))
	if len(result.Confirmation.MatchedForms) > 0 {
		writef(builder, "- Matched words: %s\n", codeSpan(strings.Join(result.Confirmation.MatchedForms, ", ")))
	}
	if strings.TrimSpace(result.Confirmation.Sentence) != "" {
		writef(builder, "- Representative sentence: %s\n", codeSpan(result.Confirmation.Sentence))
	}
}

// idiomSampleReason names why Study left an item out, falling back to the
// outcome when the confirmation carries no reason of its own.
func idiomSampleReason(result idiomSampleResult) string {
	if reason := strings.TrimSpace(result.Confirmation.Meaning.UnresolvedReason); reason != "" {
		return reason
	}
	if reason := strings.TrimSpace(result.Confirmation.Reason); reason != "" {
		return reason
	}
	switch result.Outcome {
	case study.IdiomAwaitingRead:
		return "every usable sentence lies outside the Book's Read text"
	case study.IdiomNoUsableSentence:
		return "no sentence passes the matching and sentence-quality gates"
	case study.IdiomNoDictionaryEntry:
		return "the dictionary index lists no such Idiom"
	case study.IdiomInvalidResponse:
		return "the provider response failed the evidence or translation contract"
	case study.IdiomProviderError:
		return "the provider call failed"
	case study.IdiomConfirmed, study.IdiomLiteralUse, study.IdiomAmbiguous, study.IdiomUnresolved:
	}
	return ""
}
