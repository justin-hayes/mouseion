//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestStudyDiscardTableKeepsItsIdentityRulesAndLeavesWithItsOwner holds the
// table's own rules (ADR 0146, ticket #3001): one discard per identity and
// kind, a kind-aware identity check, and rows that go with their learner.
func TestStudyDiscardTableKeepsItsIdentityRulesAndLeavesWithItsOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-discard-table", false)
	require.NoError(t, err)
	exec := func(sql string, args ...any) error {
		_, err := store.Pool().Exec(ctx, sql, args...)
		return err
	}
	const insert = `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, discarded_at) VALUES ($1,$2,'de','haus',$3,$4,$5)`
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	require.NoError(t, exec(insert, owner.ID, "word", "NOUN", "", now))
	require.Error(t, exec(insert, owner.ID, "word", "NOUN", "", now), "an identity is discarded once")
	require.NoError(t, exec(insert, owner.ID, "word", "VERB", "", now), "another part of speech is another identity")
	require.NoError(t, exec(insert, owner.ID, "idiom", "", "", now), "an Idiom is not the word with the same text")
	require.Error(t, exec(insert, owner.ID, "idiom", "NOUN", "", now), "an Idiom has no part of speech")
	require.Error(t, exec(insert, owner.ID, "word", "", "", now), "a word needs a part of speech")
	require.Error(t, exec(insert, owner.ID, "phrase", "NOUN", "", now), "the kind is a word or an Idiom")
	require.Error(t, exec(`UPDATE study_discard SET progress_material_id = gen_random_uuid() WHERE owner_id = $1`, owner.ID), "removed progress names its material and time together")

	var count int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_discard WHERE owner_id = $1`, owner.ID).Scan(&count))
	require.Equal(t, 3, count)
	require.NoError(t, exec(`DELETE FROM users WHERE id = $1`, owner.ID))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_discard`).Scan(&count))
	require.Zero(t, count, "discards leave with their owner")
}
