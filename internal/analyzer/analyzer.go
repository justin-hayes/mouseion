// Package analyzer defines the project-owned boundary for batch linguistic
// analysis of source documents.
package analyzer

import (
	"context"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// Analyzer performs one coarse-grained analysis operation for an entire
// source document. Implementations may call an external service, but must not
// expose backend-specific or transport-specific types through this interface.
type Analyzer interface {
	Analyze(context.Context, AnalyzeRequest) (Result, error)
}

// AnalyzeRequest describes a complete source document to analyze.
type AnalyzeRequest struct {
	Language string
	Document SourceDocument
}

// SourceDocument identifies a document and contains all text analyzed in one
// batch. ID is stable within the resulting corpus.
type SourceDocument struct {
	ID               string
	SourceIdentifier string
	Title            string
	Text             string
}

// Result is a normalized, transport-independent corpus produced by an
// Analyzer. Tokens carry the complete vocabulary identity required downstream:
// Language (on Result), CanonicalLemma, and UPOS.
type Result struct {
	SchemaVersion        string
	Language             string
	Sentences            []Sentence
	SourceDocuments      []SourceDocumentMetadata
	Analysis             AnalysisProvenance
	NormalizationProfile NormalizationProfile
	// NativeTagScheme names the Native tagset the analyzer gave this corpus's
	// tokens, verbatim (for example stts). It is empty when the corpus carries
	// no Native tag.
	NativeTagScheme string
}

// Sentence is a source-ordered sentence and its source-ordered tokens.
type Sentence struct {
	Text     string
	Tokens   []Token
	Location SourceLocation
	// Citations lists every cited source section the sentence touches, in
	// citation order. It is empty for an analysis that carries no citation
	// evidence (every modern-language run).
	Citations []string
	// UnprintedNodes are the syntax nodes the source parse carries but the text
	// does not print (AGDT ellipsis nodes). Only a native-AGDT imported analysis
	// has any; they have no form, lemma, morphology or occurrence.
	UnprintedNodes []UnprintedSyntaxNode
	// MultiwordTokens are the written tokens the analyzer expanded into several
	// words (German zum, Italian dirglielo). The words are ordinary entries of
	// Tokens; a Multiword token is not a vocabulary occurrence.
	MultiwordTokens []MultiwordToken
	// Entities are the sentence's typed name spans the analyzer recognized
	// (ADR 0148). Only a run whose language has an NER model carries any. The
	// words are ordinary entries of Tokens; an entity is not a vocabulary
	// occurrence, though a person entity's words are not vocabulary evidence.
	Entities []NamedEntity
}

// The four Named-entity types the analysis reports (ADR 0148). They are the
// mapping targets of each model's own labels, which AnalysisProvenance records.
const (
	NamedEntityPerson       = "person"
	NamedEntityPlace        = "place"
	NamedEntityOrganisation = "organisation"
	NamedEntityOther        = "other"
)

// NamedEntity is one typed span of a sentence's words: the words at ordinals
// FirstWord through LastWord (inclusive). Type is one of the four
// NamedEntityPerson, NamedEntityPlace, NamedEntityOrganisation or
// NamedEntityOther constants.
type NamedEntity struct {
	FirstWord uint32
	LastWord  uint32
	Type      string
}

// MultiwordToken is one written token that expands to the words at ordinals
// FirstWord through LastWord (inclusive) of its sentence's Tokens. WrittenForm
// is the token as written and Location is its span.
type MultiwordToken struct {
	FirstWord   uint32
	LastWord    uint32
	WrittenForm string
	Location    SourceLocation
}

// UnprintedSyntaxNode is one node of a sentence's source parse that has no
// printed token. SourceID is the node's id within the source sentence and
// Dependency is its relation verbatim. At most one of HeadTokenOrdinal and
// HeadUnprintedNode is set; neither means the node is the root.
type UnprintedSyntaxNode struct {
	SourceID          string
	Dependency        string
	HeadTokenOrdinal  *uint32
	HeadUnprintedNode string
}

// Token is one analyzed token. Surface removes surrounding Unicode punctuation
// and symbols while sentence text and offsets preserve the source; RawLemma
// preserves backend output. CanonicalLemma is derived using
// Result.NormalizationProfile. UPOS contains a coarse Universal Dependencies
// part-of-speech tag. Dependency is read according to the run's syntax state: a
// Universal Dependencies relation for a ud run, the source's own relation for a
// native_agdt run. Head is the 0-based ordinal of the token's head within its
// sentence; a root is its own head. When HeadUnprintedNode is set the head is an
// unprinted syntax node of the sentence, Head is the token's own ordinal and
// HeadUnprintedNode is that node's source id.
//
// Headword, LexicalDiscriminator and SearchKey are set only by imported
// classical analyses: Headword is the learner-facing citation form (the trimmed
// lemma with the source homograph number removed), LexicalDiscriminator is the
// scheme-qualified discriminator (for example morpheus:2), and SearchKey is the
// language profile's key for the surface form, used so a dedicated-profile
// language's form search never relies on SQL case folding. All are empty for
// every modern-language token.
//
// NativeTag is the analyzer's language-specific part-of-speech tag, preserved
// verbatim. It is empty when the run has no Native tag scheme. It is never part
// of vocabulary identity.
type Token struct {
	Surface              string            `json:"Surface"`
	RawLemma             string            `json:"RawLemma"`
	CanonicalLemma       string            `json:"CanonicalLemma"`
	UPOS                 domain.UPOS       `json:"UPOS"`
	Dependency           string            `json:"Dependency"`
	Head                 uint32            `json:"Head"`
	Morphology           map[string]string `json:"Morphology"`
	Location             SourceLocation    `json:"Location"`
	Headword             string            `json:"Headword,omitempty"`
	LexicalDiscriminator string            `json:"LexicalDiscriminator,omitempty"`
	SearchKey            string            `json:"SearchKey,omitempty"`
	NativeTag            string            `json:"NativeTag,omitempty"`
	HeadUnprintedNode    string            `json:"HeadUnprintedNode,omitempty"`
}

// TokenDependency returns the dependency of the token at ordinal, or the empty
// string when ordinal names no token of the sentence.
func (s Sentence) TokenDependency(ordinal int64) string {
	if ordinal < 0 || ordinal >= int64(len(s.Tokens)) {
		return ""
	}
	return s.Tokens[ordinal].Dependency
}

// isSeparableParticle reports whether tokens[index] is a component of its head
// verb's full canonical lemma rather than its own word. A compound:prt
// dependent always is. An advmod dependent is too when the NLP producer
// recovered a separable verb whose particle Stanza tagged as an adverb: it
// follows its head verb, has no dependents of its own, and the head verb's
// canonical lemma begins with the particle's surface. A true adverb of the base
// verb (for example fern meaning "far") leaves the verb's lemma unchanged and
// therefore stays eligible. withDependents holds the ordinals some token points
// at, so callers scanning a sentence compute it once.
func isSeparableParticle(tokens []Token, index int, withDependents map[int]bool) bool {
	if index < 0 || index >= len(tokens) {
		return false
	}
	token := tokens[index]
	if token.Dependency == "compound:prt" {
		return true
	}
	if token.Dependency != "advmod" || token.UPOS != domain.UPOSAdverb {
		return false
	}
	headIndex := int(token.Head)
	if headIndex == index || headIndex < 0 || headIndex >= len(tokens) {
		return false
	}
	// The producer only recovers a particle after its verb and without
	// dependents of its own; mirror those conditions here.
	if headIndex >= index || withDependents[index] {
		return false
	}
	head := tokens[headIndex]
	if head.UPOS != domain.UPOSVerb {
		return false
	}
	particle := strings.ToLower(strings.TrimSpace(token.Surface))
	lemma := strings.ToLower(strings.TrimSpace(head.CanonicalLemma))
	return particle != "" && lemma != particle && strings.HasPrefix(lemma, particle)
}

// dependentOrdinals returns the ordinals that some token in the sentence points
// at as its head.
func dependentOrdinals(tokens []Token) map[int]bool {
	withDependents := make(map[int]bool, len(tokens))
	for _, token := range tokens {
		withDependents[int(token.Head)] = true
	}
	return withDependents
}

// SourceDocumentMetadata describes a source referenced by SourceLocation.
type SourceDocumentMetadata struct {
	ID               string
	SourceIdentifier string
	Title            string
}

// AnalysisProvenance records which backend produced a result.
type AnalysisProvenance struct {
	RunID           string
	AnalyzedAt      time.Time
	AnalyzerName    string
	AnalyzerVersion string
	// NamedEntityLabels are the model's full original label set, verbatim and
	// sorted, not only the labels it emitted for the corpus. They are the
	// model's own vocabulary the four NamedEntity types were mapped from, and
	// are empty for a run with no Named-entity model.
	NamedEntityLabels []string
}

// NormalizationProfile identifies the deterministic canonicalization rules
// used to derive Token.CanonicalLemma from Token.RawLemma.
type NormalizationProfile struct {
	Name    string
	Version string
}

// SourceLocation is a reproducible half-open span [StartOffset, EndOffset) in
// Unicode code points within a source document's extracted text.
type SourceLocation struct {
	SourceDocumentID string `json:"SourceDocumentID"`
	Chapter          string `json:"Chapter"`
	Section          string `json:"Section"`
	StartOffset      uint64 `json:"StartOffset"`
	EndOffset        uint64 `json:"EndOffset"`
}
