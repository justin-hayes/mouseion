package main

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/fixtures"
)

// seedStudyEvidence gives the German Study evidence page deterministic counts.
// The fixture store binds no analysed reading, so the scenario states what its
// Read spans and Lookups stand for. One word of each state keeps the three rows
// and their rates meaningful; two forms are recorded as Study showed them, so a
// later split of the Mature row can be proved too.
func seedStudyEvidence(store *fixtures.Store) {
	now := time.Now().UTC()
	haus := domain.WordItem("de", "haus", "NOUN", "")
	buch := domain.WordItem("de", "buch", "NOUN", "")
	hund := domain.WordItem("de", "hund", "NOUN", "")
	event := func(identity domain.StudyItem, kind domain.StudyEvidenceEventKind, at time.Time, surface string) domain.StudyEvidenceEvent {
		return domain.StudyEvidenceEvent{Identity: identity, Kind: kind, At: at, Surface: surface}
	}
	store.SeedStudyEvidence(fixtures.OwnerID, "de", domain.StudyEvidenceFacts{
		Events: []domain.StudyEvidenceEvent{
			// Mature: the word was answered Already known before every Encounter.
			event(haus, domain.StudyEvidenceEncounter, now.Add(-2*time.Hour), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-90*time.Minute), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hause"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-30*time.Minute), "Haus"),
			event(haus, domain.StudyEvidenceEncounter, now.Add(-10*time.Minute), "Haus"),
			// In study, not Mature: one graded review, then three Encounters and
			// one Lookup.
			event(buch, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Buch"),
			event(buch, domain.StudyEvidenceEncounter, now.Add(-40*time.Minute), "Buches"),
			event(buch, domain.StudyEvidenceEncounter, now.Add(-5*time.Minute), "Buch"),
			event(buch, domain.StudyEvidenceLookup, now.Add(-45*time.Minute), "Buch"),
			// Not in study: four Encounters, two of them followed by a Lookup.
			event(hund, domain.StudyEvidenceEncounter, now.Add(-3*time.Hour), "Hund"),
			event(hund, domain.StudyEvidenceLookup, now.Add(-3*time.Hour+time.Minute), "Hund"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-2*time.Hour), "Hunde"),
			event(hund, domain.StudyEvidenceLookup, now.Add(-2*time.Hour+time.Minute), "Hunde"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hund"),
			event(hund, domain.StudyEvidenceEncounter, now.Add(-time.Hour), "Hund"),
		},
		Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{
			haus: {
				AlreadyKnown: []domain.StudyEvidenceAlreadyKnown{{At: now.Add(-24 * time.Hour)}},
				Forms:        []domain.StudyEvidenceForm{{Surface: "Haus", ShownAt: now.Add(-24 * time.Hour)}},
			},
			buch: {
				Reviews: []domain.StudyEvidenceReview{{At: now.Add(-24 * time.Hour), After: domain.StudyMemory{State: domain.StudyStateReview, ScheduledDays: 5}}},
				Forms:   []domain.StudyEvidenceForm{{Surface: "Buch", ShownAt: now.Add(-24 * time.Hour)}},
			},
		},
	})
}
