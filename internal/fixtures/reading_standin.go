package fixtures

// Contract status: illustrative. Canned state for browser scenarios; not held
// to internal/storecontract parity (ADR 0088).

import (
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// StandInBookID is the fixture Book that a stand-in Current reading shows: a
// Started Book in modern Greek whose only Page visit is under the qualifying
// Reading time. Its language has no other Book, so no Started Book of the
// language has a qualifying Reading day.
const StandInBookID = "fixture-standin"

// SeedReadingStandIn gives the owner a Started Book in modern Greek whose
// current run has a Page visit under CurrentReadingQualifyingTime, so a spec can
// show the tier-2 stand-in Current reading. The Book has an analysis, so its
// hero shows coverage, Boosts and a cover like any other Current reading.
func (s *Store) SeedReadingStandIn(owner string) {
	const digest = "fixture-standin-document"
	start := time.Date(2026, time.January, 2, 10, 0, 0, 0, time.UTC)
	s.mu.Lock()
	s.books = append(s.books, domain.SourceMaterialSummary{
		Source: domain.SourceMaterial{
			ID: StandInBookID, OwnerID: owner, Language: "el",
			Title: "Ένα ξεκινημένο βιβλίο", MediaType: "application/epub+zip",
			ContentRevisionID: "fixture-standin-revision", ContentSnapshotID: "fixture-standin-snapshot",
		},
		BookID: StandInBookID, BookAuthor: "Elena Papadopoulou",
		Signals: analyzedSignals, AnalysisRunID: "fixture-standin-run", CorpusID: "fixture-standin-corpus",
	})
	s.mu.Unlock()
	s.SeedBookStatus(owner, StandInBookID, digest, "fixture-standin-device", "2026-01-02", domain.BookStatusReading, start)
	s.SeedBookPageVisits(owner, StandInBookID, digest, "Fixture Boox", []domain.PageVisit{{
		Page: 1, TotalPages: 300, Start: start.Add(10 * time.Minute), Duration: 180,
	}})
}
