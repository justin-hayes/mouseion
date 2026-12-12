package analyzer

import (
	"errors"
	"fmt"
	"log"
	"maps"
	"time"

	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// FromProto converts the normalized-corpus transport and persistence schema to
// project-owned analyzer types.
func FromProto(corpus *mouseionv1.NormalizedCorpus) (Result, error) {
	if corpus == nil {
		return Result{}, errors.New("convert normalized corpus: nil corpus")
	}

	result := Result{SchemaVersion: corpus.GetSchemaVersion(), Language: corpus.GetLanguage(), NativeTagScheme: corpus.GetNativeTagScheme()}
	if analysis := corpus.GetAnalysis(); analysis != nil {
		analyzedAt, err := parseTime(analysis.GetAnalyzedAt())
		if err != nil {
			return Result{}, fmt.Errorf("convert normalized corpus analysis time: %w", err)
		}
		result.Analysis = AnalysisProvenance{
			RunID:             analysis.GetRunId(),
			AnalyzedAt:        analyzedAt,
			AnalyzerName:      analysis.GetAnalyzerName(),
			AnalyzerVersion:   analysis.GetAnalyzerVersion(),
			NamedEntityLabels: append([]string(nil), analysis.GetNamedEntityLabels()...),
		}
	}
	if profile := corpus.GetNormalizationProfile(); profile != nil {
		result.NormalizationProfile = NormalizationProfile{Name: profile.GetName(), Version: profile.GetVersion()}
	}
	for _, document := range corpus.GetSourceDocuments() {
		result.SourceDocuments = append(result.SourceDocuments, SourceDocumentMetadata{
			ID:               document.GetId(),
			SourceIdentifier: document.GetSourceIdentifier(),
			Title:            document.GetTitle(),
		})
	}
	var unknownUPOS []string
	seenUnknownUPOS := make(map[string]bool)
	reportUnknownUPOS := func(tag string) {
		if seenUnknownUPOS[tag] {
			return
		}
		seenUnknownUPOS[tag] = true
		unknownUPOS = append(unknownUPOS, tag)
	}
	for _, sentence := range corpus.GetSentences() {
		converted := sentenceFromProto(sentence, reportUnknownUPOS)
		if canonicalization.NormalizeLanguage(result.Language) == "de" {
			normalizeRecoveredParticles(converted.Tokens)
		}
		result.Sentences = append(result.Sentences, converted)
	}
	for _, tag := range unknownUPOS {
		log.Printf("mouseion: analyzer kept out-of-set UPOS tag=%q source=normalized-corpus", tag)
	}
	return result, nil
}

// sentenceFromProto converts one sentence and everything it holds, copying
// every ordinal rather than aliasing the proto message. reportUnknownUPOS is
// called with each POS tag the domain vocabulary does not recognise; the token
// still keeps that tag verbatim.
func sentenceFromProto(sentence *mouseionv1.Sentence, reportUnknownUPOS func(string)) Sentence {
	converted := Sentence{Text: sentence.GetText(), Location: locationFromProto(sentence.GetLocation())}
	for _, token := range sentence.GetTokens() {
		upos, known := domain.ParseUPOS(token.GetPos())
		if !known {
			reportUnknownUPOS(token.GetPos())
		}
		converted.Tokens = append(converted.Tokens, Token{
			Surface:        token.GetSurface(),
			RawLemma:       token.GetRawLemma(),
			CanonicalLemma: token.GetCanonicalLemma(),
			UPOS:           string(upos),
			Dependency:     token.GetDependency(),
			Head:           token.GetHead(),
			Morphology:     cloneMap(token.GetMorphology()),
			Location:       locationFromProto(token.GetLocation()),

			NativeTag:         token.GetNativeTag(),
			HeadUnprintedNode: token.GetHeadUnprintedNode(),
		})
	}
	for _, node := range sentence.GetUnprintedNodes() {
		converted.UnprintedNodes = append(converted.UnprintedNodes, UnprintedSyntaxNode{
			SourceID:          node.GetSourceId(),
			Dependency:        node.GetDependency(),
			HeadTokenOrdinal:  headOrdinalFromProto(node),
			HeadUnprintedNode: node.GetHeadUnprintedNode(),
		})
	}
	for _, multiword := range sentence.GetMultiwordTokens() {
		converted.MultiwordTokens = append(converted.MultiwordTokens, MultiwordToken{
			FirstWord:   multiword.GetFirstWordOrdinal(),
			LastWord:    multiword.GetLastWordOrdinal(),
			WrittenForm: multiword.GetWrittenForm(),
			Location:    locationFromProto(multiword.GetLocation()),
		})
	}
	for _, entity := range sentence.GetNamedEntities() {
		converted.Entities = append(converted.Entities, namedEntityFromProto(entity))
	}
	return converted
}

// normalizeRecoveredParticles gives every consumer the same view of a
// separable particle the NLP producer recovered from an advmod dependent. The
// producer keeps the analyzer's advmod relation so its precision measurement
// can count the recovery; here the particle becomes compound:prt, exactly like
// a particle the analyzer tagged itself, so selection, lemma review, and card
// bolding treat it as a component of the verb's full lemma.
func normalizeRecoveredParticles(tokens []Token) {
	withDependents := dependentOrdinals(tokens)
	for index := range tokens {
		if tokens[index].Dependency == "advmod" && isSeparableParticle(tokens, index, withDependents) {
			tokens[index].Dependency = "compound:prt"
		}
	}
}

func parseTime(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, value)
}

func locationFromProto(location *mouseionv1.SourceLocation) SourceLocation {
	if location == nil {
		return SourceLocation{}
	}
	return SourceLocation{
		SourceDocumentID: location.GetSourceDocumentId(),
		Chapter:          location.GetChapter(),
		Section:          location.GetSection(),
		StartOffset:      location.GetStartOffset(),
		EndOffset:        location.GetEndOffset(),
	}
}

func cloneMap(values map[string]string) map[string]string {
	if values == nil {
		return nil
	}
	clone := make(map[string]string, len(values))
	maps.Copy(clone, values)
	return clone
}

// namedEntityFromProto copies one Named entity so the result never aliases the
// proto message.
func namedEntityFromProto(entity *mouseionv1.NamedEntity) NamedEntity {
	return NamedEntity{
		FirstWord: entity.GetFirstWordOrdinal(),
		LastWord:  entity.GetLastWordOrdinal(),
		Type:      entity.GetType(),
	}
}

// headOrdinalFromProto copies the optional printed-head ordinal so the result
// never aliases the proto message.
func headOrdinalFromProto(node *mouseionv1.UnprintedSyntaxNode) *uint32 {
	if node.HeadTokenOrdinal == nil {
		return nil
	}
	ordinal := node.GetHeadTokenOrdinal()
	return &ordinal
}
