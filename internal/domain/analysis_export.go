package domain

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
}

// AnalysisExportSentence is one sentence of the published analysis with its
// printed tokens in token order. Offsets are source offsets within the Reading
// unit.
type AnalysisExportSentence struct {
	UnitID      string
	Ordinal     int64
	Text        string
	StartOffset int64
	EndOffset   int64
	Tokens      []AnalysisExportToken
}

// AnalysisExportToken is one printed token. Head is the 0-based ordinal of the
// token's head within its sentence, a root being its own head.
// HeadUnprintedNode is the source ID of an unprinted syntax node the token
// depends on, empty otherwise.
type AnalysisExportToken struct {
	Ordinal           int64
	Surface           string
	RawLemma          string
	CanonicalLemma    string
	UPOS              string
	Morphology        map[string]string
	Dependency        string
	Head              int64
	HeadUnprintedNode string
	StartOffset       int64
	EndOffset         int64
	// CorrectedLemma is the learner's confirmed Lemma correction of this
	// occurrence in the published analysis, empty when there is none.
	CorrectedLemma string
	// Excluded is whether the learner excluded this occurrence.
	Excluded bool
}

// AnalysisExportSink receives a Book's published analysis: the header once,
// then each sentence in Reading unit, sentence and token order.
type AnalysisExportSink interface {
	Header(AnalysisExportHeader) error
	Sentence(AnalysisExportSentence) error
}
