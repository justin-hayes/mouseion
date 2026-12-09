package study

import (
	"context"
	"log"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// modernCandidateSenses are the dictionary senses a modern-language word's
// contextual Gloss request carries (ADR 0173). They come from the same shared
// lookup the Study Forms line uses, with the same inputs, and are the entry's
// candidate senses in dictionary order across every entry returned, capped at
// enrichment.DefaultMaxCandidateSenses.
//
// A word is never held on this account: no dictionary, no entry or a failed
// lookup sends the request without senses, and a failure is logged, not
// returned.
func (w *MaterialWorker) modernCandidateSenses(ctx context.Context, material domain.StudyMaterial, evidence sentenceChoice) []enrichment.LexicalSense {
	if w.Dictionary == nil {
		return nil
	}
	entry, found, err := w.Dictionary.Lookup(ctx, enrichment.LexicalLookupRequest{
		Language: material.Language, CanonicalLemma: material.CanonicalLemma, UPOS: material.UPOS,
		TargetWord: evidence.target, RepresentativeSentence: evidence.sentence,
	})
	if err != nil {
		log.Printf("mouseion: look up Study dictionary senses: %v", err)
		return nil
	}
	if !found {
		return nil
	}
	return boundedSenses(entry.CandidateSenses)
}
