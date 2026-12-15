//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyPrimerSignalsCountsTheSpanFromTheReadingPosition holds the Primer
// read to the Upcoming text's start and counting rule (ADR 0178 §3): each
// word's count and first position come from the text after the Reading
// position, and the count agrees with the Upcoming text when every occurrence
// lies inside the Primer span.
func TestStudyPrimerSignalsCountsTheSpanFromTheReadingPosition(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primersignals")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "primersignals", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins alt zwei neu drei neu vier neu fünf", 0, 44)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
			upcomingSentence(unit, 2, 18, "neu drei", noun("neu", 18, 21), noun("drei", 22, 26)),
			upcomingSentence(unit, 3, 27, "neu vier", noun("neu", 27, 30), noun("vier", 31, 35)),
			upcomingSentence(unit, 4, 36, "neu fünf", noun("neu", 36, 39), noun("fünf", 40, 44)),
		})

	t.Run("no anchor counts from the Book's beginning", func(t *testing.T) {
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		require.Equal(t, f.book.ID, signals.Source.BookID)
		assert.Equal(t, domain.StudyPrimerSignal{Count: 2, First: 0}, signals.Words[f.word("alt")])
		assert.Equal(t, domain.StudyPrimerSignal{Count: 1, First: 1}, signals.Words[f.word("eins")])
		assert.Equal(t, domain.StudyPrimerSignal{Count: 3, First: 4}, signals.Words[f.word("neu")],
			"the first occurrence is its position among the counted word tokens")
	})

	t.Run("the count agrees with the Upcoming text", func(t *testing.T) {
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		reading, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		for item, signal := range signals.Words {
			assert.Equal(t, reading.UpcomingCurrent[item], signal.Count,
				"a word inside the Primer span counts as Upcoming text counts it: %s", item.CanonicalLemma)
		}
	})

	t.Run("a sentence anchor starts at the anchored sentence", func(t *testing.T) {
		f.anchorAt(2, domain.PositionPrecisionExact)
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		assert.Zero(t, signals.Words[f.word("alt")].Count, "read text before the position is not upcoming")
		assert.Equal(t, domain.StudyPrimerSignal{Count: 3, First: 0}, signals.Words[f.word("neu")],
			"the anchored sentence and the text after it count")
		assert.Equal(t, 0, signals.Words[f.word("neu")].First, "the span restarts at the Reading position")
	})
}

// TestStudyPrimerSourceNeedsUpcomingText holds the Primer read empty when the
// language has no Primer source Book or the Book has no current analysed
// upcoming text (ADR 0178 §3): no error, no signals.
func TestStudyPrimerSourceNeedsUpcomingText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primernoanalysis")
	require.NoError(t, err)
	newUpcomingBook(t, ctx, store, owner.ID, "primernoanalysis", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins", 0, 8)}, nil)

	source, err := store.StudyPrimerSource(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, source.BookID, "a Book with no current analysis has no upcoming text")

	signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	assert.Empty(t, signals.Source.BookID)
	assert.Empty(t, signals.Words)

	none, err := store.StudyPrimerSource(ctx, owner.ID, "")
	require.NoError(t, err)
	assert.Empty(t, none.BookID, "no study language has no Primer source Book")
}

// TestIdentityLookupCountsCountsResolvedLookupsPerIdentity holds the Primer
// lane's Lookup read: each asked-for word's resolved Lookups in the language,
// and an identity with none absent (ADR 0178 §3).
func TestIdentityLookupCountsCountsResolvedLookupsPerIdentity(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primer-lookups")
	require.NoError(t, err)
	device, err := store.CreateDevice(ctx, owner.ID, "Palma", "primer-lookups-palma", "keyhash")
	require.NoError(t, err)
	book := seedStudiedLookupBook(t, ctx, store, owner.ID, "Primer", "primerlookups", "primerlookups", "haus")
	recordLookups(t, ctx, store, owner.ID, device.ID, "primerlookups",
		domain.Lookup{Word: "Haus", LookedUpAt: time.Now().UTC()})
	resolveLookup(t, ctx, store, owner.ID, "primerlookups", "Haus", book)

	counts, err := store.IdentityLookupCounts(ctx, owner.ID, "de", []domain.StudyItem{
		domain.WordItem("de", "haus", "NOUN", ""),
		domain.WordItem("de", "tisch", "NOUN", ""),
	})
	require.NoError(t, err)
	assert.Equal(t, map[domain.StudyItem]int64{domain.WordItem("de", "haus", "NOUN", ""): 1}, counts,
		"the looked-up word counts and an identity with no Lookup is absent")
}

