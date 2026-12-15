package storecontract

import (
	"testing"
	"time"

	"github.com/google/uuid"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// primerCardMaterialScenario checks a Coming-up session holding unready words
// and the card step taking a waiting card's word's current ready material (ADR
// 0191 §2, §6, §8): session start writes every card in rank order, a ready card
// records its material and an unready card records none; taking material while
// the word has none leaves the card waiting; once ready it is recorded once and
// kept across reads; a card already holding material keeps it; and a foreign,
// wrong-language or missing card is not found.
func primerCardMaterialScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund, tisch := studyNoun("haus"), studyNoun("hund"), studyNoun("tisch")
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	hausMaterial := readyStudyWord(t, store, owner, haus)
	tischMaterial := readyStudyWord(t, store, owner, tisch)
	hundMaterial, created, err := store.ReserveStudyMaterial(owner, hund)
	require.NoError(t, err)
	require.True(t, created)

	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: hausMaterial},
		{StudyItem: hund},
		{StudyItem: tisch, MaterialID: tischMaterial},
	})
	require.NoError(t, err)
	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 3, "every word in the session, ready or not")
	assert.Equal(t, []int{0, 1, 2}, []int{cards[0].Position, cards[1].Position, cards[2].Position})
	hausCard, hundCard, tischCard := cards[0], cards[1], cards[2]
	assert.Equal(t, hausMaterial, hausCard.MaterialID, "a ready word records its material")
	assert.Empty(t, hundCard.MaterialID, "an unready word records no material")
	assert.Equal(t, tischMaterial, tischCard.MaterialID)

	// While the word has no ready material the card waits unchanged.
	taken, err := progressStore.TakeStudyPrimerCardMaterial(owner, Language, hundCard.ID, now.Add(time.Minute))
	require.NoError(t, err)
	assert.Empty(t, taken.MaterialID, "a card whose word has no ready material stays waiting")
	read, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	assert.Empty(t, studyPrimerCardByID(read, hundCard.ID).MaterialID)

	// Once the word's material is ready, the card takes it when first served.
	content := studyReadyContent()
	content.TargetWord = hund.CanonicalLemma
	require.NoError(t, store.RecordStudyMaterialReady(owner, hundMaterial, content))
	taken, err = progressStore.TakeStudyPrimerCardMaterial(owner, Language, hundCard.ID, now.Add(2*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hundMaterial, taken.MaterialID)
	read, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	assert.Equal(t, hundMaterial, studyPrimerCardByID(read, hundCard.ID).MaterialID, "the taken material is recorded on the card")

	// A later take keeps the taken material, and a card that already held one
	// keeps it too.
	again, err := progressStore.TakeStudyPrimerCardMaterial(owner, Language, hundCard.ID, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hundMaterial, again.MaterialID, "a served card keeps the material it took")
	kept, err := progressStore.TakeStudyPrimerCardMaterial(owner, Language, hausCard.ID, now.Add(3*time.Minute))
	require.NoError(t, err)
	assert.Equal(t, hausMaterial, kept.MaterialID, "a card that already held material keeps it")

	// A wrong language, another learner's call or a missing card is not found.
	_, err = progressStore.TakeStudyPrimerCardMaterial(owner, "it", hundCard.ID, now)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = progressStore.TakeStudyPrimerCardMaterial(h.Seeds().OtherOwner(), Language, hundCard.ID, now)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = progressStore.TakeStudyPrimerCardMaterial(owner, Language, uuid.NewString(), now)
	require.ErrorIs(t, err, domain.ErrNotFound)
}

