//go:build integration

package persistence

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// sourceObjectKeyColumnPresent reports whether migration 165 has added
// source_materials.content_object_key. Migration-era tests run against older
// schemas and seed sources the way the old release wrote them: inline bytea
// content and no object reference.
func sourceObjectKeyColumnPresent(t *testing.T, ctx context.Context, pool *pgxpool.Pool) bool {
	t.Helper()
	var present bool
	require.NoError(t, pool.QueryRow(ctx, `
		SELECT EXISTS(
			SELECT 1 FROM information_schema.columns
			WHERE table_schema='public' AND table_name='source_materials' AND column_name='content_object_key'
		)`).Scan(&present))
	return present
}

// seedLegacySourceMaterial writes one source material with its content revision,
// extracted-unit snapshot and units the way a pre-165 release did: bytes inline
// in the bytea columns and no object reference. It lets migration-era tests seed
// a database whose schema predates migration 165 and still remains valid after
// later migrations add the nullable reference columns.
func seedLegacySourceMaterial(t *testing.T, ctx context.Context, pool *pgxpool.Pool, owner, language, identifier, title string, content []byte, fullText string, units []domain.ExtractedUnit) domain.SourceMaterial {
	t.Helper()
	digest := "legacy:" + identifier
	digestVersion := 0
	if content != nil {
		sum := sha256.Sum256(content)
		digest = "sha256:" + hex.EncodeToString(sum[:])
		digestVersion = 1
	} else {
		content = []byte{}
	}
	var sourceID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO source_materials(owner_id, language, source_identifier, title, media_type, content_hash, content, full_text)
		VALUES ($1, $2, $3, $4, 'application/epub+zip', $5, $6, $7)
		RETURNING id::text`,
		owner, language, identifier, title, digest, content, fullText).Scan(&sourceID))
	var revisionID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO source_content_revisions(owner_id, source_material_id, digest_version, content_digest, content, full_text)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING revision_id::text`,
		owner, sourceID, digestVersion, digest, content, fullText).Scan(&revisionID))
	var snapshotID string
	require.NoError(t, pool.QueryRow(ctx, `
		INSERT INTO source_material_unit_snapshots(owner_id, source_material_id, content_revision_id, schema_version)
		VALUES ($1, $2, $3, 1)
		RETURNING snapshot_id::text`,
		owner, sourceID, revisionID).Scan(&snapshotID))
	for _, unit := range units {
		properties, err := json.Marshal(unit.Properties)
		require.NoError(t, err)
		navigationLabels, err := json.Marshal(unit.NavigationLabels)
		require.NoError(t, err)
		landmarkTypes, err := json.Marshal(unit.LandmarkTypes)
		require.NoError(t, err)
		order, err := checked.Int64FromUint64(unit.Order)
		require.NoError(t, err)
		spineIndex, err := checked.Int64FromUint64(unit.SpineIndex)
		require.NoError(t, err)
		startOffset, err := checked.Int64FromUint64(unit.StartOffset)
		require.NoError(t, err)
		endOffset, err := checked.Int64FromUint64(unit.EndOffset)
		require.NoError(t, err)
		_, err = pool.Exec(ctx, `
			INSERT INTO source_material_units(owner_id, source_material_id, snapshot_id, unit_id, unit_order,
				spine_index, title, title_source, text, start_offset, end_offset, package_path, manifest_id,
				source_href, resolved_href, media_type, properties, linear, navigation_labels, landmark_types, selected)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, true)`,
			owner, sourceID, snapshotID, unit.ID, order, spineIndex,
			unit.Title, unit.TitleSource, unit.Text, startOffset, endOffset,
			unit.PackagePath, unit.ManifestID, unit.SourceHref, unit.ResolvedHref, unit.MediaType,
			properties, unit.Linear, navigationLabels, landmarkTypes)
		require.NoError(t, err)
	}
	_, err := pool.Exec(ctx, `UPDATE source_materials SET current_content_revision_id=$1, current_snapshot_id=$2 WHERE owner_id=$3 AND id=$4`,
		revisionID, snapshotID, owner, sourceID)
	require.NoError(t, err)
	return domain.SourceMaterial{
		ID: sourceID, OwnerID: owner, Language: language, SourceIdentifier: identifier, Title: title,
		MediaType: "application/epub+zip", ContentHash: digest, ContentDigest: digest,
		ContentDigestVersion: digestVersion, ContentRevisionID: revisionID, Content: content, FullText: fullText,
	}
}
