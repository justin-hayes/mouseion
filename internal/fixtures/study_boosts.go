package fixtures

// Contract status: contractual. Boost taking and listing must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// StartStudyBoost boosts a Book: it records a Boost of up to domain.BoostSize
// of the Book's most frequent words that are not in study, held by a report or
// already on the Book's other active Boosts. The fixture models no Idioms, so
// the Idiom index version is ignored. A refusal records nothing.
func (s *Store) StartStudyBoost(_ context.Context, owner, bookID, _ string, now time.Time) (domain.Boost, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bookID = s.fixtureBookID(owner, bookID)
	if bookID == "" {
		return domain.Boost{}, domain.ErrNotFound
	}
	language, chosen, analysed := s.boostBookFactsLocked(owner, bookID)
	switch {
	case !s.fixtureBookActiveLocked(owner, bookID):
		return domain.Boost{}, domain.ErrBoostNotInReading
	case !chosen:
		return domain.Boost{}, domain.ErrBoostNoLanguage
	case !analysed:
		return domain.Boost{}, domain.ErrBoostNoAnalysis
	}
	tallies := map[domain.StudyItem]*domain.StudyCandidate{}
	s.tallyStudyBookLocked(tallies, owner, language, bookID, false)
	candidates := make([]domain.BoostCandidate, 0, len(tallies))
	for identity, tally := range tallies {
		candidates = append(candidates, domain.BoostCandidate{StudyItem: identity, Occurrences: tally.PersonalOccurrences})
	}
	items := domain.SelectBoostItems(candidates, s.boostUnavailableLocked(owner, language, bookID))
	if len(items) == 0 {
		return domain.Boost{}, domain.ErrBoostNothingLeft
	}
	s.studyBoostSeq++
	boost := domain.Boost{ID: fmt.Sprintf("fixture-study-boost-%d", s.studyBoostSeq), OwnerID: owner, Language: language, BookID: bookID, CreatedAt: now, Items: items}
	s.studyBoosts = append(s.studyBoosts, boost)
	return boost, nil
}

// boostBookFactsLocked is the Book's study language, whether it has a chosen
// one, and whether it has a current analysis. The caller holds s.mu.
func (s *Store) boostBookFactsLocked(owner, bookID string) (language string, chosen, analysed bool) {
	for _, source := range s.books {
		if source.Source.OwnerID == owner && source.BookID == bookID {
			language = normalizeFixtureLanguage(source.Source.Language)
			return language, strings.TrimSpace(language) != "", true
		}
	}
	for _, book := range s.myBooks {
		if book.Book.OwnerID == owner && book.Book.ID == bookID {
			return normalizeFixtureLanguage(book.Book.LanguageTag), book.Book.LanguageState == domain.LanguageChosen && strings.TrimSpace(book.Book.LanguageTag) != "", false
		}
	}
	return "", false, false
}

// boostUnavailableLocked is the items a new Boost of the Book cannot list: in
// study (withdrawn included), held by an open Wrong-word report, or on the
// Book's other active Boosts. The caller holds s.mu.
func (s *Store) boostUnavailableLocked(owner, language, bookID string) map[domain.StudyItem]bool {
	unavailable := map[domain.StudyItem]bool{}
	for _, progress := range s.studyProgress {
		if progress.OwnerID == owner && progress.Language == language {
			unavailable[progress.StudyItem] = true
		}
	}
	for _, report := range s.studyReports {
		if report.OwnerID == owner && report.Language == language && report.Held() {
			unavailable[report.StudyItem] = true
		}
	}
	for _, boost := range s.studyBoosts {
		if boost.OwnerID == owner && boost.BookID == bookID && !s.boostEndedLocked(boost.ID) {
			for _, item := range boost.Items {
				unavailable[item] = true
			}
		}
	}
	return unavailable
}

// ListStudyBoostsForBook returns the Book's active Boosts, most recent first,
// each with how many of its items are in study.
func (s *Store) ListStudyBoostsForBook(_ context.Context, owner, bookID string) ([]domain.BoostProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	bookID = s.fixtureBookID(owner, bookID)
	inStudy := map[domain.StudyItem]bool{}
	for _, progress := range s.studyProgress {
		if progress.OwnerID == owner {
			inStudy[progress.StudyItem] = true
		}
	}
	var boosts []domain.BoostProgress
	for _, boost := range slices.Backward(s.studyBoosts) { // newest first, so equal times keep that order
		if boost.OwnerID != owner || boost.BookID != bookID || s.boostEndedLocked(boost.ID) {
			continue
		}
		boosts = append(boosts, boostProgressOf(boost, inStudy))
	}
	sort.SliceStable(boosts, func(i, j int) bool { return boosts[i].CreatedAt.After(boosts[j].CreatedAt) })
	return boosts, nil
}

// boostProgressOf is the Boost with how many of its items are in study.
func boostProgressOf(boost domain.Boost, inStudy map[domain.StudyItem]bool) domain.BoostProgress {
	progress := domain.BoostProgress{ID: boost.ID, Language: boost.Language, BookID: boost.BookID, CreatedAt: boost.CreatedAt, Total: len(boost.Items)}
	for _, item := range boost.Items {
		if inStudy[item] {
			progress.InStudy++
		}
	}
	return progress
}

// boostEndedLocked reports whether the Boost has ended. The caller holds s.mu.
func (s *Store) boostEndedLocked(id string) bool {
	_, ended := s.endedStudyBoosts[id]
	return ended
}

