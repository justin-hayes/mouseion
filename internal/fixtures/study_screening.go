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
// with no occurrence behind it is not: the word was never met. The domain
// orders the words and decides the rest.
func (s *Store) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	tallies := s.screeningTallies(owner, language)
	identities := make([]domain.StudyItem, 0, len(tallies))
	for identity := range tallies {
		identities = append(identities, identity)
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	screening := make([]domain.StudyScreeningCandidate, 0, len(tallies))
	for identity, candidate := range tallies {
		candidate.Forms = distinctForms(forms[identity])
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

// SeedScreeningScenario gives German four words the learner has met in Read
// text, with a small frequency table so the browser spec sees a stated order:
// Haus, Hund, Tisch, Fenster. It changes nothing outside its own fixture
// server.
func (s *Store) SeedScreeningScenario(owner string) {
	s.WithStudyFrequencies(func(language string) domain.StudyFrequencyTable {
		if canonicalization.NormalizeLanguage(language) != "de" {
			return domain.StudyFrequencyTableFor(language)
		}
		return domain.StudyFrequencyTable{"haus": 5.0, "hund": 4.7, "tisch": 4.5, "fenster": 4.2}
	})
	for i, lemma := range screeningScenarioWords {
		s.SeedLemmaReviewOccurrence(domain.LemmaReviewOccurrence{
			OwnerID: owner, BookID: BookID, CorpusID: "fixture-corpus", AnalysisRunID: ResultRunID,
			SourceDocumentID: "fixture-unit", StartOffset: int64(100 + 10*i), EndOffset: int64(105 + 10*i),
			SentenceOrdinal: int64(5 + i), TokenOrdinal: 1, Surface: lemma, RawLemma: lemma,
			CanonicalLemma: lemma, UPOS: "NOUN", SentenceText: "Hier steht " + lemma + " im Satz.",
		})
	}
}

// screeningTallies counts each identity's occurrences across the language's
// seeded Books. Every Book the store can quote contributes; a seeded candidate
// with no occurrence is absent.
func (s *Store) screeningTallies(owner, language string) map[domain.StudyItem]*domain.StudyScreeningCandidate {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.screeningTalliesLocked(owner, language)
}

// screeningTalliesLocked is screeningTallies for a caller that already holds
// s.mu.
func (s *Store) screeningTalliesLocked(owner, language string) map[domain.StudyItem]*domain.StudyScreeningCandidate {
	tallies := map[domain.StudyItem]*domain.StudyScreeningCandidate{}
	for _, book := range s.books {
		if book.Source.OwnerID != owner || canonicalization.NormalizeLanguage(book.Source.Language) != language || book.BookID == "" {
			continue
		}
		for _, occurrence := range s.lemmaOccurrences[lemmaOccurrenceKey(owner, book.BookID)] {
			identity, counts := s.effectiveStudyIdentityLocked(owner, book.BookID, language, occurrence)
			if !counts {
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

// RecordStudyScreeningPage answers a confirmed Screening page (ADR 0179 §5-7)
// with the fixture store's transitions, in one critical section. An
// Already-known word gets a superseded unpreparable placeholder, Mature Study
// progress with the spread's due time, and an Already-known event with source
// screening; no review-log row is written and the batch ledger is untouched. A
// word answered Discard gets the existing identity-keyed discard and no Study
// progress, so it leaves Screening and Study (ADR 0146, ADR 0179 §10). A
// submitted word that is no longer eligible is skipped and returned, and the
// rest of the page still confirms.
func (s *Store) RecordStudyScreeningPage(_ context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Answers) == 0 {
		return nil, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	submitted := make([]domain.StudyScreeningWordAnswer, 0, len(answer.Answers))
	for _, submittedAnswer := range answer.Answers {
		item := domain.WordItem(language, submittedAnswer.CanonicalLemma, submittedAnswer.UPOS, submittedAnswer.LexicalDiscriminator)
		submitted = append(submitted, domain.StudyScreeningWordAnswer{StudyItem: item, Answer: submittedAnswer.Answer})
	}
	confirmed, discarded, skipped := s.screeningPageAnswersLocked(owner, language, submitted)
	if len(confirmed) > 0 {
		s.writeScreeningWordsLocked(owner, language, confirmed, answer.AnsweredAt)
	}
	for _, item := range discarded {
		s.storeScreeningDiscardLocked(owner, item, answer.AnsweredAt)
	}
	if len(confirmed) > 0 || len(discarded) > 0 {
		s.noteStudyActionLocked(owner, language)
	}
	return skipped, nil
}

// screeningPageAnswersLocked re-checks a submitted page against the fixture's
// current state. It returns the eligible Already-known words in Screening order,
// the eligible Discard words, and the skipped ones in submitted order. A
// repeated identity keeps its first answer, so a duplicated discard is one
// discard. The caller holds s.mu.
func (s *Store) screeningPageAnswersLocked(owner, language string, submitted []domain.StudyScreeningWordAnswer) (confirmed, discarded, skipped []domain.StudyItem) {
	status := domain.StudyStatusOf(s.studyStatuses[owner], language)
	table := s.StudyFrequencyTable(language)
	if status != domain.StudyStatusAcquiring || len(table) == 0 {
		return nil, nil, screeningSubmitted(submitted)
	}
	wanted := screeningWantedAnswers(submitted)
	for _, candidate := range s.screeningEligibleLocked(owner, language, status, table) {
		answer, ok := wanted[candidate.StudyItem]
		if !ok {
			continue
		}
		if answer == domain.StudyScreeningAnswerDiscard {
			discarded = append(discarded, candidate.StudyItem)
		} else {
			confirmed = append(confirmed, candidate.StudyItem)
		}
		delete(wanted, candidate.StudyItem)
	}
	for _, answer := range submitted {
		if _, ok := wanted[answer.StudyItem]; ok {
			skipped = append(skipped, answer.StudyItem)
			delete(wanted, answer.StudyItem)
		}
	}
	return confirmed, discarded, skipped
}

// screeningEligibleLocked is the language's eligible Screening words in
// Screening order, composing the candidate facts with the fixture's learner
// state. The caller holds s.mu.
func (s *Store) screeningEligibleLocked(owner, language string, status domain.StudyStatus, table domain.StudyFrequencyTable) []domain.StudyScreeningCandidate {
	tallies := s.screeningTalliesLocked(owner, language)
	identities := make([]domain.StudyItem, 0, len(tallies))
	for identity := range tallies {
		identities = append(identities, identity)
	}
	forms := s.studyFrequencyFormsLocked(owner, language, identities)
	eligible := make([]domain.StudyScreeningCandidate, 0, len(tallies))
	for identity, candidate := range tallies {
		candidate.Forms = distinctForms(forms[identity])
		candidate.InStudy = s.progressIndexLocked(owner, identity) >= 0
		candidate.Held = s.studyHeldLocked(owner, identity)
		candidate.Discarded = s.studyDiscardedLocked(owner, identity)
		if domain.StudyScreeningEligible(*candidate, status, table) {
			eligible = append(eligible, *candidate)
		}
	}
	return domain.OrderStudyScreening(eligible, table)
}

// screeningWantedAnswers is the submitted page's answers by identity, keeping
// the first of a repeated identity.
func screeningWantedAnswers(submitted []domain.StudyScreeningWordAnswer) map[domain.StudyItem]domain.StudyScreeningAnswerKind {
	wanted := make(map[domain.StudyItem]domain.StudyScreeningAnswerKind, len(submitted))
	for _, answer := range submitted {
		if _, seen := wanted[answer.StudyItem]; !seen {
			wanted[answer.StudyItem] = answer.Answer
		}
	}
	return wanted
}

// screeningSubmitted is a submitted page's identities in submitted order.
func screeningSubmitted(submitted []domain.StudyScreeningWordAnswer) []domain.StudyItem {
	items := make([]domain.StudyItem, 0, len(submitted))
	for _, answer := range submitted {
		items = append(items, answer.StudyItem)
	}
	return items
}

// storeScreeningDiscardLocked keeps a confirmed page's Discard answer. The word
// has no Study progress, so the discard removes none; a repeated answer is
// skipped as no longer eligible, so it keeps the standing discard. There is no
// Undo on a confirmed page: Restore is the remedy. The caller holds s.mu.
func (s *Store) storeScreeningDiscardLocked(owner string, item domain.StudyItem, answeredAt time.Time) {
	s.storeStudyDiscardLocked(domain.StudyDiscard{
		ID: fmt.Sprintf("fixture-study-discard-%d", len(s.studyDiscardSeq)+1), OwnerID: owner, StudyItem: item,
		DiscardedAt: answeredAt.UTC(),
	})
}

// writeScreeningWordsLocked stores one page's confirmed words: each word's
// superseded placeholder, Mature progress at its spread due time, and its
// Already-known event. The caller holds s.mu.
func (s *Store) writeScreeningWordsLocked(owner, language string, words []domain.StudyItem, answeredAt time.Time) {
	load := s.screeningReviewLoadLocked(owner, language)
	due := domain.SpreadStudyScreeningFirstReviews(len(words), load, answeredAt)
	for i, item := range words {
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
		memory.Due = due[i]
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
		if event.OwnerID != owner || event.Language != language || event.Source != domain.StudyAlreadyKnownScreening {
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

// screenedLocked reports whether the word was answered Already known on a
// Screening page. The caller holds s.mu.
func (s *Store) screenedLocked(owner, progressID string) bool {
	for _, event := range s.studyAlreadyKnown {
		if event.OwnerID == owner && event.ProgressID == progressID && event.Source == domain.StudyAlreadyKnownScreening {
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
