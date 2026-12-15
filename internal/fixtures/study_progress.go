package fixtures

// Contract status: contractual. Study progress, review log and batch ledger
// transitions must match internal/storecontract scenarios shared with
// PostgreSQL (ADR 0088).

import (
	"context"
	"fmt"
	"slices"
	"sort"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

func studyLedgerKey(owner, language, studyDay string) string {
	return owner + "\x00" + strings.ToLower(language) + "\x00" + studyDay
}

// ListStudyProgress returns every word the learner has in study in the study
// language, oldest introduction first.
func (s *Store) ListStudyProgress(_ context.Context, owner, language string) ([]domain.StudyProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.listStudyProgressLocked(owner, language), nil
}

// listStudyProgressLocked is ListStudyProgress for a caller holding s.mu.
func (s *Store) listStudyProgressLocked(owner, language string) []domain.StudyProgress {
	progress := make([]domain.StudyProgress, 0, len(s.studyProgress))
	for _, item := range s.studyProgress {
		if item.OwnerID != owner || item.Language != language {
			continue
		}
		item.Reintroducing = s.studySuperseded[item.MaterialID]
		item.Screened = s.screenedLocked(owner, item.ID)
		item.Held = s.studyHeldLocked(owner, item.StudyItem)
		item.ContextReportedAt = s.contextReportedAtLocked(owner, item.ID)
		progress = append(progress, item)
	}
	sort.SliceStable(progress, func(i, j int) bool {
		a, b := progress[i], progress[j]
		if !a.IntroducedAt.Equal(b.IntroducedAt) {
			return a.IntroducedAt.Before(b.IntroducedAt)
		}
		if a.CanonicalLemma != b.CanonicalLemma {
			return a.CanonicalLemma < b.CanonicalLemma
		}
		if a.UPOS != b.UPOS {
			return a.UPOS < b.UPOS
		}
		return a.LexicalDiscriminator < b.LexicalDiscriminator
	})
	return progress
}

// StudyWordsInStudy reports which of the given words the learner has Study
// progress in, without reading the language's other words.
func (s *Store) StudyWordsInStudy(_ context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	wanted := make(map[domain.StudyItem]bool, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		wanted[domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)] = true
	}
	inStudy := make(map[domain.StudyItem]bool, len(wanted))
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.Language == language && wanted[item.StudyItem] {
			inStudy[item.StudyItem] = true
		}
	}
	return inStudy, nil
}

// SeedDueStudyReviews puts count German words in study whose reviews fell due
// the day before now and were not answered since, for a browser fixture that
// needs a due count.
func (s *Store) SeedDueStudyReviews(owner string, count int, now time.Time) {
	s.SeedDueStudyReviewsIn(owner, "de", count, now)
}

// SeedDueStudyReviewsIn is SeedDueStudyReviews for a language.
func (s *Store) SeedDueStudyReviewsIn(owner, language string, count int, now time.Time) {
	for i := range count {
		identity := domain.StudyItem{Language: language, CanonicalLemma: fmt.Sprintf("fixture-due-%d", i), UPOS: "NOUN"}
		id := s.SeedMatureStudyWord(owner, identity, domain.StudyMaterialReadyContent{
			BookID: BookID, AnalysisRunID: ResultRunID, CorpusID: "fixture-corpus",
			SentenceOrdinal: 1, TokenOrdinal: 1, Sentence: "Hier steht ein Wort.", TargetWord: "Wort",
			Gloss: "word", SentenceTranslation: "A word is here.", SentenceTranslationTargets: []string{"word"},
		}, now)
		s.mu.Lock()
		for j := range s.studyProgress {
			if s.studyProgress[j].ID == id {
				s.studyProgress[j].Memory.Due = now.Add(-24 * time.Hour)
				s.studyProgress[j].Memory.LastReview = now.Add(-72 * time.Hour)
			}
		}
		s.mu.Unlock()
	}
}

