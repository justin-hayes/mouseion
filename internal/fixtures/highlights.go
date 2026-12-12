package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"slices"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureHighlight is one stored Highlight and the Device that sent it.
type fixtureHighlight struct {
	owner, deviceID string
	highlight       domain.Highlight
	// resolution is the Highlight's resolution, and analysis the generation of the
	// Book's analysis it was made against (see analysisGenerationLocked), as for
	// Lookups. An edit or a stale resolution reads as not tried.
	resolution domain.HighlightResolution
	analysis   int
}

// RecordHighlights stores the batch's Highlights as the Postgres store does: one
// Highlight per owner, digest and key, a later one replacing it whole, including the created time and the sending Device. The batch's
// documents are registered first. A dismissed digest's Highlights are dropped
// and counted as accepted. Deletes follow the upserts and count only the
// Highlights they remove.
func (s *Store) RecordHighlights(_ context.Context, owner, deviceID string, batch domain.HighlightBatch, at time.Time) (domain.HighlightReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, document := range batch.Documents {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.HighlightReceipt
	for _, h := range batch.Upserts {
		receipt.Upserted++
		if s.kosyncProgress[kosyncKey{owner, h.Digest}].dismissed {
			continue
		}
		stored := fixtureHighlight{owner: owner, deviceID: deviceID, highlight: h} // an edit starts unresolved
		replaced := false
		for i, existing := range s.highlights {
			if existing.owner == owner && existing.highlight.Digest == h.Digest && existing.highlight.Key == h.Key {
				s.highlights[i], replaced = stored, true
				break
			}
		}
		if !replaced {
			s.highlights = append(s.highlights, stored)
		}
	}
	receipt.Deleted = s.deleteHighlightsLocked(owner, batch.Deletes)
	return receipt, nil
}

// deleteHighlightsLocked removes the owner's Highlights the deletes name and
// returns how many it removed.
func (s *Store) deleteHighlightsLocked(owner string, deletes []domain.HighlightDelete) int {
	removed := 0
	for _, d := range deletes {
		for i, existing := range s.highlights {
			if existing.owner == owner && existing.highlight.Digest == d.Digest && existing.highlight.Key == d.Key {
				s.highlights = append(s.highlights[:i], s.highlights[i+1:]...)
				removed++
				break
			}
		}
	}
	return removed
}

// BookHighlights lists the Highlights of the owner's Book's linked digests in
// reading order, limit of them after skipping offset, and whether more follow.
func (s *Store) BookHighlights(_ context.Context, owner, bookID string, offset, limit int) (domain.BookHighlightsPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var all []domain.BookHighlight
	for _, stored := range s.highlights {
		if book, linked := s.linkedBookLocked(owner, stored.highlight.Digest); stored.owner == owner && linked && book == bookID {
			all = append(all, domain.BookHighlight{Highlight: stored.highlight, DeviceName: s.deviceNames[stored.deviceID], Resolution: s.currentHighlightResolutionLocked(owner, bookID, stored)})
			all[len(all)-1].Study = fixtureHighlightStudy(all[len(all)-1].Resolution)
		}
	}
	return domain.PageBookHighlights(all, offset, limit), nil
}

// currentHighlightResolutionLocked is the Highlight's resolution as Book detail
// shows it: not tried when it has none or was made against another analysis,
// and "no analysis" once the Book has text, as the Postgres store does.
func (s *Store) currentHighlightResolutionLocked(owner, bookID string, stored fixtureHighlight) domain.HighlightResolution {
	if !stored.resolution.Tried || stored.analysis != s.analysisGenerationLocked(owner, bookID) {
		return domain.HighlightResolution{}
	}
	resolution := stored.resolution
	if resolution.Reason == domain.HighlightNoText {
		if book, err := s.bookDetailLocked(owner, bookID); err == nil && book.Acquired != nil {
			resolution.Reason = domain.HighlightNoAnalysis
		}
	}
	return resolution
}

// ResolveBookHighlights resolves the Book's Highlights that are pending, as the
// Postgres store does: those with no resolution against the Book's current
// analysis, and those that waited for the Book's text or analysis. A Book with
// no text or no analysis leaves them unresolved for that reason. Otherwise each
// is found in the seeded unit its xpointers name with the domain rules. Each unit
// is one analysed sentence, numbered by its place in the text as an analysis does.
func (s *Store) ResolveBookHighlights(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	book, err := s.bookDetailLocked(owner, bookID)
	if err != nil {
		return err
	}
	var seeded fixtureBookText
	for _, text := range s.bookTexts {
		if text.owner == owner && text.bookID == bookID {
			seeded = text
		}
	}
	generation := s.analysisGenerationLocked(owner, bookID)
	for i, stored := range s.highlights {
		if linked, ok := s.linkedBookLocked(owner, stored.highlight.Digest); stored.owner != owner || !ok || linked != bookID || !s.highlightPendingLocked(owner, bookID, stored) {
			continue
		}
		s.highlights[i].resolution = resolveFixtureHighlight(book, seeded, stored.highlight)
		s.highlights[i].analysis = generation
	}
	return nil
}

// highlightPendingLocked reports whether the Highlight still has to be tried.
func (s *Store) highlightPendingLocked(owner, bookID string, stored fixtureHighlight) bool {
	if !stored.resolution.Tried || stored.analysis != s.analysisGenerationLocked(owner, bookID) {
		return true
	}
	return slices.Contains([]domain.HighlightUnresolvedReason{domain.HighlightNoLink, domain.HighlightNoText, domain.HighlightNoAnalysis}, stored.resolution.Reason)
}

// resolveFixtureHighlight is the resolution of one Highlight of the Book.
func resolveFixtureHighlight(book domain.MyBook, text fixtureBookText, h domain.Highlight) domain.HighlightResolution {
	unresolved := func(reason domain.HighlightUnresolvedReason) domain.HighlightResolution {
		return domain.HighlightResolution{Tried: true, Reason: reason}
	}
	switch {
	case book.Acquired == nil:
		return unresolved(domain.HighlightNoText)
	case !book.Classification().AnalysisInEffect():
		return unresolved(domain.HighlightNoAnalysis)
	case h.TextEdited:
		return unresolved(domain.HighlightTextEdited)
	}
	spine, reason := domain.HighlightSpineIndex(h.Pos0, h.Pos1)
	if reason != "" {
		return unresolved(reason)
	}
	units := text.units
	at := slices.IndexFunc(units, func(u domain.ExtractedUnit) bool { return u.SpineIndex == spine })
	if at < 0 || text.unselected[spine] {
		return unresolved(domain.HighlightOutsideAnalysedText)
	}
	span, reason := domain.MatchHighlight(units[at].Text, h.Text)
	if reason != "" {
		return unresolved(reason)
	}
	return domain.HighlightResolution{Tried: true, Resolved: true, Unit: units[at].ID, Span: span, Sentences: []int64{int64(at)}}
}

// IsSentenceHighlighted reports whether any of the owner's Highlights covers the
// sentence of the unit in the Book's current analysis.
func (s *Store) IsSentenceHighlighted(_ context.Context, owner, bookID, unit string, sentenceOrdinal int64) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, stored := range s.highlights {
		if linked, ok := s.linkedBookLocked(owner, stored.highlight.Digest); stored.owner != owner || !ok || linked != bookID {
			continue
		}
		if r := s.currentHighlightResolutionLocked(owner, bookID, stored); r.Resolved && r.Unit == unit && slices.Contains(r.Sentences, sentenceOrdinal) {
			return true, nil
		}
	}
	return false, nil
}