// primerChecklistPageScenario holds a Coming-up Checklist page confirmation at
// the store seam (ADR 0191 §3, §8): one transaction stamps checked_at on every
// confirmed word, writes the pre-screen first answer for Already known, applies
// Discards and leaves Not yet unanswered, writes no Study progress or event,
// skips stale words untouched, rejects a repeated or foreign submission without
// writing, and lets a restored Discard return as an unanswered Not-yet card.
func primerChecklistPageScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, store, progressStore := h.Seeds().Owner(), h.Study(), h.StudyProgress()
	haus, hund, tisch, katze := studyNoun("haus"), studyNoun("hund"), studyNoun("tisch"), studyNoun("katze")
	seedPrimerSource(t, h, owner, map[domain.StudyItem]domain.StudyPrimerSignal{
		haus: {Count: domain.UpcomingMinCount}, hund: {Count: domain.UpcomingMinCount},
		tisch: {Count: domain.UpcomingMinCount}, katze: {Count: domain.UpcomingMinCount},
	})
	now := time.Date(2026, 11, 25, 8, 0, 0, 0, time.UTC)
	words := []domain.StudyBatchItem{
		{StudyItem: haus, MaterialID: readyStudyWord(t, store, owner, haus)},
		{StudyItem: hund, MaterialID: readyStudyWord(t, store, owner, hund)},
		{StudyItem: tisch, MaterialID: readyStudyWord(t, store, owner, tisch)},
	}
	session, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now, words)
	require.NoError(t, err)
	cards, err := progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	require.Len(t, cards, 3)
	hausCard, hundCard, tischCard := cards[0], cards[1], cards[2]
	assert.True(t, hausCard.CheckedAt.IsZero(), "a freshly started session is unchecked")
	assert.Empty(t, hausCard.FirstAnswer)

	// An empty page writes nothing, and repeated card IDs reject the page
	// without writing.
	skipped, err := progressStore.RecordStudyPrimerChecklistPage(owner, Language, session.ID, domain.StudyPrimerChecklistAnswer{})
	require.NoError(t, err)
	assert.Zero(t, skipped)
	_, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, session.ID, domain.StudyPrimerChecklistAnswer{
		Cards: []string{hausCard.ID, hausCard.ID}, AnsweredAt: now,
	})
	require.ErrorIs(t, err, domain.ErrStudyStale)
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	assert.True(t, studyPrimerCardByID(cards, hausCard.ID).CheckedAt.IsZero())

	// Confirm: Haus stays Already known, Hund turns Not yet, Tisch is Discarded
	// (and also posted as Not yet, so Discard wins).
	answer := domain.StudyPrimerChecklistAnswer{
		Cards:      []string{hausCard.ID, hundCard.ID, tischCard.ID},
		NotYet:     []string{hundCard.ID, tischCard.ID},
		Discarded:  []string{tischCard.ID},
		AnsweredAt: now,
	}
	skipped, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, session.ID, answer)
	require.NoError(t, err)
	assert.Zero(t, skipped, "every eligible word confirms")

	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	storedHaus := studyPrimerCardByID(cards, hausCard.ID)
	storedHund := studyPrimerCardByID(cards, hundCard.ID)
	storedTisch := studyPrimerCardByID(cards, tischCard.ID)
	require.NotNil(t, storedHaus)
	require.NotNil(t, storedHund)
	require.NotNil(t, storedTisch)
	for name, card := range map[string]*domain.StudyPrimerCard{"Haus": storedHaus, "Hund": storedHund, "Tisch": storedTisch} {
		assert.True(t, now.Equal(card.CheckedAt), "%s is checked at confirmation", name)
	}
	assert.Equal(t, domain.StudyPrimerAnswerAlreadyKnown, storedHaus.FirstAnswer)
	assert.True(t, now.Equal(storedHaus.FirstAnsweredAt))
	assert.True(t, storedHaus.GotItAt.IsZero(), "Already known completes the card without GotItAt")
	assert.Empty(t, storedHund.FirstAnswer, "Not yet leaves the card unanswered for its card step")
	assert.True(t, storedHund.FirstAnsweredAt.IsZero())
	assert.Empty(t, storedTisch.FirstAnswer, "Discard leaves the card unanswered")

	progress, err := progressStore.ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, progress, "a Coming-up Checklist page claims no Study progress")
	events, err := progressStore.ListStudyAlreadyKnownEvents(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, events, "the Already-known event is written only when the word enters from Read text")
	discards, err := h.StudyDiscards().ListStudyDiscards(owner, Language)
	require.NoError(t, err)
	require.Len(t, discards, 1)
	assert.Equal(t, tisch, discards[0].StudyItem)
	assert.False(t, discards[0].RemovedProgress())

	// A repeated page is stale: nothing is written a second time.
	_, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, session.ID, answer)
	require.ErrorIs(t, err, domain.ErrStudyStale)

	// A missing, foreign or wrong-language session and a card outside the
	// session are refused without writes.
	_, err = progressStore.RecordStudyPrimerChecklistPage(owner, "it", session.ID, answer)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = progressStore.RecordStudyPrimerChecklistPage(h.Seeds().OtherOwner(), Language, session.ID, answer)
	require.ErrorIs(t, err, domain.ErrNotFound)
	_, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, uuid.NewString(), answer)
	require.ErrorIs(t, err, domain.ErrNotFound)

	katzeMaterial := readyStudyWord(t, store, owner, katze)
	second, err := progressStore.StartStudyPrimerSession(owner, Language, domain.PrimerSpanDefault, now.Add(time.Minute),
		[]domain.StudyBatchItem{{StudyItem: katze, MaterialID: katzeMaterial}})
	require.NoError(t, err)
	secondCards, err := progressStore.StudyPrimerSessionCards(owner, Language, second.ID)
	require.NoError(t, err)
	require.Len(t, secondCards, 1)
	foreignAnswer := domain.StudyPrimerChecklistAnswer{
		Cards:      []string{secondCards[0].ID, hausCard.ID},
		AnsweredAt: now.Add(time.Minute),
	}
	_, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, second.ID, foreignAnswer)
	require.ErrorIs(t, err, domain.ErrNotFound, "a card outside the session rejects the page")
	secondCards, err = progressStore.StudyPrimerSessionCards(owner, Language, second.ID)
	require.NoError(t, err)
	assert.True(t, secondCards[0].CheckedAt.IsZero(), "a rejected page writes nothing")

	// A word that stopped qualifying after the page was shown is skipped
	// untouched: putting Katze in study after the session started leaves it out.
	_, err = progressStore.IntroduceStudyWord(owner, Language, now.Add(2*time.Minute),
		domain.StudyBatchItem{StudyItem: katze, MaterialID: katzeMaterial})
	require.NoError(t, err)
	skipped, err = progressStore.RecordStudyPrimerChecklistPage(owner, Language, second.ID,
		domain.StudyPrimerChecklistAnswer{Cards: []string{secondCards[0].ID}, AnsweredAt: now.Add(3 * time.Minute)})
	require.NoError(t, err)
	assert.Equal(t, 1, skipped)
	secondCards, err = progressStore.StudyPrimerSessionCards(owner, Language, second.ID)
	require.NoError(t, err)
	assert.True(t, secondCards[0].CheckedAt.IsZero(), "a stale word's checked_at is left untouched")
	assert.Empty(t, secondCards[0].FirstAnswer)

	// Restoring the Discard follows the live Discard filter: the card stays
	// checked and unanswered, so the card step treats it as an unanswered
	// Not-yet card.
	require.NoError(t, h.StudyDiscards().RestoreStudyDiscard(owner, discards[0].ID, now.Add(4*time.Minute)))
	cards, err = progressStore.StudyPrimerSessionCards(owner, Language, session.ID)
	require.NoError(t, err)
	restored := studyPrimerCardByID(cards, tischCard.ID)
	require.NotNil(t, restored)
	assert.True(t, now.Equal(restored.CheckedAt))
	assert.Empty(t, restored.FirstAnswer)
	cohort := domain.StudyPrimerCardStepCards(cards, nil)
	require.Len(t, cohort, 2)
	assert.Equal(t, []string{hundCard.ID, tischCard.ID}, []string{cohort[0].ID, cohort[1].ID})
	next, served := domain.NextStudyPrimerCard([]domain.StudyPrimerCard{*restored})
	require.True(t, served)
	assert.Equal(t, tischCard.ID, next.ID, "the restored card is served as an unanswered Not-yet card")
}
