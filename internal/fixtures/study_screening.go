package fixtures

// Contract status: contractual. The Screening read must match
// internal/storecontract scenarios shared with PostgreSQL (ADR 0088, ADR 0179).

import (
	"context"
	"fmt"
	"time"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyScreeningCandidates reads the words a Screening page may offer
// (ADR 0179 §3): the effective vocabulary identities with at least one
// occurrence in the fixture store's Read text, with their Personal
// analyzed-Book occurrences and the surface forms the frequency floor sums.
//
// The fixture store's Read text is the whole of every Book it can quote, so an
// occurrence in a seeded Book is met in Read text. A seeded Study candidate
// with no occurrence behind it is not: the word was never met. A word the
// learner answered Not yet is never met again. The domain orders the words and
// decides the rest.
func (s *Store) ListStudyScreeningCandidates(_ context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	s.mu.Lock()
	defer s.mu.Unlock()
	tallies := s.screeningTalliesLocked(owner, language)
	identities := make([]domain.StudyItem, 0, len(tallies))
	for identity := range tallies {
		identities = append(identities, identity)
	}
	forms := s.studyFrequencyFormsLocked(owner, language, identities)
	screening := make([]domain.StudyScreeningCandidate, 0, len(tallies))
	lemmaTotals := s.screeningLemmaOccurrencesLocked(owner, language)
	for identity, candidate := range tallies {
		candidate.Forms = distinctForms(forms[identity])
		candidate.LemmaOccurrences = lemmaTotals[identity.CanonicalLemma]
		screening = append(screening, *candidate)
	}
	return screening, nil
}

// distinctForms keeps one of each surface form, as the PostgreSQL read's
// DISTINCT does, so both adapters state the same frequency inputs.
func distinctForms(forms []string) []string {
	seen := make(map[string]bool, len(forms))
	distinct := make([]string, 0, len(forms))
	for _, form := range forms {
		if seen[form] {
			continue
		}
		seen[form] = true
		distinct = append(distinct, form)
	}
	return distinct
}

// screeningScenarioWords are the words the browser Screening scenario adds to
// the fixture Book. The default fixture already has Haus and Hund occurrences,
// and the dictionary gives every one of these a German article.
var screeningScenarioWords = []string{"tisch", "fenster"}

// screeningScenarioPageWords is how many further words the scenario adds, so
// the page the browser spec meets is full and a confirmation lands on a
// non-empty next page. The fixture server already seeds Haus and Hund; two
// words plus these make one more than a page.
var screeningScenarioPageWords = domain.ScreeningPageSize - 2

// screeningScenarioFrequencyTable is the Screening browser scenario's stated
// German order: Haus, Hund, Tisch and Fenster first, then enough further words
// to fill a page and leave a next one.
func screeningScenarioFrequencyTable() domain.StudyFrequencyTable {
	table := domain.StudyFrequencyTable{"haus": 5.0, "hund": 4.7, "tisch": 4.5, "fenster": 4.2}
	for i := range screeningScenarioPageWords {
		table[fmt.Sprintf("screening%02d", i)] = 3.5
	}
	return table
}

// SeedScreeningScenario gives German words the learner has met in Read text,
// with a small frequency table so a fixture sees a stated order: Haus,
// Hund, Tisch and Fenster first, then enough further words to fill a page and
// leave a next one. It changes nothing outside its own fixture server.
func (s *Store) SeedScreeningScenario(owner string) {
	s.seedScreeningScenario(owner, screeningScenarioFrequencyTable())
}

// seedScreeningScenario seeds the Screening occurrences with the given German
// frequency table, which the combined Checklist scenario extends with its
// disjoint Primer words.
func (s *Store) seedScreeningScenario(owner string, table domain.StudyFrequencyTable) {
	s.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if canonicalization.NormalizeLanguage(language) != "de" {
			return domain.StudyFrequencyTableFor(language)
		}
		return table
	})
	for i, lemma := range screeningScenarioWords {
		s.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: BookID, CorpusID: "fixture-corpus", AnalysisRunID: ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(100 + 10*i), EndOffset: int64(105 + 10*i),
			SentenceOrdinal: int64(5 + i), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + " im Satz.",
		})
	}
	for i := range screeningScenarioPageWords {
		lemma := fmt.Sprintf("screening%02d", i)
		s.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: BookID, CorpusID: "fixture-corpus", AnalysisRunID: ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(300 + 10*i), EndOffset: int64(305 + 10*i),
			SentenceOrdinal: int64(105 + i), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + " im Satz.",
		})
	}
}

