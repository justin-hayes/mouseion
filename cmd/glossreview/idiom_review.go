package main

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/study"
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
	// IdiomIndexVersion is the full index identity the sample reads the Book's
	// counts at: the matcher version, dictionary index version and idiom
	// digest (persistence.IdiomIndexVersion).
	IdiomIndexVersion string
	Sample            idiomSampleReport
	// Idioms is the dictionary-backed rule the lemma-card controls read. It is
	// required: without it the controls cannot be checked.
	Idioms *study.IdiomAvoidance
}

type idiomReviewReport struct {
	Now                    time.Time
	Provider               providerMetadata
	CaseSetVersion         string
	MatcherVersion         string
	GapBound               int
	DictionaryIndexVersion string
	IdiomIndexVersion      string
	Cases                  []idiomCaseResult
	Sample                 idiomSampleReport
	Summary                idiomReviewSummary
}

type idiomReviewSummary struct {
	Total                int
	Confirmed            int
	LiteralUse           int
	Ambiguous            int
	Unresolved           int
	InvalidResponse      int
	ProviderError        int
	LemmaCardControls    int
	CrossClauseNegatives int
	ChecksPass           int
	ChecksFail           int
	ChecksInconclusive   int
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
	idiomOutcomeCrossClause      idiomOutcomeKind = "cross-clause negative"
)

const (
	checkNameIdiomConfirmed = "outcome is confirmed"
	// checkNameIdiomOmitted is the check every literal-use and ambiguous
	// control gets: the card is omitted. Both omission kinds keep the card
	// out of the deck, so either passes (ADR 0115).
	checkNameIdiomOmitted   = "card is omitted"
	checkNameIdiomLemmaCard = "lemma card moves off the idiom sentence"
	checkNameIdiomKnownKind = "case kind is known"
	// checkNameIdiomCrossClause is the check a cross-clause negative gets: the
	// matcher must not join its headword's words across a clause boundary.
	checkNameIdiomCrossClause = "words from different clauses do not form a candidate"
	// checkNameIdiomGlossExcludes is the check a positive case with Gloss
	// exclusions adds: its confirmed Gloss contains none of them.
	checkNameIdiomGlossExcludes = "Gloss leaves out the excluded sentence words"
)

// reviewIdiom sends every provider case through the real idiom codec and
// applies the automatic checks. Lemma-card controls make no provider call; they
// check Study's avoidance rule against the dictionary index. The command never
// decides a judgement-based verdict.
func reviewIdiom(ctx context.Context, options idiomReviewOptions) idiomReviewReport {
	report := idiomReviewReport{
		Now:                    options.Now.UTC(),
		Provider:               options.Provider,
		CaseSetVersion:         options.Cases.Version,
		MatcherVersion:         options.MatcherVersion,
		GapBound:               options.GapBound,
		DictionaryIndexVersion: options.DictionaryIndexVersion,
		IdiomIndexVersion:      options.IdiomIndexVersion,
		Cases:                  make([]idiomCaseResult, 0, len(options.Cases.Cases)),
		Sample:                 options.Sample,
	}
	for _, testCase := range options.Cases.Cases {
		result := idiomCaseResult{Case: testCase}
		switch testCase.Kind {
		case idiomCaseLemmaCard:
			result.Outcome = idiomOutcomeLemmaCardControl
		case idiomCaseCrossClause:
			result.Outcome = idiomOutcomeCrossClause
		case idiomCasePositive, idiomCaseLiteralUse, idiomCaseAmbiguous:
			result.Request = testCase.request()
			result.Response, result.Err = options.Client.Translate(ctx, result.Request)
			result.Outcome = classifyIdiomOutcome(result)
		default:
			result.Request = testCase.request()
			result.Response, result.Err = options.Client.Translate(ctx, result.Request)
			result.Outcome = classifyIdiomOutcome(result)
		}
		result.Checks = []automaticCheck{idiomCaseCheck(ctx, testCase, options.Cases.LemmaCardAnalyses[testCase.ID], result, options.Idioms)}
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
		// Study's own acceptance decides a confirmation: the Gloss must cite a
		// dictionary sense and carry the sentence translation (ADR 0137 §1).
		// An uncited Gloss is not a confirmed card.
		if study.AcceptsIdiomMeaning(enrichment.ContextualMeaning{
			Gloss:               result.Response.Gloss,
			SentenceTranslation: result.Response.SentenceTranslation,
			CitedSenseIDs:       result.Response.EvidenceIDs,
		}) {
			return idiomOutcomeConfirmed
		}
		return idiomOutcomeUnresolved
	}
	switch result.Response.UnresolvedKind {
	case enrichment.ContextualGlossUnresolvedLiteralUse:
		return idiomOutcomeLiteralUse
	case enrichment.ContextualGlossUnresolvedAmbiguous:
		return idiomOutcomeAmbiguous
	case enrichment.ContextualGlossUnresolvedLemmaMismatch:
	}
	return idiomOutcomeUnresolved
}

