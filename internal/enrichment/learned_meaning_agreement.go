package enrichment

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

// learnedMeaningAgreementPromptVersion pins the learned-meaning agreement contract: one
// occurrence of a mature word, the meaning the learner learned for the word,
// and an answer giving the reason this occurrence does or does not use that meaning (ADR 0134 §7,
// spec #2691).
const learnedMeaningAgreementPromptVersion = "fluency-agreement-v3"

// The reasons a learned-meaning agreement answer gives. Only LearnedMeaningReasonSameMeaning
// agrees with the learned meaning; the others are evidence of the word's other
// uses and are never shown.
const (
	LearnedMeaningReasonSameMeaning      = "same-meaning"
	LearnedMeaningReasonDifferentMeaning = "different-meaning"
	LearnedMeaningReasonIdiomatic        = "idiomatic"
	LearnedMeaningReasonNotThisLemma     = "not-this-lemma"
	LearnedMeaningReasonUndefendable     = "undefendable"
)

// learnedMeaningReasons is the closed set of reasons the codec accepts.
var learnedMeaningReasons = []string{
	LearnedMeaningReasonSameMeaning, LearnedMeaningReasonDifferentMeaning, LearnedMeaningReasonIdiomatic,
	LearnedMeaningReasonNotThisLemma, LearnedMeaningReasonUndefendable,
}

// LearnedMeaningAgreementItemHandle is the short per-request item handle a
// learned-meaning agreement payload transmits as item_id.
const LearnedMeaningAgreementItemHandle = "f1"

// learnedMeaningAgreementSystemPrompt is the strict learned-meaning agreement contract. The
// payload carries the lemma, its part of speech, the word as it appears, the
// sentence and the learned meaning: a short English Gloss the same provider gave
// the word when it was introduced. It carries no Book, learner or passage data.
var learnedMeaningAgreementSystemPrompt = "You are checking whether one occurrence of a word uses the meaning a learner already knows for it. The payload carries a lemma with its part of speech, the word as it appears in a sentence, the sentence, and learned_meaning: a short English gloss for the lemma. Decide whether, in this sentence, the word has that meaning. Return exactly one JSON object using only these five fields: item_id, reason, gloss, sentence_translation, sentence_translation_targets. reason is exactly one of: same-meaning, when the word in this sentence has the same meaning as learned_meaning; different-meaning, when it has a different sense; idiomatic, when it is a figurative or idiomatic use that changes the meaning; not-this-lemma, when the occurrence is not the lemma; undefendable, when you cannot defend any of the others. gloss is one brief English cue for the word's meaning in this sentence, required for every reason. sentence_translation is a natural English translation of the complete sentence, required for every reason. sentence_translation_targets is an ordered array of exact plain-text excerpt(s) from sentence_translation that identify only the English words that render the target itself, never its subject, object, complements or modifiers; use one excerpt for a contiguous phrase, multiple excerpts only for a confident discontinuous correspondence, and an empty array when no reliable alignment exists. Where the English renders the target with a function word (for example \"with\" for a participle meaning \"having\"), only that word is highlighted. Echo item_id exactly. Do not return HTML or markup."

// learnedMeaningAgreementPayloadFields is the exact ordered field set a
// learned-meaning agreement request transmits in its user message. It is the
// reviewed contract the provider payload assessment pins before any request is
// sent.
var learnedMeaningAgreementPayloadFields = []string{
	"item_id", "language", "target_language", "canonical_lemma", "upos",
	"target_word", "example_sentence", "learned_meaning",
}

// LearnedMeaningAgreementPayloadFields returns a copy of the ordered field set a
// learned-meaning agreement request transmits.
func LearnedMeaningAgreementPayloadFields() []string {
	return slices.Clone(learnedMeaningAgreementPayloadFields)
}

// LearnedMeaningAgreementPromptContract returns the versioned learned-meaning agreement prompt
// contract alone, without the configured model, so the payload assessment is
// stable across model changes.
func (c *TranslationCodec) LearnedMeaningAgreementPromptContract() string {
	return learnedMeaningAgreementPromptVersion
}

