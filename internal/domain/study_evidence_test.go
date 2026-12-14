package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func evidenceDay(day int) time.Time {
	return time.Date(2026, 11, day, 9, 0, 0, 0, time.UTC)
}

func evidenceReview(at time.Time, days int64) StudyEvidenceReview {
	return StudyEvidenceReview{At: at, After: StudyMemory{State: StudyStateReview, ScheduledDays: days}}
}

func TestStudyEvidenceStateAtTheMoment(t *testing.T) {
	t.Parallel()
	learning := evidenceReview(evidenceDay(20), 5)
	crossed := evidenceReview(evidenceDay(21), MatureDays)
	lapsed := evidenceReview(evidenceDay(22), 2)
	lapsed.After.State = StudyStateRelearning

	cases := map[string]struct {
		history StudyEvidenceHistory
		at      time.Time
		want    StudyEvidenceState
	}{
		"no history":                            {StudyEvidenceHistory{}, evidenceDay(25), StudyEvidenceNotInStudy},
		"before the first review":               {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{learning}}, evidenceDay(19), StudyEvidenceNotInStudy},
		"on the first review":                   {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{learning}}, evidenceDay(20), StudyEvidenceInStudy},
		"during learning":                       {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{learning}}, evidenceDay(20).Add(time.Hour), StudyEvidenceInStudy},
		"crossing the mature interval":          {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{learning, crossed}}, evidenceDay(21), StudyEvidenceMature},
		"a review below 21 ends maturity":       {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{crossed, evidenceReview(evidenceDay(21).Add(time.Hour), 20)}}, evidenceDay(22), StudyEvidenceInStudy},
		"a lapse into relearning ends maturity": {StudyEvidenceHistory{Reviews: []StudyEvidenceReview{crossed, lapsed}}, evidenceDay(22), StudyEvidenceInStudy},
		"Already known makes it mature at once": {StudyEvidenceHistory{AlreadyKnown: []StudyEvidenceAlreadyKnown{{At: evidenceDay(20)}}}, evidenceDay(20), StudyEvidenceMature},
		"a later lapse ends Already-known maturity": {StudyEvidenceHistory{
			AlreadyKnown: []StudyEvidenceAlreadyKnown{{At: evidenceDay(20)}},
			Reviews:      []StudyEvidenceReview{lapsed},
		}, evidenceDay(23), StudyEvidenceInStudy},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, tc.history.StateAt(tc.at))
		})
	}
}

func TestStudyEvidenceFormShownBeforeTheMoment(t *testing.T) {
	t.Parallel()
	haus := WordItem("de", "haus", "NOUN", "")
	buch := WordItem("de", "buch", "NOUN", "")
	forms := StudyEvidenceForms{}
	forms.Add(haus, "Haus", evidenceDay(20))
	forms.Add(haus, "Bücher", evidenceDay(22))
	evidence := StudyEvidenceFacts{Forms: forms}

	t.Run("a form shown before the moment matches case-folded", func(t *testing.T) {
		t.Parallel()
		require.True(t, evidence.At(haus, evidenceDay(21), "haus").FormShown)
		require.True(t, evidence.At(haus, evidenceDay(21), " HAUS ").FormShown)
	})
	t.Run("a form shown after the moment does not count", func(t *testing.T) {
		t.Parallel()
		require.False(t, evidence.At(haus, evidenceDay(19), "haus").FormShown)
	})
	t.Run("a form shown at the moment counts", func(t *testing.T) {
		t.Parallel()
		require.True(t, evidence.At(haus, evidenceDay(22), "Bücher").FormShown)
		require.True(t, evidence.At(haus, evidenceDay(23), "Bücher").FormShown)
	})
	t.Run("another form of the same word does not count", func(t *testing.T) {
		t.Parallel()
		require.False(t, evidence.At(haus, evidenceDay(21), "Hund").FormShown)
	})
	t.Run("an event without a written form is not a shown form", func(t *testing.T) {
		t.Parallel()
		require.False(t, evidence.At(haus, evidenceDay(21), "").FormShown)
	})
	t.Run("a form shown for another word does not count", func(t *testing.T) {
		t.Parallel()
		require.False(t, evidence.At(buch, evidenceDay(21), "Haus").FormShown,
			"the shown forms belong to the word whose material displayed them")
	})
}

