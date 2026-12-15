//go:build integration

package persistence

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// preScreenWithMaterials marks the given Primer cards' words Already known, so
// they are Pre-screened words (ADR 0190 §5, ADR 0191 §4). The card-level
// pre-screen write is gone (#4088): these read-path fixtures set the card rows
// as a confirmed Coming-up Checklist page records them.
func preScreenWithMaterials(t *testing.T, ctx context.Context, store *PostgresStore, owner string, now time.Time, items []domain.StudyBatchItem) {
	t.Helper()
	session, err := store.StartStudyPrimerSession(ctx, owner, "de", domain.PrimerSpanDefault, now, items)
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(ctx, owner, "de", session.ID)
	require.NoError(t, err)
	require.Len(t, cards, len(items))
	for _, card := range cards {
		_, err := store.Pool().Exec(ctx, `
UPDATE study_primer_card
   SET checked_at = $1, first_answer = 'already-known', first_answered_at = $1, updated_at = $1
 WHERE owner_id = $2 AND id = $3`, now.UTC(), owner, card.ID)
		require.NoError(t, err)
	}
}

// preScreenWord marks the words Already known on a Primer card, reserving
// pending material for each.
func preScreenWord(t *testing.T, ctx context.Context, store *PostgresStore, owner string, now time.Time, words ...domain.StudyItem) {
	t.Helper()
	items := make([]domain.StudyBatchItem, 0, len(words))
	for _, word := range words {
		material, created, err := store.ReserveStudyMaterial(ctx, owner, word)
		require.NoError(t, err)
		require.True(t, created)
		items = append(items, domain.StudyBatchItem{StudyItem: word, MaterialID: material})
	}
	preScreenWithMaterials(t, ctx, store, owner, now, items)
}

// preScreenReadyMaterial gives a word ready material taken from the given
// occurrence.
func preScreenReadyMaterial(t *testing.T, ctx context.Context, store *PostgresStore, owner string, word domain.StudyItem, ref domain.StudyOccurrenceRef) string {
	t.Helper()
	id, created, err := store.ReserveStudyMaterial(ctx, owner, word)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner, id, domain.StudyMaterialReadyContent{
		BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
		Sentence: "Das Haus steht am Ende.", TargetWord: word.CanonicalLemma,
		Gloss: "a building", SentenceTranslation: "The house is at the end.",
	}))
	return id
}

// preScreenedBook seeds one German sentence in a Book and returns the
// occurrence of each word in it.
func preScreenedBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, suffix string) (*upcomingBook, []domain.StudyOccurrenceRef) {
	t.Helper()
	const text = "Haus Hund Tisch"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, owner, suffix, "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4},
			concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 5, End: 9},
			concordanceToken{Surface: "Tisch", Lemma: "tisch", Upos: "NOUN", Dependency: "root", Start: 10, End: 15},
		),
	})
	unitID, start, end := book.sentenceBounds(t, 0)
	book.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))
	return book, []domain.StudyOccurrenceRef{
		{BookID: book.book.ID, AnalysisRunID: book.runID, CorpusID: book.corpus, SentenceOrdinal: 0, TokenOrdinal: 0},
		{BookID: book.book.ID, AnalysisRunID: book.runID, CorpusID: book.corpus, SentenceOrdinal: 0, TokenOrdinal: 1},
		{BookID: book.book.ID, AnalysisRunID: book.runID, CorpusID: book.corpus, SentenceOrdinal: 0, TokenOrdinal: 2},
	}
}