func (c *TranslationCodec) encodeLearnedMeaningAgreementRequest(input TranslationRequest) ([]byte, error) {
	if strings.TrimSpace(input.Language) == "" || strings.TrimSpace(input.CanonicalLemma) == "" || strings.TrimSpace(string(input.UPOS)) == "" ||
		strings.TrimSpace(input.TargetWord) == "" || strings.TrimSpace(input.ExampleSentence) == "" || strings.TrimSpace(input.LearnedMeaning) == "" {
		return nil, errors.New("encode learned-meaning agreement input: lemma, part of speech, word, sentence and learned meaning are required")
	}
	privateInput, err := json.Marshal(struct {
		ItemID          string `json:"item_id"`
		Language        string `json:"language"`
		TargetLanguage  string `json:"target_language"`
		CanonicalLemma  string `json:"canonical_lemma"`
		UPOS            string `json:"upos"`
		TargetWord      string `json:"target_word"`
		ExampleSentence string `json:"example_sentence"`
		LearnedMeaning  string `json:"learned_meaning"`
	}{LearnedMeaningAgreementItemHandle, input.Language, translationTargetLanguage(input), input.CanonicalLemma, string(input.UPOS), input.TargetWord, input.ExampleSentence, input.LearnedMeaning})
	if err != nil {
		return nil, fmt.Errorf("encode learned-meaning agreement input: %w", err)
	}
	payload := chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: learnedMeaningAgreementSystemPrompt},
			{Role: "user", Content: string(privateInput)},
		},
	}
	if c.usesReasoningEffort {
		payload.ReasoningEffort = c.reasoningEffort
	} else {
		temperature := 0
		payload.Temperature = &temperature
	}
	payload.ResponseFormat.Type = "json_object"
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode learned-meaning agreement request: %w", err)
	}
	return body, nil
}

// decodeLearnedMeaningAgreement decodes the strict learned-meaning agreement answer. Duplicate
// keys, unknown fields, trailing content, a mismatched item_id and markup are
// rejected.
func decodeLearnedMeaningAgreement(envelope chatCompletionEnvelope) (TranslationResponse, TranslationUsage, error) {
	content := envelope.Choices[0].Message.Content
	if duplicate, err := hasDuplicateObjectKey(content); err != nil {
		return TranslationResponse{}, TranslationUsage{}, fmt.Errorf("decode learned-meaning agreement: %w", err)
	} else if duplicate {
		return TranslationResponse{}, TranslationUsage{}, errors.New("decode learned-meaning agreement: duplicate field")
	}
	var result struct {
		ItemID                     string   `json:"item_id"`
		Reason                     string   `json:"reason"`
		Gloss                      string   `json:"gloss"`
		SentenceTranslation        string   `json:"sentence_translation"`
		SentenceTranslationTargets []string `json:"sentence_translation_targets"`
	}
	decoder := json.NewDecoder(strings.NewReader(content))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(&result); err != nil {
		return TranslationResponse{}, TranslationUsage{}, fmt.Errorf("decode learned-meaning agreement: %w", err)
	}
	if err := decoder.Decode(&struct{}{}); err != io.EOF {
		return TranslationResponse{}, TranslationUsage{}, errors.New("decode learned-meaning agreement: trailing JSON content")
	}
	if strings.TrimSpace(result.ItemID) != LearnedMeaningAgreementItemHandle {
		return TranslationResponse{}, TranslationUsage{}, errors.New("decode learned-meaning agreement: item_id mismatch")
	}
	if !slices.Contains(learnedMeaningReasons, result.Reason) {
		return TranslationResponse{}, TranslationUsage{}, fmt.Errorf("decode learned-meaning agreement: reason %q is not one of %s", result.Reason, strings.Join(learnedMeaningReasons, ", "))
	}
	if hasMarkup(result.Gloss) || hasMarkup(result.SentenceTranslation) {
		return TranslationResponse{}, TranslationUsage{}, errors.New("decode learned-meaning agreement: HTML or markup is not allowed")
	}
	response := TranslationResponse{
		Gloss:                      strings.TrimSpace(result.Gloss),
		SentenceTranslation:        strings.TrimSpace(result.SentenceTranslation),
		LearnedMeaningReason:       result.Reason,
		SentenceTranslationTargets: ValidateSentenceTranslationTargets(strings.TrimSpace(result.SentenceTranslation), result.SentenceTranslationTargets),
	}
	if response.Gloss == "" || response.SentenceTranslation == "" {
		return TranslationResponse{}, TranslationUsage{}, errors.New("decode learned-meaning agreement: every answer needs a gloss and a sentence translation")
	}
	return response, envelope.Usage, nil
}

// LearnedMeaningAgreement is the outcome of one learned-meaning agreement request: the reason
// the occurrence does or does not use the learned meaning, with its own
// contextual Gloss and sentence translation whichever it is. A disagreeing
// answer's Gloss and translation are evidence of the word's other uses.
type LearnedMeaningAgreement struct {
	Reason                     string
	Gloss                      string
	SentenceTranslation        string
	SentenceTranslationTargets []string
}

// Agrees reports whether the occurrence uses the learned meaning.
func (a LearnedMeaningAgreement) Agrees() bool { return a.Reason == LearnedMeaningReasonSameMeaning }