// TestStudyPrimerSignalsStopsAtThePrimerSpan holds the Primer read to the span
// it is given, counted from the Reading position as Upcoming text counts it
// (ADR 0178 §3, ADR 0190 §2). With the short span, a word whose first
// occurrence is inside the span and second just past it counts once and is not
// a Primer word, while a word with both occurrences inside counts twice and
// qualifies (UpcomingMinCount).
func TestStudyPrimerSignalsStopsAtThePrimerSpan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primerspan")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	span := domain.PrimerSpanShort
	text, tokens := primerSpanText(span)
	f := newUpcomingBook(t, ctx, store, owner.ID, "primerspan", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", text, 0, uint64(len([]rune(text))))},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, text, tokens...)})

	signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", span)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyPrimerSignal{Count: 2, First: 0}, signals.Words[f.word("früh")],
		"a word at the span's start and second-to-last position counts twice")
	assert.Equal(t, domain.StudyPrimerSignal{Count: 1, First: span - 3}, signals.Words[f.word("spät")],
		"the first occurrence inside the span counts and the second just past it does not")

	selected := map[string]bool{}
	for _, word := range domain.StudyPrimerWords(domain.StudyPrimerFacts{Signals: signals}) {
		selected[word.CanonicalLemma] = true
	}
	assert.True(t, selected["früh"], "two occurrences inside the span qualify")
	assert.False(t, selected["spät"], "a second occurrence just past the span leaves the word one short")

	reading, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 2, reading.UpcomingCurrent[f.word("spät")],
		"the Upcoming text's longer horizon counts both occurrences, so the Primer read stops earlier")
}

// primerSpanText is one sentence of span+2 words: "früh" at the span's start
// and second-to-last position, both inside it; "spät" at the third-to-last
// position and the first position past the span, so only its first occurrence
// is inside.
func primerSpanText(span int) (string, []concordanceToken) {
	lemmas := make([]string, 0, span+2)
	lemmas = append(lemmas, "früh")
	for range span - 4 {
		lemmas = append(lemmas, "füll")
	}
	lemmas = append(lemmas, "spät", "früh", "füll", "spät", "füll")
	var text strings.Builder
	tokens := make([]concordanceToken, 0, len(lemmas))
	position := int64(0)
	for i, lemma := range lemmas {
		if i > 0 {
			text.WriteByte(' ')
			position++
		}
		start := position
		text.WriteString(lemma)
		position += int64(len([]rune(lemma)))
		tokens = append(tokens, noun(lemma, start, position))
	}
	return text.String(), tokens
}

