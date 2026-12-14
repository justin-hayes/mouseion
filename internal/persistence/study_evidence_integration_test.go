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

// TestStudyWordEvidenceFormsReadsOneWordsShownForms holds the card-scoped read
// Today uses instead of the language-wide StudyEvidenceForms: the word's
// material targets from graded reviews (superseded material included) and
// Already-known answers, and the forms its used Review contexts showed. Another
// word's forms never leak in.
func TestStudyWordEvidenceFormsReadsOneWordsShownForms(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-word-forms")
	require.NoError(t, err)

	insertMaterial := func(lemma, target, supersededAt string) string {
		var id string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material (owner_id, language, canonical_lemma, upos, lexical_discriminator, state, target_word, superseded_at)
VALUES ($1, 'de', $2, 'NOUN', '', 'pending', $3, NULLIF($4, '')::timestamptz)
RETURNING id::text`, owner.ID, lemma, target, supersededAt).Scan(&id))
		return id
	}
	insertProgress := func(lemma, materialID string) string {
		var id string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, lexical_discriminator, material_id, introduced_at, learned_meaning, state, due)
VALUES ($1, 'de', $2, 'NOUN', '', $3, now(), 'a meaning', 'new', now())
RETURNING id::text`, owner.ID, lemma, materialID).Scan(&id))
		return id
	}
	insertReview := func(progressID, materialID, contextKind, contextID string) {
		_, err := store.Pool().Exec(ctx, `
INSERT INTO study_review_log (owner_id, progress_id, material_id, grade, reviewed_at, study_day, state_before, state_after, context_kind, review_context_id)
VALUES ($1, $2, $3, 'got-it', now(), CURRENT_DATE, '{}'::jsonb, '{}'::jsonb, NULLIF($4, ''), NULLIF($5, '')::uuid)`,
			owner.ID, progressID, materialID, contextKind, contextID)
		require.NoError(t, err)
	}

	hausMaterial := insertMaterial("haus", "Haus", "")
	hausProgress := insertProgress("haus", hausMaterial)
	insertReview(hausProgress, hausMaterial, "", "")
	// A superseded material still counts: the review log points at what was
	// displayed.
	superseded := insertMaterial("haus", "Häusern", time.Now().UTC().Format(time.RFC3339))
	insertReview(hausProgress, superseded, "", "")
	var contextID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_review_context (owner_id, progress_id, agreement, reason, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation, form_surface, ranking_step)
VALUES ($1, $2, 'agrees', 'same-meaning', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Die Häuser stehen.', 'Haus', 'a house', 'The houses stand.', 'Häuser', 1)
RETURNING id::text`, owner.ID, hausProgress).Scan(&contextID))
	insertReview(hausProgress, hausMaterial, "review-context", contextID)
	// An Already-known answer's material target counts too, even when its
	// material has since been superseded.
	alreadyKnownMaterial := insertMaterial("haus", "Gehäuse", time.Now().UTC().Format(time.RFC3339))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, progress_id, material_id, source, answered_at, study_day)
VALUES ($1, 'word', 'de', 'haus', 'NOUN', '', $2, $3, 'introduction', now(), CURRENT_DATE)`,
		owner.ID, hausProgress, alreadyKnownMaterial)
	require.NoError(t, err)

	// Another word in the same language contributes none of its forms.
	sehenMaterial := insertMaterial("sehen", "Sah", "")
	sehenProgress := insertProgress("sehen", sehenMaterial)
	insertReview(sehenProgress, sehenMaterial, "", "")

	forms, err := store.studyWordEvidenceForms(ctx, owner.ID, domain.StudyProgress{ID: hausProgress, StudyItem: domain.WordItem("de", "haus", "NOUN", "")})
	require.NoError(t, err)
	require.ElementsMatch(t, []string{"Haus", "Häusern", "Häuser", "Gehäuse"}, forms,
		"the word's material targets (superseded included), Review-context form and Already-known form, and no other word's")
}

// evidenceUnit is the one unit of every Book seedEvidenceBook creates.
const evidenceUnit = "epub-unit-v1:0:chapter"

