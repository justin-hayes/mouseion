package persistence

import (
	"context"
	"errors"
	"fmt"
	"strings"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/selection"
)

// lookupOccurrence is the analyzer's facts about the occurrence a Lookup
// resolved to, in the unit at the token's offsets, with the learner's decision on
// it: a corrected lemma or an exclusion.
type lookupOccurrence struct {
	Unit                                                                                       string
	TokenStart, TokenEnd                                                                       int64
	Language, CanonicalLemma, UPOS, Dependency, LexicalDiscriminator, Headword, CorrectedLemma string
	Excluded                                                                                   bool
}

// lookupIdentity is the effective vocabulary identity of a resolved Lookup's
// occurrence, applied as the Book's word list applies it: a confirmed correction
// moves it to the corrected identity, and an excluded occurrence, one that counts
// as no word (a proper noun, a particle, a function word) or one on a speaker
// label of the snapshot's recorded structure has none, so it is nil.
func lookupIdentity(structure domain.SnapshotStructure, o lookupOccurrence) *domain.LookupIdentity {
	if structure.OverlapsSpeakerLabel(o.Unit, uint64Offset(o.TokenStart), uint64Offset(o.TokenEnd)) {
		return nil
	}
	var decision *selection.OccurrenceDecision
	switch {
	case o.Excluded:
		decision = &selection.OccurrenceDecision{Excluded: true}
	case o.CorrectedLemma != "":
		decision = &selection.OccurrenceDecision{Lemma: o.CorrectedLemma}
	}
	identity, counts := selection.Effective(selection.DefaultConfig(""), o.Language,
		selection.OccurrenceFact{Lemma: o.CanonicalLemma, UPOS: o.UPOS, Dependency: o.Dependency, LexicalDiscriminator: o.LexicalDiscriminator}, decision)
	if !counts {
		return nil
	}
	found := &domain.LookupIdentity{Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, UPOS: identity.UPOS, LexicalDiscriminator: identity.LexicalDiscriminator}
	if strings.TrimSpace(identity.CanonicalLemma) == strings.TrimSpace(o.CanonicalLemma) {
		found.Headword = o.Headword // the citation form belongs to the analyzer's lemma, not a corrected one
	}
	return found
}

// uint64Offset is a stored offset as the structure reads it; a negative one
// (which is never stored) is an empty span, which overlaps no label.
func uint64Offset(offset int64) uint64 {
	if offset < 0 {
		return 0
	}
	return uint64(offset)
}

// bookLookupStructure is the recorded source structure of the Book's current
// analysis, which says which tokens are speaker labels. A Book with no analysis
// or a snapshot that recorded none has no labels.
func bookLookupStructure(ctx context.Context, db sqlcgen.DBTX, owner, bookID string) (domain.SnapshotStructure, error) {
	current, hasAnalysis, err := currentAnalysisForLookups(ctx, sqlcgen.New(db), owner, bookID)
	if err != nil || !hasAnalysis {
		return domain.SnapshotStructure{}, err
	}
	structure, err := LoadSnapshotStructure(ctx, db, owner, current.SourceMaterialID, current.SnapshotID)
	if errors.Is(err, domain.ErrExtractedUnitsUnavailable) {
		return domain.SnapshotStructure{}, nil
	}
	if err != nil {
		return domain.SnapshotStructure{}, fmt.Errorf("load the structure of Book %s for its Lookups: %w", bookID, err)
	}
	return structure, nil
}