// idiomCaseCheck compares the expected review class with the observed outcome.
// A positive case must be confirmed; a literal-use or ambiguous control must
// be omitted as either literal_use or ambiguous (ADR 0115); a lemma-card control
// passes when Study's avoidance rule prefers its lemma-card sentence for the
// anchor (ADR 0137 §3).
func idiomCaseCheck(ctx context.Context, testCase idiomReviewCase, analysis idiomLemmaCardAnalysis, result idiomCaseResult, idioms *study.IdiomAvoidance) automaticCheck {
	switch testCase.Kind {
	case idiomCasePositive:
		return expectedIdiomOutcomeCheck(checkNameIdiomConfirmed, idiomOutcomeConfirmed, result)
	case idiomCaseLiteralUse, idiomCaseAmbiguous:
		return omittedIdiomCheck(result)
	case idiomCaseLemmaCard:
		return lemmaCardControlCheck(ctx, testCase, analysis, idioms)
	case idiomCaseCrossClause:
		return crossClauseNegativeCheck(ctx, testCase, idioms)
	default:
		return automaticCheck{Name: checkNameIdiomKnownKind, Status: checkFail, Detail: fmt.Sprintf("unknown case kind %q", testCase.Kind)}
	}
}

// crossClauseNegativeCheck runs the matcher over a case's recorded analyzed
// tokens and passes only when it yields no candidate for the headword. Words
// from different clauses must never join through a token window (ADR 0158 §2).
// It makes no provider call.
func crossClauseNegativeCheck(ctx context.Context, testCase idiomReviewCase, idioms *study.IdiomAvoidance) automaticCheck {
	check := automaticCheck{Name: checkNameIdiomCrossClause, Status: checkFail}
	if err := testCase.validateCrossClauseNegative(); err != nil {
		check.Detail = err.Error()
		return check
	}
	if idioms == nil || idioms.Index == nil {
		check.Detail = "Study's avoidance rule needs a dictionary index; set MOUSEION_DICTIONARY_INDEX"
		return check
	}
	matched, err := idiomHeadwordCandidate(ctx, idioms, testCase.Language, analyzedIdiomCaseTokens(testCase.Analysis), testCase.Headword)
	if err != nil {
		check.Detail = fmt.Sprintf("Study's idiom matcher failed: %v", err)
		return check
	}
	if matched {
		check.Detail = "the matcher joined words from different clauses into " + codeSpan(testCase.Headword)
		return check
	}
	// The check proves nothing unless the index carries the headword and the
	// analysis carries its words: with neither, no candidate could appear for
	// reasons that have nothing to do with clause boundaries.
	analyzed := analyzedIdiomCaseTokens(testCase.Analysis)
	entry, found, err := idiomHeadwordEntry(ctx, idioms, testCase.Language, analyzed, testCase.Headword)
	if err != nil {
		check.Detail = fmt.Sprintf("Study's dictionary lookup failed: %v", err)
		return check
	}
	if !found {
		check.Status = checkInconclusive
		check.Detail = "the dictionary index has no entry for " + codeSpan(testCase.Headword) + ", so the check proves nothing either way"
		return check
	}
	for _, word := range entry.MatchingWords() {
		if !sentenceCarriesWord(analyzed, word) {
			check.Status = checkInconclusive
			check.Detail = fmt.Sprintf("the analysis does not carry %s, so the check proves nothing either way", codeSpan(word))
			return check
		}
	}
	check.Status = checkPass
	return check
}

