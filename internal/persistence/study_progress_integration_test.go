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

// TestStudyWordsInStudyReadsOnlyTheAskedWords holds the read Book detail's
// Lookups use to leave a too-rare word that is in study unmarked (ADR 0160):
// only the asked identities with this learner's progress in the language come
// back, and an Idiom never does.
func TestStudyWordsInStudyReadsOnlyTheAskedWords(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	alice, err := store.CreateUser(ctx, "study-words-alice")
	require.NoError(t, err)
	bob, err := store.CreateUser(ctx, "study-words-bob")
	require.NoError(t, err)

	due := time.Date(2026, 11, 26, 9, 0, 0, 0, domain.StudyLocation())
	seedStudyDueWord(t, ctx, store, alice.ID, "de", "haus", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, alice.ID, "de", "tisch", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, alice.ID, "it", "casa", "word", "review", due, &due)
	seedStudyDueWord(t, ctx, store, bob.ID, "de", "hund", "word", "review", due, &due)

	inStudy, err := store.StudyWordsInStudy(ctx, alice.ID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "katze", "NOUN", ""),
		domain.WordItem("de", "hund", "NOUN", ""),
		domain.WordItem("it", "casa", "NOUN", ""),
		domain.IdiomItem("de", "ins gras beissen"),
	})
	require.NoError(t, err)

	assert.True(t, inStudy[domain.WordItem("de", "haus", "NOUN", "")],
		"the learner's word in the asked language is in study")
	assert.False(t, inStudy[domain.WordItem("de", "katze", "NOUN", "")],
		"a word with no progress is not in study")
	assert.False(t, inStudy[domain.WordItem("de", "hund", "NOUN", "")],
		"another learner's progress does not count")
	assert.False(t, inStudy[domain.WordItem("it", "casa", "NOUN", "")],
		"another language's progress does not count")
	assert.NotContains(t, inStudy, domain.IdiomItem("de", "ins gras beissen"),
		"an Idiom is no word identity here")
}
