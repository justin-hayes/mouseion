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
// occurrences and the surface forms the Study frequency floor sums. It reads
// no ordering; the domain orders the words.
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

// RecordStudyScreeningPage answers a confirmed Screening page in one
// transaction (ADR 0179 §5-7). An Already-known word gets a superseded
// unpreparable placeholder, Mature Study progress with the spread's due time,
// and an Already-known event with source screening; no review-log row is
// written and the batch ledger is untouched. A word answered Discard gets the
// existing identity-keyed discard and no Study progress, so it leaves Screening
// and Study (ADR 0146, ADR 0179 §10). A submitted word that is no longer
// eligible is skipped and returned, and the rest of the page still confirms: a
// progress row appearing, a discard, a hold, a lost Read-text occurrence or a
// fall below the floor all leave it out. A page with no eligible word writes
// nothing.
func (s *PostgresStore) RecordStudyScreeningPage(ctx context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Answers) == 0 {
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
		confirmed, discarded, pageSkipped, err := txStore.screeningPageAnswers(ctx, owner, language, answer.Answers)
		if err != nil {
			return err
		}
		skipped = pageSkipped
		load, err := screeningReviewLoad(ctx, q, owner, language)
		if err != nil {
			return err
		}
		due := domain.SpreadStudyScreeningFirstReviews(len(confirmed), load, answer.AnsweredAt)
		if err := screeningWriteWords(ctx, q, owner, language, day, confirmed, due, answer.AnsweredAt); err != nil {
			return err
		}
		return screeningWriteDiscards(ctx, q, owner, language, discarded, answer.AnsweredAt)
	})
	if err != nil {
		return nil, err
	}
	return skipped, nil
}

// screeningPageAnswers re-checks a submitted page inside the transaction, so
// one shown before a change answers only the words it still has. It returns the
// eligible Already-known words in Screening order, the eligible Discard words,
// and the skipped ones in submitted order. A repeated identity keeps its first
// answer, so a duplicated discard is one discard and never a second write.
func (s *PostgresStore) screeningPageAnswers(ctx context.Context, owner, language string, submitted []domain.StudyScreeningWordAnswer) (confirmed, discarded, skipped []domain.StudyItem, err error) {
	eligible, err := s.screeningEligibleCandidates(ctx, owner, language)
	if err != nil {
		return nil, nil, nil, err
	}
	wanted := make(map[domain.StudyItem]domain.StudyScreeningAnswerKind, len(submitted))
	for _, answer := range submitted {
		item := normalizedStudyIdentity(answer.StudyItem)
		item.Language = language
		if _, seen := wanted[item]; !seen {
			wanted[item] = answer.Answer
		}
	}
	confirmed = make([]domain.StudyItem, 0, len(wanted))
	for _, candidate := range eligible {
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
		item := normalizedStudyIdentity(answer.StudyItem)
		item.Language = language
		if _, ok := wanted[item]; ok {
			skipped = append(skipped, item)
			delete(wanted, item)
		}
	}
	return confirmed, discarded, skipped, nil
}

// screeningWriteWords stores one page's confirmed words: each word's superseded
// placeholder, Mature progress at its spread due time, and its Already-known
// event.
func screeningWriteWords(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, words []domain.StudyItem, due []time.Time, answeredAt time.Time) error {
	for i, item := range words {
		item.Language = language
		materialID, err := q.InsertStudyScreeningMaterial(ctx, sqlcgen.InsertStudyScreeningMaterialParams{
			Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS,
			LexicalDiscriminator: item.LexicalDiscriminator, AnsweredAt: answeredAt.UTC(),
		})
		if err != nil {
			return fmt.Errorf("insert Screening material: %w", err)
		}
		memory := domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, answeredAt)
		memory.Due = due[i]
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

// screeningWriteDiscards stores one page's Discard answers: the existing
// identity-keyed discard, with no Study progress behind it because a Screening
// word is not in Study (ADR 0146, ADR 0179 §10). InsertStudyDiscard keeps a
// standing discard, so a repeated answer is the discard. A confirmed page has no
// Undo; Restore is the remedy.
func screeningWriteDiscards(ctx context.Context, q *sqlcgen.Queries, owner, language string, words []domain.StudyItem, answeredAt time.Time) error {
	for _, item := range words {
		if _, err := q.InsertStudyDiscard(ctx, sqlcgen.InsertStudyDiscardParams{
			Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: language,
			CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS, LexicalDiscriminator: item.LexicalDiscriminator,
			DiscardedAt: answeredAt.UTC(),
		}); err != nil {
			return fmt.Errorf("insert Screening discard: %w", err)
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
