package fixtures

// Contract status: illustrative. The Checklist browser scenario's seed only.

// SeedChecklistScenario gives German the Most-common Checklist scenario for the
// Checklist browser spec: its words met in Read text with one frequency table.
// It changes nothing outside its own fixture server.
func (s *Store) SeedChecklistScenario(owner string) error {
	s.seedScreeningScenario(owner, screeningScenarioFrequencyTable())
	return nil
}
