package fixtures

// Contract status: contractual. Held to internal/storecontract parity.

import (
	"context"
	"fmt"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// fixtureLookup is one stored Lookup and the Device that sent it.
type fixtureLookup struct {
	owner, deviceID string
	lookup          domain.Lookup
	resolution      domain.LookupResolution
	// occurrence names the token the resolution points at, when it resolved;
	// the zero value otherwise. Two Lookups that name one occurrence show as
	// one card.
	occurrence domain.LookupTokenKey
	// analysis is which analysis of the Book the resolution was made against
	// (see analysisGenerationLocked), 0 for none. A resolution made against
	// another analysis than the Book's current one is stale.
	analysis int
}

// RecordLookups stores the batch's Lookups as the Postgres store does: one
// Lookup per owner, digest, word and looked-up time, the rest duplicates. The
// batch's documents are registered first. A dismissed digest's Lookups are
// dropped and counted as accepted.
func (s *Store) RecordLookups(_ context.Context, owner, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, document := range batch.Documents {
		s.registerKosyncDocumentLocked(owner, deviceID, document, at)
	}
	var receipt domain.LookupReceipt
	for _, l := range batch.Lookups {
		if s.kosyncProgress[kosyncKey{owner, l.Digest}].dismissed {
			receipt.Accepted++
			continue
		}
		if slices.ContainsFunc(s.lookups, func(stored fixtureLookup) bool {
			return stored.owner == owner && stored.lookup.Digest == l.Digest && stored.lookup.Word == l.Word && stored.lookup.LookedUpAt.Equal(l.LookedUpAt)
		}) {
			receipt.Duplicates++
			continue
		}
		s.lookups = append(s.lookups, fixtureLookup{owner: owner, deviceID: deviceID, lookup: l})
		receipt.Accepted++
	}
	return receipt, nil
}

// BookLookups lists the Lookups of the owner's Book's linked digests, one card
// per looked-up occurrence: newest first, limit of them after skipping offset,
// and whether more follow. Repeats of one occurrence are one card; it takes its
// date, Device and raw strings from its newest Lookup. A resolved occurrence
// that names no word is left out, so a later Lemma correction brings it back.
func (s *Store) BookLookups(_ context.Context, owner, bookID string, offset, limit int) (domain.BookLookupsPage, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var entries []domain.BookLookupEntry
	for _, stored := range s.lookups {
		if book, linked := s.linkedBookLocked(owner, stored.lookup.Digest); stored.owner == owner && linked && book == bookID {
			resolution := s.currentResolutionLocked(owner, bookID, stored)
			var key domain.LookupOccurrenceKey
			if resolution.Resolved {
				key = domain.LookupOccurrenceKey{HasToken: true, Token: stored.occurrence}
			} else {
				key = domain.LookupOccurrenceKey{
					Digest: stored.lookup.Digest, Selection: stored.lookup.Selection,
					ContextBefore: stored.lookup.ContextBefore, ContextAfter: stored.lookup.ContextAfter,
				}
			}
			entries = append(entries, domain.BookLookupEntry{
				Lookup: domain.BookLookup{Lookup: stored.lookup, DeviceName: s.deviceNames[stored.deviceID], Resolution: resolution},
				Key:    key,
			})
		}
	}
	slices.SortStableFunc(entries, func(a, b domain.BookLookupEntry) int { return b.Lookup.LookedUpAt.Compare(a.Lookup.LookedUpAt) })
	return domain.PageBookLookups(entries, offset, limit), nil
}

// currentResolutionLocked is the resolution as the Lookups list shows it, as the
// Postgres store reads it: none when it was made against another analysis of the
// Book than the one in effect now, and a "no text" resolution reads as "no
// analysis" once the Book has text.
func (s *Store) currentResolutionLocked(owner, bookID string, stored fixtureLookup) domain.LookupResolution {
	if !stored.resolution.Tried || stored.analysis != s.analysisGenerationLocked(owner, bookID) {
		return domain.LookupResolution{}
	}
	resolution := stored.resolution
	if resolution.Reason == domain.LookupNoText {
		if book, err := s.bookDetailLocked(owner, bookID); err == nil && book.Acquired != nil {
			resolution.Reason = domain.LookupNoAnalysis
		}
	}
	return resolution
}

// analysisGenerationLocked identifies the analysis in effect for the Book: 0
// when it has none, otherwise 1 plus the number of times it was analysed again.
// Two analyses of one Book differ, as two published runs do.
func (s *Store) analysisGenerationLocked(owner, bookID string) int {
	book, err := s.bookDetailLocked(owner, bookID)
	if err != nil || !book.Classification().AnalysisInEffect() {
		return 0
	}
	return 1 + s.reanalyses[owner+"/"+bookID]
}

// SeedReanalysis publishes another analysis of the owner's Book, which makes
// every resolution made against its earlier one stale.
func (s *Store) SeedReanalysis(owner, bookID string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.reanalyses == nil {
		s.reanalyses = map[string]int{}
	}
	s.reanalyses[owner+"/"+bookID]++
}

// SeedBookLookups links the Document digest to the Book and stores the Lookups
// as sent by a Device named deviceName, for browser scenarios.
func (s *Store) SeedBookLookups(owner, bookID, digest, deviceName string, lookups []domain.Lookup) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.deviceNames == nil {
		s.deviceNames = map[string]string{}
	}
	deviceID := "seeded-device-" + deviceName
	s.deviceNames[deviceID] = deviceName
	s.linkDocumentLocked(owner, digest, bookID, domain.LinkAutomatic, time.Now())
	for _, l := range lookups {
		l.Digest = digest
		s.lookups = append(s.lookups, fixtureLookup{owner: owner, deviceID: deviceID, lookup: l})
	}
}