// SeedHighlightResolution stores the resolution of the owner's Highlight, as the
// resolve job would, for browser scenarios.
func (s *Store) SeedHighlightResolution(owner, digest, key string, resolution domain.HighlightResolution) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i, stored := range s.highlights {
		if stored.owner == owner && stored.highlight.Digest == digest && stored.highlight.Key == key {
			s.highlights[i].resolution = resolution
			bookID, _ := s.linkedBookLocked(owner, digest)
			s.highlights[i].analysis = s.analysisGenerationLocked(owner, bookID)
		}
	}
}

// fixtureHighlightStudy is where a resolved Highlight's study link opens when it
// sits in the fixture sentence the Sentence study fixture serves: the words its
// span overlaps. Any other unit has no study sentence in the fixtures.
func fixtureHighlightStudy(resolution domain.HighlightResolution) *domain.HighlightStudy {
	if !resolution.Resolved || resolution.Unit != "fixture-concordance-unit" || len(resolution.Sentences) == 0 {
		return nil
	}
	var words []domain.HighlightWord
	for _, token := range fixtureSentenceStudy("", 0, 0, "").Tokens {
		if int(token.StartOffset) < resolution.Span.End && int(token.EndOffset) > resolution.Span.Start {
			words = append(words, domain.HighlightWord{Ordinal: token.Ordinal, Surface: token.Surface, Punctuation: token.UPOS == domain.UPOSPunctuation})
		}
	}
	first, last, ok := domain.HighlightStudyWords(words)
	if !ok {
		return nil
	}
	return &domain.HighlightStudy{Sentence: resolution.Sentences[0], Target: first.Ordinal, Through: last.End(), Surface: first.Surface}
}
