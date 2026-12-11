package persistence

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/selection"
)

// ListStudyScreeningCandidates reads the words a Screening page may offer
// (ADR 0179 §3): the effective vocabulary identities with at least one
// occurrence in the language's Read text, with their Personal analyzed-Book
// occurrences and the surface forms the Study frequency floor sums. A word the
// learner answered Not yet is left out. It reads no ordering; the domain orders
// the words.
//
// Read text is the rule domain.StudyReadTextOf returns from the same store
// inputs Study material uses, so Screening and material cannot disagree about
// what the learner has read (ADR 0159). An identity that occurs only outside
// Read text is absent.
func (s *PostgresStore) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	readText, err := s.studyReadText(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	books, starts, ends := screeningReadRanges(readText)
	if len(books) == 0 {
		return nil, nil
	}
	rows, err := s.queries().ListStudyScreeningIdentities(ctx, sqlcgen.ListStudyScreeningIdentitiesParams{
		Owner: owner, Language: language, Books: books, Starts: starts, Ends: ends,
	})
	if err != nil {
		return nil, fmt.Errorf("list Screening identities in Read text: %w", err)
	}
	cfg := selection.DefaultConfig("")
	identities := make([]domain.StudyItem, 0, len(rows))
	seen := make(map[domain.StudyItem]bool, len(rows))
	for _, row := range rows {
		if !selection.OccurrenceEligible(cfg, language, row.CanonicalLemma, row.Upos, row.Dependency) {
			continue // not vocabulary evidence: a separable particle or a function word
		}
		identity := domain.WordItem(language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
	}
	if len(identities) == 0 {
		return nil, nil
	}
	candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	wanted := make([]domain.StudyItem, 0, len(candidates))
	for _, candidate := range candidates {
		wanted = append(wanted, candidate.StudyItem)
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, wanted)
	if err != nil {
		return nil, err
	}
	screening := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		screening = append(screening, domain.StudyScreeningCandidate{
			StudyItem: candidate.StudyItem, Occurrences: candidate.Occurrences,
			Forms: forms[candidate.StudyItem], InReadText: true,
		})
	}
	return screening, nil
}

// RecordStudyScreeningPage stores a confirmed Screening page in one
// transaction (ADR 0179 §5, §7, §9): each still-eligible word the learner left
// Already known gets a superseded unpreparable placeholder, Mature Study
// progress with the spread's due time, and an Already-known event with source
// screening; each word turned to Not yet gets only its Not yet answer, which
// claims nothing. No review-log row is written and the batch ledger is
// untouched. A submitted word that is no longer eligible is skipped and
// returned, and the rest of the page still confirms: a progress row appearing,
// a Discard, a hold, a Not yet answer, a lost Read-text occurrence or a fall
// below the floor all leave it out. A page with no eligible word writes
// nothing.
func (s *PostgresStore) RecordStudyScreeningPage(ctx context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Words) == 0 {
		return nil, nil
	}
	day, err := studyDayDate(domain.StudyDay(answer.AnsweredAt))
	if err != nil {
		return nil, err
	}
	var skipped []domain.StudyItem
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		confirmed, pageSkipped, err := txStore.screeningPageWords(ctx, owner, language, answer.Words)
		if err != nil {
			return err
		}
		skipped = pageSkipped
		submittedNotYet := make([]domain.StudyItem, 0, len(answer.NotYet))
		for _, item := range answer.NotYet {
			submittedNotYet = append(submittedNotYet, normalizedStudyIdentity(item))
		}
		notYet := domain.StudyScreeningNotYetOnPage(confirmed, submittedNotYet)
		load, err := screeningReviewLoad(ctx, q, owner, language)
		if err != nil {
			return err
		}
		due := domain.SpreadStudyScreeningFirstReviews(len(confirmed)-len(notYet), load, answer.AnsweredAt)
		return screeningWriteWords(ctx, q, owner, language, day, confirmed, notYet, due, answer.AnsweredAt)
	})
	if err != nil {
		return nil, err
	}
	return skipped, nil
}

// screeningPageWords re-checks a submitted page inside the transaction, so one
// shown before a change confirms only the words it still has. It returns the
// eligible words in Screening order and the skipped ones in submitted order.
func (s *PostgresStore) screeningPageWords(ctx context.Context, owner, language string, submitted []domain.StudyItem) (confirmed, skipped []domain.StudyItem, err error) {
	eligible, err := s.screeningEligibleCandidates(ctx, owner, language)
	if err != nil {
		return nil, nil, err
	}
	wanted := make(map[domain.StudyItem]bool, len(submitted))
	for _, item := range submitted {
		wanted[normalizedStudyIdentity(item)] = true
	}
	confirmed = make([]domain.StudyItem, 0, len(wanted))
	for _, candidate := range eligible {
		if wanted[candidate.StudyItem] {
			confirmed = append(confirmed, candidate.StudyItem)
			delete(wanted, candidate.StudyItem)
		}
	}
	for _, item := range submitted {
		item = normalizedStudyIdentity(item)
		if wanted[item] {
			skipped = append(skipped, item)
			delete(wanted, item)
		}
	}
	return confirmed, skipped, nil
}