// TestListStudyPreScreenedWordsReadsOnlyWholeReadSentences holds the entry
// condition: a word is met when an occurrence's sentence is Read text, not when
// the span only touches the token (ADR 0159, ADR 0190 §5).
func TestListStudyPreScreenedWordsReadsOnlyWholeReadSentences(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-read")
	require.NoError(t, err)

	const text = "Haus Hund"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, owner.ID, "prescreened", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4},
			concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 5, End: 9},
		),
	})
	unitID, _, _ := book.sentenceBounds(t, 0)
	// A span over the word alone touches the sentence but does not cover it.
	book.placeReadSpan(t, unitID, 0, 4, 30, time.Now().UTC().Add(-time.Hour))
	haus, hund := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	preScreenWord(t, ctx, store, owner.ID, now, haus, hund)

	words, err := store.ListStudyPreScreenedWords(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, words, 2)
	for _, word := range words {
		assert.Empty(t, word.Occurrences, "a token-only span leaves the sentence unread")
		assert.False(t, word.InStudy)
		assert.False(t, word.HasResolvedLookup)
	}

	// Covering the sentence makes both words met in Read text.
	book.placeReadSpan(t, unitID, 0, 9, 30, time.Now().UTC().Add(-30*time.Minute))
	words, err = store.ListStudyPreScreenedWords(ctx, owner.ID, "de")
	require.NoError(t, err)
	byIdentity := make(map[domain.StudyItem]domain.StudyPreScreenedWord, len(words))
	for _, word := range words {
		byIdentity[word.StudyItem] = word
	}
	require.Contains(t, byIdentity, haus)
	require.Contains(t, byIdentity, hund)
	assert.Equal(t, book.book.ID, byIdentity[haus].Occurrences[0].BookID)
	assert.Equal(t, book.runID, byIdentity[haus].Occurrences[0].AnalysisRunID)
	assert.Equal(t, book.corpus, byIdentity[haus].Occurrences[0].CorpusID)
	assert.Equal(t, int64(1), byIdentity[hund].Occurrences[0].TokenOrdinal)

	none, err := store.ListStudyPreScreenedWords(ctx, owner.ID, "it")
	require.NoError(t, err)
	assert.Empty(t, none, "another language reads nothing")
}

// TestTakeStudyBatchSkipsAPreScreenedWord holds the batch write's recheck: a
// word answered Already known after the batch was chosen is Pre-screened by the
// time the batch is taken, so the write skips it transactionally instead of
// introducing it as new (ADR 0190 §5).
func TestTakeStudyBatchSkipsAPreScreenedWord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-batch")
	require.NoError(t, err)
	_, refs := preScreenedBook(t, ctx, store, owner.ID, "batch")
	haus, hund := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", "")
	hausMaterial := preScreenReadyMaterial(t, ctx, store, owner.ID, haus, refs[0])
	hundMaterial := preScreenReadyMaterial(t, ctx, store, owner.ID, hund, refs[1])
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	// The batch was chosen with both words, then the learner answered haus
	// Already known on a Primer card.
	preScreenWithMaterials(t, ctx, store, owner.ID, now, []domain.StudyBatchItem{{StudyItem: haus, MaterialID: hausMaterial}})

	introduced, err := store.TakeStudyBatch(ctx, owner.ID, "de", domain.StudyDay(now), now, 2, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: hausMaterial},
		{StudyItem: hund, MaterialID: hundMaterial},
	})
	require.NoError(t, err)
	require.Len(t, introduced, 1, "the Pre-screened word is skipped")
	assert.Equal(t, hund, introduced[0].StudyItem)
	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	assert.Equal(t, hund, progress[0].StudyItem, "no progress is written for the Pre-screened word")
}