// SeedReadyStudyMaterial gives the language count new words whose Study
// material is ready and that are not in study, so browser acceptance can see
// more of them waiting than today's batches take.
func (s *Store) SeedReadyStudyMaterial(owner, language string, count int) error {
	ctx := context.Background()
	for i := range count {
		identity := domain.StudyItem{Language: language, CanonicalLemma: fmt.Sprintf("fixture-waiting-%d", i), UPOS: "NOUN"}
		id, created, err := s.ReserveStudyMaterial(ctx, owner, identity)
		if err != nil {
			return err
		}
		if !created {
			continue
		}
		if err := s.RecordStudyMaterialReady(ctx, owner, id, s.fixtureStudyContent(owner, identity)); err != nil {
			return err
		}
	}
	return nil
}

// SeedPoetryStudyCard puts a German word in study with a review due now and a
// multi-line source sentence, so browser acceptance can see a Study card's
// source lines.
func (s *Store) SeedPoetryStudyCard(owner string, now time.Time) {
	identity := domain.StudyItem{Language: "de", CanonicalLemma: "geist", UPOS: "NOUN"}
	s.SeedStudyCandidate(owner, domain.StudyCandidate{StudyItem: identity, Occurrences: 1})
	id := s.SeedMatureStudyWord(owner, identity, domain.StudyMaterialReadyContent{
		BookID: fixtureStudyDefaultSource.BookID, AnalysisRunID: fixtureStudyDefaultSource.AnalysisRunID, CorpusID: fixtureStudyDefaultSource.CorpusID,
		SentenceOrdinal: fixtureStudyDefaultSource.SentenceOrdinal, TokenOrdinal: fixtureStudyDefaultSource.TokenOrdinal,
		Sentence: fixturePoetrySentence, TargetWord: "Geist",
		Gloss: "spirit", SentenceTranslation: "The spirit of medicine is easy to grasp.",
		SentenceTranslationTargets: []string{"spirit"},
	}, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].ID == id {
			s.studyProgress[i].Memory.Due = now.Add(-time.Hour)
			s.studyProgress[i].Memory.LastReview = now.Add(-72 * time.Hour)
		}
	}
}

// fixtureSeparableSentence is the separable-verb card's sentence: its verb stehe
// and particle auf stand apart.
const fixtureSeparableSentence = "Morgen früh stehe ich auf."

// SeedSeparableStudyCard puts the German separable verb aufstehen in study with
// a review due now, its material storing the verb and particle positions, so
// browser acceptance can see both marked on a Study card (ADR 0067 decision 3).
func (s *Store) SeedSeparableStudyCard(owner string, now time.Time) {
	identity := domain.StudyItem{Language: "de", CanonicalLemma: "aufstehen", UPOS: "VERB"}
	s.SeedStudyCandidate(owner, domain.StudyCandidate{StudyItem: identity, Occurrences: 1})
	id := s.SeedMatureStudyWord(owner, identity, domain.StudyMaterialReadyContent{
		BookID: fixtureStudyDefaultSource.BookID, AnalysisRunID: fixtureStudyDefaultSource.AnalysisRunID, CorpusID: fixtureStudyDefaultSource.CorpusID,
		SentenceOrdinal: fixtureStudyDefaultSource.SentenceOrdinal, TokenOrdinal: fixtureStudyDefaultSource.TokenOrdinal,
		Sentence: fixtureSeparableSentence, TargetWord: "stehe",
		Gloss: "to get up", SentenceTranslation: "I get up early tomorrow.",
		SentenceTranslationTargets: []string{"get up"},
		MatchedTokenOrdinals:       []int{2, 4},
	}, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].ID == id {
			s.studyProgress[i].Memory.Due = now.Add(-time.Hour)
			s.studyProgress[i].Memory.LastReview = now.Add(-72 * time.Hour)
		}
	}
}