func TestStudyEvidenceFormShownFoldsGreekFinalSigma(t *testing.T) {
	t.Parallel()
	logos := WordItem("el", "λόγος", "NOUN", "")
	forms := StudyEvidenceForms{}
	// Material written in capitals displays "ΛΌΓΟΣ", which lowercases to a
	// medial sigma; the learner's reading event meets the final sigma.
	forms.Add(logos, "ΛΌΓΟΣ", evidenceDay(20))
	evidence := StudyEvidenceFacts{Forms: forms}

	require.True(t, evidence.At(logos, evidenceDay(21), "λόγος").FormShown,
		"a final sigma and a medial sigma are the same written form")
	require.True(t, evidence.At(logos, evidenceDay(21), "ΛΌΓΟΣ").FormShown)
	require.False(t, evidence.At(logos, evidenceDay(19), "λόγος").FormShown)
}

func TestStudyEvidenceTalliesEachEventInItsRowAtTheMoment(t *testing.T) {
	t.Parallel()
	haus := WordItem("de", "haus", "NOUN", "")
	buch := WordItem("de", "buch", "NOUN", "")
	evidence := StudyEvidenceFacts{
		Events: []StudyEvidenceEvent{
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(19), Surface: "Haus"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(19), Surface: "Haus"},
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(22), Surface: "Haus"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(22), Surface: " Haus "},
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(22), Surface: "Hause"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(22), Surface: "Hause"},
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(22)},
			// "Häusern" is Distinct from "Haus"; Study shows it only later, so
			// an event before that moment is in the unshown Distinct row...
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(22), Surface: "Häusern"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(22), Surface: "Häusern"},
			// ...and an event at the showing moment is in the shown row.
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(23), Surface: "Häusern"},
			{Identity: buch, Kind: StudyEvidenceLookup, At: evidenceDay(20), Surface: "Buch"},
		},
		Histories: map[StudyItem]StudyEvidenceHistory{
			haus: {AlreadyKnown: []StudyEvidenceAlreadyKnown{{At: evidenceDay(20)}}},
			buch: {Reviews: []StudyEvidenceReview{evidenceReview(evidenceDay(20), 5)}},
		},
		Forms: StudyEvidenceForms{haus: {"haus": evidenceDay(20), "häusern": evidenceDay(23)}},
	}

	require.True(t, evidence.HasData())
	got := evidence.Tallies()
	require.Equal(t, map[StudyEvidenceRow]StudyEvidenceTally{
		StudyEvidenceRowNotInStudyPrimed:       {},
		StudyEvidenceRowNotInStudyNotPrimed:    {Encounters: 1, Lookups: 1},
		StudyEvidenceRowInStudy:                {Lookups: 1},
		StudyEvidenceRowMatureShown:            {Encounters: 2, Lookups: 1},
		StudyEvidenceRowMatureDistinctNotShown: {Encounters: 1, Lookups: 1},
		StudyEvidenceRowMatureOtherNotShown:    {Encounters: 2, Lookups: 1},
	}, got)
	require.Equal(t, int64(5), got[StudyEvidenceRowMatureShown].Encounters+
		got[StudyEvidenceRowMatureDistinctNotShown].Encounters+
		got[StudyEvidenceRowMatureOtherNotShown].Encounters,
		"the three Mature rows count every Mature event")
	require.Equal(t, int64(3), got[StudyEvidenceRowMatureShown].Lookups+
		got[StudyEvidenceRowMatureDistinctNotShown].Lookups+
		got[StudyEvidenceRowMatureOtherNotShown].Lookups)
}