// TestRecordStudyPreScreenedEntrancesWritesScreeningShape holds the entry's
// stored shape (ADR 0190 §5, ADR 0179 §6): Mature progress at the shared
// spread's next Study day, a superseded placeholder, an Already-known event
// with source priming, and no second write on a rerun.
func TestRecordStudyPreScreenedEntrancesWritesScreeningShape(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-entry")
	require.NoError(t, err)
	_, _ = preScreenedBook(t, ctx, store, owner.ID, "entry")
	haus := domain.WordItem("de", "haus", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	preScreenWord(t, ctx, store, owner.ID, now, haus)

	entered, err := store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus}, now)
	require.NoError(t, err)
	require.Len(t, entered, 1)
	assert.False(t, entered[0].MaterialKept, "pending Primer material cannot serve")

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word := progress[0]
	assert.True(t, domain.IsStudyMature(word))
	assert.Equal(t, domain.StudyStateReview, word.Memory.State)
	assert.EqualValues(t, domain.StudyAlreadyKnownDays, word.Memory.ScheduledDays)
	assert.EqualValues(t, 1, word.Memory.Reps)
	assert.Equal(t, "haus", word.LearnedMeaning)
	assert.True(t, domain.NextStudyDayStart(now).Equal(word.Memory.Due))
	assert.True(t, word.Screened, "a priming claim never counts against the new-word allowance")
	assert.True(t, word.AwaitingFirstMaterial)
	assert.True(t, word.Reintroducing, "its placeholder is superseded")

	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, domain.StudyAlreadyKnownPriming, events[0].Source)
	assert.Equal(t, progress[0].ID, events[0].ProgressID)

	again, err := store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus}, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, again, "a word already in study is untouched")
}

// TestRecordStudyPreScreenedEntrancesKeepsAReadMaterialAndReplacesAnother holds
// ADR 0190 §5 and ADR 0179 §8: ready material whose sentence the learner read
// serves the first review, while material from another sentence is replaced so
// the first material is prepared from Read text.
func TestRecordStudyPreScreenedEntrancesKeepsAReadMaterialAndReplacesAnother(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-material")
	require.NoError(t, err)
	_, occurrences := preScreenedBook(t, ctx, store, owner.ID, "material")
	haus, hund := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	read := occurrences[0]
	keptID := preScreenReadyMaterial(t, ctx, store, owner.ID, haus, read)
	unread := read
	unread.SentenceOrdinal = 99
	replacedID := preScreenReadyMaterial(t, ctx, store, owner.ID, hund, unread)
	preScreenWithMaterials(t, ctx, store, owner.ID, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: keptID}, {StudyItem: hund, MaterialID: replacedID},
	})

	entered, err := store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus, hund}, now)
	require.NoError(t, err)
	require.Len(t, entered, 2)
	kept := make(map[domain.StudyItem]bool, len(entered))
	for _, entrance := range entered {
		kept[entrance.StudyItem] = entrance.MaterialKept
	}
	assert.True(t, kept[haus], "the read sentence's material is kept")
	assert.False(t, kept[hund], "material from another sentence is replaced")

	material, err := store.ListCurrentStudyMaterial(ctx, owner.ID, "de")
	require.NoError(t, err)
	current := make(map[domain.StudyItem]string, len(material))
	for _, item := range material {
		current[item.StudyItem] = item.ID
	}
	assert.Equal(t, keptID, current[haus])
	assert.NotContains(t, current, hund, "the replaced material is superseded")
	assert.NotEqual(t, replacedID, current[hund])

	// Completing reintroductions moves the kept material onto the word as its
	// first material, with no Corrected mark.
	require.NoError(t, store.CompleteStudyReintroductions(ctx, owner.ID, "de", now.Add(time.Hour)))
	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	byIdentity := make(map[domain.StudyItem]domain.StudyProgress, len(progress))
	for _, word := range progress {
		byIdentity[word.StudyItem] = word
	}
	assert.Equal(t, keptID, byIdentity[haus].MaterialID)
	assert.False(t, byIdentity[haus].AwaitingFirstMaterial)
	assert.True(t, byIdentity[haus].CorrectedAt.IsZero())
	assert.NotEqual(t, replacedID, byIdentity[hund].MaterialID)
	assert.True(t, byIdentity[hund].AwaitingFirstMaterial, "the replaced material is prepared again from Read text")
}