// TestStudyPrimerTablesEnforceTheirShape holds the migration's checks and
// cascade (ADR 0178 §7): an out-of-shape batch or card row is refused, and a
// batch's cards leave with it.
func TestStudyPrimerTablesEnforceTheirShape(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primer-shape")
	require.NoError(t, err)
	material, created, err := store.ReserveStudyMaterial(ctx, owner.ID, domain.WordItem("de", "haus", "NOUN", ""))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, material, domain.StudyMaterialReadyContent{
		BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
		Sentence: "Das Haus steht.", TargetWord: "Haus", Gloss: "house", SentenceTranslation: "The house stands.",
	}))
	now := time.Now().UTC()
	batch, err := store.StartStudyPrimerSession(ctx, owner.ID, "de", domain.PrimerSpanDefault, now, nil)
	require.NoError(t, err)

	_, err = store.Pool().Exec(ctx, `INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at) VALUES ($1, 'de', '2026-11-25', 'bogus', $2)`, owner.ID, now)
	require.Error(t, err, "an unknown outcome is refused")
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at, answered_at) VALUES ($1, 'de', '2026-11-25', 'offered', $2, $2)`, owner.ID, now)
	require.Error(t, err, "an offered batch has no answered time")
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_primer_batch (owner_id, language, study_day, outcome, offered_at) VALUES ($1, 'de', '2026-11-25', 'taken', $2)`, owner.ID, now)
	require.Error(t, err, "a decided batch has an answered time")

	insertCard := func(firstAnswer any, firstAnsweredAt any, gotItAt any) error {
		_, err := store.Pool().Exec(ctx, `INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, material_id, "position", first_answer, first_answered_at, got_it_at)
VALUES ($1, $2, 'de', 'hund', 'NOUN', $3, 0, $4, $5, $6)`, owner.ID, batch.ID, material, firstAnswer, firstAnsweredAt, gotItAt)
		return err
	}
	require.Error(t, insertCard("bogus", now, nil), "an unknown first answer is refused")
	require.Error(t, insertCard("got-it", now, nil), "a first Got it records its time")
	require.Error(t, insertCard(nil, nil, now), "a Got-it time needs an answer")
	require.NoError(t, insertCard("again", now, nil))
	require.Error(t, insertCard("again", now, nil), "a word is in a batch once")

	var cards int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_primer_card WHERE owner_id=$1 AND batch_id=$2`, owner.ID, batch.ID).Scan(&cards))
	require.Equal(t, 1, cards)

	// checked_at is nullable and maps to a zero time, and a stored checked_at
	// reads back (ADR 0191 §3, §8).
	read, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", batch.ID)
	require.NoError(t, err)
	require.Len(t, read, 1)
	assert.True(t, read[0].CheckedAt.IsZero(), "a pre-migration row has a null checked_at")
	checked := now.Truncate(time.Microsecond).Add(time.Minute)
	_, err = store.Pool().Exec(ctx, `UPDATE study_primer_card SET checked_at=$3 WHERE owner_id=$1 AND batch_id=$2`, owner.ID, batch.ID, checked)
	require.NoError(t, err)
	read, err = store.StudyPrimerSessionCards(ctx, owner.ID, "de", batch.ID)
	require.NoError(t, err)
	require.Len(t, read, 1)
	assert.True(t, checked.Equal(read[0].CheckedAt), "a set checked_at is read back")
	assert.Equal(t, material, read[0].MaterialID, "a non-null material reads back")

	_, err = store.Pool().Exec(ctx, `INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, material_id, "position")
VALUES ($1, $2, 'de', 'katze', 'NOUN', NULL, 1)`, owner.ID, batch.ID)
	require.NoError(t, err, "a card with a null material_id is accepted (ADR 0191 §8)")
	_, err = store.Pool().Exec(ctx, `INSERT INTO study_primer_card (owner_id, batch_id, language, canonical_lemma, upos, material_id, "position")
VALUES ($1, $2, 'de', 'vogel', 'NOUN', $3, 2)`, owner.ID, batch.ID, uuid.NewString())
	require.Error(t, err, "a non-null material_id still needs an existing study_material row")
	read, err = store.StudyPrimerSessionCards(ctx, owner.ID, "de", batch.ID)
	require.NoError(t, err)
	require.Len(t, read, 2)
	assert.Empty(t, read[1].MaterialID, "a null material reads as no material")

	_, err = store.Pool().Exec(ctx, `DELETE FROM study_primer_batch WHERE owner_id=$1 AND id=$2`, owner.ID, batch.ID)
	require.NoError(t, err)
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_primer_card WHERE owner_id=$1 AND batch_id=$2`, owner.ID, batch.ID).Scan(&cards))
	assert.Zero(t, cards, "a session's cards leave with it")
}

