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

// TestStudyEvidenceReadsEncountersAndLookupsAcrossBooksWithTheirMoments holds
// the language-wide read the evidence page builds on: every Encounter of the
// language's Books, with the written surface and Read span time, and every
// resolved Lookup, with its own time and surface.
func TestStudyEvidenceReadsEncountersAndLookupsAcrossBooksWithTheirMoments(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence")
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

// seedEvidenceBook creates one analysed Book with a single sentence and a Read
// span that covers it, returning the Book, corpus and run the test decorates
// with decisions.
func seedEvidenceBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, device, title, suffix, digest, unit, sentence string, tokens []concordanceToken, startedAt time.Time) (bookID, corpusID, runID string) {
	t.Helper()
	book, source := createConcordanceBook(t, ctx, store, owner, title, suffix,
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", sentence, 0, uint64(len(sentence)))})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unit, Ordinal: 0, Text: sentence, Start: 0, End: int64(len(sentence)), Tokens: tokens,
	}})
	corpusID = corpusIDForSource(t, ctx, store, owner, source.ID)
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT analysis_run_id::text FROM corpora WHERE owner_id=$1 AND id=$2`, owner, corpusID).Scan(&runID))
	_, err := store.Pool().Exec(ctx, `INSERT INTO document_links (owner_id, document_digest, book_id, how) VALUES ($1, $2, $3, 'confirmed')`, owner, digest, book.ID)
	require.NoError(t, err)
	var spanID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO read_spans (owner_id, document_digest, device_id, start_xpointer, end_xpointer, started_at, duration_seconds)
VALUES ($1, $2, $3, $4, $4, $5, 30)
RETURNING id::text`, owner, digest, device, "/body/DocFragment[1]/body/p[1]/text().0", startedAt).Scan(&spanID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO read_span_placements (read_span_id, analysis_run_id, corpus_id, unit_id, span_start, span_end, start_precision, end_precision)
VALUES ($1, $2, $3, $4, 0, $5, 'exact', 'exact')`, spanID, runID, corpusID, unit, len(sentence))
	require.NoError(t, err)
	return book.ID, corpusID, runID
}

// TestStudyEvidenceAppliesCorrectionsExclusionsAndPersonEntities holds that the
// evidence page's Go-side decisions match the token rules the other Encounter
// readers apply: a correction changes the identity, an exclusion drops the
// occurrence, a person entity is not vocabulary evidence, and a correction
// restores it.
func TestStudyEvidenceAppliesCorrectionsExclusionsAndPersonEntities(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-decisions")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-evidence-decisions-palma", "keyhash")
	require.NoError(t, err)
	started := time.Now().UTC().Truncate(time.Second).Add(-time.Hour)
	const unit = "epub-unit-v1:0:chapter"
	book, corpus, run := seedEvidenceBook(t, ctx, store, owner.ID, device.ID, "Entscheidungen", "decisions",
		"studyevevidencedecisions", unit, "Ein Hund bellt laut.", []concordanceToken{
			{Surface: "Ein", Lemma: "ein", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
			{Surface: "bellt", Lemma: "bellen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
			{Surface: "laut", Lemma: "laut", Upos: "ADV", Dependency: "adv", Head: 1, Start: 15, End: 19},
		}, started)
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, unit, 4, 8, "katze", false)
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, unit, 9, 14, "", true)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_named_entities (owner_id, analysis_run_id, corpus_id, sentence_ordinal, first_word_ordinal, last_word_ordinal, type)
VALUES ($1, $2, $3, 0, 3, 3, 'person')`, owner.ID, run, corpus)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, facts.Events, 1, "the correction counts, the exclusion and the person entity do not")
	event := facts.Events[0]
	require.Equal(t, domain.WordItem("de", "katze", "NOUN", ""), event.Identity)
	require.Equal(t, "Hund", event.Surface)
	require.True(t, event.At.Equal(started))

	// A correction restores a person name as vocabulary evidence (ADR 0148).
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, unit, 15, 19, "lautstärke", false)
	facts, err = store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, facts.Events, 2)
	identities := map[domain.StudyItem]string{}
	for _, event := range facts.Events {
		identities[event.Identity] = event.Surface
	}
	require.Equal(t, "laut", identities[domain.WordItem("de", "lautstärke", "ADV", "")])
}