// SeedProductionIdiomRecognitionCard puts a German Mature Idiom in study with
// its Study material and a review due now, so a browser fixture can see an
// Idiom recognition card offered no Production choice (ADR 0192 §4).
func (s *Store) SeedProductionIdiomRecognitionCard(owner string, now time.Time) {
	identity := domain.IdiomItem("de", "ins Gras beißen")
	id := s.SeedMatureStudyWord(owner, identity, domain.StudyMaterialReadyContent{
		BookID: fixtureStudyDefaultSource.BookID, AnalysisRunID: fixtureStudyDefaultSource.AnalysisRunID, CorpusID: fixtureStudyDefaultSource.CorpusID,
		SentenceOrdinal: fixtureStudyDefaultSource.SentenceOrdinal, TokenOrdinal: fixtureStudyDefaultSource.TokenOrdinal,
		Sentence: "Er muss ins Gras beißen.", TargetWord: "ins Gras beißen",
		Gloss: "to bite the dust", SentenceTranslation: "He has to bite the dust.",
		SentenceTranslationTargets: []string{"bite the dust"},
	}, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].ID == id {
			s.studyProgress[i].Memory.Due = now.Add(-time.Hour)
			s.studyProgress[i].Memory.LastReview = now.Add(-72 * time.Hour)
		}
	}
}

// CountStudyReviewsDue counts the reviews still due on the Study day containing
// now: Today's finish line over the language's progress.
func (s *Store) CountStudyReviewsDue(ctx context.Context, owner, language string, now time.Time) (int, error) {
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return 0, err
	}
	return domain.StudyFinishLine(progress, now).Remaining, nil
}

// CountStudyReviewsDueByLanguage counts the reviews still due on the Study day
// containing now for every language with some.
func (s *Store) CountStudyReviewsDueByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error) {
	s.mu.Lock()
	var languages []string
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && !slices.Contains(languages, item.Language) {
			languages = append(languages, item.Language)
		}
	}
	s.mu.Unlock()
	due := map[string]int{}
	for _, language := range languages {
		count, err := s.CountStudyReviewsDue(ctx, owner, language, now)
		if err != nil {
			return nil, err
		}
		if count > 0 {
			due[language] = count
		}
	}
	return due, nil
}

// StudyBatchLedger reports the batches taken and declined on a Study day.
func (s *Store) StudyBatchLedger(_ context.Context, owner, language, studyDay string) (domain.StudyBatchLedger, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	ledger := s.studyLedger[studyLedgerKey(owner, language, studyDay)]
	ledger.StudyDay = studyDay
	return ledger, nil
}

// takeCarriedLocked takes a word of an earlier Study day's batch again: it
// becomes new and due now. A word no longer waiting is skipped. The caller
// holds s.mu.
func (s *Store) takeCarriedLocked(owner, language, progressID string, now time.Time) []domain.StudyProgress {
	for i := range s.studyProgress {
		item := &s.studyProgress[i]
		if item.OwnerID != owner || item.ID != progressID || item.Language != language {
			continue
		}
		if item.Memory.State != domain.StudyStateNew || item.Graded() || item.Withdrawn || !item.IntroducedAt.Before(domain.StudyDayStart(now)) {
			return nil
		}
		item.IntroducedAt, item.Memory.Due, item.UpdatedAt = now.UTC(), now.UTC(), now.UTC()
		return []domain.StudyProgress{*item}
	}
	return nil
}

// RecordStudyBatchOffer records that Today has offered this many batches on the
// Study day. The count only grows.
func (s *Store) RecordStudyBatchOffer(_ context.Context, owner, language, studyDay string, offered int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := studyLedgerKey(owner, language, studyDay)
	ledger := s.studyLedger[key]
	ledger.Offered = max(ledger.Offered, offered)
	s.storeLedgerLocked(key, ledger)
	return nil
}

func (s *Store) storeLedgerLocked(key string, ledger domain.StudyBatchLedger) {
	if s.studyLedger == nil {
		s.studyLedger = map[string]domain.StudyBatchLedger{}
	}
	s.studyLedger[key] = ledger
}