// TestStudyPrimerCardTakesItsReadyMaterial holds the card step's material
// pickup at the store seam (ADR 0191 §6, §8): a session start writes a card
// with a null material for each unready word; taking material while the word
// has none leaves the card waiting; once ready the material is recorded on the
// card, stays across reads, and a foreign, wrong-language, missing or malformed
// card is ErrNotFound.
func TestStudyPrimerCardTakesItsReadyMaterial(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primer-material")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "primer-material-other")
	require.NoError(t, err)
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	content := func(target string) domain.StudyMaterialReadyContent {
		return domain.StudyMaterialReadyContent{
			BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
			Sentence: "Das " + target + " steht.", TargetWord: target, Gloss: "the " + target,
			SentenceTranslation: "The " + target + " stands.",
		}
	}
	hausMaterial, created, err := store.ReserveStudyMaterial(ctx, owner.ID, haus)
	require.NoError(t, err)
	require.True(t, created)
	hundMaterial, created, err := store.ReserveStudyMaterial(ctx, owner.ID, hund)
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, hundMaterial, content("hund")))
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)

	session, err := store.StartStudyPrimerSession(ctx, owner.ID, "de", domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus},
		{StudyItem: hund, MaterialID: hundMaterial},
	})
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2, "an unready word still gets a card row")
	assert.Equal(t, []int{0, 1}, []int{cards[0].Position, cards[1].Position})
	assert.Empty(t, cards[0].MaterialID, "an unready card stores a null material")
	assert.Equal(t, hundMaterial, cards[1].MaterialID)

	taken, err := store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", cards[0].ID, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, taken.MaterialID, "a word with no ready material leaves the card waiting")

	require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, hausMaterial, content("haus")))
	taken, err = store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", cards[0].ID, now.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hausMaterial, taken.MaterialID)
	cards, err = store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
	require.NoError(t, err)
	assert.Equal(t, hausMaterial, cards[0].MaterialID, "the taken material is stored on the card")
	assert.Equal(t, hundMaterial, cards[1].MaterialID)

	again, err := store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", cards[0].ID, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hausMaterial, again.MaterialID, "a later take keeps the stored material")
	kept, err := store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", cards[1].ID, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hundMaterial, kept.MaterialID, "a card with material keeps it")

	for name, call := range map[string]func() (domain.StudyPrimerCard, error){
		"other learner": func() (domain.StudyPrimerCard, error) {
			return store.TakeStudyPrimerCardMaterial(ctx, other.ID, "de", cards[0].ID, now)
		},
		"other language": func() (domain.StudyPrimerCard, error) {
			return store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "it", cards[0].ID, now)
		},
		"missing card": func() (domain.StudyPrimerCard, error) {
			return store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", uuid.NewString(), now)
		},
		"malformed card": func() (domain.StudyPrimerCard, error) {
			return store.TakeStudyPrimerCardMaterial(ctx, owner.ID, "de", "not-a-uuid", now)
		},
	} {
		_, err := call()
		assert.ErrorIs(t, err, domain.ErrNotFound, name)
	}
}

// primerChecklistUpcomingBook seeds a Started Book whose upcoming text has two
// occurrences of each word, in the given order, so the Primer span names them.
func primerChecklistUpcomingBook(t *testing.T, ctx context.Context, store *PostgresStore, owner, suffix string, words ...string) *upcomingBook {
	t.Helper()
	const unit = "epub-unit-v1:0:chapter"
	var text strings.Builder
	sentences := make([]concordanceSentence, 0, len(words)*2)
	offset, ordinal := int64(0), int64(0)
	for _, word := range words {
		for range 2 {
			if text.Len() > 0 {
				text.WriteByte(' ')
				offset++
			}
			start := offset
			text.WriteString(word)
			offset += int64(len([]rune(word)))
			sentences = append(sentences, upcomingSentence(unit, ordinal, start, word, noun(word, start, offset)))
			ordinal++
		}
	}
	full := text.String()
	return newUpcomingBook(t, ctx, store, owner, suffix, "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", full, 0, uint64(len([]rune(full))))}, sentences)
}