func TestStudyEvidenceTalliesSplitNotInStudyByPrimingAtTheMoment(t *testing.T) {
	t.Parallel()
	haus := WordItem("de", "haus", "NOUN", "")
	evidence := StudyEvidenceFacts{
		Events: []StudyEvidenceEvent{
			// Before the first answer, so not primed.
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(19), Surface: "Haus"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(19), Surface: "Haus"},
			// At the first answer's moment: still not primed, because the ADR
			// says before.
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(20), Surface: "Haus"},
			// After it, so primed.
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(21), Surface: "Häuser"},
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(21), Surface: "Häuser"},
		},
		Primed: StudyEvidencePrimed{haus: {evidenceDay(20)}},
	}

	got := evidence.Tallies()
	require.Equal(t, StudyEvidenceTally{Encounters: 2, Lookups: 1}, got[StudyEvidenceRowNotInStudyNotPrimed])
	require.Equal(t, StudyEvidenceTally{Encounters: 1, Lookups: 1}, got[StudyEvidenceRowNotInStudyPrimed])
	require.True(t, evidence.At(haus, evidenceDay(21), "Häuser").Primed)
	require.False(t, evidence.At(haus, evidenceDay(20), "Haus").Primed,
		"a first answer at the event's moment is not before it")
}

// TestStudyEvidenceTalliesLeaveAlreadyKnownPrimerAnswersOutOfBothNotInStudyRows
// holds ADR 0190 decision 11: a word answered Already known on a Primer card
// counts in neither Not-in-study row, whether the event came before or after
// the answer. Another word still counts as before.
func TestStudyEvidenceTalliesLeaveAlreadyKnownPrimerAnswersOutOfBothNotInStudyRows(t *testing.T) {
	t.Parallel()
	haus := WordItem("de", "haus", "NOUN", "")
	hund := WordItem("de", "hund", "NOUN", "")
	evidence := StudyEvidenceFacts{
		Events: []StudyEvidenceEvent{
			// Before the answer, so the primed split alone would count it as
			// not primed.
			{Identity: haus, Kind: StudyEvidenceLookup, At: evidenceDay(19), Surface: "Haus"},
			// After it, so the primed split alone would count it as primed.
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(21), Surface: "Haus"},
			{Identity: hund, Kind: StudyEvidenceEncounter, At: evidenceDay(21), Surface: "Hund"},
		},
		Primed:             StudyEvidencePrimed{haus: {evidenceDay(20)}},
		PrimerAlreadyKnown: StudyEvidencePrimerAlreadyKnown{haus: true},
	}

	got := evidence.Tallies()
	require.Equal(t, StudyEvidenceTally{Encounters: 1}, got[StudyEvidenceRowNotInStudyNotPrimed],
		"the other word still counts and the answered word counts in neither row")
	require.Equal(t, StudyEvidenceTally{}, got[StudyEvidenceRowNotInStudyPrimed],
		"an answered word is not primed evidence")
}

func TestStudyEvidenceRowsListTheTableInItsOrder(t *testing.T) {
	t.Parallel()
	require.Equal(t, []StudyEvidenceRow{
		StudyEvidenceRowNotInStudyPrimed,
		StudyEvidenceRowNotInStudyNotPrimed,
		StudyEvidenceRowInStudy,
		StudyEvidenceRowMatureShown,
		StudyEvidenceRowMatureDistinctNotShown,
		StudyEvidenceRowMatureOtherNotShown,
	}, StudyEvidenceRows())
}

func TestStudyEvidenceWithoutEventsHasNoData(t *testing.T) {
	t.Parallel()
	require.False(t, StudyEvidenceFacts{}.HasData())
}