// TakeStudyBatch takes one batch: it records it in the day's ledger and
// introduces each word from its ready Study material, due now, with the
// material's Gloss as its learned meaning.
func (s *Store) TakeStudyBatch(_ context.Context, owner, language, studyDay string, now time.Time, batchLimit int, words []domain.StudyBatchItem) ([]domain.StudyProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := studyLedgerKey(owner, language, studyDay)
	ledger, err := s.studyLedger[key].Take(batchLimit)
	if err != nil {
		return nil, err
	}
	var introduced []domain.StudyProgress
	for _, word := range words {
		// A word answered Already known after the batch was chosen is
		// Pre-screened and never reaches a New-word batch (ADR 0190 §5).
		if word.ProgressID == "" && s.preScreenedLocked(owner, language, word.StudyItem) {
			continue
		}
		introduced = append(introduced, s.introduceStudyWordLocked(owner, language, now, word)...)
	}
	if len(introduced) == 0 {
		return nil, errNotFound
	}
	s.noteStudyActionLocked(owner, language)
	s.storeLedgerLocked(key, ledger)
	return introduced, nil
}

// IntroduceStudyWord introduces one word from its ready Study material, due now,
// without taking a batch slot: a Keep going introduction. A carried-over word
// is taken again rather than introduced. A word whose material is no longer
// ready, or that is already in study, held or discarded, is ErrNotFound.
func (s *Store) IntroduceStudyWord(_ context.Context, owner, language string, now time.Time, word domain.StudyBatchItem) (domain.StudyProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	introduced := s.introduceStudyWordLocked(owner, language, now, word)
	if len(introduced) == 0 {
		return domain.StudyProgress{}, errNotFound
	}
	s.noteStudyActionLocked(owner, language)
	return introduced[0], nil
}

// introduceStudyWordLocked is one word's part of taking a batch, or one Keep
// going introduction. It returns nothing when the word cannot be introduced.
// The caller holds s.mu.
func (s *Store) introduceStudyWordLocked(owner, language string, now time.Time, word domain.StudyBatchItem) []domain.StudyProgress {
	if word.ProgressID != "" {
		return s.takeCarriedLocked(owner, language, word.ProgressID, now)
	}
	material, ok := s.currentReadyMaterialLocked(owner, language, word.MaterialID)
	if !ok || s.progressIndexLocked(owner, material.StudyItem) >= 0 || s.studyHeldLocked(owner, material.StudyItem) || s.studyDiscardedLocked(owner, material.StudyItem) {
		return nil
	}
	item := domain.StudyProgress{
		ID: s.nextStudyProgressIDLocked(), OwnerID: owner, StudyItem: material.StudyItem,
		MaterialID: material.ID, IntroducedAt: now.UTC(), LearnedMeaning: material.Gloss, LearnedCitations: material.Cited.Clone(),
		Memory:    domain.NewStudyMemory(now),
		CreatedAt: now.UTC(), UpdatedAt: now.UTC(),
	}
	s.studyProgress = append(s.studyProgress, item)
	return []domain.StudyProgress{item}
}

// DeclineStudyBatch declines one batch. It introduces no word.
func (s *Store) DeclineStudyBatch(_ context.Context, owner, language, studyDay string, batchLimit int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := studyLedgerKey(owner, language, studyDay)
	ledger, err := s.studyLedger[key].Decline(batchLimit)
	if err != nil {
		return err
	}
	s.noteStudyActionLocked(owner, language)
	s.storeLedgerLocked(key, ledger)
	return nil
}

// NextStudyCard returns the word to show next with its Study material, or
// ErrNotFound when nothing is due at now. What is due is decided by the domain.
func (s *Store) NextStudyCard(ctx context.Context, owner, language string, now time.Time) (domain.StudyCard, error) {
	all, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyCard{}, err
	}
	return s.NextStudyCardAmong(ctx, owner, language, all, now)
}