// TestRecordStudyPreScreenedEntrancesSkipsACancelledOrStudiedWord holds the
// live recheck: a resolved Lookup cancels the pre-screen, and a word already in
// study is left untouched (ADR 0190 §5).
func TestRecordStudyPreScreenedEntrancesSkipsACancelledOrStudiedWord(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-cancel")
	require.NoError(t, err)
	_, occurrences := preScreenedBook(t, ctx, store, owner.ID, "cancel")
	haus, hund, tisch := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", ""), domain.WordItem("de", "tisch", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	hausMaterial, created, err := store.ReserveStudyMaterial(ctx, owner.ID, haus)
	require.NoError(t, err)
	require.True(t, created)
	tischMaterial, created, err := store.ReserveStudyMaterial(ctx, owner.ID, tisch)
	require.NoError(t, err)
	require.True(t, created)
	hundMaterial := preScreenReadyMaterial(t, ctx, store, owner.ID, hund, occurrences[1])
	_, err = store.IntroduceStudyWord(ctx, owner.ID, "de", now, domain.StudyBatchItem{StudyItem: hund, MaterialID: hundMaterial})
	require.NoError(t, err)
	preScreenWithMaterials(t, ctx, store, owner.ID, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: hausMaterial},
		{StudyItem: hund, MaterialID: hundMaterial},
		{StudyItem: tisch, MaterialID: tischMaterial},
	})

	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "pre-screened-cancel-device", "keyhash")
	require.NoError(t, err)
	lookupBook := seedStudiedLookupBook(t, ctx, store, owner.ID, "Lookup", "lookup", "prescreenedcancellookup", "haus")
	recordLookups(t, ctx, store, owner.ID, device.ID, "prescreenedcancellookup", domain.Lookup{Word: "Haus", LookedUpAt: now})
	resolveLookup(t, ctx, store, owner.ID, "prescreenedcancellookup", "Haus", lookupBook)

	words, err := store.ListStudyPreScreenedWords(ctx, owner.ID, "de")
	require.NoError(t, err)
	byIdentity := make(map[domain.StudyItem]domain.StudyPreScreenedWord, len(words))
	for _, word := range words {
		byIdentity[word.StudyItem] = word
	}
	assert.True(t, byIdentity[haus].HasResolvedLookup, "the Lookup is read")
	assert.False(t, domain.StudyPreScreenedEnters(byIdentity[haus]), "a looked-up word lapses")
	assert.True(t, byIdentity[hund].InStudy, "the introduced word is in study")
	assert.False(t, domain.StudyPreScreenedEnters(byIdentity[hund]), "a studied word is untouched")
	assert.True(t, domain.StudyPreScreenedEnters(byIdentity[tisch]), "the Encounter-only control word enters")

	entered, err := store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus, hund, tisch}, now)
	require.NoError(t, err)
	require.Equal(t, []domain.StudyPreScreenedEntrance{{StudyItem: tisch}}, entered,
		"the Lookup, not a missing Encounter, blocks the looked-up word in the same plan")
	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Len(t, progress, 2, "only the ordinary introduction and the control word are in study")
	for _, word := range progress {
		assert.NotEqual(t, haus, word.StudyItem, "the looked-up word gains no Study progress")
	}
	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, events, 1, "the looked-up word records no Already-known event")
	assert.Equal(t, tisch, events[0].StudyItem, "only the Encounter-only control word enters as Already known")
	var placeholders int
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT count(*) FROM study_material
 WHERE owner_id=$1 AND canonical_lemma='hund' AND omission_reason='screening'`, owner.ID).Scan(&placeholders))
	assert.Zero(t, placeholders, "the skipped word leaves no placeholder behind")
}

// TestListStudyPlanningTargetsIncludesAPreScreenedOnlyLanguage holds the day
// rollover's booklet: a language whose only claim is a Pre-screened word is
// planned, so the rollover reconciles it (ADR 0190 §5).
func TestListStudyPlanningTargetsIncludesAPreScreenedOnlyLanguage(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-target")
	require.NoError(t, err)
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	preScreenWord(t, ctx, store, owner.ID, now, domain.WordItem("de", "haus", "NOUN", ""))

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Empty(t, progress, "a pre-screen writes no Study progress")

	targets, err := store.ListStudyPlanningTargets(ctx)
	require.NoError(t, err)
	assert.Contains(t, targets, StudyPlanningTarget{Owner: owner.ID, Language: "de"})
}

// TestRecordStudyPreScreenedEntrancesSharesScreeningFirstReviewDay holds
// ADR 0190 §6: a Study day full of screened first reviews moves the Pre-screened
// word to the next day.
func TestRecordStudyPreScreenedEntrancesSharesScreeningFirstReviewDay(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-spread")
	require.NoError(t, err)
	_, _ = preScreenedBook(t, ctx, store, owner.ID, "spread")
	haus := domain.WordItem("de", "haus", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	preScreenWord(t, ctx, store, owner.ID, now, haus)

	firstDay := domain.NextStudyDayStart(now)
	_, err = store.Pool().Exec(ctx, `
