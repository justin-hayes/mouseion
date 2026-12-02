package storecontract

import (
	"fmt"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

var studyBoostDay = time.Date(2026, 11, 28, 9, 0, 0, 0, time.UTC)

func studyBoostScenarios() []Scenario {
	return []Scenario{
		{Name: "a Boost lists the Book's most frequent words in rank order, capped, and boosting again takes the next ones", Run: boostRankingScenario},
		{Name: "a Boost skips words in study, held words and words on the Book's other Boosts, but not another Book's", Run: boostExclusionScenario},
		{Name: "a Boost ranks the effective words, applying confirmed corrections", Run: boostEffectiveWordsScenario},
		{Name: "a refused Boost says why and records nothing", Run: boostRefusalScenario},
		{Name: "an item's Boost Book is its most recent active Boost's", Run: boostBookOfItemScenario},
		{Name: "the study stream puts active Boosts first, round-robin from the most recent, and drops items in study", Run: boostStreamScenario},
		{Name: "a Book's Boosts list most recent first with how many items are in study", Run: boostProgressScenario},
		{Name: "a language lists its active Boosts with their Book's title, and removing one ends it and leaves Study progress alone", Run: boostRemoveScenario},

		{Name: "removing a Book from Reading ends its Boosts and leaves Study progress alone", Run: boostRemovedWithBookScenario},
		{Name: "removing the Current reading ends its Boosts", Run: boostRemovedCurrentEndsScenario},
		{Name: "finishing or ending the Current reading leaves its Boosts active", Run: boostSurvivesFinishAndEndScenario},
		{Name: "a Boost counts items in study and unpreparable items as done, and a Boost with nothing remaining leaves the lists and the stream", Run: boostCompletesScenario},
		{Name: "a discarded item is never listed by a new Boost, counts as done on an active one, and is remaining again once restored", Run: boostDiscardedScenario},
		{Name: "a correction or exclusion that leaves an item with no occurrence in the Book drops it from the Boost", Run: boostDropsItemsScenario},
		{Name: "an item in two Boosts counts as done in both", Run: boostDoneInBothScenario},
		{Name: "a reopened no-dictionary-entry omission is remaining again, with its place in the stream", Run: boostReopenedOmissionScenario},
	}
}

// boostBook seeds a Book of "haus" three times, "hund" twice and then count
// distinct words once each ("w01", "w02", ...).
func boostBook(t *testing.T, h Harness, count int) string {
	t.Helper()
	occurrences := []OccurrenceSeed{
		{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}, {Surface: "Haus", Lemma: "haus", UPOS: "NOUN"},
		{Surface: "Hund", Lemma: "hund", UPOS: "NOUN"}, {Surface: "Hund", Lemma: "hund", UPOS: "NOUN"},
	}
	for i := 1; i <= count; i++ {
		lemma := fmt.Sprintf("w%02d", i)
		occurrences = append(occurrences, OccurrenceSeed{Surface: lemma, Lemma: lemma, UPOS: "NOUN"})
	}
	return h.Seeds().SeedBook(t, h.Seeds().Owner(), BookSeed{Occurrences: occurrences})
}

func boostLemmas(boost domain.Boost) []string {
	lemmas := make([]string, len(boost.Items))
	for i, item := range boost.Items {
		lemmas[i] = item.CanonicalLemma
	}
	return lemmas
}

func requireNoBoosts(t *testing.T, h Harness, book string) {
	t.Helper()
	boosts, err := h.StudyBoosts().ListStudyBoostsForBook(h.Seeds().Owner(), book)
	require.NoError(t, err)
	assert.Empty(t, boosts, "a refusal records nothing")
}

func boostRankingScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, domain.BoostSize) // 52 distinct words
	first, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	assert.Equal(t, book, first.BookID)
	assert.Equal(t, Language, first.Language)
	require.Len(t, first.Items, domain.BoostSize, "a Boost lists at most 50 items")
	lemmas := boostLemmas(first)
	assert.Equal(t, []string{"haus", "hund", "w01"}, lemmas[:3], "most occurrences first, ties by lemma")
	assert.Equal(t, "w48", lemmas[domain.BoostSize-1])
	assert.Equal(t, studyNoun("haus"), first.Items[0], "items are words of the Book's language")

	second, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, []string{"w49", "w50"}, boostLemmas(second), "boosting again takes the next ones, fewer than 50 when fewer remain")

	_, err = h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay.Add(2*time.Minute))
	require.ErrorIs(t, err, domain.ErrBoostNothingLeft)
	boosts, err := h.StudyBoosts().ListStudyBoostsForBook(owner, book)
	require.NoError(t, err)
	assert.Len(t, boosts, 2, "there is no limit on active Boosts, and a refusal adds none")
}

func boostExclusionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, 3)
	other := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "w01", Lemma: "w01", UPOS: "NOUN"}}})

	// A word in study and a word held by an open Wrong-word report are skipped.
	introducedStudyWord(t, h, owner, studyNoun("haus"))
	held := introducedStudyWord(t, h, owner, studyNoun("hund"))
	_, err := h.StudyReports().CreateStudyReport(owner, reportRecord(held, domain.StudyReportWrongWord, "wrong"))
	require.NoError(t, err)
	// hund is held and in study; a word on another Book's Boost may still be listed.
	otherBoost, err := h.StudyBoosts().StartStudyBoost(owner, other, "", studyBoostDay)
	require.NoError(t, err)
	assert.Equal(t, []string{"w01"}, boostLemmas(otherBoost))

	boost, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay.Add(time.Minute))
	require.NoError(t, err)
	assert.Equal(t, []string{"w01", "w02", "w03"}, boostLemmas(boost), "words in study or held are skipped; another Book's Boost does not exclude")

	_, err = h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay.Add(2*time.Minute))
	require.ErrorIs(t, err, domain.ErrBoostNothingLeft, "the Book's own active Boost excludes its items")
}

func boostEffectiveWordsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := seedReviewBook(t, h) // two occurrences of "weg"
	before, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	assert.Equal(t, []string{"weg"}, boostLemmas(before))

	// Corrections and exclusions change the effective words of a later Boost.
	other := seedReviewBook(t, h)
	corrected := reviewProposal(h, other, "correct", "pfad", reviewOccurrence(t, h, other, 0))
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(corrected, previewProposal(t, h, corrected)))
	excluded := reviewProposal(h, other, "exclude", "", reviewOccurrence(t, h, other, 1))
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(excluded, previewProposal(t, h, excluded)))
	after, err := h.StudyBoosts().StartStudyBoost(owner, other, "", studyBoostDay)
	require.NoError(t, err)
	assert.Equal(t, []string{"pfad"}, boostLemmas(after), "the corrected word replaces the original and the excluded occurrence counts for nothing")
}

func boostRefusalScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	seeds := h.Seeds()

	removed := boostBook(t, h, 1)
	require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, removed))
	_, err := h.StudyBoosts().StartStudyBoost(owner, removed, "", studyBoostDay)
	require.ErrorIs(t, err, domain.ErrBoostNotInReading, "a Book not in Reading cannot be boosted")
	requireNoBoosts(t, h, removed)

	noLanguage := seeds.SeedBook(t, owner, BookSeed{MetadataOnly: true, LanguageUnknown: true})
	_, err = h.StudyBoosts().StartStudyBoost(owner, noLanguage, "", studyBoostDay)
	require.ErrorIs(t, err, domain.ErrBoostNoLanguage)
	requireNoBoosts(t, h, noLanguage)

	unanalysed := seeds.SeedBook(t, owner, BookSeed{MetadataOnly: true})
	_, err = h.StudyBoosts().StartStudyBoost(owner, unanalysed, "", studyBoostDay)
	require.ErrorIs(t, err, domain.ErrBoostNoAnalysis)
	requireNoBoosts(t, h, unanalysed)

	known := seeds.SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Katze", Lemma: "katze", UPOS: "NOUN"}}})
	introducedStudyWord(t, h, owner, studyNoun("katze"))
	_, err = h.StudyBoosts().StartStudyBoost(owner, known, "", studyBoostDay)
	require.ErrorIs(t, err, domain.ErrBoostNothingLeft)
	require.EqualError(t, err, "every word of this Book is already in study")
	requireNoBoosts(t, h, known)

	_, err = h.StudyBoosts().StartStudyBoost(h.Seeds().OtherOwner(), known, "", studyBoostDay)
	require.ErrorIs(t, err, domain.ErrNotFound, "another learner's Book is not found")
}

func boostProgressScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, domain.BoostSize) // haus, hund, w01..w50: two Boosts
	older, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	newer, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay.Add(time.Hour))
	require.NoError(t, err)
	introducedStudyWord(t, h, owner, studyNoun("haus"))
	introducedStudyWord(t, h, owner, studyNoun("w49"))

	boosts, err := h.StudyBoosts().ListStudyBoostsForBook(owner, book)
	require.NoError(t, err)
	require.Len(t, boosts, 2)
	assert.Equal(t, domain.BoostProgress{ID: newer.ID, Language: Language, BookID: book, CreatedAt: boosts[0].CreatedAt, Done: 1, Total: 2}, boosts[0], "the most recent Boost is first")
	assert.Equal(t, domain.BoostProgress{ID: older.ID, Language: Language, BookID: book, CreatedAt: boosts[1].CreatedAt, Done: 1, Total: domain.BoostSize}, boosts[1])
	assert.True(t, studyBoostDay.Equal(boosts[1].CreatedAt))

	other := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Zug", Lemma: "zug", UPOS: "NOUN"}}})
	elsewhere, err := h.StudyBoosts().ListStudyBoostsForBook(owner, other)
	require.NoError(t, err)
	assert.Empty(t, elsewhere, "a Book lists only its own Boosts")

	none, err := h.StudyBoosts().ListStudyBoostsForBook(h.Seeds().OtherOwner(), book)
	require.NoError(t, err)
	assert.Empty(t, none, "another learner sees none")
}

func boostBookOfItemScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	older := boostBook(t, h, 1) // haus, hund, w01
	newer := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}}})
	_, err := h.StudyBoosts().StartStudyBoost(owner, older, "", studyBoostDay)
	require.NoError(t, err)

	book, err := h.StudyBoosts().GetStudyBoostBook(owner, studyNoun("haus"))
	require.NoError(t, err)
	assert.Equal(t, older, book, "a boosted item's Book is its Boost's")

	_, err = h.StudyBoosts().StartStudyBoost(owner, newer, "", studyBoostDay.Add(time.Hour))
	require.NoError(t, err)
	book, err = h.StudyBoosts().GetStudyBoostBook(owner, studyNoun("haus"))
	require.NoError(t, err)
	assert.Equal(t, newer, book, "an item on two Boosts uses the most recently boosted Book")
	book, err = h.StudyBoosts().GetStudyBoostBook(owner, studyNoun("hund"))
	require.NoError(t, err)
	assert.Equal(t, older, book, "an item on one Boost keeps its Book")

	for name, item := range map[string]domain.StudyItem{"an unboosted word": studyNoun("zug"), "an Idiom": domain.IdiomItem(Language, "auf dem Zug")} {
		book, err = h.StudyBoosts().GetStudyBoostBook(owner, item)
		require.NoError(t, err)
		assert.Empty(t, book, name+" has no Boost Book")
	}
	book, err = h.StudyBoosts().GetStudyBoostBook(h.Seeds().OtherOwner(), studyNoun("haus"))
	require.NoError(t, err)
	assert.Empty(t, book, "another learner's Boosts do not count")

	// Removing the Book from Reading ends its Boosts: the item falls back to the
	// Book of its other Boost, then to none.
	require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, newer))
	book, err = h.StudyBoosts().GetStudyBoostBook(owner, studyNoun("haus"))
	require.NoError(t, err)
	assert.Equal(t, older, book, "an ended Boost does not count")
	require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, older))
	book, err = h.StudyBoosts().GetStudyBoostBook(owner, studyNoun("haus"))
	require.NoError(t, err)
	assert.Empty(t, book, "no active Boost, no Boost Book")
}

func boostRemoveScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	first := boostBook(t, h, 3)
	second := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Zug", Lemma: "zug", UPOS: "NOUN"}}})
	older, err := h.StudyBoosts().StartStudyBoost(owner, first, "", studyBoostDay)
	require.NoError(t, err)
	newer, err := h.StudyBoosts().StartStudyBoost(owner, second, "", studyBoostDay.Add(time.Hour))
	require.NoError(t, err)
	introducedStudyWord(t, h, owner, studyNoun("haus"))

	boosts, err := h.StudyBoosts().ListStudyBoosts(owner, Language)
	require.NoError(t, err)
	require.Len(t, boosts, 2)
	assert.Equal(t, []string{newer.ID, older.ID}, []string{boosts[0].ID, boosts[1].ID}, "every active Boost of the language, most recent first")
	assert.Equal(t, second, boosts[0].BookID)
	assert.NotEmpty(t, boosts[0].BookTitle)
	assert.Equal(t, 1, boosts[1].Done)
	assert.Equal(t, 5, boosts[1].Total)
	elsewhere, err := h.StudyBoosts().ListStudyBoosts(owner, "it")
	require.NoError(t, err)
	assert.Empty(t, elsewhere, "another language lists none")
	none, err := h.StudyBoosts().ListStudyBoosts(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, none, "another learner lists none")

	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	require.Len(t, stream.Boosts, 2)
	progressBefore, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	require.ErrorIs(t, h.StudyBoosts().EndStudyBoost(owner, "it", older.ID, studyBoostDay.Add(2*time.Hour)), domain.ErrNotFound, "another language's Remove is not found")
	require.ErrorIs(t, h.StudyBoosts().EndStudyBoost(h.Seeds().OtherOwner(), Language, older.ID, studyBoostDay.Add(2*time.Hour)), domain.ErrNotFound, "another learner's Remove is not found")
	require.NoError(t, h.StudyBoosts().EndStudyBoost(owner, Language, older.ID, studyBoostDay.Add(2*time.Hour)))

	stream, err = h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Len(t, stream.Boosts, 1, "a removed Boost's words return to the usual order")
	boosts, err = h.StudyBoosts().ListStudyBoosts(owner, Language)
	require.NoError(t, err)
	require.Len(t, boosts, 1)
	assert.Equal(t, newer.ID, boosts[0].ID, "a removed Boost is no longer listed")
	forBook, err := h.StudyBoosts().ListStudyBoostsForBook(owner, first)
	require.NoError(t, err)
	assert.Empty(t, forBook, "nor on its Book")
	progressAfter, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, progressBefore, progressAfter, "removing a Boost leaves Study progress alone")
	require.ErrorIs(t, h.StudyBoosts().EndStudyBoost(owner, Language, older.ID, studyBoostDay.Add(3*time.Hour)), domain.ErrNotFound, "a Boost already ended is not found")

	again, err := h.StudyBoosts().StartStudyBoost(owner, first, "", studyBoostDay.Add(4*time.Hour))
	require.NoError(t, err)
	assert.Equal(t, []string{"hund", "w01", "w02", "w03"}, boostLemmas(again), "the removed Boost's items can be boosted again")
}

func boostStreamLemmas(ordered []domain.StudyCandidate) []string {
	lemmas := make([]string, len(ordered))
	for i, candidate := range ordered {
		lemmas[i] = candidate.CanonicalLemma
	}
	return lemmas
}

func boostStreamScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	older := boostBook(t, h, 2) // haus, hund, w01, w02
	newer := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{
		{Surface: "Zeta", Lemma: "zeta", UPOS: "NOUN"}, {Surface: "Zeta", Lemma: "zeta", UPOS: "NOUN"}, {Surface: "Zeta", Lemma: "zeta", UPOS: "NOUN"},
		{Surface: "Yak", Lemma: "yak", UPOS: "NOUN"}, {Surface: "Yak", Lemma: "yak", UPOS: "NOUN"},
	}})
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stream.Boosts, "no Boost, no Boosted items")

	_, err = h.StudyBoosts().StartStudyBoost(owner, older, "", studyBoostDay)
	require.NoError(t, err)
	_, err = h.StudyBoosts().StartStudyBoost(owner, newer, "", studyBoostDay.Add(time.Minute))
	require.NoError(t, err)
	stream, err = h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, []string{"zeta", "haus", "yak", "hund", "w01", "w02"}, boostStreamLemmas(stream.Ordered(nil)),
		"the most recent Boost leads, and the Boosts take turns in rank order")
	targets := domain.StudyPreparationTargets(stream.Ordered(nil), map[domain.StudyItem]domain.StudyMaterialState{studyNoun("yak"): domain.StudyMaterialUnpreparable})
	assert.Equal(t, []string{"zeta", "haus", "hund", "w01", "w02"}, boostStreamLemmas(targets),
		"Study preparation targets follow the Boost order, skipping an unpreparable word")

	// A word in study leaves its Boost, and takes no turn.
	introducedStudyWord(t, h, owner, studyNoun("haus"))
	stream, err = h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, []string{"zeta", "hund", "yak", "w01", "w02"}, boostStreamLemmas(stream.Ordered(nil))[:5])

	// The bounded read keeps the Boosted words in the stream, asked for or not.
	among, err := h.Study().GetStudyStreamAmong(owner, Language, []domain.StudyItem{studyNoun("w02")})
	require.NoError(t, err)
	assert.Equal(t, []string{"zeta", "hund", "yak", "w01", "w02"}, boostStreamLemmas(among.Ordered(nil)))
	other, err := h.Study().GetStudyStream(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, other.Boosts, "another learner's Boosts are not read")
}

func boostRemovedWithBookScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, 3)
	other := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Zug", Lemma: "zug", UPOS: "NOUN"}}})
	_, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	_, err = h.StudyBoosts().StartStudyBoost(owner, other, "", studyBoostDay)
	require.NoError(t, err)
	introducedStudyWord(t, h, owner, studyNoun("haus"))
	before, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)

	require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, book))
	requireNoBoosts(t, h, book)
	elsewhere, err := h.StudyBoosts().ListStudyBoostsForBook(owner, other)
	require.NoError(t, err)
	assert.Len(t, elsewhere, 1, "another Book's Boosts stay")
	after, err := h.StudyProgress().ListStudyProgress(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, before, after, "Study progress is unchanged")

	require.NoError(t, h.BookState().SetBookDisposition(owner, book, domain.BookDispositionToRead))
	requireNoBoosts(t, h, book) // adding it back does not revive them
}

func boostRemovedCurrentEndsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, 3)
	device := h.Kosync().SeedDevice(t, owner, kosyncDeviceName)
	confirmDocumentLink(t, h, owner, device, book, kosyncDigest, 0.5, positionEpoch)
	at := bookStatusObservedAt(t)
	recordBookStatuses(t, h, owner, device, bookStatusBatch(bookStatusReport(domain.BookStatusReading, bookStatusDate, at, false)), at)
	recordReadingVisits(t, h, owner, device, kosyncDigest, at.Add(time.Hour))
	requireCurrent(t, h, book)
	_, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)

	require.NoError(t, h.BookState().RemoveBookFromMyBooks(owner, book))
	requireNoBoosts(t, h, book)
}

func boostSurvivesFinishAndEndScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	for _, finish := range []bool{true, false} {
		book := boostBook(t, h, 3)
		h.Seeds().SeedCurrentReading(t, owner, Language, book)
		_, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
		require.NoError(t, err)
		if finish {
			_, err = h.Store().FinishCurrentReading(owner, Language)
		} else {
			err = h.Store().EndCurrentReading(owner, Language)
		}
		require.NoError(t, err)
		boosts, err := h.StudyBoosts().ListStudyBoostsForBook(owner, book)
		require.NoError(t, err)
		assert.Len(t, boosts, 1, "a Boost keeps running after the Current reading finishes or ends (finish=%v)", finish)
	}
}