// NextStudyCardAmong is NextStudyCard choosing only among the given words, so
// Today can leave out a word it does not show (ADR 0160).
func (s *Store) NextStudyCardAmong(ctx context.Context, owner, language string, all []domain.StudyProgress, now time.Time) (domain.StudyCard, error) {
	progress, ok := domain.NextStudyReview(all, now)
	if !ok {
		return domain.StudyCard{}, errNotFound
	}
	var reviewContext *domain.ReviewContext
	if domain.StudyReviewRotates(progress) {
		ready, has, err := s.NextStudyReviewContext(ctx, owner, progress, language)
		if err != nil {
			return domain.StudyCard{}, err
		}
		if has {
			reviewContext = &ready
		}
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, material := range s.studyMaterial {
		if material.OwnerID == owner && material.ID == progress.MaterialID {
			return domain.StudyCard{Progress: progress, Material: cloneStudyMaterial(material), Context: reviewContext}, nil
		}
	}
	return domain.StudyCard{}, errNotFound
}

// RecordStudyGrade stores one graded review: the review-log row with the state
// before and after, and the word's new scheduling state. A card graded twice is
// graded once: the second grade is domain.ErrStudyStale.
func (s *Store) RecordStudyGrade(_ context.Context, owner string, record domain.StudyGradeRecord) error {
	if _, ok := domain.ParseStudyGrade(string(record.Grade)); !ok {
		return fmt.Errorf("record study grade: unknown grade %q", record.Grade)
	}
	kind := record.ContextKind
	if kind == "" {
		kind = domain.ReviewContextIntroducing
	}
	if (kind == domain.ReviewContextReview) != (record.ReviewContextID != "") {
		return fmt.Errorf("record study grade: context kind %q does not match review context %q", kind, record.ReviewContextID)
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if kind == domain.ReviewContextReview && !s.reviewContextUsableLocked(owner, record.ProgressID, record.ReviewContextID) {
		return domain.ErrStudyStale
	}
	for i := range s.studyProgress {
		item := &s.studyProgress[i]
		if item.OwnerID != owner || item.ID != record.ProgressID {
			continue
		}
		if s.studyGradeStaleLocked(owner, item, record) {
			return domain.ErrStudyStale
		}
		plan, planItem, stale := s.studyDayPlanAnswerTargetLocked(owner, *item, record)
		if stale {
			return domain.ErrStudyStale
		}
		s.applyStudyGradeLocked(owner, item, plan, planItem, record, kind)
		return nil
	}
	return errNotFound
}

// studyGradeStaleLocked reports whether the word's state refuses the grade: a
// withdrawn, held or superseded word, or a different rep count. The caller
// holds s.mu.
func (s *Store) studyGradeStaleLocked(owner string, item *domain.StudyProgress, record domain.StudyGradeRecord) bool {
	return item.Withdrawn || item.Memory.Reps != record.ExpectedReps ||
		s.studyHeldLocked(owner, item.StudyItem) || s.studySuperseded[item.MaterialID]
}

// applyStudyGradeLocked stores a graded review and advances the word's state
// and, when the answer is on a daily plan entry, the entry and plan count.
// The caller holds s.mu.
func (s *Store) applyStudyGradeLocked(owner string, item *domain.StudyProgress, plan *domain.StudyDayPlan, planItem *domain.StudyDayPlanItem, record domain.StudyGradeRecord, kind domain.ReviewContextKind) {
	wasMature := domain.IsStudyMature(*item)
	s.studyReviewLog = append(s.studyReviewLog, domain.StudyReviewLog{
		ID: fmt.Sprintf("fixture-study-review-%d", len(s.studyReviewLog)+1), OwnerID: owner, ProgressID: item.ID, MaterialID: item.MaterialID,
		Grade: record.Grade, ReviewedAt: record.ReviewedAt.UTC(), StudyDay: record.StudyDay, Before: item.Memory, After: record.After,
		ContextKind: kind, ReviewContextID: record.ReviewContextID,
	})
	item.Memory = record.After
	item.UpdatedAt = record.ReviewedAt.UTC()
	if wasMature && !domain.IsStudyMature(*item) {
		s.markIneligibleProductionPlanItemsLocked(owner, item.Language, record.StudyDay, item.StudyItem, record.ReviewedAt)
	}
	if plan != nil {
		plan.AnswerCount++
		if record.Grade == domain.StudyGradeGotIt {
			planItem.CompletedAt = record.ReviewedAt.UTC()
			planItem.ReturnsAfter = nil
		} else {
			returnsAfter := plan.AnswerCount + domain.AgainGap
			planItem.ReturnsAfter = &returnsAfter
		}
	}
	s.noteStudyActionLocked(owner, item.Language)
}

// reviewContextUsableLocked reports whether a context belongs to the word,
// agrees with its learned meaning and has not been used. The caller holds s.mu.
func (s *Store) reviewContextUsableLocked(owner, progressID, contextID string) bool {
	used := s.usedReviewContextsLocked(owner)
	for _, item := range s.studyReviewContexts {
		if item.OwnerID == owner && item.ID == contextID {
			return item.ProgressID == progressID && item.Agreement == domain.LearnedMeaningAgrees && !used[contextID]
		}
	}
	return false
}

// RecordStudyAlreadyKnown stores an Already-known answer on an introduction: the
// event, which is never a grade and so is not in the review log, and the word's
// new scheduling state. An introduction answered twice is answered once: the
// second answer, or an answer to a card that is not an introduction, is
// domain.ErrStudyStale.
func (s *Store) RecordStudyAlreadyKnown(_ context.Context, owner string, record domain.StudyAlreadyKnownRecord) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		item := &s.studyProgress[i]
		if item.OwnerID != owner || item.ID != record.ProgressID {
			continue
		}
		if item.Withdrawn || item.Memory.Reps != record.ExpectedReps || s.studyHeldLocked(owner, item.StudyItem) || s.studySuperseded[item.MaterialID] || !domain.StudyAlreadyKnownOffered(*item) {
			return domain.ErrStudyStale
		}
		s.studyAlreadyKnown = append(s.studyAlreadyKnown, domain.StudyAlreadyKnownEvent{
			ID: fmt.Sprintf("fixture-study-already-known-%d", len(s.studyAlreadyKnown)+1), OwnerID: owner, StudyItem: item.StudyItem,
			ProgressID: item.ID, MaterialID: item.MaterialID, Source: domain.StudyAlreadyKnownIntroduction,
			AnsweredAt: record.AnsweredAt.UTC(), StudyDay: record.StudyDay,
		})
		item.Memory = record.After
		item.UpdatedAt = record.AnsweredAt.UTC()
		s.noteStudyActionLocked(owner, item.Language)
		return nil
	}
	return errNotFound
}

