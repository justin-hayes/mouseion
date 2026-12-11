package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// screeningTable is a small frequency table written in the test, so the rule's
// inputs are stated here and never read from the real wordfreq data.
func screeningTable(values map[string]float64) StudyFrequencyTable {
	return StudyFrequencyTable(values)
}

// screeningCandidate is a word the learner has met in Read text, with no Study
// state to exclude it unless the test says otherwise.
func screeningCandidate(lemma, upos string, occurrences int64, forms ...string) StudyScreeningCandidate {
	return StudyScreeningCandidate{
		StudyItem:   WordItem("de", lemma, upos, ""),
		Occurrences: occurrences,
		// A word of a single part of speech: its share is 1.
		LemmaOccurrences: occurrences,
		Forms:            forms,
		InReadText:       true,
	}
}

func TestScreeningPageSizeIsForty(t *testing.T) {
	assert.Equal(t, 40, ScreeningPageSize)
}

func TestScreeningFirstReviewsPerDayIsForty(t *testing.T) {
	assert.Equal(t, 40, ScreeningFirstReviewsPerDay)
}

// screeningSpreadNow is an afternoon in Berlin, so the next Study day starts at
// 05:00 the following calendar day.
var screeningSpreadNow = time.Date(2026, time.December, 10, 15, 0, 0, 0, studyLocation)

// screeningDay names the Study day an instant falls in.
func screeningDay(at time.Time) string { return StudyDayStart(at).Format(time.DateOnly) }

func TestSpreadStudyScreeningFirstReviewsStartsOnTheNextStudyDay(t *testing.T) {
	due := SpreadStudyScreeningFirstReviews(2, nil, screeningSpreadNow)
	require.Len(t, due, 2)
	next := NextStudyDayStart(screeningSpreadNow)
	assert.True(t, next.Equal(due[0]), "the first review starts on the next Study day, not today")
	assert.True(t, next.Equal(due[1]))
}

func TestSpreadStudyScreeningFirstReviewsCapsEachStudyDay(t *testing.T) {
	due := SpreadStudyScreeningFirstReviews(ScreeningFirstReviewsPerDay+5, nil, screeningSpreadNow)
	require.Len(t, due, ScreeningFirstReviewsPerDay+5)
	first := NextStudyDayStart(screeningSpreadNow)
	second := NextStudyDayStart(first)
	for i := range ScreeningFirstReviewsPerDay {
		assert.True(t, first.Equal(due[i]), "word %d fills the first day", i)
	}
	for i := ScreeningFirstReviewsPerDay; i < len(due); i++ {
		assert.True(t, second.Equal(due[i]), "word %d spills onto the next day", i)
	}
}

func TestSpreadStudyScreeningFirstReviewsCarriesOverEarlierPages(t *testing.T) {
	next := NextStudyDayStart(screeningSpreadNow)
	load := []StudyScreeningReviewDay{{StudyDay: screeningDay(next), Scheduled: ScreeningFirstReviewsPerDay - 2}}
	due := SpreadStudyScreeningFirstReviews(5, load, screeningSpreadNow)
	require.Len(t, due, 5)
	assert.True(t, next.Equal(due[0]), "the last two places of the first day are filled first")
	assert.True(t, next.Equal(due[1]))
	assert.True(t, NextStudyDayStart(next).Equal(due[2]), "the rest move to the next day")
	assert.True(t, NextStudyDayStart(next).Equal(due[4]))
}

func TestSpreadStudyScreeningFirstReviewsCountsOnlyWordsAwaitingTheirFirstReview(t *testing.T) {
	next := NextStudyDayStart(screeningSpreadNow)
	// Five of the day's 45 screened words have had their first review, so only
	// 40 still count against the cap: the day is full.
	load := []StudyScreeningReviewDay{{StudyDay: screeningDay(next), Scheduled: 45, Reviewed: 5}}
	due := SpreadStudyScreeningFirstReviews(1, load, screeningSpreadNow)
	require.Len(t, due, 1)
	assert.True(t, NextStudyDayStart(next).Equal(due[0]), "a full day of unreviewed words is skipped")

	// Ten reviewed leaves room for the page.
	load = []StudyScreeningReviewDay{{StudyDay: screeningDay(next), Scheduled: 45, Reviewed: 10}}
	due = SpreadStudyScreeningFirstReviews(1, load, screeningSpreadNow)
	require.Len(t, due, 1)
	assert.True(t, next.Equal(due[0]), "reviewed words free their places")
}