// EnrichLearnedMeaningAgreement asks the provider whether one occurrence of a mature
// word, given as the candidate's word and example sentence, uses the learned
// meaning. It returns ErrExternalNotConfigured, not an agreement, when external
// enrichment is off. A provider failure is returned as an error and is
// retryable; a disagreement is an answer, with a reason, and is not an error. The caller checks
// the payload assessment before calling, so nothing is transmitted without it.
func (s *Service) EnrichLearnedMeaningAgreement(ctx context.Context, c Candidate, learnedMeaning string) (LearnedMeaningAgreement, error) {
	if !s.ExternalConfigured() {
		return LearnedMeaningAgreement{}, ErrExternalNotConfigured
	}
	request := TranslationRequest{
		Language: c.Language, TargetLanguage: "en", CanonicalLemma: c.CanonicalLemma, UPOS: domain.UPOS(strings.ToUpper(string(c.UPOS))),
		TargetWord: textmatch.CleanLexicalSurface(c.TargetWord), ExampleSentence: c.ExampleSentence,
		LearnedMeaning: learnedMeaning, RequireLearnedMeaningAgreement: true,
	}
	return s.learnedMeaningAgreementOf(ctx, request)
}

// learnedMeaningAgreementOf sends one learned-meaning agreement request, either contract, and
// reads its answer.
func (s *Service) learnedMeaningAgreementOf(ctx context.Context, request TranslationRequest) (LearnedMeaningAgreement, error) {
	var metrics ExternalMetrics
	response, err := s.callTranslationWithRetry(ctx, request, &metrics)
	if err != nil {
		return LearnedMeaningAgreement{}, err
	}
	gloss, translation := strings.TrimSpace(response.Gloss), strings.TrimSpace(response.SentenceTranslation)
	if gloss == "" || translation == "" {
		return LearnedMeaningAgreement{}, fmt.Errorf("%w: every answer needs a gloss and a sentence translation", ErrInvalidTranslationResponse)
	}
	return LearnedMeaningAgreement{
		Reason: response.LearnedMeaningReason, Gloss: gloss, SentenceTranslation: translation,
		SentenceTranslationTargets: ValidateSentenceTranslationTargets(translation, response.SentenceTranslationTargets),
	}, nil
}

// learnedMeaningAgreementSourceEvidencePromptVersion pins the source-evidence variant
// of the learned-meaning agreement contract (ADR 0138 §4). It is a contract of its own:
// the modern contract, its fields and its recorded assessment are unchanged.
const learnedMeaningAgreementSourceEvidencePromptVersion = "fluency-agreement-source-evidence-v3"

// requiresLearnedMeaningAgreement reports whether the request is a learned-meaning agreement of
// either contract, whose answer has one shape.
func (r TranslationRequest) requiresLearnedMeaningAgreement() bool {
	return r.RequireLearnedMeaningAgreement || r.RequireSourceEvidenceLearnedMeaningAgreement
}

var learnedMeaningAgreementSourceEvidenceSystemPrompt = "You are checking whether one occurrence of a word uses the meaning a learner already knows for it. The payload carries a lemma with its part of speech, the word as it appears in a sentence, the sentence, learned_meaning: a short English gloss for the lemma, learned_senses: the definitions of the dictionary senses that learned_meaning rests on (it may be empty when the dictionary has moved on, in which case judge against learned_meaning alone), and context_senses: the definitions of the dictionary senses that the word's gloss in this sentence rests on. Decide whether, in this sentence, the word has the learned meaning, judging by those definitions. Return exactly one JSON object using only these five fields: item_id, reason, gloss, sentence_translation, sentence_translation_targets. reason is exactly one of: same-meaning, when the word in this sentence has the same meaning as learned_meaning; different-meaning, when it has a different sense; idiomatic, when it is a figurative or idiomatic use that changes the meaning; not-this-lemma, when the occurrence is not the lemma; undefendable, when you cannot defend any of the others. gloss is one brief English cue for the word's meaning in this sentence, required for every reason. sentence_translation is a natural English translation of the complete sentence, required for every reason. sentence_translation_targets is an ordered array of exact plain-text excerpt(s) from sentence_translation that identify only the English words that render the target itself, never its subject, object, complements or modifiers; use one excerpt for a contiguous phrase, multiple excerpts only for a confident discontinuous correspondence, and an empty array when no reliable alignment exists. Where the English renders the target with a function word (for example \"with\" for ἔχων), only that word is highlighted. Echo item_id exactly. Do not return HTML or markup."

