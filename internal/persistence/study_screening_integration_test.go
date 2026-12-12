//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// buildScreeningCounts builds the Book's vocabulary count projection, which the
// candidate read requires.
func buildScreeningCounts(t *testing.T, ctx context.Context, store *PostgresStore, owner string, book *upcomingBook) {
	t.Helper()
	tx, err := store.Pool().Begin(ctx)
	require.NoError(t, err)
	require.NoError(t, BuildVocabularyBrowseCountsTx(ctx, tx, owner, book.book.ID, book.source.ID, book.runID, book.corpus, "de"))
	require.NoError(t, tx.Commit(ctx))
}

// assertScreeningAmongMatches holds that the confirm step's identity-scoped
// read (#3828) finds exactly what the full candidate read finds for the same
// identities, with the same facts.
func assertScreeningAmongMatches(t *testing.T, ctx context.Context, store *PostgresStore, owner string, identities ...domain.StudyItem) {
	t.Helper()
	all, err := store.ListStudyScreeningCandidates(ctx, owner, "de")
	require.NoError(t, err)
	asked := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		asked[identity] = true
	}
	want := make([]domain.StudyScreeningCandidate, 0, len(identities))
	for _, candidate := range all {
		if asked[candidate.StudyItem] {
			want = append(want, candidate)
		}
	}
	got, err := store.screeningCandidatesAmong(ctx, owner, "de", identities)
	require.NoError(t, err)
	assert.ElementsMatch(t, want, got)
}