// requireBoostDone checks the Book's single listed Boost has done of total items
// done, as the Book and its language list it.
func requireBoostDone(t *testing.T, h Harness, book string, done, total int) {
	t.Helper()
	owner := h.Seeds().Owner()
	forBook, err := h.StudyBoosts().ListStudyBoostsForBook(owner, book)
	require.NoError(t, err)
	require.Len(t, forBook, 1)
	assert.Equal(t, done, forBook[0].Done)
	assert.Equal(t, total, forBook[0].Total)
	forLanguage, err := h.StudyBoosts().ListStudyBoosts(owner, Language)
	require.NoError(t, err)
	require.Len(t, forLanguage, 1)
	assert.Equal(t, done, forLanguage[0].Done)
	assert.Equal(t, total, forLanguage[0].Total)
}

// requireNoActiveBoosts checks that no Boost is listed on the Book or the
// language and that the stream takes no Boosted item.
func requireNoActiveBoosts(t *testing.T, h Harness, book string) {
	t.Helper()
	owner := h.Seeds().Owner()
	forBook, err := h.StudyBoosts().ListStudyBoostsForBook(owner, book)
	require.NoError(t, err)
	assert.Empty(t, forBook, "a complete Boost leaves the Book's list")
	forLanguage, err := h.StudyBoosts().ListStudyBoosts(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, forLanguage, "a complete Boost leaves the language's list")
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Empty(t, stream.Boosts, "a complete Boost contributes nothing to the stream")
}

func boostCompletesScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, 2) // haus, hund, w01, w02
	boost, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	require.Len(t, boost.Items, 4)
	requireBoostDone(t, h, book, 0, 4)

	// Unpreparable material is done: it is never offered and takes no turn.
	id, created, err := h.Study().ReserveStudyMaterial(owner, studyNoun("hund"))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, h.Study().RecordStudyMaterialUnpreparable(owner, id, domain.StudyOmissionSentenceQuality))
	requireBoostDone(t, h, book, 1, 4)
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, [][]domain.StudyItem{{studyNoun("haus"), studyNoun("w01"), studyNoun("w02")}}, stream.Boosts)

	// A word in study is done.
	introducedStudyWord(t, h, owner, studyNoun("haus"))
	requireBoostDone(t, h, book, 2, 4)

	introducedStudyWord(t, h, owner, studyNoun("w01"))
	requireBoostDone(t, h, book, 3, 4)
	stream, err = h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, [][]domain.StudyItem{{studyNoun("w02")}}, stream.Boosts)

	introducedStudyWord(t, h, owner, studyNoun("w02"))
	requireNoActiveBoosts(t, h, book)

	other, err := h.StudyBoosts().ListStudyBoosts(h.Seeds().OtherOwner(), Language)
	require.NoError(t, err)
	assert.Empty(t, other)
}

func boostDiscardedScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	book := boostBook(t, h, 1) // haus, hund, w01

	// A new Boost never lists a discarded item; the next most frequent ones are
	// listed instead.
	_, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(introducedStudyWord(t, h, owner, studyNoun("haus"))))
	require.NoError(t, err)
	boost, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)
	assert.Equal(t, []string{"hund", "w01"}, boostLemmas(boost))
	requireBoostDone(t, h, book, 0, 2)

	// A discarded item on an active Boost is done, though it is not in study.
	discard, err := h.StudyDiscards().DiscardStudyItem(owner, discardRecord(introducedStudyWord(t, h, owner, studyNoun("w01"))))
	require.NoError(t, err)
	requireBoostDone(t, h, book, 1, 2)
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, [][]domain.StudyItem{{studyNoun("hund")}}, stream.Boosts)

	// Discarding the rest completes the Boost, which leaves the lists.
	_, err = h.StudyDiscards().DiscardStudyItem(owner, discardRecord(introducedStudyWord(t, h, owner, studyNoun("hund"))))
	require.NoError(t, err)
	requireNoActiveBoosts(t, h, book)

	// Restoring one reopens it, with that item remaining in its place.
	require.NoError(t, h.StudyDiscards().RestoreStudyDiscard(owner, discard.ID, studyBoostDay.Add(time.Hour)))
	requireBoostDone(t, h, book, 1, 2)
	stream, err = h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, [][]domain.StudyItem{{studyNoun("w01")}}, stream.Boosts)
}

func boostDropsItemsScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()

	// An exclusion leaves the word's other occurrence, then none.
	excluded := seedReviewBook(t, h) // two occurrences of "weg"
	_, err := h.StudyBoosts().StartStudyBoost(owner, excluded, "", studyBoostDay)
	require.NoError(t, err)
	first := reviewProposal(h, excluded, "exclude", "", reviewOccurrence(t, h, excluded, 0))
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(first, previewProposal(t, h, first)))
	requireBoostDone(t, h, excluded, 0, 1)
	second := reviewProposal(h, excluded, "exclude", "", reviewOccurrence(t, h, excluded, 1))
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(second, previewProposal(t, h, second)))
	requireNoActiveBoosts(t, h, excluded)

	// A correction of every occurrence leaves the listed word with none.
	corrected := seedReviewBook(t, h)
	_, err = h.StudyBoosts().StartStudyBoost(owner, corrected, "", studyBoostDay.Add(time.Minute))
	require.NoError(t, err)
	both := reviewProposal(h, corrected, "correct", "pfad", reviewOccurrence(t, h, corrected, 0), reviewOccurrence(t, h, corrected, 1))
	require.NoError(t, h.LemmaReview().PutLemmaDecisionProposal(both, previewProposal(t, h, both)))
	requireNoActiveBoosts(t, h, corrected)
}

func boostDoneInBothScenario(t *testing.T, h Harness) {
	t.Helper()
	owner := h.Seeds().Owner()
	first := boostBook(t, h, 1) // haus, hund, w01
	second := h.Seeds().SeedBook(t, owner, BookSeed{Occurrences: []OccurrenceSeed{{Surface: "Haus", Lemma: "haus", UPOS: "NOUN"}}})
	_, err := h.StudyBoosts().StartStudyBoost(owner, first, "", studyBoostDay)
	require.NoError(t, err)
	_, err = h.StudyBoosts().StartStudyBoost(owner, second, "", studyBoostDay.Add(time.Minute))
	require.NoError(t, err)

	introducedStudyWord(t, h, owner, studyNoun("haus"))
	boosts, err := h.StudyBoosts().ListStudyBoosts(owner, Language)
	require.NoError(t, err)
	require.Len(t, boosts, 1, "the Boost whose only item is in study is complete")
	assert.Equal(t, first, boosts[0].BookID)
	assert.Equal(t, 1, boosts[0].Done, "the word counts in the other Boost too")
	assert.Equal(t, 3, boosts[0].Total)
}

func boostReopenedOmissionScenario(t *testing.T, h Harness) {
	t.Helper()
	owner, corrections := h.Seeds().Owner(), h.StudyCorrections()
	book := boostBook(t, h, 1) // haus, hund, w01
	_, err := h.StudyBoosts().StartStudyBoost(owner, book, "", studyBoostDay)
	require.NoError(t, err)

	// An omission for want of a dictionary entry is unpreparable, so done.
	id, created, err := h.Study().ReserveStudyMaterial(owner, studyNoun("hund"))
	require.NoError(t, err)
	require.True(t, created)
	require.NoError(t, corrections.RecordStudyMaterialNoDictionaryEntry(owner, id, "pin-1"))
	requireBoostDone(t, h, book, 1, 3)

	// Reopened against another dictionary it is pending again: remaining.
	require.NoError(t, corrections.ReopenStudyMaterialNoDictionaryEntry(owner, id, "pin-2"))
	requireBoostDone(t, h, book, 0, 3)
	stream, err := h.Study().GetStudyStream(owner, Language)
	require.NoError(t, err)
	assert.Equal(t, [][]domain.StudyItem{{studyNoun("haus"), studyNoun("hund"), studyNoun("w01")}}, stream.Boosts)
}
