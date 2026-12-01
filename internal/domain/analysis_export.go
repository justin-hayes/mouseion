package domain

import "errors"

// AnalysisExportHeader identifies a Book's published analysis for its CoNLL-U
// export: the analyzer, the Analysis pipeline identity and the syntax scheme.
type AnalysisExportHeader struct {
	Language             string
	AnalyzerName         string
	AnalyzerVersion      string
	ConfigIdentity       string
	NormalizationProfile string
	NormalizationVersion string
	// SyntaxState is ud, native_agdt or absent.
	SyntaxState string
	// NativeTagScheme names the tagset of the tokens' Native tags, empty when
	// the run records none.
	NativeTagScheme string
}

// AnalysisExportSentence is one sentence of the published analysis with its
// printed tokens in token order and its Multiword tokens. Offsets are source
// offsets within the readable unit.
type AnalysisExportSentence struct {
	UnitID      string
	Ordinal     int64
	Text        string
	StartOffset int64
	EndOffset   int64
	Tokens      []AnalysisExportToken
	// MultiwordTokens are the sentence's Multiword tokens in word order. Every
	// syntax state can carry them; a run from before they were stored has none.
	MultiwordTokens []AnalysisExportMultiwordToken
	// UnprintedNodes are the sentence's unprinted syntax nodes in source order;
	// only a native_agdt run has any.
	UnprintedNodes []AnalysisExportNode
	// NamedEntities are the sentence's typed name spans in word order; a run
	// whose language has no NER model has none.
	NamedEntities []AnalysisExportNamedEntity
}

// AnalysisExportNamedEntity is one Named entity of a sentence: the typed span
// of the words at 0-based ordinals FirstWord through LastWord, inclusive.
type AnalysisExportNamedEntity struct {
	FirstWord, LastWord int64
	Type                AnalysisExportNamedEntityType
}

// AnalysisExportNamedEntityType is a Named entity's type, the analysis's
// mapping of a model's labels onto ADR 0148's four types.
type AnalysisExportNamedEntityType string

// The four Named-entity types the analysis records (ADR 0148).
const (
	AnalysisExportNamedEntityPerson       AnalysisExportNamedEntityType = "person"
	AnalysisExportNamedEntityPlace        AnalysisExportNamedEntityType = "place"
	AnalysisExportNamedEntityOrganisation AnalysisExportNamedEntityType = "organisation"
	AnalysisExportNamedEntityOther        AnalysisExportNamedEntityType = "other"
)

// AnalysisExportMultiwordToken is one Multiword token of a sentence: the
// written form the analyzer expanded into the words at ordinals FirstWord
// through LastWord, which share its span.
type AnalysisExportMultiwordToken struct {
	FirstWord, LastWord    int64
	WrittenForm            string
	StartOffset, EndOffset int64
}

// AnalysisExportNode is one unprinted syntax node of a sentence. SourceID is
// its ID in the source sentence, where printed tokens and nodes share one
// numbering. HeadToken is the 0-based ordinal of the printed token it depends
// on, or nil; HeadNode is the SourceID of the node it depends on, or empty.
// With neither set the node is the root.
type AnalysisExportNode struct {
	SourceID   string
	Dependency string
	HeadToken  *int64
	HeadNode   string
}

// AnalysisExportToken is one printed token. Head is the 0-based ordinal of the
// token's head within its sentence, a root being its own head.
// HeadUnprintedNode is the source ID of an unprinted syntax node the token
// depends on, empty otherwise.
type AnalysisExportToken struct {
	Ordinal        int64
	Surface        string
	RawLemma       string
	CanonicalLemma string
	UPOS           string
	// NativeTag is the analyzer's language-specific part-of-speech tag,
	// verbatim, empty when it gave none.
	NativeTag         string
	Morphology        map[string]string
	Dependency        string
	Head              int64
	HeadUnprintedNode string
	// Headword and LexicalDiscriminator are set for an imported classical
	// analysis only.
	Headword             string
	LexicalDiscriminator string
	StartOffset          int64
	EndOffset            int64
	// CorrectedLemma is the learner's confirmed Lemma correction of this
	// occurrence in the published analysis, empty when there is none.
	CorrectedLemma string
	// Excluded is whether the learner excluded this occurrence.
	Excluded bool
}

// AnalysisExportSink receives a Book's published analysis: the header once,
// then each sentence in readable unit, sentence and token order.
type AnalysisExportSink interface {
	Header(AnalysisExportHeader) error
	Sentence(AnalysisExportSentence) error
}

// ErrAnalysisExportEmpty is returned, before the sink has seen anything, when
// the published analysis has no printed tokens to export.
var ErrAnalysisExportEmpty = errors.New("domain: published analysis has no tokens to export")