// TestListStudyProgressReadsAScreeningPlaceholderAsAwaitingItsFirstMaterial
// holds ADR 0179 §8: a Screening page's superseded placeholder is the word's
// first Study material waiting, not a correction, and the real material that
// replaces it completes the word without marking it corrected.
func TestListStudyProgressReadsAScreeningPlaceholderAsAwaitingItsFirstMaterial(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-first-material")
	require.NoError(t, err)

	answeredAt := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	due := domain.NextStudyDayStart(answeredAt)
	var placeholderID string
	require.NoError(t, store.Pool().QueryRow(ctx, `
INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, omission_reason, superseded_at)
VALUES($1, 'de', 'haus', 'NOUN', 'unpreparable', 'screening', $2)
RETURNING id::text`, owner.ID, answeredAt).Scan(&placeholderID))
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_progress(owner_id, language, canonical_lemma, upos, material_id, introduced_at, learned_meaning, state, due, stability, difficulty, scheduled_days, reps, last_review)
VALUES($1, 'de', 'haus', 'NOUN', $2, $3, 'haus', 'review', $4, 30, 5, 30, 1, $3)`,
		owner.ID, placeholderID, answeredAt, due)
	require.NoError(t, err)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word := progress[0]
	assert.True(t, word.Reintroducing, "the placeholder is superseded")
	assert.True(t, word.AwaitingFirstMaterial, "it is the word's first material waiting, not a correction")
	assert.False(t, word.Corrected())

	// The material prepared from Read text replaces the placeholder: the word
	// was never corrected, only answered Already known on a Screening page.
	_, err = store.Pool().Exec(ctx, `
INSERT INTO study_material(owner_id, language, canonical_lemma, upos, state, book_id, analysis_run_id, corpus_id, sentence_ordinal, token_ordinal, sentence, target_word, gloss, sentence_translation)
VALUES($1, 'de', 'haus', 'NOUN', 'ready', gen_random_uuid(), gen_random_uuid(), gen_random_uuid(), 0, 0, 'Anna ist nicht mit dem Haus.', 'Haus', 'house', 'Anna is not with the house.')`, owner.ID)
	require.NoError(t, err)
	require.NoError(t, store.CompleteStudyReintroductions(ctx, owner.ID, "de", due.Add(time.Hour)))

	progress, err = store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1)
	word = progress[0]
	assert.False(t, word.Reintroducing)
	assert.False(t, word.AwaitingFirstMaterial)
	assert.True(t, word.CorrectedAt.IsZero(), "a first material is not a correction")
	assert.False(t, word.Corrected())
}

// TestListStudyScreeningCandidatesReadsOnlyWordsMetInReadText holds the read
// behind a Screening page (ADR 0179 §3): the effective identities with an
// occurrence in the language's Read text, with their Personal analyzed-Book
// occurrences and the surface forms the floor sums. A word outside Read text,
// and one in another language, is absent.
func TestListStudyScreeningCandidatesReadsOnlyWordsMetInReadText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			// Hund leads on frequency alone, though Haus has more occurrences.
			return domain.StudyFrequencyTable{"hund": 4.5, "haus": 3.5}
		}
		return nil
	})
	owner, err := store.CreateUser(ctx, "study-screening-read")
	require.NoError(t, err)

	const text = "Haus Hauser Hund"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, owner.ID, "screening", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, "Haus Hauser", concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4}, concordanceToken{Surface: "Hauser", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 5, End: 11}),
		upcomingSentence("epub-unit-v1:0:chapter", 1, 12, "Hund", concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 12, End: 16}),
	})
	unitID, hausStart, hausEnd := book.sentenceBounds(t, 0)
	book.placeReadSpan(t, unitID, hausStart, hausEnd, 30, time.Now().UTC().Add(-time.Hour))
	buildScreeningCounts(t, ctx, store, owner.ID, book)

	byIdentity := func() map[domain.StudyItem]domain.StudyScreeningCandidate {
		t.Helper()
		candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
		require.NoError(t, err)
		indexed := make(map[domain.StudyItem]domain.StudyScreeningCandidate, len(candidates))
		for _, candidate := range candidates {
			indexed[candidate.StudyItem] = candidate
		}
		return indexed
	}

	haus, hund := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", "")
	t.Run("a word met in Read text is read with its occurrences and every distinct form", func(t *testing.T) {
		indexed := byIdentity()
		require.Contains(t, indexed, haus)
		assert.EqualValues(t, 2, indexed[haus].Occurrences)
		assert.ElementsMatch(t, []string{"Haus", "Hauser"}, indexed[haus].Forms)
		assert.True(t, indexed[haus].InReadText)
	})
	t.Run("a word outside Read text is absent", func(t *testing.T) {
		assert.NotContains(t, byIdentity(), hund)
		assertScreeningAmongMatches(t, ctx, store, owner.ID, haus, hund)
	})
	t.Run("another language and another learner read nothing", func(t *testing.T) {
		otherLanguage, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "it")
		require.NoError(t, err)
		assert.Empty(t, otherLanguage)
		otherOwner, err := store.CreateUser(ctx, "study-screening-other")
		require.NoError(t, err)
		none, err := store.ListStudyScreeningCandidates(ctx, otherOwner.ID, "de")
		require.NoError(t, err)
		assert.Empty(t, none)
	})

	t.Run("reading the next sentence adds its word", func(t *testing.T) {
		_, hundStart, hundEnd := book.sentenceBounds(t, 1)
		book.placeReadSpan(t, unitID, hundStart, hundEnd, 30, time.Now().UTC().Add(-time.Hour))
		indexed := byIdentity()
		require.Contains(t, indexed, hund)
		assert.EqualValues(t, 1, indexed[hund].Occurrences)
		assert.ElementsMatch(t, []string{"Hund"}, indexed[hund].Forms)

		ordered, err := store.screeningEligibleAmong(ctx, owner.ID, "de", []domain.StudyItem{haus, hund})
		require.NoError(t, err)
		require.Len(t, ordered, 2)
		assert.Equal(t, hund, ordered[0].StudyItem, "the higher-frequency word leads")
		assert.Equal(t, haus, ordered[1].StudyItem)
	})
	t.Run("an empty language reads nothing", func(t *testing.T) {
		candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "")
		require.NoError(t, err)
		assert.Empty(t, candidates)
	})
	t.Run("a canceled read fails", func(t *testing.T) {
		canceled, cancel := context.WithCancel(ctx)
		cancel()
		_, err := store.ListStudyScreeningCandidates(canceled, owner.ID, "de")
		require.Error(t, err)
	})
}

// seedScreeningWriteBook gives the learner Read text meeting Haus, Hund, Wiese
// and Baum, each above the store's stated frequency floor. It returns the mixed
// case's two words and the atomicity test's two words.
func seedScreeningWriteBook(t *testing.T, ctx context.Context, store *PostgresStore, suffix string) (owner string, haus, hund, wiese, baum domain.StudyItem) {
	t.Helper()
	store.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if language == "de" {
			return domain.StudyFrequencyTable{"haus": 5.0, "hund": 4.5, "wiese": 4.0, "baum": 3.5}
		}
		return nil
	})
	user, err := store.CreateUser(ctx, "study-screening-discard-"+suffix)
	require.NoError(t, err)
	const text = "Haus Hund Wiese Baum"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, user.ID, suffix, "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4},
			concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 5, End: 9},
			concordanceToken{Surface: "Wiese", Lemma: "wiese", Upos: "NOUN", Dependency: "root", Start: 10, End: 15},
			concordanceToken{Surface: "Baum", Lemma: "baum", Upos: "NOUN", Dependency: "root", Start: 16, End: 20},
		),
	})
	unitID, start, end := book.sentenceBounds(t, 0)
	book.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))
	buildScreeningCounts(t, ctx, store, user.ID, book)
	return user.ID, domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", ""),
		domain.WordItem("de", "wiese", "NOUN", ""), domain.WordItem("de", "baum", "NOUN", "")
}

// TestRecordStudyScreeningPageAppliesADiscardInTheSameWrite holds the page's
// mixed answers (ADR 0179 §10): the Already-known word enters Study, the
// Discard word gets the existing identity-keyed discard and no progress, a
// repeated and duplicated answer keeps the standing discard, and Restore makes
// the word eligible again.
func TestRecordStudyScreeningPageAppliesADiscardInTheSameWrite(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, haus, hund, _, _ := seedScreeningWriteBook(t, ctx, store, "mixed")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	answer := func(words, discarded []domain.StudyItem) domain.StudyScreeningAnswer {
		return domain.StudyScreeningAnswer{Words: words, Discarded: discarded, AnsweredAt: now}
	}

	skipped, err := store.RecordStudyScreeningPage(ctx, owner, "de", answer(
		[]domain.StudyItem{haus, hund}, []domain.StudyItem{hund},
	))
	require.NoError(t, err)
	assert.Empty(t, skipped)

	progress, err := store.ListStudyProgress(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "only the Already-known word enters Study")
	assert.Equal(t, haus, progress[0].StudyItem)
	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, events, 1)
	assert.Equal(t, haus, events[0].StudyItem)
	discards, err := store.ListStudyDiscards(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, hund, discards[0].StudyItem)
	assert.False(t, discards[0].RemovedProgress(), "a Screening word has no Study progress to remove")
	standing := discards[0].ID

	// A duplicate identity and a repeat keep the standing discard.
	stillSkipped, err := store.RecordStudyScreeningPage(ctx, owner, "de", answer(
		[]domain.StudyItem{hund, hund}, []domain.StudyItem{hund, hund},
	))
	require.NoError(t, err)
	assert.ElementsMatch(t, []domain.StudyItem{hund}, stillSkipped)
	discards, err = store.ListStudyDiscards(ctx, owner, "de")
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, standing, discards[0].ID)

	require.NoError(t, store.RestoreStudyDiscard(ctx, owner, standing, now.Add(time.Hour)))
	restoredSkipped, err := store.RecordStudyScreeningPage(ctx, owner, "de", answer([]domain.StudyItem{hund}, nil))
	require.NoError(t, err)
	assert.Empty(t, restoredSkipped, "a restored word is eligible again")
	progress, err = store.ListStudyProgress(ctx, owner, "de")
	require.NoError(t, err)
	assert.Len(t, progress, 2)

	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, err = store.RecordStudyScreeningPage(canceled, owner, "de", answer([]domain.StudyItem{haus}, nil))
	require.Error(t, err, "a canceled write fails before it writes anything")
}

// TestScreeningPageWordsFailsWhenItsEligibilityReadFails holds the page
// write's read error inside the transaction.
func TestScreeningPageWordsFailsWhenItsEligibilityReadFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-read-error")
	require.NoError(t, err)
	canceled, cancel := context.WithCancel(ctx)
	cancel()
	_, _, err = store.screeningPageWords(canceled, owner.ID, "de", []domain.StudyItem{domain.WordItem("de", "haus", "NOUN", "")})
	require.Error(t, err)
}

// TestRecordStudyScreeningPageRollsBackThePageWhenADiscardFails holds the
// page's one transaction with a Discard included: the Already-known word
// written before the failing discard rolls back with it, and no discard
// remains.
func TestRecordStudyScreeningPageRollsBackThePageWhenADiscardFails(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, _, _, wiese, baum := seedScreeningWriteBook(t, ctx, store, "atomic")

	_, err := store.Pool().Exec(ctx, `
CREATE FUNCTION reject_baum_discard() RETURNS trigger LANGUAGE plpgsql AS $$
BEGIN
  IF NEW.canonical_lemma = 'baum' THEN RAISE EXCEPTION 'rejected for the test'; END IF;
  RETURN NEW;
END $$;`)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx,
		`CREATE TRIGGER reject_baum_discard BEFORE INSERT ON study_discard FOR EACH ROW EXECUTE FUNCTION reject_baum_discard();`)
	require.NoError(t, err)
	t.Cleanup(func() {
		if _, err := store.Pool().Exec(context.Background(), `DROP TRIGGER IF EXISTS reject_baum_discard ON study_discard`); err != nil {
			t.Logf("drop the test trigger: %v", err)
		}
		if _, err := store.Pool().Exec(context.Background(), `DROP FUNCTION IF EXISTS reject_baum_discard()`); err != nil {
			t.Logf("drop the test trigger function: %v", err)
		}
	})

	_, err = store.RecordStudyScreeningPage(ctx, owner, "de", domain.StudyScreeningAnswer{
		Words: []domain.StudyItem{wiese, baum}, Discarded: []domain.StudyItem{baum},
		AnsweredAt: time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC),
	})
	require.Error(t, err)

	progress, err := store.ListStudyProgress(ctx, owner, "de")
	require.NoError(t, err)
	assert.Empty(t, progress, "the Already-known word rolled back with the failing discard")
	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	discards, err := store.ListStudyDiscards(ctx, owner, "de")
	require.NoError(t, err)
	assert.Empty(t, discards)
}

// TestListStudyScreeningCandidatesAppliesCorrectionsAndVocabularyEvidence holds
// that the read keeps the candidate projection's effective identities: a
// corrected token moves to the corrected lemma, an excluded occurrence is never
// met, and a person-entity token contributes nothing.
func TestListStudyScreeningCandidatesAppliesCorrectionsAndVocabularyEvidence(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-evidence")
	require.NoError(t, err)

	const text = "Weg Weg Anna"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, owner.ID, "evidence", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Weg", Lemma: "weg", Upos: "NOUN", Dependency: "root", Start: 0, End: 3},
			concordanceToken{Surface: "Weg", Lemma: "weg", Upos: "NOUN", Dependency: "root", Start: 4, End: 7},
			concordanceToken{Surface: "Anna", Lemma: "anna", Upos: "NOUN", Dependency: "root", Start: 8, End: 12},
		),
	})
	unitID, start, end := book.sentenceBounds(t, 0)
	book.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))

	_, err = store.Pool().Exec(ctx, `
INSERT INTO corpus_named_entities(owner_id,analysis_run_id,corpus_id,sentence_ordinal,type,first_word_ordinal,last_word_ordinal)
VALUES($1,$2,$3,0,'person',2,2)`, owner.ID, book.runID, book.corpus)
	require.NoError(t, err)

	_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
   canonical_lemma, normalization_profile, normalization_version)
VALUES ($1,$2,$3,$4,$5,0,3,'pfad','test','1')`, owner.ID, book.book.ID, book.corpus, book.runID, unitID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset, excluded)
VALUES ($1,$2,$3,$4,$5,4,7,true)`, owner.ID, book.book.ID, book.corpus, book.runID, unitID)
	require.NoError(t, err)
	buildScreeningCounts(t, ctx, store, owner.ID, book)

	candidates, err := store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	byIdentity := make(map[domain.StudyItem]domain.StudyScreeningCandidate, len(candidates))
	for _, candidate := range candidates {
		byIdentity[candidate.StudyItem] = candidate
	}
	require.Contains(t, byIdentity, domain.WordItem("de", "pfad", "NOUN", ""))
	assert.EqualValues(t, 1, byIdentity[domain.WordItem("de", "pfad", "NOUN", "")].Occurrences,
		"a correction moves the occurrence to the corrected identity")
	assert.NotContains(t, byIdentity, domain.WordItem("de", "weg", "NOUN", ""),
		"the excluded occurrence was the identity's only one left")
	assert.NotContains(t, byIdentity, domain.WordItem("de", "anna", "NOUN", ""),
		"a person-entity word without a correction is not vocabulary evidence")
	evidence := []domain.StudyItem{
		domain.WordItem("de", "pfad", "NOUN", ""), domain.WordItem("de", "weg", "NOUN", ""),
		domain.WordItem("de", "anna", "NOUN", ""), domain.WordItem("de", "mensch", "NOUN", ""),
	}
	assertScreeningAmongMatches(t, ctx, store, owner.ID, evidence...)

	// A correction that names the person-entity occurrence a word makes it
	// vocabulary evidence, as selection.Effective does (ADR 0148).
	_, err = store.Pool().Exec(ctx, `