// ResolveBookLookups resolves the Book's Lookups that are pending, as the
// Postgres store does: those with no resolution against the Book's current
// analysis, and those that waited for the Book's text or analysis. A Book with
// no text or no analysis leaves them unresolved for that reason. Otherwise the
// Lookup's context is matched against each unit's text with the domain matcher:
// found in exactly one unit it resolves to the word at the match, found in none
// or in several it is not found or ambiguous. Each word of a unit is an analysed
// noun, its sentence the whole unit; the Lookups of one Book are matched against
// the units of the text seeded for it.
func (s *Store) ResolveBookLookups(_ context.Context, owner, bookID string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	book, err := s.bookDetailLocked(owner, bookID)
	if err != nil {
		return err
	}
	var units []fixtureUnit
	for _, seeded := range s.bookTexts {
		if seeded.owner == owner && seeded.bookID == bookID {
			for _, unit := range seeded.units {
				units = append(units, fixtureUnit{text: unit.Text, matcher: domain.NewLookupText(unit.Text)})
			}
		}
	}
	generation := s.analysisGenerationLocked(owner, bookID)
	for i, stored := range s.lookups {
		if linked, ok := s.linkedBookLocked(owner, stored.lookup.Digest); stored.owner != owner || !ok || linked != bookID || !s.pendingLocked(owner, bookID, stored) {
			continue
		}
		resolution, occurrence := resolveFixtureLookup(book, units, stored.lookup)
		s.lookups[i].resolution = resolution
		s.lookups[i].occurrence = occurrence
		s.lookups[i].analysis = generation
	}
	return nil
}

// pendingLocked reports whether the Lookup still has to be tried: it has no
// resolution against the Book's current analysis, or it waited for the Book's
// text or analysis, which may have arrived.
func (s *Store) pendingLocked(owner, bookID string, stored fixtureLookup) bool {
	if !stored.resolution.Tried || stored.analysis != s.analysisGenerationLocked(owner, bookID) {
		return true
	}
	return slices.Contains([]domain.LookupUnresolvedReason{domain.LookupNoLink, domain.LookupNoText, domain.LookupNoAnalysis}, stored.resolution.Reason)
}

// fixtureUnit is one unit of a Book's seeded text, prepared for matching.
type fixtureUnit struct {
	text    string
	matcher *domain.LookupText
}