// learnedMeaningAgreementSourceEvidencePayloadFields is the exact ordered field set the
// variant transmits: the modern fields plus both sides' cited sense
// definitions. No dictionary sense ID is transmitted.
var learnedMeaningAgreementSourceEvidencePayloadFields = []string{
	"item_id", "language", "target_language", "canonical_lemma", "upos",
	"target_word", "example_sentence", "learned_meaning", "learned_senses", "context_senses",
}

// LearnedMeaningAgreementSourceEvidencePayloadFields returns a copy of the ordered
// field set the source-evidence variant transmits.
func LearnedMeaningAgreementSourceEvidencePayloadFields() []string {
	return slices.Clone(learnedMeaningAgreementSourceEvidencePayloadFields)
}

// LearnedMeaningAgreementSourceEvidencePromptContract returns the versioned variant
// prompt contract alone, without the configured model.
func (c *TranslationCodec) LearnedMeaningAgreementSourceEvidencePromptContract() string {
	return learnedMeaningAgreementSourceEvidencePromptVersion
}

func (c *TranslationCodec) encodeSourceEvidenceLearnedMeaningAgreementRequest(input TranslationRequest) ([]byte, error) {
	if strings.TrimSpace(input.Language) == "" || strings.TrimSpace(input.CanonicalLemma) == "" || strings.TrimSpace(string(input.UPOS)) == "" ||
		strings.TrimSpace(input.TargetWord) == "" || strings.TrimSpace(input.ExampleSentence) == "" || strings.TrimSpace(input.LearnedMeaning) == "" ||
		len(input.ContextSenses) == 0 {
		return nil, errors.New("encode learned-meaning agreement input: lemma, part of speech, word, sentence, learned meaning and the occurrence's cited sense definitions are required")
	}
	privateInput, err := json.Marshal(struct {
		ItemID          string   `json:"item_id"`
		Language        string   `json:"language"`
		TargetLanguage  string   `json:"target_language"`
		CanonicalLemma  string   `json:"canonical_lemma"`
		UPOS            string   `json:"upos"`
		TargetWord      string   `json:"target_word"`
		ExampleSentence string   `json:"example_sentence"`
		LearnedMeaning  string   `json:"learned_meaning"`
		LearnedSenses   []string `json:"learned_senses"`
		ContextSenses   []string `json:"context_senses"`
	}{LearnedMeaningAgreementItemHandle, input.Language, translationTargetLanguage(input), input.CanonicalLemma, string(input.UPOS), input.TargetWord, input.ExampleSentence, input.LearnedMeaning, append([]string{}, input.LearnedSenses...), input.ContextSenses})
	if err != nil {
		return nil, fmt.Errorf("encode learned-meaning agreement input: %w", err)
	}
	payload := chatRequest{
		Model: c.model,
		Messages: []chatMessage{
			{Role: "system", Content: learnedMeaningAgreementSourceEvidenceSystemPrompt},
			{Role: "user", Content: string(privateInput)},
		},
	}
	if c.usesReasoningEffort {
		payload.ReasoningEffort = c.reasoningEffort
	} else {
		temperature := 0
		payload.Temperature = &temperature
	}
	payload.ResponseFormat.Type = "json_object"
	body, err := json.Marshal(payload)
	if err != nil {
		return nil, fmt.Errorf("encode learned-meaning agreement request: %w", err)
	}
	return body, nil
}

// EnrichSourceEvidenceLearnedMeaningAgreement is EnrichLearnedMeaningAgreement for a
// source-evidence language: it also sends the definitions of the dictionary
// senses that the learned meaning and the occurrence's Gloss cite, never their
// IDs. The occurrence must cite something; the learned side is empty when its
// senses are no longer in the dictionary. The caller checks the variant's payload assessment
// before calling, so nothing is transmitted without it.
func (s *Service) EnrichSourceEvidenceLearnedMeaningAgreement(ctx context.Context, c Candidate, learnedMeaning string, learned, occurrence []string) (LearnedMeaningAgreement, error) {
	if !s.ExternalConfigured() {
		return LearnedMeaningAgreement{}, ErrExternalNotConfigured
	}
	request := TranslationRequest{
		Language: c.Language, TargetLanguage: "en", CanonicalLemma: c.CanonicalLemma, UPOS: domain.UPOS(strings.ToUpper(string(c.UPOS))),
		TargetWord: textmatch.CleanLexicalSurface(c.TargetWord), ExampleSentence: c.ExampleSentence,
		LearnedMeaning: learnedMeaning, RequireSourceEvidenceLearnedMeaningAgreement: true,
		LearnedSenses: slices.Clone(learned), ContextSenses: slices.Clone(occurrence),
	}
	return s.learnedMeaningAgreementOf(ctx, request)
}