INSERT INTO occurrence_lemma_corrections
  (owner_id, book_id, corpus_id, analysis_run_id, source_document_id, start_offset, end_offset,
   canonical_lemma, normalization_profile, normalization_version)
VALUES ($1,$2,$3,$4,$5,8,12,'mensch','test','1')`, owner.ID, book.book.ID, book.corpus, book.runID, unitID)
	require.NoError(t, err)
	buildScreeningCounts(t, ctx, store, owner.ID, book)
	candidates, err = store.ListStudyScreeningCandidates(ctx, owner.ID, "de")
	require.NoError(t, err)
	byIdentity = make(map[domain.StudyItem]domain.StudyScreeningCandidate, len(candidates))
	for _, candidate := range candidates {
		byIdentity[candidate.StudyItem] = candidate
	}
	require.Contains(t, byIdentity, domain.WordItem("de", "mensch", "NOUN", ""))
	assert.EqualValues(t, 1, byIdentity[domain.WordItem("de", "mensch", "NOUN", "")].Occurrences)
	assertScreeningAmongMatches(t, ctx, store, owner.ID, evidence...)
}

// TestRecordStudyScreeningPageAnswersAWordNotYet holds the store's Not yet
// answer (ADR 0179 §9): it is stored in the page's transaction, writes no Study
// progress, and removes the word from that learner's Screening while another
// learner still reads it.
func TestRecordStudyScreeningPageAnswersAWordNotYet(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-not-yet")
	require.NoError(t, err)

	const text = "Haus Hund"
	unit := concordanceUnit(0, "chapter", text, 0, uint64(len(text)))
	book := newUpcomingBook(t, ctx, store, owner.ID, "notyet", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4},
			concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 5, End: 9},
		),
	})
	unitID, start, end := book.sentenceBounds(t, 0)
	book.placeReadSpan(t, unitID, start, end, 30, time.Now().UTC().Add(-time.Hour))
	buildScreeningCounts(t, ctx, store, owner.ID, book)

	otherOwner, err := store.CreateUser(ctx, "study-screening-not-yet-other")
	require.NoError(t, err)
	otherBook := newUpcomingBook(t, ctx, store, otherOwner.ID, "notyetother", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence("epub-unit-v1:0:chapter", 0, 0, text,
			concordanceToken{Surface: "Haus", Lemma: "haus", Upos: "NOUN", Dependency: "root", Start: 0, End: 4},
			concordanceToken{Surface: "Hund", Lemma: "hund", Upos: "NOUN", Dependency: "root", Start: 5, End: 9},
		),
	})
	otherUnitID, otherStart, otherEnd := otherBook.sentenceBounds(t, 0)
	otherBook.placeReadSpan(t, otherUnitID, otherStart, otherEnd, 30, time.Now().UTC().Add(-time.Hour))
	buildScreeningCounts(t, ctx, store, otherOwner.ID, otherBook)

	haus, hund := domain.WordItem("de", "haus", "NOUN", ""), domain.WordItem("de", "hund", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	answer := domain.StudyScreeningAnswer{Words: []domain.StudyItem{haus, hund}, NotYet: []domain.StudyItem{hund}, AnsweredAt: now}
	skipped, err := store.RecordStudyScreeningPage(ctx, owner.ID, "de", answer)
	require.NoError(t, err)
	assert.Empty(t, skipped)

	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, progress, 1, "Not yet writes no Study progress")
	assert.Equal(t, "haus", progress[0].CanonicalLemma)

	var lemma, language string
	var answeredAt time.Time
	require.NoError(t, store.Pool().QueryRow(ctx, `