// screeningTalliesLocked counts each identity's occurrences across the
// language's seeded Books. Every Book the store can quote contributes; a seeded
// candidate with no occurrence is absent. The caller holds s.mu.
func (s *Store) screeningTalliesLocked(owner, language string) map[domain.StudyItem]*domain.StudyScreeningCandidate {
	tallies := map[domain.StudyItem]*domain.StudyScreeningCandidate{}
	for _, book := range s.books {
		if book.Source.OwnerID != owner || canonicalization.NormalizeLanguage(book.Source.Language) != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			identity, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, language, occurrence)
			if !counts || s.studyScreeningNotYetLocked(owner, identity) || s.preScreenedLocked(owner, language, identity) {
				continue
			}
			candidate := tallies[identity]
			if candidate == nil {
				candidate = &domain.StudyScreeningCandidate{StudyItem: identity, InReadText: true}
				tallies[identity] = candidate
			}
			candidate.Occurrences++
		}
	}
	return tallies
}

// screeningLemmaOccurrencesLocked counts each lemma's occurrences across the
// language's seeded Books under every part of speech, including the ones
// Screening never offers and occurrences that are not Eligible occurrences
// (ADR 0181 §1). Only an excluded occurrence decision removes one, and a
// corrected occurrence counts under its decision's lemma. The caller holds s.mu.
func (s *Store) screeningLemmaOccurrencesLocked(owner, language string) map[string]int64 {
	totals := map[string]int64{}
	for _, book := range s.books {
		if book.Source.OwnerID != owner || canonicalization.NormalizeLanguage(book.Source.Language) != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			if identity, counts := s.resolvedStudyIdentityLocked(owner, book.BookID, language, occurrence); counts {
				totals[identity.CanonicalLemma]++
			}
		}
	}
	return totals
}

// RecordStudyScreeningPage stores a confirmed Screening page (ADR 0179 §5,
// §7, §9) with the fixture store's transitions, in one critical section. Each
// word left Already known gets a superseded unpreparable placeholder, Mature
// Study progress with the spread's due time, and an Already-known event with
// source screening; each word turned to Not yet gets only its Not yet answer,
// which claims nothing; each word answered Discard gets the existing
// identity-keyed discard and no Study progress (ADR 0146, ADR 0179 §10). No
// review-log row is written and the batch ledger is untouched. A submitted word
// that is no longer eligible is skipped and returned, and the rest of the page
// still confirms. A word answered both Not yet and Discard is Discarded.
func (s *Store) RecordStudyScreeningPage(_ context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Words) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	submitted := make([]domain.StudyItem, 0, len(answer.Words))
	for _, item := range answer.Words {
		submitted = append(submitted, domain.WordItem(language, item.CanonicalLemma, item.UPOS, item.LexicalDiscriminator))
	}
	submittedNotYet := make([]domain.StudyItem, 0, len(answer.NotYet))
	for _, item := range answer.NotYet {
		submittedNotYet = append(submittedNotYet, domain.WordItem(language, item.CanonicalLemma, item.UPOS, item.LexicalDiscriminator))
	}
	submittedDiscarded := make([]domain.StudyItem, 0, len(answer.Discarded))
	for _, item := range answer.Discarded {
		submittedDiscarded = append(submittedDiscarded, domain.WordItem(language, item.CanonicalLemma, item.UPOS, item.LexicalDiscriminator))
	}
	confirmed, skipped := s.screeningPageWordsLocked(owner, language, submitted, answer.AnsweredAt)
	if len(confirmed) > 0 {
		notYet := domain.StudyScreeningNotYetOnPage(confirmed, submittedNotYet)
		discarded := domain.StudyScreeningDiscardedOnPage(confirmed, submittedDiscarded)
		s.writeScreeningWordsLocked(owner, language, confirmed, notYet, discarded, answer.AnsweredAt)
		s.noteStudyActionLocked(owner, language)
	}
	return skipped, nil
}