// TestStudyPrimerChecklistConfirmRejectsBadInput holds the confirmation's
// transaction boundaries and errors (ADR 0191 §3, §8): an empty page writes
// nothing, a missing/foreign/wrong-language session and a card outside the
// session are ErrNotFound with no writes, a repeated card ID or an already
// checked card is ErrStudyStale, and a valid page confirms.
func TestStudyPrimerChecklistConfirmRejectsBadInput(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	store.WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
	owner, err := store.CreateUser(ctx, "primer-checklist-confirm")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "primer-checklist-other")
	require.NoError(t, err)
	primerChecklistUpcomingBook(t, ctx, store, owner.ID, "checklistconfirm", "haus", "hund")
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	ready := func(item domain.StudyItem) string {
		id, created, err := store.ReserveStudyMaterial(ctx, owner.ID, item)
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, store.RecordStudyMaterialReady(ctx, owner.ID, id, domain.StudyMaterialReadyContent{
			BookID: uuid.NewString(), AnalysisRunID: uuid.NewString(), CorpusID: uuid.NewString(),
			Sentence: "Das Haus steht.", TargetWord: "Haus", Gloss: "house", SentenceTranslation: "The house stands.",
		}))
		return id
	}
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	session, err := store.StartStudyPrimerSession(ctx, owner.ID, "de", domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: ready(haus)}, {StudyItem: hund, MaterialID: ready(hund)},
	})
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	checked := func() []domain.StudyPrimerCard {
		t.Helper()
		stored, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
		require.NoError(t, err)
		return stored
	}

	skipped, err := store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, domain.StudyPrimerChecklistAnswer{})
	require.NoError(t, err)
	assert.Zero(t, skipped, "an empty page writes nothing")

	page := domain.StudyPrimerChecklistAnswer{Cards: []string{cards[0].ID}, AnsweredAt: now}
	_, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", "not-a-uuid", page)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "it", session.ID, page)
	require.ErrorIs(t, err, domain.ErrNotFound, "a session belongs to its language")
	_, err = store.RecordStudyPrimerChecklistPage(ctx, other.ID, "de", session.ID, page)
	require.ErrorIs(t, err, domain.ErrNotFound, "a session belongs to its learner")
	_, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{cards[0].ID, uuid.NewString()}, AnsweredAt: now,
	})
	require.ErrorIs(t, err, domain.ErrNotFound, "a card outside the session rejects the page")
	for _, card := range checked() {
		assert.True(t, card.CheckedAt.IsZero(), "a rejected page rolls back every write")
	}
	_, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{cards[0].ID, cards[0].ID}, AnsweredAt: now,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale, "a repeated card ID rejects the page")
	for _, card := range checked() {
		assert.True(t, card.CheckedAt.IsZero())
	}

	skipped, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{cards[0].ID}, AnsweredAt: now,
	})
	require.NoError(t, err)
	assert.Zero(t, skipped)
	stored := checked()
	assert.True(t, now.Equal(stored[0].CheckedAt))
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, stored[0].FirstAnswer)
	_, err = store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, page)
	require.ErrorIs(t, err, domain.ErrStudyStale, "an already-checked card rejects the page")
}

// TestStudyPrimerChecklistConfirmSkipsAWordThatLeftTheSpan holds ADR 0191 §3:
// the confirmation rechecks each posted card against the session span's current
// signals, so a word the Reading position moved past is left untouched (no
// checked_at, first answer, Discard or event) and counted in skipped, while the
// other posted word confirms in the same transaction.
func TestStudyPrimerChecklistConfirmSkipsAWordThatLeftTheSpan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	store.WithStudyFrequencies(func(string) domain.StudyFrequencyTable { return nil })
	owner, err := store.CreateUser(ctx, "primer-checklist-stale")
	require.NoError(t, err)
	f := primerChecklistUpcomingBook(t, ctx, store, owner.ID, "checkliststale", "haus", "hund")
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)

	session, err := store.StartStudyPrimerSession(ctx, owner.ID, "de", domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus}, {StudyItem: hund},
	})
	require.NoError(t, err)
	cards, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	hausCard, hundCard := cards[0], cards[1]

	// Move the Reading position past Haus's two sentences, leaving Hund upcoming.
	f.anchorAt(2, domain.PositionPrecisionExact)
	skipped, err := store.RecordStudyPrimerChecklistPage(ctx, owner.ID, "de", session.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{hausCard.ID, hundCard.ID}, Discarded: []string{hausCard.ID}, AnsweredAt: now.Add(time.Minute),
	})
	require.NoError(t, err)
	assert.Equal(t, 1, skipped, "the word that left the span is skipped")

	stored, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", session.ID)
	require.NoError(t, err)
	byID := map[string]domain.StudyPrimerCard{}
	for _, card := range stored {
		byID[card.ID] = card
	}
	stale := byID[hausCard.ID]
	assert.True(t, stale.CheckedAt.IsZero(), "the stale card keeps checked_at null")
	assert.Empty(t, stale.FirstAnswer, "the stale card takes no pre-screen answer")
	assert.True(t, stale.FirstAnsweredAt.IsZero())
	confirmed := byID[hundCard.ID]
	assert.True(t, now.Add(time.Minute).Equal(confirmed.CheckedAt), "the eligible card still confirms")
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, confirmed.FirstAnswer)
	assert.True(t, now.Add(time.Minute).Equal(confirmed.FirstAnsweredAt))

	discards, err := store.ListStudyDiscards(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, discards, "the stale word's Discard is not written")
	events, err := store.ListStudyAlreadyKnownEvents(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, events)
	progress, err := store.ListStudyProgress(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, progress)
	var reviews int
	require.NoError(t, store.Pool().QueryRow(ctx, `SELECT count(*) FROM study_review_log WHERE owner_id=$1`, owner.ID).Scan(&reviews))
	assert.Zero(t, reviews)
}

