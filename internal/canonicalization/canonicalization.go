// Package canonicalization derives stable, language-specific vocabulary
// identities from raw analyzer lemmas.
package canonicalization

import (
	"errors"
	"fmt"
	"strings"
	"sync"
)

// Profile is a pure, deterministic set of lemma normalization rules.
// Name and Version are persisted with the canonical lemma. Selecting a newer
// active profile affects new items only; migration of stored items is explicit.
type Profile interface {
	Name() string
	Version() string
	Language() string
	Canonical(lemma string) string
}

// NormalizedLemma keeps the analyzer lemma intact and records exactly which
// rules derived its canonical value. Persist these fields together.
type NormalizedLemma struct {
	RawLemma       string
	CanonicalLemma string
	ProfileName    string
	ProfileVersion string
}

var (
	ErrUnsupportedLanguage = errors.New("canonicalization: unsupported language")
	ErrProfileNotFound     = errors.New("canonicalization: profile not found")
	ErrDuplicateProfile    = errors.New("canonicalization: duplicate profile")
)

type profileKey struct{ language, version string }

// Registry stores immutable profiles and active versions. It is concurrency-safe.
type Registry struct {
	mu       sync.RWMutex
	profiles map[profileKey]Profile
	active   map[string]string
	fallback Profile
}

func NewRegistry() *Registry {
	return &Registry{profiles: make(map[profileKey]Profile), active: make(map[string]string), fallback: LanguageNeutral()}
}

// Register adds a profile. If active, future normalization uses this version;
// older versions remain addressable through Lookup for reproducibility.
func (r *Registry) Register(profile Profile, active bool) error {
	if profile == nil || strings.TrimSpace(profile.Name()) == "" || strings.TrimSpace(profile.Version()) == "" {
		return errors.New("canonicalization: profile name and version are required")
	}
	language := normalizeLanguage(profile.Language())
	if language == "" {
		return errors.New("canonicalization: profile language is required")
	}
	key := profileKey{language, profile.Version()}
	r.mu.Lock()
	defer r.mu.Unlock()
	if _, exists := r.profiles[key]; exists {
		return fmt.Errorf("%w: %s version %s", ErrDuplicateProfile, language, profile.Version())
	}
	r.profiles[key] = profile
	if active {
		r.active[language] = profile.Version()
	}
	return nil
}

// dedicatedProfileLanguages require a profile of their own. The registry never
// substitutes the language-neutral fallback for them: resolution returns either
// the registered dedicated profile or an error.
var dedicatedProfileLanguages = map[string]struct{}{ancientGreekLanguage: {}, latinLanguage: {}}

// DedicatedProfileLanguage reports whether language requires a dedicated
// normalization profile and therefore never uses the language-neutral fallback.
// A caller with its own fallback branch must report such a language as
// unsupported instead of normalizing it with the fallback.
func DedicatedProfileLanguage(language string) bool {
	_, ok := dedicatedProfileLanguages[normalizeLanguage(language)]
	return ok
}

// For returns the active profile. Locales first use an exact registration and
// then fall back to their base language (for example, de-DE to de).
func (r *Registry) For(language string) (Profile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, candidate := range languageCandidates(language) {
		if version, ok := r.active[candidate]; ok {
			return r.profiles[profileKey{candidate, version}], nil
		}
	}
	if DedicatedProfileLanguage(language) {
		return nil, fmt.Errorf("%w: %s", ErrUnsupportedLanguage, language)
	}
	if language != "" && r.fallback != nil {
		return r.fallback, nil
	}
	return nil, fmt.Errorf("%w: %s", ErrUnsupportedLanguage, language)
}

// Lookup returns a specifically versioned profile.
func (r *Registry) Lookup(language, version string) (Profile, error) {
	r.mu.RLock()
	defer r.mu.RUnlock()
	for _, candidate := range languageCandidates(language) {
		if profile, ok := r.profiles[profileKey{candidate, version}]; ok {
			return profile, nil
		}
	}
	if DedicatedProfileLanguage(language) {
		return nil, fmt.Errorf("%w: %s version %s", ErrProfileNotFound, language, version)
	}
	if language != "" && r.fallback != nil && r.fallback.Version() == version {
		return r.fallback, nil
	}
	return nil, fmt.Errorf("%w: %s version %s", ErrProfileNotFound, language, version)
}

