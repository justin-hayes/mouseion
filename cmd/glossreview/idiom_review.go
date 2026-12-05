package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// idiomReviewOptions freezes everything one idiom report records besides the
// provider answers. Matcher metadata is recorded because a review approves the
// exact matching rules as well as the prompt. DictionaryIndexVersion names the
// reviewed index the deployment will read.
type idiomReviewOptions struct {
	Now                    time.Time
	Cases                  idiomReviewCaseSet
	Client                 translationClient
	Provider               providerMetadata
	MatcherVersion         string
	GapBound               int
	DictionaryIndexVersion string
	Sample                 idiomSampleReport
}

type idiomReviewReport struct {
	Now                    time.Time
	Provider               providerMetadata
	CaseSetVersion         string
	MatcherVersion         string
	GapBound               int
	DictionaryIndexVersion string
	Cases                  []idiomCaseResult
	Sample                 idiomSampleReport
	Summary                idiomReviewSummary
}

type idiomReviewSummary struct {
	Total             int
	Confirmed         int
	LiteralUse        int
	Ambiguous         int
	Unresolved        int
	InvalidResponse   int
	ProviderError     int
	LemmaCardControls int
	ChecksPass        int
	ChecksFail        int
}

type idiomCaseResult struct {
	Case     idiomReviewCase
	Request  enrichment.TranslationRequest
	Response enrichment.TranslationResponse
	Err      error
	Outcome  idiomOutcomeKind
	Checks   []automaticCheck
}

type idiomOutcomeKind string

const (
	idiomOutcomeConfirmed        idiomOutcomeKind = "confirmed"
	idiomOutcomeLiteralUse       idiomOutcomeKind = "literal_use"
	idiomOutcomeAmbiguous        idiomOutcomeKind = "ambiguous"
	idiomOutcomeUnresolved       idiomOutcomeKind = "unresolved"
	idiomOutcomeInvalid          idiomOutcomeKind = "invalid response"
	idiomOutcomeProviderError    idiomOutcomeKind = "provider error"
	idiomOutcomeLemmaCardControl idiomOutcomeKind = "lemma-card control"
)

const (
	checkNameIdiomConfirmed = "outcome is confirmed"
	// checkNameIdiomOmitted is the check every literal-use and ambiguous
	// control gets: the card is omitted. Both omission kinds keep the card
	// out of the deck, so either passes (ADR 0115).
	checkNameIdiomOmitted   = "card is omitted"
	checkNameIdiomLemmaCard = "lemma card moves off the idiom sentence"
	checkNameIdiomKnownKind = "case kind is known"
	// checkNameIdiomGlossExcludes is the check a positive case with Gloss
	// exclusions adds: its confirmed Gloss contains none of them.
	checkNameIdiomGlossExcludes = "Gloss leaves out the excluded sentence words"
)

// reviewIdiom sends every provider case through the real idiom codec and
// applies the automatic checks. Lemma-card controls are repository data and
// need no provider call; Study's avoidance rule that will check them is #3364.
// The command never decides a judgement-based verdict.
func reviewIdiom(ctx context.Context, options idiomReviewOptions) idiomReviewReport {
	report := idiomReviewReport{
		Now:                    options.Now.UTC(),
		Provider:               options.Provider,
		CaseSetVersion:         options.Cases.Version,
		MatcherVersion:         options.MatcherVersion,
		GapBound:               options.GapBound,
		DictionaryIndexVersion: options.DictionaryIndexVersion,
		Cases:                  make([]idiomCaseResult, 0, len(options.Cases.Cases)),
		Sample:                 options.Sample,
	}
	for _, testCase := range options.Cases.Cases {
		result := idiomCaseResult{Case: testCase}
		if testCase.Kind == idiomCaseLemmaCard {
			result.Outcome = idiomOutcomeLemmaCardControl
		} else {
			result.Request = testCase.request()
			result.Response, result.Err = options.Client.Translate(ctx, result.Request)
			result.Outcome = classifyIdiomOutcome(result)
		}
		result.Checks = []automaticCheck{idiomCaseCheck(testCase, result)}
		if len(testCase.GlossExcludes) > 0 {
			result.Checks = append(result.Checks, glossExcludesCheck(testCase, result))
		}
		report.Cases = append(report.Cases, result)
	}
	report.Summary = summarizeIdiom(report.Cases)
	return report
}

// classifyIdiomOutcome names the visible result class of one idiom provider
// call.
func classifyIdiomOutcome(result idiomCaseResult) idiomOutcomeKind {
	if result.Err != nil {
		if errors.Is(result.Err, enrichment.ErrInvalidTranslationResponse) {
			return idiomOutcomeInvalid
		}
		return idiomOutcomeProviderError
	}
	if strings.TrimSpace(result.Response.Gloss) != "" {
		return idiomOutcomeConfirmed
	}
	switch result.Response.UnresolvedKind {
	case enrichment.ContextualGlossUnresolvedLiteralUse:
		return idiomOutcomeLiteralUse
	case enrichment.ContextualGlossUnresolvedAmbiguous:
		return idiomOutcomeAmbiguous
	default:
		return idiomOutcomeUnresolved
	}
}

