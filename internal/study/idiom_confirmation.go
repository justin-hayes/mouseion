package study

import (
	"context"
	"errors"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// IdiomConfirmationOutcome says how one Idiom confirmation ended: a confirmed
// Gloss, one of the provider's meaning omissions, a provider response the
// evidence could not defend or the transport rejected, a provider failure, or a
// Study-side reason no sentence was sent.
type IdiomConfirmationOutcome string

const (
	// IdiomConfirmed is a Gloss the provider confirmed, with its sentence
	// translation and a dictionary sense it cites.
	IdiomConfirmed IdiomConfirmationOutcome = "confirmed"
	// IdiomLiteralUse is a provider answer that the sentence uses the words
	// literally.
	IdiomLiteralUse IdiomConfirmationOutcome = "literal_use"
	// IdiomAmbiguous is a provider answer that the sentence has no defensible
	// meaning for the Idiom.
	IdiomAmbiguous IdiomConfirmationOutcome = "ambiguous"
	// IdiomUnresolved is any other provider answer with no confirmed Gloss.
	IdiomUnresolved IdiomConfirmationOutcome = "unresolved"
	// IdiomInvalidResponse is a provider response that failed the evidence or
	// translation contract.
	IdiomInvalidResponse IdiomConfirmationOutcome = "invalid response"
	// IdiomProviderError is a provider failure, which is retryable rather than
	// an omission.
	IdiomProviderError IdiomConfirmationOutcome = "provider error"
	// IdiomNoDictionaryEntry is an Idiom the dictionary index does not list.
	IdiomNoDictionaryEntry IdiomConfirmationOutcome = "no_dictionary_entry"
	// IdiomNoUsableSentence is an Idiom with no sentence that passes the
	// matching, quality and reading gates.
	IdiomNoUsableSentence IdiomConfirmationOutcome = "no_usable_sentence"
	// IdiomAwaitingRead is an Idiom whose only usable sentences lie outside
	// Read text (spec #3349).
	IdiomAwaitingRead IdiomConfirmationOutcome = "awaiting_read"
)

// IdiomConfirmationStore is the smallest read seam an Idiom confirmation needs,
// so a read-only transaction can back it (spec #3360, ticket #3365).
type IdiomConfirmationStore interface {
	ListStudyIdiomSentenceRefs(ctx context.Context, owner, language, headword string, words []string) ([]persistence.StudyIdiomSentenceRef, error)
	LoadStudyIdiomSentences(ctx context.Context, owner string, refs []persistence.StudyIdiomSentenceRef) ([]persistence.StudyIdiomSentence, error)
	ListRetiredStudyOccurrencesOfWord(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error)
	StudyReadText(ctx context.Context, owner, language string) ([]domain.StudyBookReadText, error)
	StudyCurrentAnalyses(ctx context.Context, owner, language string) ([]domain.StudyAnalysisRef, error)
}

// IdiomCardEnricher is the provider entry point an Idiom confirmation needs.
type IdiomCardEnricher interface {
	EnrichIdiomCard(ctx context.Context, card enrichment.IdiomCard) (enrichment.ContextualMeaning, error)
}

// AcceptsIdiomMeaning reports whether a provider answer confirms an Idiom: a
// Gloss that cites at least one dictionary sense, with the sentence translation
// (ADR 0137 §1). A Gloss given from context alone is not a confirmation, so a
// caller that judges an answer uses this rather than testing for a non-empty
// Gloss.
func AcceptsIdiomMeaning(meaning enrichment.ContextualMeaning) bool {
	return meaning.Resolved() && strings.TrimSpace(meaning.SentenceTranslation) != "" && len(meaning.CitedSenseIDs) > 0
}

// IdiomConfirmer chooses an Idiom's best sentence and asks the provider to
// confirm it, recording nothing. Its Idioms index is used directly: the switch
// is the caller's concern, so a review can pass switch-on while the Material
// Worker keeps failing closed before it calls Confirm.
type IdiomConfirmer struct {
	Store    IdiomConfirmationStore
	Enricher IdiomCardEnricher
	// Idioms supplies the dictionary index and matching parameters. Its
	// Enabled switch is not consulted.
	Idioms *IdiomAvoidance
}

// IdiomConfirmation is one Idiom confirmation's outcome and the sentence and
// provider answer it rests on. A confirmed confirmation carries the provider's
// Gloss, plain translation and sentence translation, plus the matched words and
// the sentence that was sent. A provider outcome carries the last sentence
// tried; a Study-side outcome may carry no sentence at all.
type IdiomConfirmation struct {
	Headword             string
	BookID               string
	AnalysisRunID        string
	CorpusID             string
	SentenceOrdinal      int64
	Sentence             string
	MatchedForms         []string
	MatchedTokenOrdinals []int
	Meaning              enrichment.ContextualMeaning
	Outcome              IdiomConfirmationOutcome
	Reason               string
	// Failure is the last attempt's provider or validation error where the
	// outcome discarded it, such as an evidence citation the request's senses
	// cannot defend. The worker acts on Outcome and Reason; a review reports
	// Failure so the operator sees why the answer was rejected.
	Failure string

	// choice is the sentence the provider was asked about, for the worker to
	// record on confirmation. reading is the evidence an awaiting-read
	// confirmation was made against.
	choice  idiomChoice
	reading readingEvidence
}

// Confirm chooses the Idiom's best usable sentence, optionally restricted to
// one Book, and asks the provider about up to maxIdiomAttempts of them. It
// writes nothing. A provider failure is returned with its outcome, so a caller
// can list it; every other outcome carries no error.
func (c *IdiomConfirmer) Confirm(ctx context.Context, owner, language, headword, bookID string) (IdiomConfirmation, error) {
	if c == nil || c.Store == nil || c.Enricher == nil {
		return IdiomConfirmation{}, errors.New("study: idiom confirmation is not configured")
	}
	if c.Idioms == nil || c.Idioms.Index == nil {
		return IdiomConfirmation{}, errors.New("study: idiom confirmation needs a dictionary index")
	}
	language = canonicalization.NormalizeLanguage(language)
	reader := &idiomReader{
		avoidance: c.Idioms,
		index:     idiom.NewCachedIndex(c.Idioms.Index),
		language:  language,
	}
	entry, found, err := reader.entry(ctx, headword)
	if err != nil {
		return IdiomConfirmation{}, err
	}
	if !found {
		return IdiomConfirmation{Headword: headword, Outcome: IdiomNoDictionaryEntry, Reason: domain.StudyOmissionNoDictionaryEntry}, nil
	}
	retired, err := c.Store.ListRetiredStudyOccurrencesOfWord(ctx, owner, domain.IdiomItem(language, headword))
	if err != nil {
		return IdiomConfirmation{}, err
	}
	reading, err := readReadingEvidence(ctx, c.Store, owner, reader.language)
	if err != nil {
		return IdiomConfirmation{}, err
	}
	choices, outsideRead, err := idiomChoicesOf(ctx, c.Store, owner, reader, entry, retired, reading.readText, bookID)
	if err != nil {
		return IdiomConfirmation{}, err
	}
	if len(choices) == 0 {
		if outsideRead > 0 {
			return IdiomConfirmation{Headword: headword, Outcome: IdiomAwaitingRead, reading: reading}, nil
		}
		return IdiomConfirmation{Headword: headword, Outcome: IdiomNoUsableSentence, Reason: domain.StudyOmissionSentenceQuality}, nil
	}
	return c.confirm(ctx, language, headword, choices)
}

// confirm asks the provider about the candidate sentences, best first, until
// one confirms the Idiom. When none does it keeps the last answer's outcome and
// Study omission reason: literal use or no defensible meaning. The Idiom is
// given up on only when every sentence tried came back literal or ambiguous
// (bounded by maxIdiomAttempts).
func (c *IdiomConfirmer) confirm(ctx context.Context, language, headword string, choices []idiomChoice) (IdiomConfirmation, error) {
	confirmation := IdiomConfirmation{Headword: headword, Outcome: IdiomUnresolved, Reason: domain.StudyOmissionMeaning}
	for _, choice := range choices[:min(len(choices), maxIdiomAttempts)] {
		confirmation.apply(choice)
		confirmation.Failure = ""
		meaning, err := c.Enricher.EnrichIdiomCard(ctx, enrichment.IdiomCard{
			Language: language, Headword: headword, MatchedForms: choice.forms,
			Sentence: choice.sentence, Senses: boundedSenses(choice.senses),
		})
		confirmation.Meaning = meaning
		switch {
		case errors.Is(err, enrichment.ErrExternalNotConfigured):
			confirmation.Outcome = IdiomProviderError
			confirmation.Reason = ""
			return confirmation, err
		case errors.Is(err, enrichment.ErrInvalidEvidenceCitation):
			// An answer the evidence cannot defend: the next sentence may fare
			// better, so it is not recorded as the Idiom's reason. The error is
			// kept so a review can show why the answer was rejected.
			confirmation.Outcome = IdiomInvalidResponse
			confirmation.Reason = domain.StudyOmissionMeaning
			confirmation.Failure = err.Error()
			continue
		case errors.Is(err, enrichment.ErrInvalidTranslationResponse):
			confirmation.Outcome = IdiomInvalidResponse
			confirmation.Reason = ""
			return confirmation, err
		case err != nil:
			confirmation.Outcome = IdiomProviderError
			confirmation.Reason = ""
			return confirmation, err
		}
		// A confirmed Gloss cites the dictionary sense it rests on (ADR 0137 §1).
		if AcceptsIdiomMeaning(meaning) {
			confirmation.Outcome = IdiomConfirmed
			confirmation.Reason = ""
			return confirmation, nil
		}
		confirmation.Outcome = IdiomUnresolved
		confirmation.Reason = domain.StudyOmissionMeaning
		switch meaning.UnresolvedKind {
		case enrichment.ContextualGlossUnresolvedLiteralUse:
			confirmation.Outcome = IdiomLiteralUse
			confirmation.Reason = domain.StudyOmissionLiteralUse
		case enrichment.ContextualGlossUnresolvedAmbiguous:
			confirmation.Outcome = IdiomAmbiguous
		case enrichment.ContextualGlossUnresolvedLemmaMismatch:
		default:
		}
	}
	return confirmation, nil
}

// apply records the sentence the provider is about to be asked about.
func (c *IdiomConfirmation) apply(choice idiomChoice) {
	c.choice = choice
	c.Headword = choice.headword
	c.BookID = choice.sentenceRef.BookID
	c.AnalysisRunID = choice.sentenceRef.AnalysisRunID
	c.CorpusID = choice.sentenceRef.CorpusID
	c.SentenceOrdinal = choice.sentenceRef.SentenceOrdinal
	c.Sentence = choice.sentence
	c.MatchedForms = append([]string(nil), choice.forms...)
	c.MatchedTokenOrdinals = append([]int(nil), choice.matched...)
}