// TestStudyPrimerCardRecordsReadTheRetirement holds the card read Primer
// selection takes across Study days (ADR 0178 §5): every card of the language
// with its session's Study day and first answer, another learner's and another
// language's cards out of it, and the domain facts retiring a first-showing
// Got it while a first Again returns the word to a later session.
func TestStudyPrimerCardRecordsReadTheRetirement(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primer-card-records")
	require.NoError(t, err)
	other, err := store.CreateUser(ctx, "primer-card-records-other")
	require.NoError(t, err)

	const day, nextDay = "2026-11-25", "2026-11-26"
	haus := domain.WordItem("de", "haus", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	tisch := domain.WordItem("de", "tisch", "NOUN", "")
	casa := domain.WordItem("it", "casa", "NOUN", "")

	type materialKey struct {
		learner string
		item    domain.StudyItem
	}
	materials := map[materialKey]string{}
	reserve := func(learner string, item domain.StudyItem) {
		id, created, err := store.ReserveStudyMaterial(ctx, learner, item)
		require.NoError(t, err)
		require.True(t, created)
		materials[materialKey{learner: learner, item: item}] = id
	}
	reserve(owner.ID, haus)
	reserve(owner.ID, hund)
	reserve(owner.ID, tisch)
	reserve(owner.ID, casa)
	reserve(other.ID, haus)

	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	start := func(learner, language string, at time.Time, items ...domain.StudyItem) domain.StudyPrimerBatch {
		words := make([]domain.StudyBatchItem, len(items))
		for i, item := range items {
			words[i] = domain.StudyBatchItem{StudyItem: item, MaterialID: materials[materialKey{learner: learner, item: item}]}
		}
		session, err := store.StartStudyPrimerSession(ctx, learner, language, domain.PrimerSpanDefault, at, words)
		require.NoError(t, err)
		return session
	}

	first := start(owner.ID, "de", now, haus, hund)
	start(owner.ID, "de", now.Add(24*time.Hour), tisch)
	start(owner.ID, "it", now, casa)
	start(other.ID, "de", now, haus)

	cards, err := store.StudyPrimerSessionCards(ctx, owner.ID, "de", first.ID)
	require.NoError(t, err)
	require.Len(t, cards, 2)
	require.NoError(t, store.AnswerStudyPrimerCard(ctx, owner.ID, "de", cards[0].ID, domain.StudyGradeGotIt, now))
	require.NoError(t, store.AnswerStudyPrimerCard(ctx, owner.ID, "de", cards[1].ID, domain.StudyGradeAgain, now))

	records, err := store.ListStudyPrimerCardRecords(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.ElementsMatch(t, []domain.StudyPrimerCardRecord{
		{StudyItem: haus, StudyDay: day, FirstAnswer: domain.StudyPrimerAnswerGotIt},
		{StudyItem: hund, StudyDay: day, FirstAnswer: domain.StudyPrimerAnswerAgain},
		{StudyItem: tisch, StudyDay: nextDay},
	}, records, "each card carries its session's Study day and first answer; other learners and languages are out")

	facts := domain.StudyPrimerCardFactsOf(records)
	assert.Equal(t, map[domain.StudyItem]bool{haus: true}, facts.Retired,
		"only the first-showing Got it retires its word; the Again word returns to a later session")
}
