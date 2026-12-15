package fixtures

// Contract status: illustrative. The combined Checklist browser scenario's
// seeds only; the Checklist store transitions are contractual in study_primer.go.

import "github.com/justin-hayes/mouseion/internal/domain"

// checklistPrimerScenarioWords are the German Primer words the combined
// Checklist browser scenario seeds. They are disjoint from the Most-common
// scenario's words (its Haus and Hund supplied by the fixture server, Tisch and
// Fenster, and the screeningNN words), so confirming either source leaves the
// other's counts and order unchanged.
var checklistPrimerScenarioWords = []domain.StudyItem{
	domain.WordItem("de", "garten", "NOUN", ""),
	domain.WordItem("de", "blume", "NOUN", ""),
	domain.WordItem("de", "brot", "NOUN", ""),
	domain.WordItem("de", "fisch", "NOUN", ""),
	domain.WordItem("de", "katze", "NOUN", ""),
	domain.WordItem("de", "licht", "NOUN", ""),
	domain.WordItem("de", "mond", "NOUN", ""),
	domain.WordItem("de", "wald", "NOUN", ""),
	domain.WordItem("de", "wasser", "NOUN", ""),
	domain.WordItem("de", "stadt", "NOUN", ""),
	domain.WordItem("de", "berg", "NOUN", ""),
	domain.WordItem("de", "ufer", "NOUN", ""),
}

// SeedChecklistScenario gives German both Checklist sources at once for the
// Checklist browser spec: the Most-common scenario's words met in Read text and
// the Coming-up scenario's twelve ready Primer words, with disjoint identities
// and one frequency table covering both sets, so each source's assertions are
// independent of what the other confirmed. It changes nothing outside its own
// fixture server.
func (s *Store) SeedChecklistScenario(owner string) error {
	table := screeningScenarioFrequencyTable()
	for _, item := range checklistPrimerScenarioWords {
		table[item.CanonicalLemma] = 3.4
	}
	s.seedScreeningScenario(owner, table)
	return s.seedPrimerScenarioWords(owner, checklistPrimerScenarioWords)
}
