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
	s.tallyStudyBookLocked(tallies, owner, language, bookID)
	candidates := make([]domain.BoostCandidate, 0, len(tallies))
	for identity, tally := range tallies {
		candidates = append(candidates, domain.BoostCandidate{StudyItem: identity, Occurrences: tally.Occurrences})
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
// study (withdrawn included), held by an open Wrong-word report, discarded, or
// on the Book's other active Boosts. The caller holds s.mu.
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
	for _, discard := range s.studyDiscards {
		if discard.OwnerID == owner && discard.Language == language {
			unavailable[discard.StudyItem] = true
		}
	}
	s.addBoostedItemsLocked(owner, bookID, unavailable)
	return unavailable
}

// addBoostedItemsLocked adds, to items, those on the Book's active Boosts. The
// caller holds s.mu.
func (s *Store) addBoostedItemsLocked(owner, bookID string, items map[domain.StudyItem]bool) {
	for _, boost := range s.studyBoosts {
		if boost.OwnerID == owner && boost.BookID == bookID && !s.boostEndedLocked(boost.ID) {
			for _, item := range boost.Items {
				items[item] = true
			}
		}
	}
}

// ListStudyBoostsForBook returns the Book's active Boosts, most recent first,
// each with how many of its items are done. A complete Boost is not listed.
func (s *Store) ListStudyBoostsForBook(ctx context.Context, owner, bookID string, idiomsActive func(string) bool) ([]domain.BoostProgress, error) {
	s.mu.Lock()
	bookID = s.fixtureBookID(owner, bookID)
	s.mu.Unlock()
	statuses, err := s.studyBoostStatuses(ctx, owner, func(boost domain.Boost) bool { return boost.BookID == bookID })
	if err != nil {
		return nil, err
	}
	boosts := domain.ActiveBoostProgress(domain.WithIdiomSwitch(statuses, idiomsActive))
	for i := range boosts {
		boosts[i].BookTitle = ""
	}
	return boosts, nil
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
// with its Book's title and how many of its items are done. A complete Boost is
// not listed.
func (s *Store) ListStudyBoosts(ctx context.Context, owner, language string, idiomsActive func(string) bool) ([]domain.BoostProgress, error) {
	statuses, err := s.studyBoostStatuses(ctx, owner, func(boost domain.Boost) bool { return boost.Language == language })
	if err != nil {
		return nil, err
	}
	return domain.ActiveBoostProgress(domain.WithIdiomSwitch(statuses, idiomsActive)), nil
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

// StudyBoostItems lists the items on the language's active Boosts, done ones
// included, in Boost order. A card introduced from a Boost shows no New-word
// reason even once the item is in study and no longer remaining.
func (s *Store) StudyBoostItems(ctx context.Context, owner, language string) ([]domain.StudyItem, error) {
	statuses, err := s.studyBoostStatuses(ctx, owner, func(boost domain.Boost) bool { return boost.Language == language })
	if err != nil {
		return nil, err
	}
	var items []domain.StudyItem
	for _, status := range statuses {
		for _, item := range status.Items {
			items = append(items, item.StudyItem)
		}
	}
	return items, nil
}

// activeStudyBoosts returns the language's Boosts as the stream takes them, the
// most recent first, each as its remaining items in rank order. A complete Boost
// contributes nothing.
func (s *Store) activeStudyBoosts(ctx context.Context, owner, language string) ([][]domain.StudyItem, error) {
	statuses, err := s.studyBoostStatuses(ctx, owner, func(boost domain.Boost) bool { return boost.Language == language })
	if err != nil {
		return nil, err
	}
	return domain.RemainingBoostItems(statuses), nil
}

// studyBoostStatuses is the learner's active Boosts that match, most recent
// first, each item with what decides whether it is done: in study, dropped by a
// correction or exclusion, unpreparable, discarded, or held by a report. It takes the
// store's lock itself, so call it unlocked.
func (s *Store) studyBoostStatuses(ctx context.Context, owner string, match func(domain.Boost) bool) ([]domain.BoostStatus, error) {
	s.mu.Lock()
	var matched []domain.Boost
	for _, boost := range slices.Backward(s.studyBoosts) { // newest first, so equal times keep that order
		if boost.OwnerID == owner && !s.boostEndedLocked(boost.ID) && match(boost) {
			matched = append(matched, boost)
		}
	}
	s.mu.Unlock()
	sort.SliceStable(matched, func(i, j int) bool { return matched[i].CreatedAt.After(matched[j].CreatedAt) })
	facts, err := s.boostItemFacts(ctx, owner, matched)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	statuses := make([]domain.BoostStatus, len(matched))
	for i, boost := range matched {
		// The Book's effective words: a word the Book no longer holds an
		// eligible occurrence of is dropped.
		tallies := map[domain.StudyItem]*domain.StudyCandidate{}
		s.tallyStudyBookLocked(tallies, owner, boost.Language, boost.BookID)
		status := domain.BoostStatus{ID: boost.ID, Language: boost.Language, BookID: boost.BookID, BookTitle: s.boostBookTitleLocked(owner, boost.BookID), CreatedAt: boost.CreatedAt}
		for _, item := range boost.Items {
			fact := facts[item]
			fact.Dropped = item.ItemKind == domain.StudyItemWord && tallies[item] == nil
			fact.StudyItem = item
			status.Items = append(status.Items, fact)
		}
		statuses[i] = status
	}
	return statuses, nil
}

// boostItemFacts is, for the items of the Boosts, whether each is in study, held
// by a report, discarded or unpreparable. It takes the store's lock itself, so call it
// unlocked.
func (s *Store) boostItemFacts(ctx context.Context, owner string, boosts []domain.Boost) (map[domain.StudyItem]domain.BoostItemStatus, error) {
	facts := map[domain.StudyItem]domain.BoostItemStatus{}
	languages := map[string]bool{}
	for _, boost := range boosts {
		if !languages[boost.Language] {
			languages[boost.Language] = true
			if err := s.addBoostLanguageFacts(ctx, owner, boost.Language, facts); err != nil {
				return nil, err
			}
		}
	}
	return facts, nil
}

// addBoostLanguageFacts records, in facts, the language's items in study, held
// by an open Wrong-word report, discarded and with unpreparable material.
func (s *Store) addBoostLanguageFacts(ctx context.Context, owner, language string, facts map[domain.StudyItem]domain.BoostItemStatus) error {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return err
	}
	material, err := s.ListCurrentStudyMaterial(ctx, owner, language)
	if err != nil {
		return err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return err
	}
	mark := func(item domain.StudyItem, set func(*domain.BoostItemStatus)) {
		fact := facts[item]
		set(&fact)
		facts[item] = fact
	}
	for _, item := range progress {
		mark(item.StudyItem, func(f *domain.BoostItemStatus) { f.InStudy = true })
	}
	for _, item := range domain.StudyHeldIdentities(reports) {
		mark(item, func(f *domain.BoostItemStatus) { f.Held = true })
	}
	for _, discard := range discards {
		mark(discard.StudyItem, func(f *domain.BoostItemStatus) { f.Discarded = true })
	}
	for _, record := range material {
		if record.State == domain.StudyMaterialUnpreparable {
			mark(record.StudyItem, func(f *domain.BoostItemStatus) { f.Unpreparable = true })
		}
	}
	return nil
}
