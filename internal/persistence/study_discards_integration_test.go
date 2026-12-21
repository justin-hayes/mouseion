//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyDiscardTableKeepsItsIdentityRulesAndLeavesWithItsOwner holds the
// table's own rules (ADR 0146, ticket #3001): one discard per identity and
// kind, a kind-aware identity check, and rows that go with their learner.
func TestStudyDiscardTableKeepsItsIdentityRulesAndLeavesWithItsOwner(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-discard-table")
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

// TestStudyDiscardTableKeepsDispositionRulesAndKnownMarkEvents holds the
// disposition rules and the study_known_mark_event table (ADR 0206 §11, §6): a
// Marked known row is a word, one identity is at most one of Discarded and
// Marked known, a mark event's action is mark or unmark, both tables' rows
// leave with their owner, and an existing discard reads as discarded with its
// disposition time set from its recorded time.
func TestStudyDiscardTableKeepsDispositionRulesAndKnownMarkEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-known-mark-table")
	require.NoError(t, err)
	exec := func(sql string, args ...any) error {
		_, err := store.Pool().Exec(ctx, sql, args...)
		return err
	}
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)

	// A row inserted without a disposition is a Discard whose disposition time
	// is its recorded time.
	require.NoError(t, exec(`INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at) VALUES ($1,'word','de','haus','NOUN',$2)`, owner.ID, now))
	var disposition string
	var dispositionAtMatchesRecorded bool
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT disposition, disposition_at = recorded_at FROM study_discard WHERE owner_id = $1 AND canonical_lemma = 'haus'`, owner.ID).Scan(&disposition, &dispositionAtMatchesRecorded))
	require.Equal(t, "discarded", disposition)
	require.True(t, dispositionAtMatchesRecorded)

	const insertDiscard = `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, discarded_at, disposition) VALUES ($1,$2,'de',$3,$4,$5,$6,$7)`
	require.Error(t, exec(insertDiscard, owner.ID, "word", "haus", "NOUN", "", now, "marked_known"), "one identity cannot be both discarded and marked known")
	require.Error(t, exec(insertDiscard, owner.ID, "idiom", "ins gras beissen", "", "", now, "marked_known"), "an Idiom cannot be marked known")
	require.NoError(t, exec(insertDiscard, owner.ID, "word", "buch", "NOUN", "", now, "marked_known"))

	const insertEvent = `INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, action, held_since, occurred_at) VALUES ($1, gen_random_uuid(), 'de', $2, 'NOUN', $3, $4, $4)`
	require.Error(t, exec(insertEvent, owner.ID, "buch", "retire", now), "an event action is mark or unmark")
	require.NoError(t, exec(insertEvent, owner.ID, "buch", "mark", now))
	require.NoError(t, exec(insertEvent, owner.ID, "buch", "unmark", now))
	require.Error(t, exec(`INSERT INTO study_known_mark_event (owner_id, batch_id, language, canonical_lemma, upos, action, held_since, occurred_at) VALUES ($1, gen_random_uuid(), 'de', 'buch', '', 'mark', $2, $2)`, owner.ID, now), "a mark event names a word's part of speech")

	var count int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id = $1`, owner.ID).Scan(&count))
	require.Equal(t, 2, count)
	require.NoError(t, exec(`DELETE FROM users WHERE id = $1`, owner.ID))
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_discard WHERE owner_id = $1`, owner.ID).Scan(&count))
	require.Zero(t, count, "discards leave with their owner")
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_known_mark_event WHERE owner_id = $1`, owner.ID).Scan(&count))
	require.Zero(t, count, "mark events leave with their owner")
}

// TestStudyMarkedKnownRowIsHeldButNotRestorableOrUndoable holds the store's
// Discard-only readers against a Marked known row (ADR 0206 §11): the list
// returns it with its disposition, the hold reads it, and Restore, Undo and the
// Undo offer do not find it.
func TestStudyMarkedKnownRowIsHeldButNotRestorableOrUndoable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-marked-known-held")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	seedCoverageStudyWord(t, ctx, store, owner.ID, "de", "haus", "NOUN", true)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_discard (owner_id, item_kind, language, canonical_lemma, upos, discarded_at, disposition) VALUES ($1, 'word', 'de', 'haus', 'NOUN', $2, 'marked_known')`, owner.ID, now)
	require.NoError(t, err)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.True(t, progress[0].Held, "a Marked known word is held")

	discards, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	require.Equal(t, domain.StudyDiscardMarkedKnown, discards[0].Disposition)
	assert.False(t, discards[0].DispositionAt.IsZero())

	require.ErrorIs(t, store.RestoreStudyDiscard(ctx, owner.ID, discards[0].ID, now), ErrNotFound)
	require.ErrorIs(t, store.UndoStudyDiscard(ctx, owner.ID, discards[0].ID, now), ErrNotFound)
	_, undoable, err := store.StudyDiscardUndoable(ctx, owner.ID, discards[0].ID)
	require.NoError(t, err)
	assert.False(t, undoable)
	remaining, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, remaining, 1, "the held row stays")
}