// screeningPageWordsLocked re-checks a submitted page against the fixture's
// current state. It returns the eligible words in Screening order and the
// skipped ones in submitted order. The caller holds s.mu.
func (s *Store) screeningPageWordsLocked(owner, language string, submitted []domain.StudyItem, now time.Time) (confirmed, skipped []domain.StudyItem) {
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	table := s.StudyFrequencyTable(language)
	if status != domain.StudyStatusAcquiring || len(table) == 0 {
		return nil, submitted
	}
	tallies := s.screeningTalliesLocked(owner, language)
	identities := make([]domain.StudyItem, 0, len(tallies))
	for identity := range tallies {
		identities = append(identities, identity)
	}
	forms := s.studyFrequencyFormsLocked(owner, language, identities)
	eligible := make([]domain.StudyScreeningCandidate, 0, len(tallies))
	lemmaTotals := s.screeningLemmaOccurrencesLocked(owner, language)
	reserved := s.activePlannedNewWordsLocked(owner, language, now)
	for identity, candidate := range tallies {
		if reserved[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] {
			continue
		}
		candidate.Forms = distinctForms(forms[identity])
		candidate.LemmaOccurrences = lemmaTotals[identity.CanonicalLemma]
		candidate.InStudy = s.progressIndexLocked(owner, identity) >= 0
		candidate.Held = s.studyHeldLocked(owner, identity)
		candidate.Discarded = s.studyDiscardedLocked(owner, identity)
		if domain.StudyScreeningEligible(*candidate, status, table) {
			eligible = append(eligible, *candidate)
		}
	}
	wanted := make(map[domain.StudyItem]bool, len(submitted))
	for _, item := range submitted {
		wanted[item] = true
	}
	for _, candidate := range domain.OrderStudyScreening(eligible, table) {
		if wanted[candidate.StudyItem] {
			confirmed = append(confirmed, candidate.StudyItem)
			delete(wanted, candidate.StudyItem)
		}
	}
	for _, item := range submitted {
		if wanted[item] {
			skipped = append(skipped, item)
			delete(wanted, item)
		}
	}
	return confirmed, skipped
}

// writeScreeningWordsLocked stores one page's confirmed words: each word the
// learner left Already known gets its superseded placeholder, Mature progress
// at its spread due time, and its Already-known event; each Not yet word gets
// only its Not yet answer, which claims nothing (ADR 0179 §9); each Discard word
// gets only the existing identity-keyed discard, which removes no progress
// (ADR 0146, ADR 0179 §10). The caller holds s.mu.
func (s *Store) writeScreeningWordsLocked(owner, language string, words []domain.StudyItem, notYet, discarded map[domain.StudyItem]bool, answeredAt time.Time) {
	alreadyKnown := make([]domain.StudyItem, 0, len(words))
	for _, item := range words {
		if !notYet[item] && !discarded[item] {
			alreadyKnown = append(alreadyKnown, item)
		}
	}
	load := s.screeningReviewLoadLocked(owner, language)
	due := domain.SpreadStudyScreeningFirstReviews(len(alreadyKnown), load, answeredAt)
	dueAt := 0
	for _, item := range words {
		item.Language = language
		if discarded[item] {
			// Discard wins over Not yet: the stronger answer leaves the word
			// out of Study and out of Screening.
			s.storeStudyDiscardLocked(domain.StudyDiscard{
				ID:          fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1),
				OwnerID:     owner,
				StudyItem:   item,
				DiscardedAt: answeredAt.UTC(),
			})
			continue
		}
		if notYet[item] {
			s.studyScreeningNotYet = append(s.studyScreeningNotYet, domain.StudyScreeningNotYet{
				OwnerID: owner, StudyItem: item, AnsweredAt: answeredAt.UTC(),
			})
			continue
		}
		materialID := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
		s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{
			ID: materialID, OwnerID: owner, StudyItem: item,
			State: domain.StudyMaterialUnpreparable, OmissionReason: domain.StudyOmissionScreening,
			CreatedAt: answeredAt.UTC(), UpdatedAt: answeredAt.UTC(),
		})
		if s.studySuperseded == nil {
			s.studySuperseded = map[string]bool{}
		}
		s.studySuperseded[materialID] = true
		memory := domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, answeredAt)
		memory.Due = due[dueAt]
		dueAt++
		progressID := s.nextStudyProgressIDLocked()
		s.studyProgress = append(s.studyProgress, domain.StudyProgress{
			ID: progressID, OwnerID: owner, StudyItem: item, MaterialID: materialID,
			IntroducedAt: answeredAt.UTC(), LearnedMeaning: item.CanonicalLemma, Memory: memory,
			CreatedAt: answeredAt.UTC(), UpdatedAt: answeredAt.UTC(),
		})
		s.studyAlreadyKnown = append(s.studyAlreadyKnown, domain.StudyAlreadyKnownEvent{
			ID: fmt.Sprintf("fixture-study-already-known-%d", len(s.studyAlreadyKnown)+1), OwnerID: owner, StudyItem: item,
			ProgressID: progressID, MaterialID: materialID, Source: domain.StudyAlreadyKnownScreening,
			AnsweredAt: answeredAt.UTC(), StudyDay: domain.StudyDay(answeredAt),
		})
	}
}