func TestSpreadStudyScreeningFirstReviewsIgnoresDaysBeforeTheNext(t *testing.T) {
	today := StudyDayStart(screeningSpreadNow)
	load := []StudyScreeningReviewDay{{StudyDay: screeningDay(today), Scheduled: 400}}
	due := SpreadStudyScreeningFirstReviews(1, load, screeningSpreadNow)
	require.Len(t, due, 1)
	assert.True(t, NextStudyDayStart(screeningSpreadNow).Equal(due[0]), "a full earlier day never delays the next page")
}

func TestStudyFrequencyTotalSumsTheLemmaAndItsForms(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 3.0, "hauser": 2.0})
	total := StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), []string{"Hauser"}, table)
	assert.InDelta(t, 1_000+100, total, 1e-9, "the lemma and its distinct forms are summed")
	assert.Zero(t, StudyFrequencyTotal(IdiomItem("de", "ins gras beissen"), nil, table), "an Idiom has no evidence")
	assert.Zero(t, StudyFrequencyTotal(WordItem("de", "haus", "NOUN", ""), nil, nil), "no table, no evidence")
}

func TestStudyScreeningEligibleNeedsAWordOfAnAnalyzablePartOfSpeech(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	status := StudyStatusAcquiring

	word := screeningCandidate("haus", "NOUN", 1)
	assert.True(t, StudyScreeningEligible(word, status, table), "a noun is a word")

	for _, upos := range []string{"NOUN", "VERB", "ADJ", "ADV"} {
		candidate := screeningCandidate("haus", upos, 1)
		assert.True(t, StudyScreeningEligible(candidate, status, table), upos)
	}
	for _, upos := range []string{"PRON", "DET", "ADP", "PART", ""} {
		candidate := screeningCandidate("haus", upos, 1)
		assert.False(t, StudyScreeningEligible(candidate, status, table), upos)
	}

	idiom := screeningCandidate("ins gras beissen", "", 1)
	idiom.ItemKind = StudyItemIdiom
	assert.False(t, StudyScreeningEligible(idiom, status, table), "Screening handles words only")
}

func TestStudyScreeningEligibleNeedsAnAcquiringLanguageWithFrequencyData(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	candidate := screeningCandidate("haus", "NOUN", 1)

	assert.True(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table))
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusMaintaining, table), "Maintaining takes no new words")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusPaused, table), "Paused takes no new words")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, nil), "no frequency data, no order")
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, StudyFrequencyTable{}), "an empty table has no data")
}

func TestStudyScreeningEligibleAppliesTheStudyFrequencyFloor(t *testing.T) {
	table := screeningTable(map[string]float64{
		"accorgere": 2.7,
		"accorgo":   2.7,
		"accorsi":   2.5,
		"haus":      StudyFrequencyFloor,
	})
	candidate := StudyScreeningCandidate{StudyItem: WordItem("it", "accorgere", "VERB", ""), Occurrences: 1, InReadText: true}
	assert.False(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table), "the lemma alone is below the floor")
	candidate.Forms = []string{"accorgo", "accorsi"}
	assert.True(t, StudyScreeningEligible(candidate, StudyStatusAcquiring, table), "the lemma and its forms cross the floor")

	atFloor := screeningCandidate("haus", "NOUN", 1)
	assert.True(t, StudyScreeningEligible(atFloor, StudyStatusAcquiring, table), "a value exactly at the floor is not below it")
}

func TestStudyScreeningEligibleNeedsNoStudyStateAndAReadTextOccurrence(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 5.0})
	status := StudyStatusAcquiring
	base := screeningCandidate("haus", "NOUN", 1)
	require.True(t, StudyScreeningEligible(base, status, table))

	inStudy := base
	inStudy.InStudy = true
	assert.False(t, StudyScreeningEligible(inStudy, status, table), "a word in study is never screened")

	// A withdrawn word still has Study progress, so it is InStudy and stays out.
	withdrawn := base
	withdrawn.InStudy = true
	assert.False(t, StudyScreeningEligible(withdrawn, status, table), "withdrawn progress is still progress")

	held := base
	held.Held = true
	assert.False(t, StudyScreeningEligible(held, status, table), "an open Wrong-word report holds the word")

	discarded := base
	discarded.Discarded = true
	assert.False(t, StudyScreeningEligible(discarded, status, table), "a Discarded word stays out")

	notYet := base
	notYet.NotYet = true
	assert.False(t, StudyScreeningEligible(notYet, status, table), "a word answered Not yet never returns to Screening")

	unread := base
	unread.InReadText = false
	assert.False(t, StudyScreeningEligible(unread, status, table), "a word never met in Read text is not screened")
}