// seedEvidenceBook creates one analysed Book with a single sentence in
// evidenceUnit and a Read span that covers it, returning the Book, corpus and run the test decorates
// with decisions.
func seedEvidenceBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, device, title, suffix, digest, sentence string, tokens []concordanceToken, startedAt time.Time) (bookID, corpusID, runID string) {
	t.Helper()
	book, source := createConcordanceBook(t, ctx, store, owner, title, suffix,
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", sentence, 0, uint64(len(sentence)))})
	insertConcordanceAnalysis(t, ctx, store, source, true, []concordanceSentence{{
		UnitID: evidenceUnit, Ordinal: 0, Text: sentence, Start: 0, End: int64(len(sentence)), Tokens: tokens,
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
VALUES ($1, $2, $3, $4, 0, $5, 'exact', 'exact')`, spanID, runID, corpusID, evidenceUnit, len(sentence))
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
	book, corpus, run := seedEvidenceBook(t, ctx, store, owner.ID, device.ID, "Entscheidungen", "decisions",
		"studyevevidencedecisions", "Ein Hund bellt laut.", []concordanceToken{
			{Surface: "Ein", Lemma: "ein", Upos: "DET", Dependency: "det", Head: 1, Start: 0, End: 3},
			{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 4, End: 8},
			{Surface: "bellt", Lemma: "bellen", Upos: "VERB", Dependency: "root", Head: 1, Start: 9, End: 14},
			{Surface: "laut", Lemma: "laut", Upos: "ADV", Dependency: "adv", Head: 1, Start: 15, End: 19},
		}, started)
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, evidenceUnit, 4, 8, "katze", false)
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, evidenceUnit, 9, 14, "", true)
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
	insertOccurrenceDecision(t, ctx, store, owner.ID, book, corpus, run, evidenceUnit, 15, 19, "lautstärke", false)
	facts, err = store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, facts.Events, 2)
	identities := map[domain.StudyItem]string{}
	for _, event := range facts.Events {
		identities[event.Identity] = event.Surface
	}
	require.Equal(t, "laut", identities[domain.WordItem("de", "lautstärke", "ADV", "")])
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

// TestStudyEvidenceListsOneLookupEventPerOccurrenceAtItsNewestTime holds the
// Lookups column's merge: repeats of one occurrence are one event, timed at the
// occurrence's newest Lookup.
func TestStudyEvidenceListsOneLookupEventPerOccurrenceAtItsNewestTime(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-lookups")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-evidence-lookups-palma", "keyhash")
	require.NoError(t, err)
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Book", "evidence-lookups", "studyevevidenceoccurrence", "haus")
	first := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	recordLookups(t, ctx, store, owner.ID, device.ID, "studyevevidenceoccurrence",
		domain.Lookup{Word: "Haus", LookedUpAt: first},
		domain.Lookup{Word: "Haus", LookedUpAt: first.Add(30 * time.Minute)})

	resolveLookup(t, ctx, store, owner.ID, "studyevevidenceoccurrence", "Haus", book)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	var lookups []domain.StudyEvidenceEvent
	for _, event := range facts.Events {
		if event.Kind == domain.StudyEvidenceLookup {
			lookups = append(lookups, event)
		}
	}
	require.Len(t, lookups, 1, "one event per occurrence, whatever the number of Lookups")
	t.Run("the event names the occurrence's identity", func(t *testing.T) {
		require.Equal(t, domain.WordItem("de", "haus", "NOUN", ""), lookups[0].Identity)
	})
	t.Run("the event takes the occurrence's newest Lookup time", func(t *testing.T) {
		require.True(t, lookups[0].At.Equal(first.Add(30*time.Minute)))
	})
}

// TestStudyEvidenceSplitsNotInStudyByPrimingAtEachEventsMoment holds the
// evidence page's primed split (ADR 0178 decision 8): a word not in study is
// primed when a Primer card of it was first answered before the Encounter or
// Lookup's own moment, and not primed otherwise.
func TestStudyEvidenceSplitsNotInStudyByPrimingAtEachEventsMoment(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-primed")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-evidence-primed-palma", "keyhash")
	require.NoError(t, err)

	answeredAt := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	const sentence = "Haus"
	tokens := []concordanceToken{{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4}}
	// One Book is read and looked up before the first answer, the other after
	// it, so each event is classified at its own moment.
	_, _, beforeRun := seedEvidenceBook(t, ctx, store, owner.ID, device.ID, "Vorher", "before", "studyevevidenceprimedbefore",
		sentence, tokens, answeredAt.Add(-time.Hour))
	_, _, afterRun := seedEvidenceBook(t, ctx, store, owner.ID, device.ID, "Nachher", "after", "studyevevidenceprimedafter",
		sentence, tokens, answeredAt.Add(time.Hour))

	insertLookup := func(runID, digest string, at time.Time) {
		var lookupID string
		require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
VALUES ($1, $2, $3, 'Haus', 'Haus', $4)
RETURNING id::text`, owner.ID, digest, device.ID, at).Scan(&lookupID))
		_, err := store.Pool().Exec(ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, $3, 0, 4, 0, 0)`, lookupID, runID, evidenceUnit)
		require.NoError(t, err)
	}
	insertLookup(beforeRun, "studyevevidenceprimedbefore", answeredAt.Add(-55*time.Minute))
	insertLookup(afterRun, "studyevevidenceprimedafter", answeredAt.Add(55*time.Minute))

	// A Primer card of the word was first answered between the two Books.
	materialID, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "haus", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	var batchID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at)
VALUES ($1, 'de', CURRENT_DATE, 'taken', $2, $2)
RETURNING id::text`, owner.ID, answeredAt).Scan(&batchID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position", first_answer, first_answered_at)
VALUES ($1, $2, 'de', 'haus', 'NOUN', '', $3, 0, 'again', $4)`, owner.ID, batchID, materialID, answeredAt)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	tallies := facts.Tallies()
	require.Equal(t, domain.StudyEvidenceTally{Encounters: 1, Lookups: 1}, tallies[domain.StudyEvidenceRowNotInStudyNotPrimed],
		"the Encounter and Lookup before the first answer are not primed")
	require.Equal(t, domain.StudyEvidenceTally{Encounters: 1, Lookups: 1}, tallies[domain.StudyEvidenceRowNotInStudyPrimed],
		"the Encounter and Lookup after the first answer are primed")
}

// TestStudyEvidenceLeavesAlreadyKnownPrimerAnswersOutOfBothNotInStudyRows holds
// ADR 0190 decision 11: a word whose Primer card was answered Already known
// counts in neither Not-in-study row, even after a Lookup cancelled its
// pre-screen and even for a meeting before the answer. Another not-in-study
// word still counts as before.
func TestStudyEvidenceLeavesAlreadyKnownPrimerAnswersOutOfBothNotInStudyRows(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-evidence-prescreened")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "study-evidence-prescreened-palma", "keyhash")
	require.NoError(t, err)

	lookedUpAt := time.Now().UTC().Truncate(time.Second).Add(-2 * time.Hour)
	answeredAt := lookedUpAt.Add(30 * time.Minute)
	const sentence = "Haus Hund"
	tokens := []concordanceToken{
		{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "sb", Head: 1, Start: 0, End: 4},
		{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Head: 1, Start: 5, End: 9},
	}
	_, _, runID := seedEvidenceBook(t, ctx, store, owner.ID, device.ID, "Später", "later", "studyevevidenceprescreened",
		sentence, tokens, answeredAt.Add(30*time.Minute))

	// The Lookup is the word's first meeting, so it cancels the pre-screen
	// (ADR 0190 decision 5); the raw answer alone still keeps the word out of
	// both rows.
	var lookupID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO lookups (owner_id, document_digest, device_id, word, selection, looked_up_at)
VALUES ($1, 'studyevevidenceprescreened', $2, 'Haus', 'Haus', $3)
RETURNING id::text`, owner.ID, device.ID, lookedUpAt).Scan(&lookupID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO lookup_resolutions (lookup_id, analysis_run_id, unit_id, span_start, span_end, sentence_ordinal, token_ordinal)
VALUES ($1, $2, $3, 0, 4, 0, 0)`, lookupID, runID, evidenceUnit)
	require.NoError(t, err)

	// Its Primer card was first answered Already known after the Lookup and
	// before the Encounter, so the primed split alone would count the Lookup as
	// not primed and the Encounter as primed.
	materialID, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "haus", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	var batchID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at)
VALUES ($1, 'de', CURRENT_DATE, 'taken', $2, $2)
RETURNING id::text`, owner.ID, answeredAt).Scan(&batchID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, lexical_discriminator, material_id, "position", first_answer, first_answered_at)
VALUES ($1, $2, 'de', 'haus', 'NOUN', '', $3, 0, 'already-known', $4)`, owner.ID, batchID, materialID, answeredAt)
	require.NoError(t, err)

	facts, err := store.StudyEvidence(ctx, owner.ID, "de")
	require.NoError(t, err)
	tallies := facts.Tallies()
	require.Equal(t, domain.StudyEvidenceTally{Encounters: 1}, tallies[domain.StudyEvidenceRowNotInStudyNotPrimed],
		"the other word still counts, and the answered word counts in neither row")
	require.Equal(t, domain.StudyEvidenceTally{}, tallies[domain.StudyEvidenceRowNotInStudyPrimed],
		"an answered word is not primed evidence")
}

// TestStudyEvidencePrimerAlreadyKnownReadReportsAFailedQuery holds the read's
// error path: a query that cannot run surfaces with what could not be read.
func TestStudyEvidencePrimerAlreadyKnownReadReportsAFailedQuery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	facts := &domain.StudyEvidenceFacts{Events: []domain.StudyEvidenceEvent{
		{Identity: domain.WordItem("de", "haus", "NOUN", "")},
	}}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	err := store.addStudyEvidencePrimerAlreadyKnown(canceled, facts, "owner", "de")
	require.Error(t, err)
	require.Contains(t, err.Error(), "list study primer already-known identities")
}

// TestStudyEvidencePrimedReadReportsAFailedQuery holds the read's error path:
// a query that cannot run surfaces with what could not be read.
func TestStudyEvidencePrimedReadReportsAFailedQuery(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	facts := &domain.StudyEvidenceFacts{Primed: domain.StudyEvidencePrimed{}}
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	err := store.addStudyEvidencePrimed(canceled, facts, "owner", "de")
	require.Error(t, err)
	require.Contains(t, err.Error(), "read the Primer cards' first answers")
}