SELECT canonical_lemma, language, answered_at FROM study_screening_not_yet
 WHERE owner_id=$1 AND upos='NOUN' AND lexical_discriminator=''`, owner.ID).Scan(&lemma, &language, &answeredAt))
	assert.Equal(t, "hund", lemma)
	assert.Equal(t, "de", language)
	assert.True(t, now.Equal(answeredAt), "the answer keeps the confirmation's time")

	byIdentity := func(ownerID string) map[domain.StudyItem]bool {
		t.Helper()
		candidates, err := store.ListStudyScreeningCandidates(ctx, ownerID, "de")
		require.NoError(t, err)
		indexed := make(map[domain.StudyItem]bool, len(candidates))
		for _, candidate := range candidates {
			indexed[candidate.StudyItem] = true
		}
		return indexed
	}
	assert.NotContains(t, byIdentity(owner.ID), hund, "a word answered Not yet never returns to Screening")
	assert.Contains(t, byIdentity(owner.ID), haus, "the eligibility read still sees the screened word")
	assert.Contains(t, byIdentity(otherOwner.ID), hund, "another learner's answer removes nothing from this learner")
	assertScreeningAmongMatches(t, ctx, store, owner.ID, haus, hund)
	assertScreeningAmongMatches(t, ctx, store, otherOwner.ID, haus, hund)

	again, err := store.RecordStudyScreeningPage(ctx, owner.ID, "de", answer)
	require.NoError(t, err)
	assert.ElementsMatch(t, answer.Words, again, "a repeat is skipped, not failed")
	var answers int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_screening_not_yet WHERE owner_id=$1`, owner.ID).Scan(&answers))
	assert.Equal(t, 1, answers, "a repeat writes no second row")
}

