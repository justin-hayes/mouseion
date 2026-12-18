package persistence

import (
	"context"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// SourceStructureUpdateOffer is one Book's durable update-available structure
// check for a target contract and convention set, while its source still holds
// the checked revision and snapshot.
type SourceStructureUpdateOffer struct {
	SourceMaterialID      string
	ContentRevisionID     string
	SnapshotID            string
	TargetContractVersion int
	ConventionSet         string
	ResultIdentity        string
}

// SourceStructureDecisionCount is the number of confirmed corrections and
// exclusions on a Book's published analysis, which a changed structure does not
// carry over.
type SourceStructureDecisionCount struct {
	SourceMaterialID     string
	LemmaCorrections     int
	OccurrenceExclusions int
}

// SourceStructureAdoptionSource is the exact source evidence a structure
// confirmation reads before it re-extracts the retained bytes: the current
// revision and snapshot identity plus the retained content.
type SourceStructureAdoptionSource struct {
	Source            domain.SourceMaterial
	BookID            string
	ContentRevisionID string
	SnapshotID        string
	RetainedData      []byte
}

// SourceStructureUpdateOffers lists the Books whose current evidence has a
// successful update-available structure check for the target contract and
// convention set (ADR 0103). A check is an offer only while the source still
// holds the revision and snapshot it was checked against.
func (s *PostgresStore) SourceStructureUpdateOffers(ctx context.Context, owner string, sourceIDs []string, targetContractVersion int, conventionSet string) ([]SourceStructureUpdateOffer, error) {
	rows, err := s.queries().SourceStructureUpdateOffers(ctx, sqlcgen.SourceStructureUpdateOffersParams{
		OwnerID: owner, SourceIds: sourceIDs,
		TargetContractVersion: targetContractVersion, ConventionSet: conventionSet,
	})
	if err != nil {
		return nil, fmt.Errorf("load source structure update offers: %w", err)
	}
	offers := make([]SourceStructureUpdateOffer, len(rows))
	for i, row := range rows {
		offers[i] = SourceStructureUpdateOffer{
			SourceMaterialID: row.SourceMaterialID, ContentRevisionID: row.ContentRevisionID,
			SnapshotID: row.SnapshotID, TargetContractVersion: row.TargetContractVersion,
			ConventionSet: row.StructureConventionSet, ResultIdentity: row.ResultIdentity,
		}
	}
	return offers, nil
}

// SourceStructureDecisionCounts returns the confirmed corrections and
// exclusions on each Book's published analysis, by source ID.
func (s *PostgresStore) SourceStructureDecisionCounts(ctx context.Context, owner string, sourceIDs []string) ([]SourceStructureDecisionCount, error) {
	rows, err := s.queries().SourceStructureDecisionCounts(ctx, sqlcgen.SourceStructureDecisionCountsParams{OwnerID: owner, SourceIds: sourceIDs})
	if err != nil {
		return nil, fmt.Errorf("load source structure decision counts: %w", err)
	}
	counts := make([]SourceStructureDecisionCount, len(rows))
	for i, row := range rows {
		counts[i] = SourceStructureDecisionCount{
			SourceMaterialID:     row.SourceMaterialID,
			LemmaCorrections:     int(row.LemmaCorrections),
			OccurrenceExclusions: int(row.OccurrenceExclusions),
		}
	}
	return counts, nil
}

// SourceStructureAdoptionSource loads the exact source evidence a structure
// confirmation reads before it re-extracts the retained bytes. It never
// extracts or writes, and a missing source is ErrNotFound.
func (s *PostgresStore) SourceStructureAdoptionSource(ctx context.Context, owner, sourceID string) (SourceStructureAdoptionSource, error) {
	row, err := s.queries().SourceStructureAdoptionSource(ctx, sqlcgen.SourceStructureAdoptionSourceParams{
		OwnerID: owner, SourceMaterialID: sourceID,
	})
	if err != nil {
		return SourceStructureAdoptionSource{}, fmt.Errorf("load source for structure adoption: %w", missing(err))
	}
	retainedData, err := s.sourceContent(ctx, row.ContentObjectKey, row.RetainedData)
	if err != nil {
		return SourceStructureAdoptionSource{}, fmt.Errorf("load source for structure adoption: %w", err)
	}
	return SourceStructureAdoptionSource{
		Source: domain.SourceMaterial{
			ID: row.ID, OwnerID: row.OwnerID, Language: row.Language,
			SourceIdentifier: row.SourceIdentifier, Title: row.Title, MediaType: row.MediaType,
		},
		BookID: row.BookID, ContentRevisionID: row.ContentRevisionID, SnapshotID: row.SnapshotID,
		RetainedData: retainedData,
	}, nil
}