// studyBoostEnd is when a Boost ended and why (ADR 0141 §4).
type studyBoostEnd struct {
	At     time.Time
	Reason domain.BoostEnd
}

// endStudyBoostLocked records that the Boost ended, once. It is the one place
// either ending (the learner removed it, or its Book left Reading) is written,
// as ended_at and end_reason are together in PostgreSQL. The caller holds s.mu.
func (s *Store) endStudyBoostLocked(id string, at time.Time, reason domain.BoostEnd) {
	if s.boostEndedLocked(id) {
		return
	}
	if s.endedStudyBoosts == nil {
		s.endedStudyBoosts = map[string]studyBoostEnd{}
	}
	s.endedStudyBoosts[id] = studyBoostEnd{At: at, Reason: reason}
}

// endBookBoostsLocked ends every active Boost of the Book that left Reading.
// The caller holds s.mu.
func (s *Store) endBookBoostsLocked(owner, bookID string, at time.Time) {
	for _, boost := range s.studyBoosts {
		if boost.OwnerID == owner && boost.BookID == bookID {
			s.endStudyBoostLocked(boost.ID, at, domain.BoostEndBookRemoved)
		}
	}
}

// ListStudyBoosts returns the language's active Boosts, most recent first, each
// with its Book's title and how many of its items are in study.
func (s *Store) ListStudyBoosts(_ context.Context, owner, language string) ([]domain.BoostProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	inStudy := map[domain.StudyItem]bool{}
	for _, progress := range s.studyProgress {
		if progress.OwnerID == owner {
			inStudy[progress.StudyItem] = true
		}
	}
	var boosts []domain.BoostProgress
	for _, boost := range slices.Backward(s.studyBoosts) {
		if boost.OwnerID != owner || boost.Language != language || s.boostEndedLocked(boost.ID) {
			continue
		}
		progress := boostProgressOf(boost, inStudy)
		progress.BookTitle = s.boostBookTitleLocked(owner, boost.BookID)
		boosts = append(boosts, progress)
	}
	sort.SliceStable(boosts, func(i, j int) bool { return boosts[i].CreatedAt.After(boosts[j].CreatedAt) })
	return boosts, nil
}

// GetStudyBoostBook is the Book of the most recent active Boost that lists the
// item, "" when none does.
func (s *Store) GetStudyBoostBook(_ context.Context, owner string, item domain.StudyItem) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, boost := range slices.Backward(s.studyBoosts) {
		if boost.OwnerID == owner && !s.boostEndedLocked(boost.ID) && slices.Contains(boost.Items, item) {
			return boost.BookID, nil
		}
	}
	return "", nil
}

// boostBookTitleLocked is the Book's title. The caller holds s.mu.
func (s *Store) boostBookTitleLocked(owner, bookID string) string {
	for _, source := range s.books {
		if source.Source.OwnerID == owner && source.BookID == bookID {
			if source.BookTitle != "" {
				return source.BookTitle
			}
			return source.Source.Title
		}
	}
	for _, book := range s.myBooks {
		if book.Book.OwnerID == owner && book.Book.ID == bookID {
			return book.Book.Title
		}
	}
	return ""
}

// EndStudyBoost ends the language's active Boost as removed. Study progress is
// untouched. A Boost that is not active, of another language or of another
// learner is domain.ErrNotFound.
func (s *Store) EndStudyBoost(_ context.Context, owner, language, boostID string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, boost := range s.studyBoosts {
		if boost.ID == boostID && boost.OwnerID == owner && boost.Language == language && !s.boostEndedLocked(boost.ID) {
			s.endStudyBoostLocked(boost.ID, now, domain.BoostEndRemoved)
			return nil
		}
	}
	return domain.ErrNotFound
}

// activeStudyBoosts returns the language's active Boosts, the most recent
// first, each as its remaining items in rank order: the items not in study and
// not held by a report.
func (s *Store) activeStudyBoosts(ctx context.Context, owner, language string) ([][]domain.StudyItem, error) {
	unavailable, err := s.studiedOrHeldItems(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	var boosts []domain.Boost
	for _, boost := range slices.Backward(s.studyBoosts) { // newest first, so equal times keep that order
		if boost.OwnerID == owner && boost.Language == language && !s.boostEndedLocked(boost.ID) {
			boosts = append(boosts, boost)
		}
	}
	sort.SliceStable(boosts, func(i, j int) bool { return boosts[i].CreatedAt.After(boosts[j].CreatedAt) })
	var active [][]domain.StudyItem
	for _, boost := range boosts {
		remaining := slices.DeleteFunc(slices.Clone(boost.Items), func(item domain.StudyItem) bool { return unavailable[item] })
		if len(remaining) > 0 {
			active = append(active, remaining)
		}
	}
	return active, nil
}

// studiedOrHeldItems is the language's items in study or held by an open
// Wrong-word report. It takes the store's lock itself, so call it unlocked.
func (s *Store) studiedOrHeldItems(ctx context.Context, owner, language string) (map[domain.StudyItem]bool, error) {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	unavailable := map[domain.StudyItem]bool{}
	for _, item := range progress {
		unavailable[item.StudyItem] = true
	}
	for _, item := range domain.StudyHeldIdentities(reports) {
		unavailable[item] = true
	}
	return unavailable, nil
}