// registerModernGreekHistoricalVersions adds every preserved Modern Greek
// version. The list is fixed, so a rejected or duplicate registration is a
// programming error rather than a condition callers can handle.
func registerModernGreekHistoricalVersions(r *Registry) {
	for _, version := range modernGreekHistoricalVersions {
		if err := r.Register(ModernGreekProfile{version: version}, false); err != nil {
			panic(err)
		}
	}
}

var defaultRegistry = func() *Registry {
	r := NewRegistry()
	if err := r.Register(GermanPost1996Profile{version: "2"}, false); err != nil {
		panic(err)
	}
	if err := r.Register(GermanPost1996Profile{version: "3"}, false); err != nil {
		panic(err)
	}
	if err := r.Register(GermanPost1996Profile{version: "4"}, false); err != nil {
		panic(err)
	}
	if err := r.Register(GermanPost1996Profile{version: "5"}, false); err != nil {
		panic(err)
	}
	registerModernGreekHistoricalVersions(r)
	if err := r.Register(ModernGreek(), true); err != nil {
		panic(err)
	}
	if err := r.Register(AncientGreek(), true); err != nil {
		panic(err)
	}
	if err := r.Register(Latin(), true); err != nil {
		panic(err)
	}
	for _, version := range frenchHistoricalVersions {
		if err := r.Register(FrenchProfile{version: version}, false); err != nil {
			panic(err)
		}
	}
	if err := r.Register(French(), true); err != nil {
		panic(err)
	}
	if err := r.Register(italianLegacyProfile{}, false); err != nil {
		panic(err)
	}
	for _, version := range italianHistoricalVersions {
		if err := r.Register(ItalianProfile{version: version}, false); err != nil {
			panic(err)
		}
	}
	if err := r.Register(Italian(), true); err != nil {
		panic(err)
	}
	if err := r.Register(GermanPost1996(), true); err != nil {
		panic(err)
	}
	return r
}()

func For(language string) (Profile, error) { return defaultRegistry.For(language) }
func Lookup(language, version string) (Profile, error) {
	return defaultRegistry.Lookup(language, version)
}

// Normalize derives a canonical lemma using the active language profile while
// preserving the raw analyzer value and applied profile metadata.
func Normalize(language, rawLemma string) (NormalizedLemma, error) {
	profile, err := For(language)
	if err != nil {
		return NormalizedLemma{}, err
	}
	return NormalizeWith(profile, rawLemma), nil
}

// NormalizeWith applies an explicitly selected profile. It is useful for
// reproducible imports and explicit re-normalization migrations.
func NormalizeWith(profile Profile, rawLemma string) NormalizedLemma {
	return NormalizedLemma{
		RawLemma:       rawLemma,
		CanonicalLemma: profile.Canonical(rawLemma),
		ProfileName:    profile.Name(),
		ProfileVersion: profile.Version(),
	}
}

// Lemma applies the baseline language-neutral normalization. It remains for
// backward compatibility; language-aware callers should select a Profile.
func Lemma(value string) string { return strings.ToLower(strings.TrimSpace(value)) }

// NormalizeLanguage returns the canonical comparison form for a language tag.
// It preserves a locale's base language relationship while normalizing case
// and separator spelling for owner preferences and service capabilities.
func NormalizeLanguage(language string) string {
	return normalizeLanguage(language)
}

func normalizeLanguage(language string) string {
	language = strings.ToLower(strings.ReplaceAll(strings.TrimSpace(language), "_", "-"))
	if base, _, found := strings.Cut(language, "-"); found {
		return base
	}
	return language
}

func languageCandidates(language string) []string {
	language = normalizeLanguage(language)
	if language == "" {
		return nil
	}
	if base, _, found := strings.Cut(language, "-"); found {
		return []string{language, base}
	}
	return []string{language}
}
