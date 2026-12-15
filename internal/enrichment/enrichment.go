// Package enrichment enriches vocabulary candidates inline while keeping all
// external-provider policy and privacy decisions at the package boundary.
package enrichment

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/cenkalti/backoff/v7"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/textmatch"
)

type (
	Identity struct {
		Language, CanonicalLemma string
		UPOS                     domain.UPOS
	}
	Candidate struct {
		Identity
		Morphology                map[string]string
		TargetWord                string
		ExampleSentence           string
		DictionaryProviderVersion string
		CandidateSenses           []LexicalSense
	}
)

// TranslationRequest is deliberately the complete external-provider input.
// Adding user, document, corpus, or reading metadata to it is prohibited:
// PassageContext carries only the pinned source translation of the cited
// sections and identifies neither the learner nor the Book (ADR 0101).
type TranslationRequest struct {
	Language, TargetLanguage, CanonicalLemma string
	UPOS                                     domain.UPOS
	TargetWord, ExampleSentence              string
	// PassageContext is the labelled English of the cited sections a
	// representative sentence touches. It is sent only by the Ancient Greek
	// evidence-assisted pass, which uses it as background; it is never an
	// English target alignment (ADR 0101).
	PassageContext  string
	CandidateSenses []LexicalSense
	// RequireContextualGloss marks the modern-language contextual-gloss
	// contract, which requires a resolved Gloss.
	RequireContextualGloss bool `json:"-"`
	// RequireEvidenceAssistedPass marks the Ancient Greek evidence-assisted
	// pass contract: the representative sentence, its passage context and the
	// pinned LSJ senses with their native IDs. The pass can only add to a card,
	// so an abstaining or failed answer is not an omission (ADR 0101).
	RequireEvidenceAssistedPass bool `json:"-"`
	// RequireIdiomCard marks the dictionary-anchored idiom-card contract: the
	// headword, the matched forms, the representative sentence and the
	// entry's bounded candidate senses, with no lemma or learner metadata
	// (ADR 0114).
	RequireIdiomCard bool `json:"-"`
	// IdiomHeadword and IdiomMatchedForms are transmitted only under
	// RequireIdiomCard. CanonicalLemma carries the headword for cache identity.
	IdiomHeadword     string   `json:"-"`
	IdiomMatchedForms []string `json:"-"`
	// RequireLearnedMeaningAgreement marks the learned-meaning agreement contract: one
	// occurrence of a mature word and LearnedMeaning, the Gloss the learner
	// learned for it, answered with whether the occurrence uses that meaning
	// (ADR 0134 §7). It is the one payload that sends a learned meaning.
	RequireLearnedMeaningAgreement bool   `json:"-"`
	LearnedMeaning                 string `json:"-"`
	// RequireSourceEvidenceLearnedMeaningAgreement marks the separate contract variant
	// of the learned-meaning agreement for a source-evidence language (ADR 0138 §4). It
	// also sends LearnedSenses and ContextSenses: the definitions of the
	// dictionary senses that the Learned meaning and the occurrence's Gloss
	// cite. No sense ID is sent. It takes the place of RequireLearnedMeaningAgreement, never joins it.
	RequireSourceEvidenceLearnedMeaningAgreement bool     `json:"-"`
	LearnedSenses                                []string `json:"-"`
	ContextSenses                                []string `json:"-"`
}

// ContextualGlossUnresolvedKind is the enumerated reason a contextual Gloss
// request has no resolved meaning. It is required when the Gloss is empty and
// empty when a Gloss is resolved.
type ContextualGlossUnresolvedKind string

const (
	ContextualGlossUnresolvedAmbiguous     ContextualGlossUnresolvedKind = "ambiguous"
	ContextualGlossUnresolvedLemmaMismatch ContextualGlossUnresolvedKind = "lemma_mismatch"
	// ContextualGlossUnresolvedLiteralUse is the idiom-card outcome that says
	// the sentence uses the idiom's words literally rather than as the idiom
	// (ADR 0114).
	ContextualGlossUnresolvedLiteralUse ContextualGlossUnresolvedKind = "literal_use"
)

type TranslationResponse struct {
	// ItemID is the stable translation item identity a contextual Gloss
	// response resolves back to. The transmitted payload carries a short
	// per-request handle instead, so the field is empty for responses that were
	// never transmitted under that contract. It is never part of the provider
	// wire format.
	ItemID                     string                        `json:"-"`
	Translation                string                        `json:"translation"`
	SentenceTranslation        string                        `json:"sentence_translation"`
	SentenceTranslationTargets []string                      `json:"sentence_translation_targets"`
	Gloss                      string                        `json:"gloss,omitempty"`
	EvidenceIDs                []string                      `json:"evidence_ids,omitempty"`
	ContextOnly                bool                          `json:"context_only,omitempty"`
	UnresolvedKind             ContextualGlossUnresolvedKind `json:"unresolved_kind,omitempty"`
	UnresolvedReason           string                        `json:"unresolved_reason,omitempty"`
	Warnings                   []string                      `json:"-"`
	// LearnedMeaningReason is a learned-meaning agreement answer: why the occurrence does or
	// does not have the learned meaning, one of the LearnedMeaningReason constants. It
	// is empty for every other contract.
	LearnedMeaningReason string `json:"-"`
}

// TranslationUsage is the bounded usage portion of a provider response. It
// is exposed for the operator validation harness; it is not part of cache
// identity or the persisted prepared-deck result.
type TranslationUsage struct {
	PromptTokens     int64 `json:"prompt_tokens"`
	CompletionTokens int64 `json:"completion_tokens"`
	TotalTokens      int64 `json:"total_tokens"`
}
type TranslationProvider interface {
	Name() string
	Version() string
	// Enabled reports whether Translate reaches an external service. A disabled
	// provider is an explicit value, so callers ask this rather than checking nil.
	Enabled() bool
	Translate(context.Context, TranslationRequest) (TranslationResponse, error)
}