// resolveFixtureLookup is the resolution of one Lookup of the Book, and the
// token it names: its unit and span, the zero value when it did not resolve.
func resolveFixtureLookup(book domain.MyBook, units []fixtureUnit, lookup domain.Lookup) (domain.LookupResolution, domain.LookupTokenKey) {
	switch {
	case book.Acquired == nil:
		return domain.LookupResolution{Tried: true, Reason: domain.LookupNoText}, domain.LookupTokenKey{}
	case !book.Classification().AnalysisInEffect():
		return domain.LookupResolution{Tried: true, Reason: domain.LookupNoAnalysis}, domain.LookupTokenKey{}
	}
	var found fixtureUnit
	foundIndex := 0
	var span domain.LookupSpan
	hits := 0
	for index, unit := range units {
		switch at, finding := unit.matcher.Find(lookup.ContextBefore, lookup.Surface(), lookup.ContextAfter); finding {
		case domain.LookupOneMatch:
			found, foundIndex, span = unit, index, at
			hits++
		case domain.LookupManyMatches:
			hits += 2 // the same phrase twice in a unit
		case domain.LookupNoMatch:
		}
	}
	switch {
	case hits > 1:
		return domain.LookupResolution{Tried: true, Reason: domain.LookupAmbiguous}, domain.LookupTokenKey{}
	case hits == 0:
		return domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound}, domain.LookupTokenKey{}
	}
	runes := []rune(found.text)
	wordStart, wordEnd := fixtureWordSpan(runes, span.Start)
	if wordStart == wordEnd {
		return domain.LookupResolution{Tried: true, Reason: domain.LookupNotFound}, domain.LookupTokenKey{} // text with no analysed word
	}
	return domain.LookupResolution{
		Tried: true, Resolved: true,
		Sentence: domain.LookupSentence{Before: string(runes[:span.Start]), Surface: string(runes[span.Start:span.End]), After: string(runes[span.End:])},
		Identity: &domain.LookupIdentity{Language: book.Acquired.Source.Language, CanonicalLemma: strings.ToLower(string(runes[wordStart:wordEnd])), UPOS: "NOUN"},
	}, domain.LookupTokenKey{UnitID: fmt.Sprintf("unit-%d", foundIndex), TokenOrdinal: int64(wordStart)}
}

// fixtureWordSpan is where the whitespace-separated word at the rune offset
// starts and ends, or two equal offsets where the offset is on whitespace. The
// fixture store models each of these words as one analysed token.
func fixtureWordSpan(runes []rune, at int) (int, int) {
	if at < 0 || at >= len(runes) || unicode.IsSpace(runes[at]) {
		return 0, 0
	}
	start, end := at, at+1
	for start > 0 && !unicode.IsSpace(runes[start-1]) {
		start--
	}
	for end < len(runes) && !unicode.IsSpace(runes[end]) {
		end++
	}
	return start, end
}

// SeedLookupResolution stores the resolution of the owner's Lookup, as the
// resolve job would, for browser scenarios. A Lookup that already resolved
// keeps the occurrence it resolved to; a seeded one without an occurrence is
// keyed by the occurrence its sentence names.
func (s *Store) SeedLookupResolution(owner, digest, word string, lookedUpAt time.Time, resolution domain.LookupResolution) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bookID, _ := s.linkedBookLocked(owner, digest)
	for i, stored := range s.lookups {
		if stored.owner == owner && stored.lookup.Digest == digest && stored.lookup.Word == word && stored.lookup.LookedUpAt.Equal(lookedUpAt) {
			s.lookups[i].resolution = resolution
			if stored.occurrence == (domain.LookupTokenKey{}) {
				s.lookups[i].occurrence = s.seededOccurrenceLocked(owner, bookID, resolution)
			}
			s.lookups[i].analysis = s.analysisGenerationLocked(owner, bookID)
		}
	}
}

// seededOccurrenceLocked names the occurrence a seeded resolution points at.
// When the Book's seeded text has the resolution's sentence, it is the unit and
// the surface's start in it; otherwise the sentence alone is all the store has.
// Callers hold s.mu.
func (s *Store) seededOccurrenceLocked(owner, bookID string, resolution domain.LookupResolution) domain.LookupTokenKey {
	if !resolution.Resolved {
		return domain.LookupTokenKey{}
	}
	sentence := resolution.Sentence
	text := sentence.Before + sentence.Surface + sentence.After
	before := len([]rune(sentence.Before))
	for _, seeded := range s.bookTexts {
		if seeded.owner != owner || seeded.bookID != bookID {
			continue
		}
		for index, unit := range seeded.units {
			if unit.Text == text {
				return domain.LookupTokenKey{UnitID: fmt.Sprintf("unit-%d", index), TokenOrdinal: int64(before)}
			}
		}
	}
	return domain.LookupTokenKey{UnitID: "sentence", SentenceOrdinal: int64(before), TokenOrdinal: int64(before + len([]rune(sentence.Surface)))}
}
