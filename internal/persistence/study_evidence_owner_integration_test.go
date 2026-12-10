//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestStudyEvidenceReadsOnlyTheLearnersEvents holds the evidence page's
// ownership rule in the queries: another learner's Book and Read span make no
// Encounter, however alike the library is.
func TestStudyEvidenceReadsOnlyTheLearnersEvents(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	first, err := store.CreateUser(ctx, "study-evidence-first")
	require.NoError(t, err)
	second, err := store.CreateUser(ctx, "study-evidence-second")
	require.NoError(t, err)
	firstDevice, err := store.CreateDevice(ctx, first.ID, "Palma", "study-evidence-first-palma", "keyhash")
	require.NoError(t, err)
	secondDevice, err := store.CreateDevice(ctx, second.ID, "Palma", "study-evidence-second-palma", "keyhash")
	require.NoError(t, err)

	started := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	const unit = "epub-unit-v1:0:chapter"
	seedEvidenceBook(t, ctx, store, first.ID, firstDevice.ID, "Erstes Buch", "first", "studyevevidencefirst", unit, "Das Haus steht.", []concordanceToken{
		{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
		{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
		{Surface: "steht", Lemma: "stehen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
	}, started)
	seedEvidenceBook(t, ctx, store, second.ID, secondDevice.ID, "Zweites Buch", "second", "studyevevidencesecond", unit, "Der Hund bellt.", []concordanceToken{
		{Surface: "Der", Lemma: "der", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
		{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
		{Surface: "bellt", Lemma: "bellen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
	}, started)

	facts, err := store.StudyEvidence(ctx, first.ID, "de")
	require.NoError(t, err)
	require.Len(t, facts.Events, 2, "only the learner's own Book gives the events")
	surfaces := map[string]bool{}
	for _, event := range facts.Events {
		surfaces[event.Surface] = true
	}
	require.True(t, surfaces["Haus"])
	require.False(t, surfaces["Hund"], "another learner's Book makes no event")
	require.False(t, surfaces["bellt"], "another learner's Book makes no event")
}