func TestStudyEvidenceContextTalliesCountMatureReviewsSinceD1(t *testing.T) {
	t.Parallel()
	mature := StudyMemory{State: StudyStateReview, ScheduledDays: MatureDays}
	lapsed := StudyMemory{State: StudyStateRelearning, ScheduledDays: 1}
	learning := StudyMemory{State: StudyStateLearning, ScheduledDays: 5}
	word := WordItem("de", "haus", "NOUN", "")
	facts := StudyEvidenceFacts{Histories: map[StudyItem]StudyEvidenceHistory{
		word: {Reviews: []StudyEvidenceReview{
			{At: evidenceDay(1), Grade: StudyGradeGotIt, Before: mature, After: mature, ContextKind: ReviewContextReview},
			{At: evidenceDay(2), Grade: StudyGradeAgain, Before: mature, After: lapsed, ContextKind: ReviewContextReview},
			{At: evidenceDay(3), Grade: StudyGradeGotIt, Before: mature, After: mature, ContextKind: ReviewContextIntroducing},
			{At: evidenceDay(4), Grade: StudyGradeAgain, Before: mature, After: lapsed, ContextKind: ReviewContextIntroducing},
			{At: evidenceDay(5), Grade: StudyGradeAgain, Before: mature, After: lapsed, ContextKind: ReviewContextIntroducing},
			// A review from before D1: the context kind was not recorded.
			{At: evidenceDay(6), Grade: StudyGradeAgain, Before: mature, After: lapsed},
			// A non-Mature review keeps the introducing sentence and does not
			// count.
			{At: evidenceDay(7), Grade: StudyGradeAgain, Before: learning, After: lapsed, ContextKind: ReviewContextIntroducing},
		}},
	}}

	tallies, readiness := facts.ContextTallies()
	require.Equal(t, StudyEvidenceContextTally{Reviews: 2, Again: 1}, tallies[StudyEvidenceContextReview])
	require.Equal(t, StudyEvidenceContextTally{Reviews: 3, Again: 2}, tallies[StudyEvidenceContextIntroducing])
	reviewRate, ok := tallies[StudyEvidenceContextReview].AgainRate()
	require.True(t, ok)
	require.InDelta(t, 50.0, reviewRate, 0.0001)
	introducingRate, ok := tallies[StudyEvidenceContextIntroducing].AgainRate()
	require.True(t, ok)
	require.InDelta(t, 66.6667, introducingRate, 0.0001)
	require.Equal(t, StudyEvidenceReadiness{Used: 2, Qualifying: 5}, readiness)
	share, ok := readiness.Share()
	require.True(t, ok)
	require.InDelta(t, 40.0, share, 0.0001)
}

func TestStudyEvidenceContextTalliesAreEmptyWithoutQualifyingReviews(t *testing.T) {
	t.Parallel()
	mature := StudyMemory{State: StudyStateReview, ScheduledDays: MatureDays}
	learning := StudyMemory{State: StudyStateLearning, ScheduledDays: 5}
	word := WordItem("de", "haus", "NOUN", "")
	facts := StudyEvidenceFacts{Histories: map[StudyItem]StudyEvidenceHistory{
		word: {Reviews: []StudyEvidenceReview{
			{At: evidenceDay(1), Grade: StudyGradeAgain, Before: mature}, // pre-D1
			{At: evidenceDay(2), Grade: StudyGradeAgain, Before: learning, ContextKind: ReviewContextIntroducing},
		}},
	}}

	tallies, readiness := facts.ContextTallies()
	require.Equal(t, StudyEvidenceContextTally{}, tallies[StudyEvidenceContextReview])
	require.Equal(t, StudyEvidenceContextTally{}, tallies[StudyEvidenceContextIntroducing])
	_, ok := tallies[StudyEvidenceContextReview].AgainRate()
	require.False(t, ok)
	_, ok = tallies[StudyEvidenceContextIntroducing].AgainRate()
	require.False(t, ok)
	require.Equal(t, StudyEvidenceReadiness{}, readiness)
	_, ok = readiness.Share()
	require.False(t, ok)
}

func TestStudyEvidenceContextRowsListTheTableInItsOrder(t *testing.T) {
	t.Parallel()
	require.Equal(t, []StudyEvidenceContextRow{
		StudyEvidenceContextReview,
		StudyEvidenceContextIntroducing,
	}, StudyEvidenceContextRows())
}