WITH made AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason, superseded_at, created_at, updated_at)
  SELECT $1, 'de', 'screened'||i, 'NOUN', 'unpreparable', 'screening', $2, $2, $2
    FROM generate_series(1, $3) i
  RETURNING id, canonical_lemma
)
INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
SELECT $1, 'de', canonical_lemma, 'NOUN', id, $2, canonical_lemma, 'review', $4, 21, 5, 21, 1, $2
  FROM made`, owner.ID, now, domain.ScreeningFirstReviewsPerDay, firstDay)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, progress_id, material_id, source, answered_at, study_day)
SELECT p.owner_id, p.item_kind, p.language, p.canonical_lemma, p.upos, p.id, p.material_id, 'screening', $2, $3::date
  FROM study_progress p
 WHERE p.owner_id = $1 AND p.canonical_lemma LIKE 'screened%'`, owner.ID, now, domain.StudyDay(now))
	require.NoError(t, err)

	entered, err := store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus}, now)
	require.NoError(t, err)
	require.Len(t, entered, 1)
	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	var due time.Time
	for _, word := range progress {
		if word.StudyItem == haus {
			due = word.Memory.Due
		}
	}
	assert.True(t, domain.NextStudyDayStart(firstDay).Equal(due), "the full day moves the entry to the following Study day")
}

// seedFirstReviewLoad gives a language count words already entered from the
// given source, all due on day, so a writer reads the shared first-review load.
func seedFirstReviewLoad(t *testing.T, ctx context.Context, store *PostgresStore, owner string, now, day time.Time, source domain.StudyAlreadyKnownSource, prefix string, count int) {
	t.Helper()
	_, err := store.Pool().Exec(ctx, `
WITH made AS (
  INSERT INTO study_material (owner_id, language, canonical_lemma, upos, state, omission_reason, superseded_at, created_at, updated_at)
  SELECT $1, 'de', $5||i, 'NOUN', 'unpreparable', 'screening', $2, $2, $2
    FROM generate_series(1, $6) i
  RETURNING id, canonical_lemma
), inserted AS (
  INSERT INTO study_progress (owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
  SELECT $1, 'de', canonical_lemma, 'NOUN', id, $2, canonical_lemma, 'review', $3, 21, 5, 21, 1, $2
    FROM made
  RETURNING id, canonical_lemma, material_id
)
INSERT INTO study_already_known_event (owner_id, item_kind, language, canonical_lemma, upos, progress_id, material_id, source, answered_at, study_day)
SELECT $1, 'word', 'de', canonical_lemma, 'NOUN', id, material_id, $4, $2, $7::date
  FROM inserted`, owner, now, day, string(source), prefix, count, domain.StudyDay(now))
	require.NoError(t, err)
}