// idiomCaseCheck compares the expected review class with the observed outcome.
// A positive case must be confirmed; a literal-use or ambiguous control must
// be omitted as either literal_use or ambiguous (ADR 0115); a lemma-card control
// waits for Study's avoidance rule (#3364) and is reported as not yet checked.
func idiomCaseCheck(testCase idiomReviewCase, result idiomCaseResult) automaticCheck {
	switch testCase.Kind {
	case idiomCasePositive:
		return expectedIdiomOutcomeCheck(checkNameIdiomConfirmed, idiomOutcomeConfirmed, result)
	case idiomCaseLiteralUse, idiomCaseAmbiguous:
		return omittedIdiomCheck(result)
	case idiomCaseLemmaCard:
		return lemmaCardControlCheck(testCase)
	default:
		return automaticCheck{Name: checkNameIdiomKnownKind, Status: checkFail, Detail: fmt.Sprintf("unknown case kind %q", testCase.Kind)}
	}
}

func expectedIdiomOutcomeCheck(name string, want idiomOutcomeKind, result idiomCaseResult) automaticCheck {
	check := automaticCheck{Name: name, Status: checkFail}
	if result.Outcome == want {
		check.Status = checkPass
		return check
	}
	check.Detail = fmt.Sprintf("expected %q, observed %q", want, result.Outcome)
	return check
}

// omittedIdiomCheck passes a control whose card is omitted as literal_use or
// ambiguous. An unresolved answer with no kind, an invalid response and a
// provider error all fail: none of them says why the card is left out.
func omittedIdiomCheck(result idiomCaseResult) automaticCheck {
	check := automaticCheck{Name: checkNameIdiomOmitted, Status: checkPass}
	if result.Outcome == idiomOutcomeLiteralUse || result.Outcome == idiomOutcomeAmbiguous {
		return check
	}
	check.Status = checkFail
	check.Detail = fmt.Sprintf("expected %q or %q, observed %q", idiomOutcomeLiteralUse, idiomOutcomeAmbiguous, result.Outcome)
	return check
}

// glossExcludesCheck fails a confirmed Gloss that contains an excluded word as
// a whole word, ignoring case. An unconfirmed case has no Gloss to check.
func glossExcludesCheck(testCase idiomReviewCase, result idiomCaseResult) automaticCheck {
	check := automaticCheck{Name: checkNameIdiomGlossExcludes, Status: checkNotApplicable}
	if result.Outcome != idiomOutcomeConfirmed {
		return check
	}
	words := strings.FieldsFunc(strings.ToLower(result.Response.Gloss), func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsNumber(r) && r != '\''
	})
	for _, excluded := range testCase.GlossExcludes {
		if slices.Contains(words, strings.ToLower(strings.TrimSpace(excluded))) {
			check.Status = checkFail
			check.Detail = fmt.Sprintf("Gloss %s contains %s", codeSpan(result.Response.Gloss), codeSpan(excluded))
			return check
		}
	}
	check.Status = checkPass
	return check
}

// lemmaCardControlCheck reports the control data without grading it. The rule
// that decides whether the anchor's card moved to an idiom-free sentence is
// Study's, and this command checks it once Study exposes it (#3364).
func lemmaCardControlCheck(testCase idiomReviewCase) automaticCheck {
	check := automaticCheck{Name: checkNameIdiomLemmaCard, Status: checkNotApplicable, Detail: "Study's avoidance rule checks this control; not yet checked (#3364)"}
	if problem := lemmaCardControlProblem(testCase); problem != "" {
		check.Status = checkFail
		check.Detail = problem
	}
	return check
}

// idiomCheckStatus finds one named automatic check on an idiom case result.
func idiomCheckStatus(result idiomCaseResult, name string) checkStatus {
	for _, check := range result.Checks {
		if check.Name == name {
			return check.Status
		}
	}
	return checkNotApplicable
}

// summarizeIdiom counts outcomes and automatic checks across the full case set.
func summarizeIdiom(cases []idiomCaseResult) idiomReviewSummary {
	summary := idiomReviewSummary{Total: len(cases)}
	for _, result := range cases {
		switch result.Outcome {
		case idiomOutcomeConfirmed:
			summary.Confirmed++
		case idiomOutcomeLiteralUse:
			summary.LiteralUse++
		case idiomOutcomeAmbiguous:
			summary.Ambiguous++
		case idiomOutcomeUnresolved:
			summary.Unresolved++
		case idiomOutcomeInvalid:
			summary.InvalidResponse++
		case idiomOutcomeProviderError:
			summary.ProviderError++
		case idiomOutcomeLemmaCardControl:
			summary.LemmaCardControls++
		}
		for _, check := range result.Checks {
			switch check.Status {
			case checkPass:
				summary.ChecksPass++
			case checkFail:
				summary.ChecksFail++
			case checkNotApplicable:
			}
		}
	}
	return summary
}