// idiomHeadwordEntry finds the index entry for a headword through the words of
// a recorded analysis, so a matcher-only check can tell a missing entry from a
// clause boundary.
func idiomHeadwordEntry(ctx context.Context, idioms *study.IdiomAvoidance, language string, tokens []analyzer.Token, headword string) (idiom.Entry, bool, error) {
	entries, err := idiom.SentenceEntries(ctx, idioms.Index, language, tokens)
	if err != nil {
		return idiom.Entry{}, false, err
	}
	headword = strings.TrimSpace(headword)
	for _, entry := range entries {
		if strings.EqualFold(strings.TrimSpace(entry.Headword), headword) {
			return entry, true, nil
		}
	}
	return idiom.Entry{}, false, nil
}

// sentenceCarriesWord reports whether a token's surface form or lemma is word,
// ignoring case.
func sentenceCarriesWord(tokens []analyzer.Token, word string) bool {
	word = strings.TrimSpace(word)
	for _, token := range tokens {
		if strings.EqualFold(strings.TrimSpace(token.Surface), word) ||
			strings.EqualFold(strings.TrimSpace(token.CanonicalLemma), word) {
			return true
		}
	}
	return false
}

// analyzedIdiomCaseTokens turns a case's recorded analyzed tokens into the
// analyzer tokens the matcher reads. The token's position in the case is its
// ordinal.
func analyzedIdiomCaseTokens(tokens []idiomCaseToken) []analyzer.Token {
	result := make([]analyzer.Token, len(tokens))
	for index, token := range tokens {
		result[index] = analyzer.Token{
			Surface:        token.Surface,
			CanonicalLemma: token.Lemma,
			UPOS:           token.UPOS,
			Dependency:     token.Dependency,
			Head:           token.Head,
		}
	}
	return result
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

// lemmaCardControlCheck applies Study's avoidance rule to a lemma-card control
// with the language's switch on. The rule prefers a sentence whose anchor is
// outside every Idiom candidate over one whose anchor is inside one, so the
// control passes only when the idiom sentence is a candidate and the lemma-card
// sentence is not. A tie fails: a sentence no candidate reaches is not evidence
// that the rule moved the card. A control whose idiom sentence carries no
// candidate for its headword is inconclusive instead, because the matcher
// cannot see the Idiom at all, so the control proves nothing either way. It
// makes no provider call.
func lemmaCardControlCheck(ctx context.Context, testCase idiomReviewCase, analysis idiomLemmaCardAnalysis, idioms *study.IdiomAvoidance) automaticCheck {
	check := automaticCheck{Name: checkNameIdiomLemmaCard, Status: checkFail}
	if problem := lemmaCardControlProblem(testCase); problem != "" {
		check.Detail = problem
		return check
	}
	if idioms == nil || idioms.Index == nil {
		check.Detail = "Study's avoidance rule needs a dictionary index; set MOUSEION_DICTIONARY_INDEX"
		return check
	}
	idiomTokens := lemmaControlTokens(testCase.IdiomSentence, analysis.Idiom)
	lemmaTokens := lemmaControlTokens(testCase.LemmaCardSentence, analysis.LemmaCard)
	idiomAnchor, ok := anchorOrdinal(idiomTokens, testCase.AnchorForm)
	if !ok {
		check.Detail = "idiom sentence does not carry the anchor form " + codeSpan(testCase.AnchorForm)
		return check
	}
	lemmaAnchor, ok := anchorOrdinal(lemmaTokens, testCase.AnchorForm)
	if !ok {
		check.Detail = "lemma-card sentence does not carry the anchor form " + codeSpan(testCase.AnchorForm)
		return check
	}
	matched, err := idiomHeadwordCandidate(ctx, idioms, testCase.Language, idiomTokens, testCase.Headword)
	if err != nil {
		check.Detail = fmt.Sprintf("Study's idiom matcher failed: %v", err)
		return check
	}
	if !matched {
		// The control proves nothing when the current matcher does not see the
		// Idiom in its own sentence (German placeholders, ADR 0158). Report it as
		// inconclusive rather than a failure so the operator decides.
		check.Status = checkInconclusive
		check.Detail = fmt.Sprintf("the current matcher finds no Idiom candidate for %s in the idiom sentence %s, so the control proves nothing either way",
			codeSpan(testCase.Headword), codeSpan(testCase.IdiomSentence))
		return check
	}
	preferred, err := idioms.PrefersSentence(ctx, testCase.Language, lemmaTokens, lemmaAnchor, idiomTokens, idiomAnchor)
	if err != nil {
		check.Detail = fmt.Sprintf("Study's avoidance rule failed: %v", err)
		return check
	}
	if preferred {
		check.Status = checkPass
		return check
	}
	reversed, err := idioms.PrefersSentence(ctx, testCase.Language, idiomTokens, idiomAnchor, lemmaTokens, lemmaAnchor)
	if err != nil {
		check.Detail = fmt.Sprintf("Study's avoidance rule failed: %v", err)
		return check
	}
	if reversed {
		check.Detail = "Study's avoidance rule prefers the idiom sentence " + codeSpan(testCase.IdiomSentence)
	} else {
		check.Detail = fmt.Sprintf("Study's avoidance rule prefers neither sentence: idiom sentence %s, lemma-card sentence %s",
			codeSpan(testCase.IdiomSentence), codeSpan(testCase.LemmaCardSentence))
	}
	return check
}

// idiomHeadwordCandidate reports whether the current matcher finds a candidate
// for the control's headword in the sentence, so a control the matcher cannot
// see can be reported as inconclusive rather than failed.
func idiomHeadwordCandidate(ctx context.Context, idioms *study.IdiomAvoidance, language string, tokens []analyzer.Token, headword string) (bool, error) {
	candidates, err := idiom.CandidatesInSentence(ctx, idioms.Index, language, tokens)
	if err != nil {
		return false, err
	}
	headword = strings.TrimSpace(headword)
	for _, candidate := range candidates {
		if strings.EqualFold(strings.TrimSpace(candidate.Entry.Headword), headword) {
			return true, nil
		}
	}
	return false, nil
}

// lemmaControlTokens turns a raw case sentence into analyzed tokens the idiom
// matcher reads. A case that records an analysis uses it, because a raw split
// carries no parts of speech or heads and a German verb entry cannot match.
// Otherwise each run of letters, digits, apostrophes and hyphens becomes one
// token carrying the same surface form and a lower-cased lemma, which is enough
// for a control whose language matches in order.
func lemmaControlTokens(sentence string, analysis []idiomCaseToken) []analyzer.Token {
	if len(analysis) > 0 {
		return analyzedIdiomCaseTokens(analysis)
	}
	fields := strings.FieldsFunc(sentence, func(r rune) bool {
		return !unicode.IsLetter(r) && !unicode.IsDigit(r) && r != '\'' && r != '-'
	})
	tokens := make([]analyzer.Token, 0, len(fields))
	for _, field := range fields {
		tokens = append(tokens, analyzer.Token{Surface: field, CanonicalLemma: strings.ToLower(field)})
	}
	return tokens
}

// anchorOrdinal finds the first token whose surface form or canonical lemma is
// the case's anchor form, ignoring case.
func anchorOrdinal(tokens []analyzer.Token, form string) (int64, bool) {
	form = strings.TrimSpace(form)
	for index, token := range tokens {
		if strings.EqualFold(strings.TrimSpace(token.Surface), form) ||
			strings.EqualFold(strings.TrimSpace(token.CanonicalLemma), form) {
			return int64(index), true
		}
	}
	return 0, false
}

// idiomCheck finds one named automatic check on an idiom case result.
func idiomCheck(result idiomCaseResult, name string) (automaticCheck, bool) {
	for _, check := range result.Checks {
		if check.Name == name {
			return check, true
		}
	}
	return automaticCheck{}, false
}

// idiomCheckStatus finds one named automatic check's status on an idiom case
// result.
func idiomCheckStatus(result idiomCaseResult, name string) checkStatus {
	check, ok := idiomCheck(result, name)
	if !ok {
		return checkNotApplicable
	}
	return check.Status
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
		case idiomOutcomeCrossClause:
			summary.CrossClauseNegatives++
		}
		for _, check := range result.Checks {
			switch check.Status {
			case checkPass:
				summary.ChecksPass++
			case checkFail:
				summary.ChecksFail++
			case checkInconclusive:
				summary.ChecksInconclusive++
			case checkNotApplicable:
			}
		}
	}
	return summary
}