// ListStudyAlreadyKnownEvents returns the learner's Already-known events of a
// study language, oldest first.
func (s *Store) ListStudyAlreadyKnownEvents(_ context.Context, owner, language string) ([]domain.StudyAlreadyKnownEvent, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var events []domain.StudyAlreadyKnownEvent
	for _, event := range s.studyAlreadyKnown {
		if event.OwnerID == owner && event.Language == language {
			events = append(events, event)
		}
	}
	return events, nil
}

// ListStudyReviewLog returns a word's review log, oldest first.
func (s *Store) ListStudyReviewLog(_ context.Context, owner, progressID string) ([]domain.StudyReviewLog, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	var logs []domain.StudyReviewLog
	for _, entry := range s.studyReviewLog {
		if entry.OwnerID == owner && entry.ProgressID == progressID {
			logs = append(logs, entry)
		}
	}
	return logs, nil
}

// currentReadyMaterialLocked returns the owner's current, ready material with
// the ID. The caller holds s.mu.
func (s *Store) currentReadyMaterialLocked(owner, language, id string) (domain.StudyMaterial, bool) {
	for _, item := range s.studyMaterial {
		if item.OwnerID == owner && item.ID == id && item.Language == language && item.State == domain.StudyMaterialReady && !s.studySuperseded[item.ID] {
			return item, true
		}
	}
	return domain.StudyMaterial{}, false
}

// progressIndexLocked is the index of the word's progress, or -1. The caller
// holds s.mu.
func (s *Store) progressIndexLocked(owner string, identity domain.StudyItem) int {
	for i, item := range s.studyProgress {
		if item.OwnerID == owner && item.StudyItem == identity {
			return i
		}
	}
	return -1
}

