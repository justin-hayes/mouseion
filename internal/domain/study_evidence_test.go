package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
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
	crossed := evidenceReview(evidenceDay(21), FluencyMaturityDays)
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
			assert.Equal(t, tc.want, tc.history.StateAt(tc.at))
		})
	}
}

func TestStudyEvidenceFormShownBeforeTheMoment(t *testing.T) {
	t.Parallel()
	haus := WordItem("de", "haus", "NOUN", "")
	buch := WordItem("de", "buch", "NOUN", "")
	evidence := StudyEvidenceFacts{Forms: []StudyEvidenceForm{
		{Surface: "Haus", ShownAt: evidenceDay(20)},
		{Surface: "Bücher", ShownAt: evidenceDay(22)},
	}}

	assert.True(t, evidence.At(haus, evidenceDay(21), "haus").FormShown, "forms compare case-folded")
	assert.True(t, evidence.At(haus, evidenceDay(21), " HAUS ").FormShown)
	assert.False(t, evidence.At(haus, evidenceDay(19), "haus").FormShown, "a form shown after the event does not count")
	assert.True(t, evidence.At(haus, evidenceDay(22), "Bücher").FormShown, "a form shown at the moment counts")
	assert.True(t, evidence.At(haus, evidenceDay(23), "Bücher").FormShown)
	assert.False(t, evidence.At(haus, evidenceDay(21), "Hund").FormShown)
	assert.False(t, evidence.At(haus, evidenceDay(21), "").FormShown, "an event without a written form is not a shown form")
	assert.True(t, evidence.At(buch, evidenceDay(21), "Haus").FormShown,
		"the shown set is the language's, whatever word displayed the form")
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
			{Identity: haus, Kind: StudyEvidenceEncounter, At: evidenceDay(22)},
			{Identity: buch, Kind: StudyEvidenceLookup, At: evidenceDay(20), Surface: "Buch"},
		},
		Histories: map[StudyItem]StudyEvidenceHistory{
			haus: {AlreadyKnown: []StudyEvidenceAlreadyKnown{{At: evidenceDay(20)}}},
			buch: {Reviews: []StudyEvidenceReview{evidenceReview(evidenceDay(20), 5)}},
		},
		Forms: []StudyEvidenceForm{{Surface: "haus", ShownAt: evidenceDay(20)}},
	}

	assert.True(t, evidence.HasData())
	got := evidence.Tallies()
	assert.Equal(t, map[StudyEvidenceRow]StudyEvidenceTally{
		StudyEvidenceRowNotInStudy:     {Encounters: 1, Lookups: 1},
		StudyEvidenceRowInStudy:        {Lookups: 1},
		StudyEvidenceRowMatureShown:    {Encounters: 1, Lookups: 1},
		StudyEvidenceRowMatureNotShown: {Encounters: 2},
	}, got)
	assert.Equal(t, int64(3), got[StudyEvidenceRowMatureShown].Encounters+got[StudyEvidenceRowMatureNotShown].Encounters,
		"the two Mature rows sum to the former Mature row")
	assert.Equal(t, int64(1), got[StudyEvidenceRowMatureShown].Lookups+got[StudyEvidenceRowMatureNotShown].Lookups)
}

func TestStudyEvidenceRowsListTheTableInItsOrder(t *testing.T) {
	t.Parallel()
	assert.Equal(t, []StudyEvidenceRow{
		StudyEvidenceRowNotInStudy,
		StudyEvidenceRowInStudy,
		StudyEvidenceRowMatureShown,
		StudyEvidenceRowMatureNotShown,
	}, StudyEvidenceRows())
}

func TestStudyEvidenceWithoutEventsHasNoData(t *testing.T) {
	t.Parallel()
	assert.False(t, StudyEvidenceFacts{}.HasData())
}
