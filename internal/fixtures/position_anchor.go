package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/epub"
)

// fixturePositionAnchor is where a device report was anchored: the analysis it
// was resolved against and the sentence it names, nil for the chapter only.
type fixturePositionAnchor struct {
	analysis int
	sentence *domain.PositionSentence
}

// SeedBookContent gives the Book's seeded text the bytes of its content revision,
// the extraction contract and the matched Markup convention of its snapshot, so
// a Device position can be located in it. The text is seeded first.
func (s *Store) SeedBookContent(owner, bookID string, content []byte, contract int, matched domain.MatchedConvention) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, text := range s.bookTexts {
		if text.owner == owner && text.bookID == bookID {
			s.bookTexts[i].content, s.bookTexts[i].contract, s.bookTexts[i].matched = content, contract, matched
		}
	}
}

// ResolveBookPositionAnchors anchors the Book's device reports that have a
// chapter and no anchor, as the River job does against the Postgres store: to
// the sentence of the Book's current analysis at the report's xpointer when it
// is matched (exact, unwrapped or element), otherwise to the chapter alone. Each unit is one sentence,
// as the contract analysis models it. Running it again changes nothing.
func (s *Store) ResolveBookPositionAnchors(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	generation := s.analysisGenerationLocked(owner, bookID)
	if generation == 0 {
		return nil
	}
	for _, seeded := range s.bookTexts {
		if seeded.owner != owner || seeded.bookID != bookID {
			continue
		}
		text := domain.ChapterText{Analysed: true, DocumentDigests: seeded.digests(), Units: seeded.units}
		for i, report := range s.positionReports {
			if !report.awaitsAnchor(owner, bookID, generation, seeded.digests()) {
				continue
			}
			anchor, err := anchorFixtureReport(seeded, text, report, generation)
			if err != nil {
				return err
			}
			s.positionReports[i].anchor = anchor
		}
	}
	return nil
}

// awaitsAnchor reports whether the report is the owner's progress-sync report
// for the Book, in one of the given documents, and not yet anchored to the
// generation.
func (report fixturePositionReport) awaitsAnchor(owner, bookID string, generation int, digests []string) bool {
	if report.owner != owner || report.bookID != bookID || report.source != domain.PositionSourceProgressSync {
		return false
	}
	if report.anchor != nil && report.anchor.analysis == generation {
		return false
	}
	return slices.Contains(digests, report.digest)
}

// anchorFixtureReport is the anchor of one report, nil when it names no unit.
func anchorFixtureReport(seeded fixtureBookText, text domain.ChapterText, report fixturePositionReport, generation int) (*fixturePositionAnchor, error) {
	chapter, err := domain.AnchorChapter(domain.ChapterReport{Source: report.source, Digest: report.digest, Progress: report.progress}, &text)
	if domain.IsChapterRefusal(err) {
		return nil, nil //nolint:nilnil // a report naming no unit has no anchor
	}
	if err != nil {
		return nil, err
	}
	anchor := &fixturePositionAnchor{analysis: generation}
	for _, unit := range seeded.units {
		if unit.ID != chapter.UnitID {
			continue
		}
		spine, err := domain.ParseDocFragment(report.progress)
		if err != nil {
			return anchor, nil //nolint:nilerr // AnchorChapter parsed it already
		}
		sentences := []domain.SentenceSpan{{Ordinal: int64(unit.Order), Text: unit.Text, End: int64(utf8.RuneCountInString(unit.Text))}} //nolint:gosec // a seed's small unit order
		place, err := epub.PlacePosition(seeded.content, spine, report.progress, seeded.contract, seeded.matched, unit.Text, sentences)
		if err != nil {
			return nil, err
		}
		if place.Precision != domain.PositionPrecisionUnit {
			anchor.sentence = &domain.PositionSentence{Text: unit.Text, Ordinal: place.Ordinal, Precision: place.Precision}
		}
	}
	return anchor, nil
}

// PositionAnchorCount is how many of the Book's reports carry an anchor.
func (s *Store) PositionAnchorCount(owner, bookID string) int {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, report := range s.positionReports {
		if report.owner == owner && report.bookID == bookID && report.anchor != nil {
			count++
		}
	}
	return count
}

// SeedPositionSentence anchors the Book's latest report to the sentence, for
// browser scenarios, against the analysis in effect.
func (s *Store) SeedPositionSentence(owner, bookID string, sentence domain.PositionSentence) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := s.latestPositionReportLocked(owner, bookID, func(fixturePositionReport) bool { return true })
	if i >= 0 {
		s.positionReports[i].anchor = &fixturePositionAnchor{analysis: s.analysisGenerationLocked(owner, bookID), sentence: &sentence}
	}
}

// reportSentenceLocked is the sentence of the report's anchor when it was made
// against the Book's current analysis. Callers hold s.mu.
func (s *Store) reportSentenceLocked(owner, bookID string, report fixturePositionReport) *domain.PositionSentence {
	if report.anchor == nil || report.anchor.sentence == nil || report.anchor.analysis != s.analysisGenerationLocked(owner, bookID) {
		return nil
	}
	sentence := *report.anchor.sentence
	return &sentence
}
