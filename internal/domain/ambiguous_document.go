package domain

// AmbiguousCandidate is one of the learner's Books that carries an ambiguous
// Document digest.
type AmbiguousCandidate struct {
	BookID string
	Title  string
}

// AmbiguousDocument is a pushed Document no Document link joins to a Book and
// that several of the learner's Books carry in a content revision, current or
// superseded. It stays unlinked until the learner chooses one of Candidates.
type AmbiguousDocument struct {
	UnlinkedDocument
	Candidates []AmbiguousCandidate
}