// GetStudyProgress returns one word's Study progress.
func (s *Store) GetStudyProgress(_ context.Context, owner, id string) (domain.StudyProgress, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, item := range s.studyProgress {
		if item.OwnerID == owner && item.ID == id {
			item.Held = s.studyHeldLocked(owner, item.StudyItem)
			return item, nil
		}
	}
	return domain.StudyProgress{}, errNotFound
}

// SeedMatureStudyWord puts a word in study as already mature, with its Study
// material, so a browser fixture can show a Mature review without weeks of
// reviews. The word is on a 30-day schedule, due long after now.
func (s *Store) SeedMatureStudyWord(owner string, identity domain.StudyItem, content domain.StudyMaterialReadyContent, now time.Time) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	materialID := fmt.Sprintf("fixture-study-material-%d", len(s.studyMaterial)+1)
	s.studyMaterial = append(s.studyMaterial, domain.StudyMaterial{
		ID: materialID, OwnerID: owner, StudyItem: identity, State: domain.StudyMaterialReady,
		BookID: content.BookID, AnalysisRunID: content.AnalysisRunID, CorpusID: content.CorpusID,
		SentenceOrdinal: content.SentenceOrdinal, TokenOrdinal: content.TokenOrdinal,
		Sentence: content.Sentence, TargetWord: content.TargetWord, Gloss: content.Gloss,
		SentenceTranslation: content.SentenceTranslation, SentenceTranslationTargets: content.SentenceTranslationTargets,
		Cited: content.Cited.Clone(), Passage: content.Passage, MatchedTokenOrdinals: append([]int{}, content.MatchedTokenOrdinals...),
		CreatedAt: now, UpdatedAt: now,
	})
	id := s.nextStudyProgressIDLocked()
	s.studyProgress = append(s.studyProgress, domain.StudyProgress{
		ID: id, OwnerID: owner, StudyItem: identity, MaterialID: materialID,
		IntroducedAt: now.Add(-40 * 24 * time.Hour), LearnedMeaning: content.Gloss, LearnedCitations: content.Cited.Clone(),
		Memory: domain.StudyMemory{
			State: domain.StudyStateReview, Due: now.Add(30 * 24 * time.Hour), Stability: 30, Difficulty: 5,
			ScheduledDays: 30, Reps: 6, LastReview: now.Add(-24 * time.Hour),
		},
		CreatedAt: now, UpdatedAt: now,
	})
	return id
}

// SeedDueRecognitionCard puts a Mature word in study with ready Study material
// and a recognition review due now, so a browser fixture can show a recognition
// card without a Production card taking its place.
func (s *Store) SeedDueRecognitionCard(owner string, identity domain.StudyItem, content domain.StudyMaterialReadyContent, now time.Time) string {
	id := s.SeedMatureStudyWord(owner, identity, content, now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].OwnerID != owner || s.studyProgress[i].ID != id {
			continue
		}
		s.studyProgress[i].Memory.Due = now.Add(-time.Hour)
		s.studyProgress[i].Memory.LastReview = now.Add(-72 * time.Hour)
	}
	return id
}

// SeedEarlyStudyWord puts a word in study in the Review state with ready Study
// material, not due today and with a predicted recall below Keep going's floor:
// its review was answered stability days ago and is due stability days from now,
// so FSRS recalls it at about 0.90. A browser fixture can then see an Early
// review.
func (s *Store) SeedEarlyStudyWord(owner, language, lemma string, stability int, now time.Time) string {
	identity := domain.StudyItem{Language: language, CanonicalLemma: lemma, UPOS: "NOUN"}
	id := s.SeedMatureStudyWord(owner, identity, s.fixtureStudyContent(owner, identity), now)
	s.mu.Lock()
	defer s.mu.Unlock()
	for i := range s.studyProgress {
		if s.studyProgress[i].ID != id {
			continue
		}
		s.studyProgress[i].Memory.Stability = float64(stability)
		s.studyProgress[i].Memory.ScheduledDays = 1
		s.studyProgress[i].Memory.Due = now.AddDate(0, 0, stability)
		s.studyProgress[i].Memory.LastReview = now.AddDate(0, 0, -stability)
		s.studyProgress[i].Memory.Reps = 6
	}
	return id
}
