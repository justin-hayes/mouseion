package main

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
)

// seedStudyEvidence gives the German Study evidence page deterministic counts.
// The fixture store binds no analysed reading, so the scenario states what its
// Read spans and Lookups stand for. One word of each state keeps the rows and
// their rates meaningful; "Haus" is shown, "Hause" is another unshown form, and
// "Häusern" is a Distinct unshown form, so all three Mature rows are populated.
// "Hund" is not in study and was not primed, and "Maus" is not in study and was
// primed before every Encounter, so both not-in-study rows are populated.
// A word with reviews only seeds the second table: four Mature reviews with a
// Review context (one Again), two with the introducing sentence (one Again),
// and one each of a pre-D1 review and a non-Mature review that do not count.
// Two new words wait for a read sentence, so the waiting line has a
// deterministic count.
func seedStudyEvidence(store *fixtures.Store) {
	now := time.Now().UTC()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	maus := domain.WordItem("de", "maus", "NOUN", "")
	tuer := domain.WordItem("de", "tür", "NOUN", "")
	event := func(identity domain.StudyItem, kind domain.StudyEvidenceEventKind, at time.Time, surface string) domain.StudyEvidenceEvent {
		return domain.StudyEvidenceEvent{Identity: identity, Kind: kind, At: at, Surface: surface}
	}
	mature := domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: 30}
	again := domain.StudyMemory{State: domain.StudyStateRelearning, ScheduledDays: 1}
	review := func(at time.Time, grade domain.StudyGrade, kind domain.ReviewContextKind, before, after domain.StudyMemory) domain.StudyEvidenceReview {
		return domain.StudyEvidenceReview{At: at, Grade: grade, Before: before, After: after, ContextKind: kind}
	}
	store.SeedStudyEvidence(fixtures.OwnerID, "de", domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{
			// Mature: the word was answered Already known before every Encounter.
			event(haus, domain.StudyEvidenceEncounter, now.Add(-2*time.Hour), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-90*time.Minute), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hause"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-30*time.Minute), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-20*time.Minute), "Häusern"),
			event(haus, domain.StudyEvidenceLookup, now.Add(-18*time.Minute), "Häusern"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-15*time.Minute), "Häusern"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-10*time.Minute), "Haus"),
			// In study, not Mature: one graded review, then three Encounters and
			// one Lookup.
			event(buch, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Buch"),
			event(buch, domain.StudyEvidenceEncounter, now.Add(-40*time.Minute), "Buches"),
			event(buch, domain.StudyEvidenceEncounter, now.Add(-5*time.Minute), "Buch"),
			event(buch, domain.StudyEvidenceLookup, now.Add(-45*time.Minute), "Buch"),
			// Not in study, not primed: four Encounters, two of them followed
			// by a Lookup.
			event(hund, domain.StudyEvidenceEncounter, now.Add(-3*time.Hour), "Hund"),
			event(hund, domain.StudyEvidenceLookup, now.Add(-3*time.Hour+time.Minute), "Hund"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-2*time.Hour), "Hunde"),
			event(hund, domain.StudyEvidenceLookup, now.Add(-2*time.Hour+time.Minute), "Hunde"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hund"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hund"),
			// Not in study, primed: a Primer card was first answered before both
			// Encounters, and no Lookup followed them.
			event(maus, domain.StudyEvidenceEncounter, now.Add(-4*time.Hour), "Maus"),
			event(maus, domain.StudyEvidenceEncounter, now.Add(-3*time.Hour-30*time.Minute), "Mäuse"),
		},
		Primed: domain.StudyEvidencePrimed{
			maus: {now.Add(-5 * time.Hour)},
		},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{
			haus: {AlreadyKnown: []domain.StudyEvidenceAlreadyKnown{{At: now.Add(-24 * time.Hour)}}},
			buch: {Reviews: []domain.StudyEvidenceReview{{
				At: now.Add(-24 * time.Hour), Grade: domain.StudyGradeGotIt,
				Before:      domain.StudyMemory{State: domain.StudyStateLearning},
				After:       domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: 5},
				ContextKind: domain.ReviewContextIntroducing,
			}}},
			tuer: {Reviews: []domain.StudyEvidenceReview{
				review(now.Add(-7*time.Hour), domain.StudyGradeGotIt, domain.ReviewContextReview, mature, mature),
				review(now.Add(-6*time.Hour), domain.StudyGradeGotIt, domain.ReviewContextReview, mature, mature),
				review(now.Add(-5*time.Hour), domain.StudyGradeAgain, domain.ReviewContextReview, mature, again),
				review(now.Add(-4*time.Hour), domain.StudyGradeGotIt, domain.ReviewContextReview, mature, mature),
				review(now.Add(-3*time.Hour), domain.StudyGradeGotIt, domain.ReviewContextIntroducing, mature, mature),
				review(now.Add(-2*time.Hour), domain.StudyGradeAgain, domain.ReviewContextIntroducing, mature, again),
				// Before D1: the context kind is empty, so neither row counts it.
				review(now.Add(-time.Hour), domain.StudyGradeAgain, "", mature, again),
				// Not Mature before the review: excluded too.
				review(now.Add(-30*time.Minute), domain.StudyGradeAgain, domain.ReviewContextIntroducing, domain.StudyMemory{State: domain.StudyStateLearning, ScheduledDays: 5}, again),
			}},
		},
		Forms: domain.StudyEvidenceForms{
			haus: {"haus": now.Add(-24 * time.Hour)},
			buch: {"buch": now.Add(-24 * time.Hour)},
		},
		WaitingWords: 2,
	})
}