func TestStudyScreeningNotYetOnPageKeepsOnlyConfirmedWords(t *testing.T) {
	haus, hund, tisch := WordItem("de", "haus", "NOUN", ""), WordItem("de", "hund", "NOUN", ""), WordItem("de", "tisch", "NOUN", "")
	answers := StudyScreeningNotYetOnPage([]StudyItem{haus, hund}, []StudyItem{hund, tisch})
	assert.Equal(t, map[StudyItem]bool{hund: true}, answers,
		"an answer for a word the confirmation skipped is ignored")
}

func TestOrderStudyScreeningRanksByFrequencyThenOccurrencesThenKey(t *testing.T) {
	table := screeningTable(map[string]float64{
		"haus":    4.0,
		"hund":    4.0,
		"tisch":   3.5,
		"fenster": 3.1,
	})
	candidates := []StudyScreeningCandidate{
		screeningCandidate("fenster", "NOUN", 9),
		screeningCandidate("tisch", "NOUN", 1),
		screeningCandidate("hund", "NOUN", 3),
		screeningCandidate("haus", "VERB", 2),
		screeningCandidate("haus", "NOUN", 2),
	}

	ordered := OrderStudyScreening(candidates, table)
	require.Len(t, ordered, 5)
	assert.Equal(t, "hund", ordered[0].CanonicalLemma, "the highest summed frequency leads, ranked by occurrences")
	assert.Equal(t, "haus", ordered[1].CanonicalLemma, "an equal frequency and occurrence count falls to the key")
	assert.Equal(t, "NOUN", ordered[1].UPOS)
	assert.Equal(t, "haus", ordered[2].CanonicalLemma)
	assert.Equal(t, "VERB", ordered[2].UPOS)
	assert.Equal(t, "tisch", ordered[3].CanonicalLemma)
	assert.Equal(t, "fenster", ordered[4].CanonicalLemma, "occurrences never outrank a higher frequency")
}

func TestOrderStudyScreeningIgnoresSurfaceForms(t *testing.T) {
	table := screeningTable(map[string]float64{"accorgere": 2.7, "accorgo": 5.0, "tisch": 3.0})
	forms := screeningCandidate("accorgere", "VERB", 1, "accorgo")
	plain := screeningCandidate("tisch", "NOUN", 1)

	ordered := OrderStudyScreening([]StudyScreeningCandidate{forms, plain}, table)
	require.Len(t, ordered, 2)
	assert.Equal(t, plain.StudyItem, ordered[0].StudyItem, "a surface form's frequency never lifts its lemma's rank")
}

func TestOrderStudyScreeningWeighsFrequencyByPartOfSpeechShare(t *testing.T) {
	table := screeningTable(map[string]float64{"nicht": 6.0, "haus": 4.0, "wohl": 4.5})
	misTag := screeningCandidate("nicht", "NOUN", 1)
	misTag.LemmaOccurrences = 1319
	attested := screeningCandidate("haus", "NOUN", 5)
	adv := screeningCandidate("wohl", "ADV", 2)
	adv.LemmaOccurrences = 8 // the rest is PART or another part Screening never offers

	ordered := OrderStudyScreening([]StudyScreeningCandidate{misTag, adv, attested}, table)
	require.Len(t, ordered, 3)
	assert.Equal(t, attested.StudyItem, ordered[0].StudyItem, "a well-attested word outranks a rare mis-tag of a commoner lemma")
	assert.Equal(t, adv.StudyItem, ordered[1].StudyItem, "a minority use ranks by its share")
	assert.Equal(t, misTag.StudyItem, ordered[2].StudyItem)
}

func TestOrderStudyScreeningScoresAnAbsentLemmaZeroAndLast(t *testing.T) {
	table := screeningTable(map[string]float64{"haus": 4.0, "voraus": 3.0})
	absent := screeningCandidate("voraussein", "VERB", 50, "voraus")
	known := screeningCandidate("haus", "NOUN", 1)

	ordered := OrderStudyScreening([]StudyScreeningCandidate{absent, known}, table)
	assert.Equal(t, []StudyItem{known.StudyItem, absent.StudyItem}, []StudyItem{ordered[0].StudyItem, ordered[1].StudyItem})
	assert.Zero(t, StudyScreeningScore(absent, table))
	assert.True(t, StudyScreeningEligible(absent, StudyStatusAcquiring, table), "a zero score leaves the word eligible")
}

func TestStudyScreeningPOSShareSurvivesAZeroLemmaTotal(t *testing.T) {
	candidate := screeningCandidate("haus", "NOUN", 3)
	candidate.LemmaOccurrences = 0
	assert.Zero(t, StudyScreeningPOSShare(candidate))
	assert.InDelta(t, 0.25, StudyScreeningPOSShare(StudyScreeningCandidate{Occurrences: 1, LemmaOccurrences: 4}), 1e-9)
}
