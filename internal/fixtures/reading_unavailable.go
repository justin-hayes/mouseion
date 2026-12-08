package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// UnavailableBookID is the browser spec's Unavailable Book: a French Book whose
// dependency-parsing analysis failed while the fixture capabilities do not
// report French ready.
const UnavailableBookID = "fixture-unavailable"

// SeedUnavailableBook appends one Unavailable Book to the shelf and its failed
// analysis job, so Reading names it in the calm notice and Activity lists it
// under Done. The fixture capabilities report only German and Italian ready, so
// French is Unavailable whatever its retry admission.
func (s *Store) SeedUnavailableBook(owner string) {
	const digest = "fixture-unavailable-document"
	now := time.Now().UTC()
	start := now.Add(-2 * time.Hour)
	finished := now.Add(-time.Hour)
	signals := failedSignals
	signals.FailureCode = domain.BookPreparationCodeDependencyParsingUnavailable
	s.mu.Lock()
	s.books = append(s.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: UnavailableBookID, OwnerID: owner, Language: "fr",
			Title: "Le livre indisponible", MediaType: "application/epub+zip",
			ContentRevisionID: "fixture-unavailable-revision", ContentSnapshotID: "fixture-unavailable-snapshot",
		},
		BookID: UnavailableBookID, BookTitle: "Le livre indisponible", BookAuthor: "Camille Laurent",
		Signals: signals, AnalysisRunID: "fixture-unavailable-run", CorpusID: "fixture-unavailable-corpus",
	})
	s.jobs = append(s.jobs, domain.AnalysisJob{
		ID: 60, DisplayNumber: 21, OwnerID: owner, SourceMaterialID: UnavailableBookID,
		AnalysisRunID: "fixture-unavailable-run", CorpusID: "fixture-unavailable-corpus",
		Lifecycle: domain.JobLifecycleFailed, Stage: domain.BookPreparationStageAnalysis,
		FailureCode: domain.BookPreparationCodeDependencyParsingUnavailable,
		Progress:    40, CreatedAt: start, UpdatedAt: finished, FinishedAt: &finished,
	})
	s.mu.Unlock()
	s.SeedBookStatus(owner, UnavailableBookID, digest, "fixture-unavailable-device", now.Format(time.DateOnly), domain.BookStatusReading, now.Add(-24*time.Hour))
}
