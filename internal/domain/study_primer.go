package domain

// StudyPrimerCardRecord is one historical Primer card as the retired fixture
// snapshot reads it: its word, the Study day of the batch it was in, and its
// first answer. It stays minimal until #4150 drops the Primer tables.
type StudyPrimerCardRecord struct {
	StudyItem
	StudyDay    string
	FirstAnswer StudyPrimerAnswer
}
