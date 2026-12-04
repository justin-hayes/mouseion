//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// TestStudyEvidenceReadsEncountersAndLookupsAcrossBooksWithTheirMoments holds
// the language-wide read the evidence page builds on: every Encounter of the
// language's Books, with the written surface and Read span time, and every
// resolved Lookup, with its own time and surface.
func TestStudyEvidenceReadsEncountersAndLookupsAcrossBooksWithTheirMoments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence", false)
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-evidence-palma", "keyhash")
	require.NoError(t, err)

	first := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	second := first.Add(time.Hour)
	lookedUpAt := first.Add(30 * time.Minute)

	seed := func(title, suffix, digest, unit, sentence string, tokens []concordanceToken, startedAt time.Time) {
		book, source := createConcordanceBook(t, ctx, store, owner.ID, title, suffix,
			[]domain.ExtractedUnit{concordanceUnit(0, "chapter", sentence, 0, uint64(len(sentence)))})
		insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
			UnitID: unit, Ordinal: 0, Text: sentence, Start: 0, End: int64(len(sentence)), Tokens: tokens,
		}})
		corpusID := corpusIDForSource(t, ctx, store, owner.ID, source.ID)
		var runID string
		require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM corpora WHERE owner_id=$1 AND id=$2`, owner.ID, corpusID).Scan(&runID))
		_, err := store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner.ID, digest, book.ID)
		require.NoError(t, err)
		var spanID string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, 30)
RETURNING id::text`, owner.ID, digest, device.ID, "/body/DocFragment[1]/body/p[1]/text().0", startedAt).Scan(&spanID))
		_, err = store.Pool().Exec(ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, 0, $5, 'exact', 'exact')`, spanID, runID, corpusID, unit, len(sentence))
		require.NoError(t, err)
	}
	seed("Das erste Buch", "first", "studyevevidenceone", "epub-unit-v1:0:chapter", "Das Haus steht.",
		[]concordanceToken{
			{Surface: "Das", Lemma: "das", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
			{Surface: "steht", Lemma: "stehen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
		}, first)
	seed("Das zweite Buch", "second", "studyevevidencetwo", "epub-unit-v1:0:chapter", "Ein Hund bellt.",
		[]concordanceToken{
			{Surface: "Ein", Lemma: "ein", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
			{Surface: "bellt", Lemma: "bellen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
		}, second)

	// A Lookup of the first Book's Haus, resolved to its occurrence.
	var lookupID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
VALUES ($1, 'studyevevidenceone', $2, 'Haus', 'Haus', $3)
RETURNING id::text`, owner.ID, device.ID, lookedUpAt).Scan(&lookupID))
	var runID, corpusID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT cai.analysis_run_id::text, cai.corpus_id::text
  FROM current_analysis_identity cai
  JOIN document_links k ON k.owner_id = cai.owner_id AND k.book_id = cai.book_id
 WHERE cai.owner_id=$1 AND k.document_digest='studyevevidenceone'`, owner.ID).Scan(&runID, &corpusID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, 'epub-unit-v1:0:chapter', 4, 8, 0, 1)`, lookupID, runID)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.True(t, facts.HasData())
	require.Len(t, facts.Events, 5, "both Books' vocabulary Encounters and the one Lookup")

	byKindAndSurface := map[string]domain.StudyEvidenceEvent{}
	for _, event := range facts.Events {
		key := "lookup:" + event.Surface
		if event.Kind == domain.StudyEvidenceEncounter {
			key = "encounter:" + event.Surface
		}
		byKindAndSurface[key] = event
	}
	hausEncounter, ok := byKindAndSurface["encounter:Haus"]
	require.True(t, ok)
	require.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), hausEncounter.Identity)
	require.True(t, hausEncounter.At.Equal(first))
	hundEncounter, ok := byKindAndSurface["encounter:Hund"]
	require.True(t, ok, "the second Book's Encounter is in the language-wide read")
	require.True(t, hundEncounter.At.Equal(second))
	hausLookup, ok := byKindAndSurface["lookup:Haus"]
	require.True(t, ok)
	require.True(t, hausLookup.At.Equal(lookedUpAt), "a Lookup is classified at its own time")
}