// TestRecordStudyPreScreenedEntrancesAndScreeningShareTheDayUnderRace holds
// ADR 0190 §6 and the lock both writers take: a concurrent Pre-screened entry
// and Screening page, each with one word, fill the fortieth place on the next
// Study day and move the other to the following day, whichever runs first.
func TestRecordStudyPreScreenedEntrancesAndScreeningShareTheDayUnderRace(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"haus": 5.0, "tisch": 5.0}
		}
		return nil
	})
	owner, err := store.CreateUser(ctx, "pre-screened-race")
	require.NoError(t, err)
	book, _ := preScreenedBook(t, ctx, store, owner.ID, "race")
	buildScreeningCounts(t, ctx, store, owner.ID, book)
	haus, tisch := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "tisch", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	firstDay := domain.NextStudyDayStart(now)
	preScreenWord(t, ctx, store, owner.ID, now, haus)
	// Mixed sources fill all but one place of the next Study day.
	seedFirstReviewLoad(t, ctx, store, owner.ID, now, firstDay, domain.StudyAlreadyKnownScreening, "seed-screened-", 20)
	seedFirstReviewLoad(t, ctx, store, owner.ID, now, firstDay, domain.StudyAlreadyKnownPriming, "seed-primed-", 19)

	var entryErr, pageErr error
	var skipped []domain.StudyItem
	var wait sync.WaitGroup
	wait.Add(2)
	go func() {
		defer wait.Done()
		_, entryErr = store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus}, now)
	}()
	go func() {
		defer wait.Done()
		skipped, pageErr = store.RecordStudyScreeningPage(ctx, owner.ID, "de", domain.StudyScreeningAnswer{
			Words: []domain.StudyItem{tisch}, AnsweredAt: now,
		})
	}()
	wait.Wait()
	require.NoError(t, entryErr)
	require.NoError(t, pageErr)
	assert.Empty(t, skipped)

	rows, err := store.Pool().Query(ctx, `
SELECT (p.due AT TIME ZONE 'Europe/Berlin')::date::text AS study_day, count(*)
  FROM study_progress p
  JOIN study_already_known_event e ON e.owner_id = p.owner_id AND e.progress_id = p.id
 WHERE p.owner_id = $1 AND p.language = 'de' AND e.source IN ('screening', 'priming')
 GROUP BY 1`, owner.ID)
	require.NoError(t, err)
	defer rows.Close()
	days := make(map[string]int)
	total := 0
	for rows.Next() {
		var day string
		var count int
		require.NoError(t, rows.Scan(&day, &count))
		days[day] = count
		total += count
	}
	require.NoError(t, rows.Err())
	assert.Equal(t, 41, total, "both writers' words are stored")
	assert.Equal(t, 40, days[domain.StudyDay(firstDay)], "the shared cap holds the first day")
	assert.Equal(t, 1, days[domain.StudyDay(domain.NextStudyDayStart(firstDay))], "the loser of the race moves to the next day")
}

// TestRecordStudyPreScreenedEntrancesRollsBackOnAFailedWrite holds the entry's
// one transaction: a failing event write leaves no placeholder, progress or
// event behind.
func TestRecordStudyPreScreenedEntrancesRollsBackOnAFailedWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pre-screened-rollback")
	require.NoError(t, err)
	_, _ = preScreenedBook(t, ctx, store, owner.ID, "rollback")
	haus := domain.WordItem("de", "haus", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	preScreenWord(t, ctx, store, owner.ID, now, haus)

	_, err = store.Pool().Exec(ctx, `
CREATE FUNCTION reject_priming_event() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.source = 'priming' THEN RAISE EXCEPTION 'rejected for the test'; END IF;
  RETURN NEW;
END $$;`)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `CREATE TRIGGER reject_priming_event BEFORE INSERT ON study_already_known_event FOR EACH ROW EXECUTE FUNCTION reject_priming_event();`)
	require.NoError(t, err)
	t.Cleanup(func() {
		if _, err := store.Pool().Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_priming_event ON study_already_known_event`); err != nil {
			t.Logf("drop the test trigger: %v", err)
		}
		if _, err := store.Pool().Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_priming_event()`); err != nil {
			t.Logf("drop the test trigger function: %v", err)
		}
	})

	_, err = store.RecordStudyPreScreenedEntrances(ctx, owner.ID, "de", []domain.StudyItem{haus}, now)
	require.Error(t, err)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "the progress rolled back with the failed event")
	var placeholders int
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT count(*) FROM study_material
 WHERE owner_id=$1 AND canonical_lemma='haus' AND omission_reason='screening'`, owner.ID).Scan(&placeholders))
	assert.Zero(t, placeholders, "the placeholder rolled back")
	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
}