// TestStudyEvidenceFormsExcludeRespondedFluencyContexts holds the shared shown
// set the evidence page and Review-context preparation read: a responded
// Fluency context no longer contributes its form, so only material and
// Review-context forms count (spec #3295, ADR 0157 §15).
func TestStudyEvidenceFormsExcludeRespondedFluencyContexts(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-fluency")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	book, source := createConcordanceBook(t, ctx, store, owner.ID, "Der Wind", "study-evidence-fluency", []domain.ExtractedUnit{
		concordanceUnit(0, "chapter", "Der Wind weht.", 0, 14),
	})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: unit, Ordinal: 0, Text: "Der Wind weht.", Start: 0, End: 14,
		Tokens: []concordanceToken{
			{Surface: "Der", Lemma: "der", Upos: "DET", Dependency: "det", Head: 1, Morphology: map[string]string{}, Start: 0, End: 3},
			{Surface: "Wind", Lemma: "wind", Upos: "NOUN", Dependency: "sb", Head: 1, Morphology: map[string]string{}, Start: 4, End: 8},
			{Surface: "weht", Lemma: "wehen", Upos: "VERB", Dependency: "root", Head: 1, Morphology: map[string]string{}, Start: 9, End: 13},
		},
	}})
	corpus, run := currentSentenceStudyAnalysis(t, ctx, store, owner.ID, book.ID)

	var materialID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal,
	sentence, target_word, gloss, sentence_translation)
VALUES ($1, 'word', 'de', 'wind', 'NOUN', '', 'ready', $2, $3, $4, 0, 1,
        'Der Wind weht.', 'Wind', 'wind', 'The wind blows.')
RETURNING id::text`, owner.ID, book.ID, run, corpus).Scan(&materialID))
	var progressID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	material_id, introduced_at, learned_meaning, state, due, scheduled_days, reps)
VALUES ($1, 'word', 'de', 'wind', 'NOUN', '', $2, now(), 'wind', 'review', now(), 30, 1)
RETURNING id::text`, owner.ID, materialID).Scan(&progressID))
	var contextID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_fluency_context (owner_id, progress_id, item_kind, agreement, reason, book_id,
	analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss,
	sentence_translation, form_surface)
VALUES ($1, $2, 'word', 'agrees', 'same-meaning', $3, $4, $5, 0, 1,
        'Der Wind weht.', 'Wind', 'wind', 'The wind blows.', 'Wind')
RETURNING id::text`, owner.ID, progressID, book.ID, run, corpus).Scan(&contextID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_fluency_response (owner_id, context_id, response, responded_at)
VALUES ($1, $2, 'recognised', now())`, owner.ID, contextID)
	require.NoError(t, err)

	word := domain.WordItem("de", "wind", "NOUN", "")
	forms, err := store.StudyEvidenceForms(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.NotContains(t, forms[word], "wind", "a responded Fluency context's form is not a shown form")
	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.False(t, facts.Forms.Shown(word, "Wind", time.Now()),
		"the evidence page does not count a responded Fluency context")
}

// TestStudyEvidenceCountsWordsWaitingOnTheCurrentReadingEvidence holds the
// language-wide count the evidence page shows: a pending word whose attempt saw
// the current reading evidence counts, while a stale attempt and a word already
// in study do not (spec #3349).
func TestStudyEvidenceCountsWordsWaitingOnTheCurrentReadingEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	// The test's own table, so its numbers are stated here rather than read from
	// the real wordfreq data (spec #3375 Testing Decisions).
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"wartet": 5.0, "warten": 5.0}
		}
		return nil
	})
	owner, err := store.CreateUser(ctx, "study-evidence-waiting")
	require.NoError(t, err)
	unit := concordanceUnit(0, "chapter", "Das Haus steht.", 0, 15)
	sentences := []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, "Das Haus steht.", noun("haus", 4, 8)),
	}
	reading := newUpcomingBook(t, ctx, store, owner.ID, "waiting", "", []domain.ExtractedUnit{unit}, sentences)
	unitID, start, end := reading.sentenceBounds(t, 0)
	reading.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))

	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	analyses, err := store.StudyCurrentAnalyses(ctx, owner.ID, "de")
	require.NoError(t, err)
	evidence := domain.StudyReadingEvidenceFingerprint(readText, analyses)

	reserve := func(lemma string) string {
		id, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", lemma, "NOUN", ""))
		require.NoError(t, err)
		require.True(t, created)
		return id
	}
	waiting := reserve("wartet")
	require.NoError(t, store.SetStudyMaterialReadingEvidence(ctx, owner.ID, waiting, evidence))
	stale := reserve("warten") // above the floor, so only its stale evidence excludes it
	require.NoError(t, store.SetStudyMaterialReadingEvidence(ctx, owner.ID, stale, "older evidence"))
	// A word absent from the test table is below the floor, so Study would not
	// offer it and the page does not wait on it (ADR 0160).
	rare := reserve("zzyzx")
	require.NoError(t, store.SetStudyMaterialReadingEvidence(ctx, owner.ID, rare, evidence))

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Equal(t, 1, facts.WaitingWords, "only the current-evidence attempt above the floor waits")

	// A word already in study is passed over, even with the same evidence.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_progress (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator,
	material_id, introduced_at, learned_meaning, state, due, scheduled_days, reps)
VALUES ($1, 'word', 'de', 'wartet', 'NOUN', '', $2, now(), 'the waiting', 'learning', now(), 0, 0)`,
		owner.ID, waiting)
	require.NoError(t, err)
	facts, err = store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Zero(t, facts.WaitingWords, "a word already in study is not waiting for a sentence")
}