// screeningReviewLoadLocked is the screened first reviews already scheduled per
// Study day: each screened word counts, and one with a review-log row has had
// its first review. The caller holds s.mu.
func (s *Store) screeningReviewLoadLocked(owner, language string) []domain.StudyScreeningReviewDay {
	byDay := map[string]*domain.StudyScreeningReviewDay{}
	for _, event := range s.studyAlreadyKnown {
		if event.OwnerID != owner || event.Language != language ||
			(event.Source != domain.StudyAlreadyKnownScreening && event.Source != domain.StudyAlreadyKnownPriming) {
			continue
		}
		progress := s.progressByIDLocked(owner, event.ProgressID)
		if progress == nil {
			continue
		}
		day := domain.StudyDay(progress.Memory.Due)
		entry := byDay[day]
		if entry == nil {
			entry = &domain.StudyScreeningReviewDay{StudyDay: day}
			byDay[day] = entry
		}
		entry.Scheduled++
		if s.screenedReviewedLocked(owner, progress.ID) {
			entry.Reviewed++
		}
	}
	load := make([]domain.StudyScreeningReviewDay, 0, len(byDay))
	for _, entry := range byDay {
		load = append(load, *entry)
	}
	return load
}

// screenedReviewedLocked reports whether the word has had a graded review.
// The caller holds s.mu.
func (s *Store) screenedReviewedLocked(owner, progressID string) bool {
	for _, entry := range s.studyReviewLog {
		if entry.OwnerID == owner && entry.ProgressID == progressID {
			return true
		}
	}
	return false
}

// studyScreeningNotYetLocked reports whether the learner answered the word Not
// yet on a Screening page, so Screening never offers it again. The caller holds
// s.mu.
func (s *Store) studyScreeningNotYetLocked(owner string, identity domain.StudyItem) bool {
	for _, answer := range s.studyScreeningNotYet {
		if answer.OwnerID == owner && answer.StudyItem == identity {
			return true
		}
	}
	return false
}

// preScreenedLocked reports whether a word is a Pre-screened word (ADR 0190 §5,
// §10): a Primer card first answer Already known, no Study progress and no
// resolved Lookup that cancels the pre-screen. It is computed, never stored, and
// the rule itself is domain.StudyPreScreened. The caller holds s.mu.
func (s *Store) preScreenedLocked(owner, language string, identity domain.StudyItem) bool {
	return domain.StudyPreScreened(domain.StudyPreScreenedFacts{
		AlreadyKnownAnswer: s.alreadyKnownPrimerAnswerLocked(owner, language, identity),
		InStudy:            s.progressIndexLocked(owner, identity) >= 0,
		HasResolvedLookup:  s.resolvedLookupOfLocked(owner, language, identity),
	})
}

// alreadyKnownPrimerAnswerLocked reports a Primer card first answer Already
// known for the word. The caller holds s.mu.
func (s *Store) alreadyKnownPrimerAnswerLocked(owner, language string, identity domain.StudyItem) bool {
	for _, card := range s.studyPrimerCards {
		if card.OwnerID == owner && card.Language == language && card.StudyItem == identity &&
			card.FirstAnswer == domain.StudyPrimerAnswerAlreadyKnown {
			return true
		}
	}
	return false
}

// resolvedLookupOfLocked reports a resolved Lookup of the word, which cancels
// its pre-screen (ADR 0190 §5). It reads the one resolved-Lookup fact the store
// keeps (resolvedLookupFactsLocked). The caller holds s.mu.
func (s *Store) resolvedLookupOfLocked(owner, language string, identity domain.StudyItem) bool {
	identity.Language = canonicalization.NormalizeLanguage(identity.Language)
	return s.resolvedLookupFactsLocked(owner, language)[identity] > 0
}

// screenedLocked reports whether the word was answered Already known on a
// Screening page or entered study from a pre-screen. The caller holds s.mu.
func (s *Store) screenedLocked(owner, progressID string) bool {
	for _, event := range s.studyAlreadyKnown {
		if event.OwnerID == owner && event.ProgressID == progressID &&
			(event.Source == domain.StudyAlreadyKnownScreening || event.Source == domain.StudyAlreadyKnownPriming) {
			return true
		}
	}
	return false
}

// CountStudyScreenedWords is how many words the learner has answered Already
// known on a Screening page in the language, which the Study link shows.
func (s *Store) CountStudyScreenedWords(_ context.Context, owner, language string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	count := 0
	for _, event := range s.studyAlreadyKnown {
		if event.OwnerID == owner && event.Language == language && event.Source == domain.StudyAlreadyKnownScreening {
			count++
		}
	}
	return count, nil
}