// TestStudyScreeningNotYetIsOneAnswerPerIdentity holds the new table's key
// (ADR 0179 §11): one Not yet answer per identity per learner, and the identity
// keeps the word's shape as Study progress does.
func TestStudyScreeningNotYetIsOneAnswerPerIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "study-screening-not-yet-unique")
	require.NoError(t, err)

	_, err = store.Pool().Exec(ctx, `INSERT INTO study_screening_not_yet (owner_id, language, canonical_lemma, upos, answered_at)
VALUES ($1, 'de', 'haus', 'NOUN', now())`, owner.ID)
	require.NoError(t, err)
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_screening_not_yet (owner_id, language, canonical_lemma, upos, answered_at)
VALUES ($1, 'de', 'haus', 'NOUN', now())`, owner.ID)
	require.Error(t, err, "a second answer for the identity is rejected")

	// The generated insert keeps the first answer rather than failing a page.
	params := sqlcgen.InsertStudyScreeningNotYetParams{
		Owner: owner.ID, Language: "de", CanonicalLemma: "hund", Upos: "NOUN", AnsweredAt: time.Now().UTC(),
	}
	require.NoError(t, store.queries().InsertStudyScreeningNotYet(ctx, params))
	require.NoError(t, store.queries().InsertStudyScreeningNotYet(ctx, params), "a repeated answer is harmless")
	var answers int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_screening_not_yet WHERE owner_id=$1 AND canonical_lemma='hund'`, owner.ID).Scan(&answers))
	assert.Equal(t, 1, answers)

	// An Idiom leaves upos empty; a word keeps it.
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, answered_at)
VALUES ($1, 'idiom', 'de', 'ins gras beissen', '', now())`, owner.ID)
	require.NoError(t, err, "an Idiom has no part of speech")
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, answered_at)
VALUES ($1, 'word', 'de', 'no upos', '', now())`, owner.ID)
	require.Error(t, err, "a word without a part of speech is rejected")
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_screening_not_yet (owner_id, item_kind, language, canonical_lemma, upos, lexical_discriminator, answered_at)
VALUES ($1, 'idiom', 'de', 'ins gras beissen', '', 'x', now())`, owner.ID)
	require.Error(t, err, "an Idiom keeps an empty discriminator")
}

// TestScreeningLemmaOccurrencesReportsAFailedRead holds that a failed lemma-wide
// count fails the Screening read instead of ranking every share as zero
// (ADR 0181 §1).
func TestScreeningLemmaOccurrencesReportsAFailedRead(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	cancelled, cancel := context.WithCancel(ctx)
	cancel()

	words := []domain.StudyItem{domain.WordItem("de", "haus", "NOUN", "")}
	_, err := screeningLemmaOccurrences(cancelled, "00000000-0000-0000-0000-000000000001", "de", words, store.screeningLibraryLemmaCount)
	require.ErrorContains(t, err, "list Screening lemma occurrences")
	_, err = screeningLemmaOccurrences(cancelled, "00000000-0000-0000-0000-000000000001", "de", words, store.screeningPageLemmaCount)
	require.ErrorContains(t, err, "list the page's Screening lemma occurrences")
}
