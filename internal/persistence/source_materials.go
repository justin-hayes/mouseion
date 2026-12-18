package persistence

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
)

func (s *PostgresStore) PutSourceMaterial(ctx context.Context, v domain.SourceMaterial) (out domain.SourceMaterial, err error) {
	content := v.Content
	if content == nil {
		content = []byte{}
	}
	objectKey, err := s.putSourceContent(ctx, content)
	if err != nil {
		return out, err
	}
	id, err := s.queries().PutSourceMaterial(ctx, sqlcgen.PutSourceMaterialParams{
		OwnerID: v.OwnerID, Language: v.Language, SourceIdentifier: v.SourceIdentifier, Title: v.Title,
		MediaType: v.MediaType, ContentHash: v.ContentHash, ContentObjectKey: nullableTextArg(objectKey), FullText: v.FullText,
	})
	if err != nil {
		return out, err
	}
	return s.GetSourceMaterial(ctx, v.OwnerID, id)
}

func (s *PostgresStore) GetSourceMaterial(ctx context.Context, owner, id string) (v domain.SourceMaterial, err error) {
	row, err := s.queries().GetSourceMaterial(ctx, sqlcgen.GetSourceMaterialParams{OwnerID: owner, ID: id})
	if err != nil {
		return v, missing(err)
	}
	content, err := s.sourceContent(ctx, row.ContentObjectKey, row.Content)
	if err != nil {
		return v, fmt.Errorf("load source material %s content: %w", id, err)
	}
	return sourceMaterialFromFields(row.SID, row.SOwnerID, row.Language, row.SourceIdentifier, row.Title, row.MediaType, row.ContentHash, row.ContentDigest, row.ContentRevisionID, content, row.FullText, row.DigestVersion, row.CreatedAt), nil
}

// FindSourceMaterialForAcquisition returns an existing owner-scoped source
// when the current bytes match an OPDS acquisition, either through its source
// identity or through its content digest. A changed download for an existing
// source identity must pass through the immutable revision path instead of
// being incorrectly reported as AlreadyPresent.
func (s *PostgresStore) FindSourceMaterialForAcquisition(ctx context.Context, owner, sourceIdentifier, contentHash string) (v domain.SourceMaterial, found bool, err error) {
	row, err := s.queries().FindSourceMaterialForAcquisition(ctx, sqlcgen.FindSourceMaterialForAcquisitionParams{
		OwnerID: owner, SourceIdentifier: sourceIdentifier, ContentHash: contentHash,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.SourceMaterial{}, false, nil
	}
	if err != nil {
		return domain.SourceMaterial{}, false, err
	}
	content, err := s.sourceContent(ctx, row.ContentObjectKey, row.Content)
	if err != nil {
		return domain.SourceMaterial{}, false, fmt.Errorf("load source material %s content: %w", row.SID, err)
	}
	return sourceMaterialFromFields(row.SID, row.SOwnerID, row.Language, row.SourceIdentifier, row.Title, row.MediaType, row.ContentHash, row.ContentDigest, row.ContentRevisionID, content, row.FullText, row.DigestVersion, row.CreatedAt), true, nil
}

// FillContentRevisionDocumentDigest records a file's Document digest on a
// content revision: it fills the revision's digest column when that is empty,
// never overwriting it, and adds the digest to the revision's set with its
// origin, which must be named. A digest the set holds keeps its
// row.
func (s *PostgresStore) FillContentRevisionDocumentDigest(ctx context.Context, owner, revisionID, documentDigest string, origin domain.DocumentDigestOrigin) error {
	// The two writes are not in one transaction. Each is idempotent (the fill
	// only touches an empty column, the insert ignores a digest the set holds),
	// so a failure between them is healed by running the call again.
	q := s.queries()
	if err := q.FillSourceContentRevisionDocumentDigest(ctx, sqlcgen.FillSourceContentRevisionDocumentDigestParams{OwnerID: owner, RevisionID: revisionID, DocumentDigest: documentDigest}); err != nil {
		return err
	}
	return recordRevisionDocumentDigest(ctx, q, owner, revisionID, documentDigest, origin)
}

// ListSourceMaterials returns an owner's library with lifecycle state and the
// owner/book-scoped current analysis. Operational jobs remain visible for
// status, but never select a learner-facing result.
func (s *PostgresStore) ListSourceMaterials(ctx context.Context, owner string) ([]domain.SourceMaterialSummary, error) {
	rows, err := s.queries().ListSourceMaterials(ctx, owner)
	if err != nil {
		return nil, err
	}
	var out []domain.SourceMaterialSummary
	for _, row := range rows {
		summary, err := sourceMaterialSummaryFromRow(row)
		if err != nil {
			return nil, err
		}
		out = append(out, summary)
	}
	return out, nil
}