// screeningWriteWords stores one page's confirmed words: each word the learner
// left Already known gets its superseded placeholder, Mature progress at its
// spread due time, and its Already-known event; each Not yet word gets only its
// Not yet answer, which claims nothing (ADR 0179 §9). due holds one time per
// Already-known word, in Screening order.
func screeningWriteWords(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, words []domain.StudyItem, notYet map[domain.StudyItem]bool, due []time.Time, answeredAt time.Time) error {
	alreadyKnown := 0
	for _, item := range words {
		item.Language = language
		if notYet[normalizedStudyIdentity(item)] {
			if err := q.InsertStudyScreeningNotYet(ctx, sqlcgen.InsertStudyScreeningNotYetParams{
				Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS,
				LexicalDiscriminator: item.LexicalDiscriminator, AnsweredAt: answeredAt.UTC(),
			}); err != nil {
				return fmt.Errorf("insert Screening Not yet answer: %w", err)
			}
			continue
		}
		materialID, err := q.InsertStudyScreeningMaterial(ctx, sqlcgen.InsertStudyScreeningMaterialParams{
			Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS,
			LexicalDiscriminator: item.LexicalDiscriminator, AnsweredAt: answeredAt.UTC(),
		})
		if err != nil {
			return fmt.Errorf("insert Screening material: %w", err)
		}
		memory := domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, answeredAt)
		memory.Due = due[alreadyKnown]
		alreadyKnown++
		progressID, err := q.InsertStudyScreeningProgress(ctx, sqlcgen.InsertStudyScreeningProgressParams{
			Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS,
			LexicalDiscriminator: item.LexicalDiscriminator, Material: materialID, AnsweredAt: answeredAt.UTC(),
			LearnedMeaning: item.CanonicalLemma, State: string(memory.State), Due: memory.Due.UTC(),
			Stability: memory.Stability, Difficulty: memory.Difficulty, ScheduledDays: memory.ScheduledDays,
			Reps: memory.Reps, Lapses: memory.Lapses, RemainingSteps: memory.RemainingSteps, LastReview: memory.LastReview.UTC(),
		})
		if err != nil {
			return fmt.Errorf("insert Screening progress: %w", err)
		}
		if err := q.InsertStudyAlreadyKnownEvent(ctx, sqlcgen.InsertStudyAlreadyKnownEventParams{
			Source: string(domain.StudyAlreadyKnownScreening), AnsweredAt: answeredAt.UTC(), StudyDay: day,
			Owner: owner, Progress: progressID,
		}); err != nil {
			return fmt.Errorf("insert Screening Already-known event: %w", err)
		}
	}
	return nil
}

// screeningReviewLoad reads the screened first reviews already scheduled per
// Study day, so a page's spread fills the earliest days under the cap.
func screeningReviewLoad(ctx context.Context, q *sqlcgen.Queries, owner, language string) ([]domain.StudyScreeningReviewDay, error) {
	rows, err := q.ListStudyScreeningReviewLoad(ctx, sqlcgen.ListStudyScreeningReviewLoadParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("list Screening first-review load: %w", err)
	}
	load := make([]domain.StudyScreeningReviewDay, 0, len(rows))
	for _, row := range rows {
		load = append(load, domain.StudyScreeningReviewDay{
			StudyDay: row.StudyDay, Scheduled: int(row.Scheduled), Reviewed: int(row.Reviewed),
		})
	}
	return load, nil
}

// screeningEligibleCandidates is the language's eligible Screening words in
// Screening order, composing the candidate facts with the learner state exactly
// as the page does. The write calls it inside its transaction, so eligibility
// is decided and stored against one state.
func (s *PostgresStore) screeningEligibleCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	statuses, err := s.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return nil, err
	}
	status := domain.StudyStatusOf(statuses, language)
	table := s.StudyFrequencyTable(language)
	if status != domain.StudyStatusAcquiring || len(table) == 0 {
		return nil, nil
	}
	candidates, err := s.ListStudyScreeningCandidates(ctx, owner, language)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	inStudy := make(map[domain.StudyItem]bool, len(progress))
	for _, item := range progress {
		inStudy[item.StudyItem] = true
	}
	held := make(map[domain.StudyItem]bool)
	for _, item := range domain.StudyHeldIdentities(reports) {
		held[item] = true
	}
	discarded := make(map[domain.StudyItem]bool)
	for _, item := range domain.StudyDiscardedIdentities(discards) {
		discarded[item] = true
	}
	eligible := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		candidate.InStudy = inStudy[candidate.StudyItem]
		candidate.Held = held[candidate.StudyItem]
		candidate.Discarded = discarded[candidate.StudyItem]
		if domain.StudyScreeningEligible(candidate, status, table) {
			eligible = append(eligible, candidate)
		}
	}
	return domain.OrderStudyScreening(eligible, table), nil
}

// CountStudyScreenedWords is how many words the learner has answered Already
// known on a Screening page in the language, which the Study link shows.
func (s *PostgresStore) CountStudyScreenedWords(ctx context.Context, owner, language string) (int, error) {
	screened, err := s.queries().CountStudyScreenedWords(ctx, sqlcgen.CountStudyScreenedWordsParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language),
	})
	if err != nil {
		return 0, fmt.Errorf("count screened words: %w", err)
	}
	return int(screened), nil
}

// screeningReadRanges flattens each Book's Read text into parallel range arrays
// for the SQL read. A Book with no range contributes nothing.
func screeningReadRanges(readText []domain.StudyBookReadText) (books []string, starts, ends []int64) {
	for _, book := range readText {
		for _, read := range book.Ranges {
			books = append(books, book.BookID)
			starts = append(starts, read.Start)
			ends = append(ends, read.End)
		}
	}
	return books, starts, ends
}
