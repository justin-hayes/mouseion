package analyzer

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"golang.org/x/sync/singleflight"
)

// CapabilityProvider reports the analysis languages currently exposed by the
// NLP service.
type CapabilityProvider interface {
	GetCapabilities(context.Context) (Capabilities, error)
}

type LanguageCapability struct {
	Language          string
	DisplayName       string
	ModelVersion      string
	SupportedFeatures []string
	Ready             bool
	// NormalizationProfile and NormalizationVersion are the language's part of
	// the Analysis pipeline identity (ADR 0107). They are empty when the
	// service does not report them.
	NormalizationProfile string
	NormalizationVersion string
	// NativeTagScheme is the language's declared Native tagset (for example
	// stts). It is empty when the service does not report one.
	NativeTagScheme string
}

const (
	FeatureDepparse = "depparse"
	FeatureNER      = "ner"
)

func (c LanguageCapability) Supports(feature string) bool {
	return slices.Contains(c.SupportedFeatures, feature)
}

type Capabilities struct {
	Languages []LanguageCapability
	Degraded  bool
}

func (c Capabilities) SupportsLanguage(language, feature string) bool {
	normalizedLanguage := canonicalization.NormalizeLanguage(language)
	for _, capability := range c.Languages {
		if canonicalization.NormalizeLanguage(capability.Language) == normalizedLanguage && capability.Supports(feature) {
			return true
		}
	}
	return false
}

// Language returns the reported capability for a language, matching codes as
// SupportsLanguage does.
func (c Capabilities) Language(language string) (LanguageCapability, bool) {
	normalizedLanguage := canonicalization.NormalizeLanguage(language)
	for _, capability := range c.Languages {
		if canonicalization.NormalizeLanguage(capability.Language) == normalizedLanguage {
			return capability, true
		}
	}
	return LanguageCapability{}, false
}

// ReadyLanguages lists the languages the service reports ready for dependency
// parsing: the same languages SupportsLanguage(language, FeatureDepparse)
// accepts.
func (c Capabilities) ReadyLanguages() []string {
	ready := make([]string, 0, len(c.Languages))
	for _, language := range c.Languages {
		if language.Supports(FeatureDepparse) {
			ready = append(ready, language.Language)
		}
	}
	return ready
}

// CachedCapabilityProvider bounds capability RPC traffic and returns the last
// successful response as degraded data during temporary NLP outages.
type CachedCapabilityProvider struct {
	provider CapabilityProvider
	ttl      time.Duration
	now      func() time.Time
	lookup   singleflight.Group

	mu      sync.Mutex
	value   Capabilities
	fetched time.Time
}

func NewCachedCapabilityProvider(provider CapabilityProvider, ttl time.Duration, now func() time.Time) *CachedCapabilityProvider {
	return &CachedCapabilityProvider{provider: provider, ttl: ttl, now: now}
}

func (c *CachedCapabilityProvider) GetCapabilities(ctx context.Context) (Capabilities, error) {
	c.mu.Lock()
	now := c.now()
	if c.cacheFresh(now) {
		value := cloneCapabilities(c.value)
		c.mu.Unlock()
		return value, nil
	}
	c.mu.Unlock()

	resultCh := c.lookup.DoChan("capabilities", func() (any, error) {
		c.mu.Lock()
		now := c.now()
		if c.cacheFresh(now) {
			value := cloneCapabilities(c.value)
			c.mu.Unlock()
			return value, nil
		}
		c.mu.Unlock()

		// Keep a shared refresh alive for other waiters, but retain the elected caller's deadline.
		lookupContext := context.WithoutCancel(ctx)
		if deadline, ok := ctx.Deadline(); ok {
			var cancel context.CancelFunc
			lookupContext, cancel = context.WithDeadline(lookupContext, deadline)
			defer cancel()
		}
		value, err := c.provider.GetCapabilities(lookupContext)
		if err == nil {
			value.Degraded = false
			c.mu.Lock()
			c.value = cloneCapabilities(value)
			c.fetched = now
			result := cloneCapabilities(value)
			c.mu.Unlock()
			return result, nil
		}
		c.mu.Lock()
		defer c.mu.Unlock()
		if !c.fetched.IsZero() {
			value = cloneCapabilities(c.value)
			value.Degraded = true
			return value, nil
		}
		return Capabilities{}, err
	})
	select {
	case result := <-resultCh:
		if result.Err != nil {
			return Capabilities{}, result.Err
		}
		value, ok := result.Val.(Capabilities)
		if !ok {
			return Capabilities{}, fmt.Errorf("capability refresh returned %T, want analyzer.Capabilities", result.Val)
		}
		return cloneCapabilities(value), nil
	case <-ctx.Done():
		return Capabilities{}, ctx.Err()
	}
}

func (c *CachedCapabilityProvider) cacheFresh(now time.Time) bool {
	return !c.fetched.IsZero() && now.Sub(c.fetched) < c.ttl
}

func cloneCapabilities(value Capabilities) Capabilities {
	result := Capabilities{Degraded: value.Degraded, Languages: make([]LanguageCapability, len(value.Languages))}
	copy(result.Languages, value.Languages)
	for i := range result.Languages {
		result.Languages[i].SupportedFeatures = append([]string(nil), value.Languages[i].SupportedFeatures...)
	}
	return result
}