// ExternalMetrics contains only aggregate, content-free measurements for one
// external enrichment operation. It is safe to roll up into job telemetry;
// candidate identity, requests, responses, and provider error messages are
// deliberately excluded.
type ExternalMetrics struct {
	CacheHits, CacheMisses                  int
	ProviderCalls, Attempts, Retries        int
	Cancellations                           int
	CacheLatency, ProviderLatency           time.Duration
	RateLimitErrors, Provider5xxErrors      int
	TimeoutErrors, CacheErrors, OtherErrors int
}

type EnrichmentConfig struct {
	ExternalEnabled, UserOptIn bool
	MaxAttempts                int
	RetryBaseDelay             time.Duration
}

// Config is retained as the concise constructor-facing name.
type (
	Config  = EnrichmentConfig
	Service struct {
		config      Config
		translation TranslationProvider
	}
)

// NewService builds the live external-provider policy boundary.
func NewService(config Config, translation TranslationProvider) *Service {
	if config.MaxAttempts < 1 {
		config.MaxAttempts = 1
	}
	if config.RetryBaseDelay <= 0 {
		config.RetryBaseDelay = 100 * time.Millisecond
	}
	return &Service{config: config, translation: translation}
}

// ExternalConfigured reports whether admin configuration, user consent, and a
// provider are all present. Callers use it to avoid enqueueing no-op work.
func (s *Service) ExternalConfigured() bool {
	return s.config.ExternalEnabled && s.config.UserOptIn && s.translation.Enabled()
}

// externalTranslationRequest builds the provider request from the candidate
// facts, keeping the sentence and target word only when context is available.
func externalTranslationRequest(c Candidate, sentence string) TranslationRequest {
	target := textmatch.CleanLexicalSurface(c.TargetWord)
	if target == "" {
		target = textmatch.CleanLexicalSurface(c.CanonicalLemma)
	}
	req := TranslationRequest{Language: c.Language, TargetLanguage: "en", CanonicalLemma: c.CanonicalLemma, UPOS: domain.UPOS(strings.ToUpper(string(c.UPOS))), CandidateSenses: CloneLexicalSenses(c.CandidateSenses)}
	if sentence != "" {
		req.TargetWord = target
	}
	req.ExampleSentence = sentence
	return req
}

// callTranslationWithRetry performs the bounded provider call and retries
// retryable failures under the configured backoff policy.
func (s *Service) callTranslationWithRetry(ctx context.Context, req TranslationRequest, metrics *ExternalMetrics) (TranslationResponse, error) {
	metrics.ProviderCalls++
	maxRetries, conversionErr := checked.UintFromInt(s.config.MaxAttempts - 1)
	if conversionErr != nil {
		return TranslationResponse{}, conversionErr
	}
	response, err := backoff.Retry(ctx, func() (TranslationResponse, error) {
		metrics.Attempts++
		if metrics.Attempts > 1 {
			metrics.Retries++
		}
		started := time.Now() //nolint:forbidigo // elapsed-time measurement; provider latency reads the monotonic clock.
		response, err := s.translation.Translate(ctx, req)
		metrics.ProviderLatency += time.Since(started)
		if err == nil {
			return response, nil
		}
		if ctx.Err() != nil {
			return response, ctx.Err()
		}
		var retryable interface{ Temporary() bool }
		if errors.As(err, &retryable) && !retryable.Temporary() {
			return response, backoff.Permanent(err)
		}
		return response, err
	},
		backoff.WithBackOff(&backoff.ExponentialBackOff{
			InitialInterval:     s.config.RetryBaseDelay,
			Multiplier:          2,
			RandomizationFactor: 0,
			MaxInterval:         time.Duration(1<<63 - 1),
		}),
		backoff.WithMaxTries(maxRetries+1),
		// Retry otherwise stops after 15 minutes; only the context and the
		// attempt budget bound it.
		backoff.WithMaxElapsedTime(0),
	)
	return response, retryOutcome(ctx, err)
}

// retryOutcome unwraps the *backoff.RetryError that Retry returns on every
// failure, so callers see the operation's own error: the context error once
// the context has ended, otherwise the last attempt's error.
func retryOutcome(ctx context.Context, err error) error {
	retryErr := backoff.AsRetryError(err)
	if retryErr == nil {
		return err
	}
	if !errors.Is(retryErr.Cause, backoff.ErrPermanent) && ctx.Err() != nil {
		return ctx.Err()
	}
	return retryErr.LastErr
}

var ErrInvalidProvider = errors.New("enrichment: provider name and version are required")

type TranslationClient interface {
	Translate(context.Context, TranslationRequest) (TranslationResponse, error)
}
type LLMProvider struct {
	name, version string
	client        TranslationClient
}

func NewLLMProvider(name, version string, client TranslationClient) (*LLMProvider, error) {
	if strings.TrimSpace(name) == "" || strings.TrimSpace(version) == "" || client == nil {
		return nil, ErrInvalidProvider
	}
	return &LLMProvider{name, version, client}, nil
}
func (p *LLMProvider) Name() string    { return p.name }
func (p *LLMProvider) Version() string { return p.version }
func (p *LLMProvider) Enabled() bool   { return true }
func (p *LLMProvider) Translate(ctx context.Context, r TranslationRequest) (TranslationResponse, error) {
	return p.client.Translate(ctx, r)
}
