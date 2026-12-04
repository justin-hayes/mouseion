package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// ReportedBookID is the fixture Book that a tier-3 Current reading shows: a
// Started Book in modern Greek with a Reading status report and no Page visit.
// Its language has no other Book, so no Book of the language has been read.
const ReportedBookID = "fixture-reported"

// SeedReadingReported gives the owner a Started Book in modern Greek whose
// current run holds no Page visit, so a spec can show the tier-3 Current
// reading: the Book its Device reported as Started, standing in because its
// language has not been read. The Book has an analysis, so its hero shows
// coverage, Boosts and a cover like any other Current reading.
func (s *Store) SeedReadingReported(owner string) {
	const digest = "fixture-reported-document"
	start := time.Date(2026, time.January, 5, 10, 0, 0, 0, time.UTC)
	s.mu.Lock()
	s.books = append(s.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: ReportedBookID, OwnerID: owner, Language: "el",
			Title: "Ένα δηλωμένο βιβλίο", MediaType: "application/epub+zip",
			ContentRevisionID: "fixture-reported-revision", ContentSnapshotID: "fixture-reported-snapshot",
		},
		BookID: ReportedBookID, BookAuthor: "Elena Papadopoulou",
		Signals: analyzedSignals, AnalysisRunID: "fixture-reported-run", CorpusID: "fixture-reported-corpus",
	})
	s.mu.Unlock()
	s.SeedBookStatus(owner, ReportedBookID, digest, "fixture-reported-device", "2026-01-05", domain.BookStatusReading, start)
}
