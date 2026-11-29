package domain

// AmbiguousCandidate is one of the learner's Books that carries an ambiguous
// Document digest.
type AmbiguousCandidate struct {
	BookID string
	Title  string
}

// AmbiguousDocument is a pushed Document no Document link joins to a Book that
// is ambiguous in one of two ways. Several of the learner's Books carry it in a
// content revision, current or superseded: it stays unlinked until the learner
// chooses one of Candidates. Or KOReader's statistics record it under several
// titles (TitleAmbiguous): Candidates is empty and the learner chooses any Book
// in their Reading; Titles are the distinct titles recorded. A digest both
// kinds of ambiguity apply to is listed as the first.
type AmbiguousDocument struct {
	UnlinkedDocument
	Candidates     []AmbiguousCandidate
	TitleAmbiguous bool
	Titles         []string
}
