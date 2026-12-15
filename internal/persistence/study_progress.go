package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyProgress returns every word the learner has in study in the study
// language, oldest introduction first.
func (s *PostgresStore) ListStudyProgress(ctx context.Context, owner, language string) ([]domain.StudyProgress, error) {
	rows, err := s.queries().ListStudyProgress(ctx, sqlcgen.ListStudyProgressParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study progress: %w", err)
	}
	progress := make([]domain.StudyProgress, 0, len(rows))
	for _, row := range rows {
		item := studyProgressFromRow(row.StudyProgress)
		item.Reintroducing = row.Reintroducing
		item.AwaitingFirstMaterial = row.AwaitingFirstMaterial
		item.Screened = row.Screened
		item.Held = row.Held
		if row.ContextReportedAt.Unix() != 0 {
			item.ContextReportedAt = row.ContextReportedAt
		}
		progress = append(progress, item)
	}
	return progress, nil
}

// StudyWordsInStudy reports which of the given words the learner has Study
// progress in, without reading the language's other words. An Idiom has no
// word identity here, so it is not asked for.
func (s *PostgresStore) StudyWordsInStudy(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	language = canonicalization.NormalizeLanguage(language)
	lemmas := make([]string, 0, len(identities))
	uposes := make([]string, 0, len(identities))
	discriminators := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		lemmas = append(lemmas, identity.CanonicalLemma)
		uposes = append(uposes, string(identity.UPOS))
		discriminators = append(discriminators, identity.LexicalDiscriminator)
	}
	inStudy := make(map[domain.StudyItem]bool, len(lemmas))
	if len(lemmas) == 0 {
		return inStudy, nil
	}
	rows, err := s.queries().StudyWordsInStudy(ctx, sqlcgen.StudyWordsInStudyParams{
		Owner: owner, Language: language, Lemmas: lemmas, Uposes: uposes, Discriminators: discriminators,
	})
	if err != nil {
		return nil, fmt.Errorf("list study words in study: %w", err)
	}
	for _, row := range rows {
		inStudy[domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)] = true
	}
	return inStudy, nil
}

// StudyPlanningTarget is one learner and Study language with progress. The
// Study-day rollover plans each one.
type StudyPlanningTarget struct {
	Owner, Language string
}

// ListStudyPlanningTargets returns every learner and Study language with
// progress, whatever its Study status, so the Study-day rollover can plan each
// one without Today being opened.
func (s *PostgresStore) ListStudyPlanningTargets(ctx context.Context) ([]StudyPlanningTarget, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyPlanningTargets(ctx)
	if err != nil {
		return nil, fmt.Errorf("list study planning targets: %w", err)
	}
	targets := make([]StudyPlanningTarget, 0, len(rows))
	for _, row := range rows {
		targets = append(targets, StudyPlanningTarget{Owner: row.OwnerID, Language: row.Language})
	}
	return targets, nil
}

// CountStudyReviewsDue counts the reviews still due on the Study day containing
// now, by the rule Today counts them (domain.StudyCountsToday).
func (s *PostgresStore) CountStudyReviewsDue(ctx context.Context, owner, language string, now time.Time) (int, error) {
	due, err := s.CountStudyReviewsDueByLanguage(ctx, owner, now)
	if err != nil {
		return 0, err
	}
	return due[canonicalization.NormalizeLanguage(language)], nil
}

// CountStudyReviewsDueByLanguage counts, in one read, the reviews still due on
// the Study day containing now for every language with some. A language with
// none is absent.
func (s *PostgresStore) CountStudyReviewsDueByLanguage(ctx context.Context, owner string, now time.Time) (map[string]int, error) {
	rows, err := sqlcgen.New(s.pool).CountStudyReviewsDueByLanguage(ctx, sqlcgen.CountStudyReviewsDueByLanguageParams{
		Owner: owner, DayStart: domain.StudyDayStart(now), NextDayStart: domain.NextStudyDayStart(now),
	})
	if err != nil {
		return nil, fmt.Errorf("count study reviews due by language: %w", err)
	}
	due := make(map[string]int, len(rows))
	for _, row := range rows {
		due[row.Language] = int(row.Due)
	}
	return due, nil
}

// StudyBatchLedger reports the New-word batches taken and declined on a Study
// day. A day with none is the zero ledger.
func (s *PostgresStore) StudyBatchLedger(ctx context.Context, owner, language, studyDay string) (domain.StudyBatchLedger, error) {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return domain.StudyBatchLedger{}, err
	}
	row, err := sqlcgen.New(s.pool).GetStudyBatchLedger(ctx, sqlcgen.GetStudyBatchLedgerParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language), StudyDay: day})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyBatchLedger{StudyDay: studyDay}, nil
	}
	if err != nil {
		return domain.StudyBatchLedger{}, fmt.Errorf("get study batch ledger: %w", err)
	}
	return domain.StudyBatchLedger{StudyDay: studyDay, Offered: row.BatchesOffered, Taken: row.BatchesTaken, Declined: row.BatchesDeclined}, nil
}

// RecordStudyBatchOffer records that Today has offered this many batches on the
// Study day. The count only grows.
func (s *PostgresStore) RecordStudyBatchOffer(ctx context.Context, owner, language, studyDay string, offered int) error {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	if err := sqlcgen.New(s.pool).RecordStudyBatchOffer(ctx, sqlcgen.RecordStudyBatchOfferParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language), StudyDay: day, Offered: offered}); err != nil {
		return fmt.Errorf("record study batch offer: %w", err)
	}
	return nil
}

// TakeStudyBatch takes one New-word batch on the Study day: it records the
// batch in the day's ledger and introduces each word from its ready Study
// material, with the material's Gloss as the learned meaning, due now. It
// returns the words introduced. A word already in study, or whose material is
// no longer ready, is skipped; so is a word the learner answered Already known
// on a Primer card after the batch was chosen, which is Pre-screened and never
// reaches a New-word batch (ADR 0190 §5). A batch that introduces nothing is
// taken by nobody and returns ErrNotFound. domain.ErrStudyBatchLimit means the
// day's batches are all answered.
func (s *PostgresStore) TakeStudyBatch(ctx context.Context, owner, language, studyDay string, now time.Time, batchLimit int, words []domain.StudyBatchItem) ([]domain.StudyProgress, error) {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return nil, err
	}
	language = canonicalization.NormalizeLanguage(language)
	var introduced []domain.StudyProgress
	err = withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if _, err := q.TakeStudyBatchSlot(ctx, sqlcgen.TakeStudyBatchSlotParams{Owner: owner, Language: language, StudyDay: day, BatchLimit: batchLimit}); err != nil {
			return mapBatchSlotError(err)
		}
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		kept, err := txStore.studyBatchWithoutPreScreened(ctx, owner, language, words)
		if err != nil {
			return err
		}
		introduced, err = introduceStudyWords(ctx, q, owner, language, now, kept)
		if err != nil {
			return err
		}
		if len(introduced) == 0 {
			return ErrNotFound
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return introduced, nil
}

// studyBatchWithoutPreScreened drops the batch's new words that are Pre-screened
// now, rechecked inside the taking transaction: a word answered Already known
// after the batch was chosen never reaches a New-word batch (ADR 0190 §5).
func (s *PostgresStore) studyBatchWithoutPreScreened(ctx context.Context, owner, language string, words []domain.StudyBatchItem) ([]domain.StudyBatchItem, error) {
	identities := make([]domain.StudyItem, 0, len(words))
	for _, word := range words {
		if word.ProgressID == "" {
			identities = append(identities, word.StudyItem)
		}
	}
	preScreened, err := s.studyPreScreenedAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	kept := words[:0:0]
	for _, word := range words {
		if preScreened[word.StudyItem] {
			continue
		}
		kept = append(kept, word)
	}
	return kept, nil
}

// mapBatchSlotError turns the ledger's refusal, an upsert that returns no row,
// into domain.ErrStudyBatchLimit.
func mapBatchSlotError(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrStudyBatchLimit
	}
	return fmt.Errorf("study batch ledger: %w", err)
}

func introduceStudyWords(ctx context.Context, q *sqlcgen.Queries, owner, language string, now time.Time, words []domain.StudyBatchItem) ([]domain.StudyProgress, error) {
	var introduced []domain.StudyProgress
	for _, word := range words {
		introducedWord, err := introduceStudyWord(ctx, q, owner, language, now, word)
		if err != nil {
			return nil, err
		}
		introduced = append(introduced, introducedWord...)
	}
	return introduced, nil
}

// introduceStudyWord introduces one word from its ready material, or takes a
// carried-over word again. It returns nothing when the word cannot be introduced,
// which a batch passes over.
func introduceStudyWord(ctx context.Context, q *sqlcgen.Queries, owner, language string, now time.Time, word domain.StudyBatchItem) ([]domain.StudyProgress, error) {
	if word.ProgressID != "" {
		return takeCarriedStudyWord(ctx, q, owner, language, now, word.ProgressID)
	}
	if !validUUID(word.MaterialID) {
		return nil, nil
	}
	row, err := q.IntroduceStudyWord(ctx, sqlcgen.IntroduceStudyWordParams{Now: now.UTC(), Owner: owner, Material: word.MaterialID, Language: language})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("introduce study word: %w", err)
	}
	return []domain.StudyProgress{studyProgressFromRow(row)}, nil
}

// IntroduceStudyWord introduces one word from its ready Study material, new and
// due now, without taking a batch slot: a Keep going introduction. A
// carried-over word is taken again rather than introduced. A word whose
// material is no longer ready, or that is already in study, held or discarded,
// is ErrNotFound.
func (s *PostgresStore) IntroduceStudyWord(ctx context.Context, owner, language string, now time.Time, word domain.StudyBatchItem) (domain.StudyProgress, error) {
	language = canonicalization.NormalizeLanguage(language)
	introduced, err := introduceStudyWord(ctx, sqlcgen.New(s.pool), owner, language, now, word)
	if err != nil {
		return domain.StudyProgress{}, err
	}
	if len(introduced) == 0 {
		return domain.StudyProgress{}, ErrNotFound
	}
	return introduced[0], nil
}

// takeCarriedStudyWord takes a word of an earlier Study day's batch again in
// today's. A word no longer waiting is skipped.
func takeCarriedStudyWord(ctx context.Context, q *sqlcgen.Queries, owner, language string, now time.Time, progressID string) ([]domain.StudyProgress, error) {
	if !validUUID(progressID) {
		return nil, nil
	}
	row, err := q.TakeCarriedStudyWord(ctx, sqlcgen.TakeCarriedStudyWordParams{Now: now.UTC(), Owner: owner, ID: progressID, Language: language, DayStart: domain.StudyDayStart(now).UTC()})
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("take carried study word: %w", err)
	}
	return []domain.StudyProgress{studyProgressFromRow(row)}, nil
}

// DeclineStudyBatch declines one New-word batch on the Study day. It
// introduces no word. domain.ErrStudyBatchLimit means the day's batches are
// all answered.
func (s *PostgresStore) DeclineStudyBatch(ctx context.Context, owner, language, studyDay string, batchLimit int) error {
	day, err := studyDayDate(studyDay)
	if err != nil {
		return err
	}
	if _, err = sqlcgen.New(s.pool).DeclineStudyBatchSlot(ctx, sqlcgen.DeclineStudyBatchSlotParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language), StudyDay: day, BatchLimit: batchLimit}); err != nil {
		return mapBatchSlotError(err)
	}
	return nil
}

// NextStudyCard returns the word to show next, with the Study material it is
// reviewed in. What is due is decided by the domain (Today's due set and the
// same-day repeats), so both adapters agree. ErrNotFound means nothing is due
// at now.
func (s *PostgresStore) NextStudyCard(ctx context.Context, owner, language string, now time.Time) (domain.StudyCard, error) {
	all, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return domain.StudyCard{}, err
	}
	return s.NextStudyCardAmong(ctx, owner, language, all, now)
}

// NextStudyCardAmong is NextStudyCard choosing only among the given words, so
// Today can leave out a word it does not show (a not-yet-introduced one below
// the Study frequency floor, ADR 0160 decision 2) without hiding a later due
// word. What is due is decided by the domain.
func (s *PostgresStore) NextStudyCardAmong(ctx context.Context, owner, language string, all []domain.StudyProgress, now time.Time) (domain.StudyCard, error) {
	progress, ok := domain.NextStudyReview(all, now)
	if !ok {
		return domain.StudyCard{}, ErrNotFound
	}
	material, err := s.GetStudyMaterial(ctx, owner, progress.MaterialID)
	if err != nil {
		return domain.StudyCard{}, err
	}
	card := domain.StudyCard{Progress: progress, Material: material}
	if domain.StudyReviewRotates(progress) {
		reviewContext, ready, err := s.NextStudyReviewContext(ctx, owner, progress, language)
		if err != nil {
			return domain.StudyCard{}, err
		}
		if ready {
			card.Context = &reviewContext
		}
	}
	return card, nil
}

// RecordStudyGrade stores one graded review: the review-log row with the state
// before and after, the word's new scheduling state and, for an answer on the
// day's daily plan, the entry's completion and the plan's answer count in the
// same transaction (ADR 0193 §5). The word is locked first, so a card graded
// twice is graded once: the second grade returns domain.ErrStudyStale. Plan
// mutations lock the word's progress row first where one exists, then the plan
// row, so they serialize on the plan without deadlocking an action that holds
// both. ErrNotFound means the word is not the learner's.
func (s *PostgresStore) RecordStudyGrade(ctx context.Context, owner string, record domain.StudyGradeRecord) error {
	if !validUUID(record.ProgressID) {
		return ErrNotFound
	}
	day, err := studyDayDate(record.StudyDay)
	if err != nil {
		return err
	}
	if _, ok := domain.ParseStudyGrade(string(record.Grade)); !ok {
		return fmt.Errorf("record study grade: unknown grade %q", record.Grade)
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study progress: %w", err)
		}
		before := studyProgressFromRow(row)
		if err := refuseStaleStudyGrade(ctx, q, owner, before, record.ExpectedReps); err != nil {
			return err
		}
		if err := appendStudyReview(ctx, q, owner, before, record, day); err != nil {
			return err
		}
		return applyStudyGradeTx(ctx, q, owner, before, record, day)
	})
}

func applyStudyGradeTx(ctx context.Context, q *sqlcgen.Queries, owner string, before domain.StudyProgress, record domain.StudyGradeRecord, day pgtype.Date) error {
	after := record.After
	if err := q.UpdateStudyProgressMemory(ctx, sqlcgen.UpdateStudyProgressMemoryParams{
		State: string(after.State), Due: after.Due.UTC(), Stability: after.Stability, Difficulty: after.Difficulty,
		ScheduledDays: after.ScheduledDays, Reps: after.Reps, Lapses: after.Lapses, RemainingSteps: after.RemainingSteps,
		LastReview: pgtype.Timestamptz{Time: after.LastReview.UTC(), Valid: !after.LastReview.IsZero()},
		Owner:      owner, ID: record.ProgressID,
	}); err != nil {
		return fmt.Errorf("update study progress: %w", err)
	}
	afterWord := before
	afterWord.Memory = after
	if domain.IsStudyMature(before) && !domain.IsStudyMature(afterWord) {
		if err := removeIneligibleStudyDayPlanProductionItemsTx(ctx, q, owner, before.Language, record.StudyDay, before.StudyItem, record.ReviewedAt); err != nil {
			return err
		}
	}
	if record.PlanID != "" {
		return answerStudyDayPlanItemTx(ctx, q, owner, before, record, day)
	}
	return nil
}

// RecordStudyAlreadyKnown stores an Already-known answer on an introduction: the
// event, which is never a grade and so is not in the review log, and the word's
// new scheduling state. The word is locked first, so an introduction answered
// twice is answered once: the second answer returns domain.ErrStudyStale, as
// does an answer to a card that is no longer an introduction. ErrNotFound means
// the word is not the learner's.
func (s *PostgresStore) RecordStudyAlreadyKnown(ctx context.Context, owner string, record domain.StudyAlreadyKnownRecord) error {
	if !validUUID(record.ProgressID) {
		return ErrNotFound
	}
	day, err := studyDayDate(record.StudyDay)
	if err != nil {
		return err
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study progress: %w", err)
		}
		before := studyProgressFromRow(row)
		if err := refuseStaleStudyGrade(ctx, q, owner, before, record.ExpectedReps); err != nil {
			return err
		}
		if !domain.StudyAlreadyKnownOffered(before) {
			return domain.ErrStudyStale
		}
		if err := q.InsertStudyAlreadyKnownEvent(ctx, sqlcgen.InsertStudyAlreadyKnownEventParams{
			Source: string(domain.StudyAlreadyKnownIntroduction), AnsweredAt: record.AnsweredAt.UTC(), StudyDay: day, Owner: owner, Progress: record.ProgressID,
		}); err != nil {
			return fmt.Errorf("insert study already-known event: %w", err)
		}
		after := record.After
		if err := q.UpdateStudyProgressMemory(ctx, sqlcgen.UpdateStudyProgressMemoryParams{
			State: string(after.State), Due: after.Due.UTC(), Stability: after.Stability, Difficulty: after.Difficulty,
			ScheduledDays: after.ScheduledDays, Reps: after.Reps, Lapses: after.Lapses, RemainingSteps: after.RemainingSteps,
			LastReview: pgtype.Timestamptz{Time: after.LastReview.UTC(), Valid: !after.LastReview.IsZero()},
			Owner:      owner, ID: record.ProgressID,
		}); err != nil {
			return fmt.Errorf("update study progress: %w", err)
		}
		return nil
	})
}

// ListStudyAlreadyKnownEvents returns the learner's Already-known events of a
// study language, oldest first.
func (s *PostgresStore) ListStudyAlreadyKnownEvents(ctx context.Context, owner, language string) ([]domain.StudyAlreadyKnownEvent, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyAlreadyKnownEvents(ctx, sqlcgen.ListStudyAlreadyKnownEventsParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study already-known events: %w", err)
	}
	events := make([]domain.StudyAlreadyKnownEvent, 0, len(rows))
	for _, row := range rows {
		event := domain.StudyAlreadyKnownEvent{
			ID: row.ID, OwnerID: row.OwnerID,
			ProgressID: uuidString(row.ProgressID), MaterialID: uuidString(row.MaterialID),
			Source: domain.StudyAlreadyKnownSource(row.Source), AnsweredAt: row.AnsweredAt, StudyDay: row.StudyDay.Time.Format(time.DateOnly),
		}
		event.ItemKind, event.Language, event.CanonicalLemma, event.UPOS, event.LexicalDiscriminator = studyItemKind(row.ItemKind), row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator
		events = append(events, event)
	}
	return events, nil
}

// refuseStaleStudyGrade rejects a grade of a card already graded, of a
// withdrawn word, or of a word an open Wrong-word report holds: a report made
// as the card was answered wins.
func refuseStaleStudyGrade(ctx context.Context, q *sqlcgen.Queries, owner string, word domain.StudyProgress, expectedReps int64) error {
	if word.Withdrawn || word.Memory.Reps != expectedReps {
		return domain.ErrStudyStale
	}
	// A word whose material was replaced by an Unsuitable-context report has no
	// card to grade; a grade that was already in flight is stale.
	superseded, err := q.StudyMaterialIsSuperseded(ctx, sqlcgen.StudyMaterialIsSupersededParams{Owner: owner, ID: word.ID})
	if err != nil {
		return fmt.Errorf("check study material: %w", err)
	}
	if superseded {
		return domain.ErrStudyStale
	}
	held, err := q.IsStudyItemHeld(ctx, sqlcgen.IsStudyItemHeldParams{
		Owner: owner, ItemKind: word.ItemKind.String(), Language: word.Language, CanonicalLemma: word.CanonicalLemma, Upos: string(word.UPOS), LexicalDiscriminator: word.LexicalDiscriminator,
	})
	if err != nil {
		return fmt.Errorf("check study hold: %w", err)
	}
	if held {
		return domain.ErrStudyStale
	}
	return nil
}

func appendStudyReview(ctx context.Context, q *sqlcgen.Queries, owner string, before domain.StudyProgress, record domain.StudyGradeRecord, day pgtype.Date) error {
	encodedBefore, err := json.Marshal(before.Memory)
	if err != nil {
		return fmt.Errorf("encode study state: %w", err)
	}
	encodedAfter, err := json.Marshal(record.After)
	if err != nil {
		return fmt.Errorf("encode study state: %w", err)
	}
	kind := record.ContextKind
	if kind == "" {
		kind = domain.ReviewContextIntroducing
	}
	if kind != domain.ReviewContextIntroducing && kind != domain.ReviewContextReview {
		return fmt.Errorf("record study grade: unknown context kind %q", kind)
	}
	if (kind == domain.ReviewContextReview) != (record.ReviewContextID != "") {
		return fmt.Errorf("record study grade: context kind %q does not match review context %q", kind, record.ReviewContextID)
	}
	rows, err := q.AppendStudyReviewLog(ctx, sqlcgen.AppendStudyReviewLogParams{
		Owner: owner, Progress: record.ProgressID, Material: before.MaterialID, Grade: string(record.Grade),
		ReviewedAt: record.ReviewedAt.UTC(), StudyDay: day, StateBefore: encodedBefore, StateAfter: encodedAfter,
		ContextKind:   pgtype.Text{String: string(kind), Valid: true},
		ReviewContext: nullableUUIDArg(record.ReviewContextID),
	})
	if err != nil {
		return fmt.Errorf("append study review log: %w", err)
	}
	if rows == 0 {
		// The Review context was used since the card was shown, or is not the
		// word's: the card is stale.
		return domain.ErrStudyStale
	}
	return nil
}

// ListStudyReviewLog returns a word's review log, oldest first.
func (s *PostgresStore) ListStudyReviewLog(ctx context.Context, owner, progressID string) ([]domain.StudyReviewLog, error) {
	if !validUUID(progressID) {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListStudyReviewLog(ctx, sqlcgen.ListStudyReviewLogParams{Owner: owner, Progress: progressID})
	if err != nil {
		return nil, fmt.Errorf("list study review log: %w", err)
	}
	logs := make([]domain.StudyReviewLog, 0, len(rows))
	for _, row := range rows {
		entry := domain.StudyReviewLog{
			ID: row.ID, OwnerID: row.OwnerID, ProgressID: row.ProgressID, MaterialID: row.MaterialID,
			Grade: domain.StudyGrade(row.Grade), ReviewedAt: row.ReviewedAt, StudyDay: row.StudyDay.Time.Format(time.DateOnly),
			ContextKind: domain.ReviewContextKind(pgText(row.ContextKind)), ReviewContextID: uuidString(row.ReviewContextID),
		}
		if err := json.Unmarshal(row.StateBefore, &entry.Before); err != nil {
			return nil, fmt.Errorf("decode study state: %w", err)
		}
		if err := json.Unmarshal(row.StateAfter, &entry.After); err != nil {
			return nil, fmt.Errorf("decode study state: %w", err)
		}
		logs = append(logs, entry)
	}
	return logs, nil
}

func studyDayDate(studyDay string) (pgtype.Date, error) {
	parsed, err := time.Parse(time.DateOnly, studyDay)
	if err != nil {
		return pgtype.Date{}, fmt.Errorf("study day %q: %w", studyDay, err)
	}
	return pgtype.Date{Time: parsed, Valid: true}, nil
}

func studyProgressFromRow(row sqlcgen.StudyProgress) domain.StudyProgress {
	memory := domain.StudyMemory{
		State: domain.StudyCardState(row.State), Due: row.Due, Stability: row.Stability, Difficulty: row.Difficulty,
		ScheduledDays: row.ScheduledDays, Reps: row.Reps, Lapses: row.Lapses, RemainingSteps: row.RemainingSteps,
	}
	if row.LastReview.Valid {
		memory.LastReview = row.LastReview.Time
	}
	var corrected, meaningRefreshed time.Time
	if row.CorrectedAt.Valid {
		corrected = row.CorrectedAt.Time
	}
	if row.MeaningRefreshedAt.Valid {
		meaningRefreshed = row.MeaningRefreshedAt.Time
	}
	return domain.StudyProgress{
		CorrectedAt: corrected, MeaningRefreshedAt: meaningRefreshed,
		ID: row.ID, OwnerID: row.OwnerID,
		ItemKind: studyItemKind(row.ItemKind), Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), LexicalDiscriminator: row.LexicalDiscriminator,
		MaterialID: row.MaterialID, IntroducedAt: row.IntroducedAt, LearnedMeaning: row.LearnedMeaning,
		LearnedCitations: domain.StudyCitations{SenseIDs: row.LearnedSenseIds, EntryIDs: row.LearnedEntryIds, DictionaryPin: row.LearnedDictionaryPin},
		Memory:           memory, Withdrawn: row.WithdrawnAt.Valid, WithdrawnReason: row.WithdrawnReason.String, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
	}
}

// GetStudyProgress returns one word's Study progress, with whether it is held,
// ErrNotFound when the owner has none with that ID.
func (s *PostgresStore) GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error) {
	if !validUUID(id) {
		return domain.StudyProgress{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyProgress{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyProgress{}, fmt.Errorf("get study progress: %w", err)
	}
	item := studyProgressFromRow(row)
	// Held is read here so a material job queued before a discard or a
	// Wrong-word report prepares nothing for the item (ADR 0146 §5).
	held, err := sqlcgen.New(s.pool).IsStudyItemHeld(ctx, sqlcgen.IsStudyItemHeldParams{
		Owner: owner, ItemKind: item.ItemKind.String(), Language: item.Language, CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if err != nil {
		return domain.StudyProgress{}, fmt.Errorf("check study hold: %w", err)
	}
	item.Held = held
	return item, nil
}

// StudyCorpusChangedAt is when the Corpus of the study language last changed: a
// Book of the language created, or one of its analysis runs completed. The zero
// time means it never has.
func (s *PostgresStore) StudyCorpusChangedAt(ctx context.Context, owner, language string) (time.Time, error) {
	changed, err := sqlcgen.New(s.pool).GetStudyCorpusChangedAt(ctx, sqlcgen.GetStudyCorpusChangedAtParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return time.Time{}, fmt.Errorf("get study corpus changed at: %w", err)
	}
	return epochAsZero(changed), nil
}

// epochAsZero reads the Unix epoch a query returns for "never" as the zero time.
func epochAsZero(t time.Time) time.Time {
	if t.Unix() == 0 {
		return time.Time{}
	}
	return t
}
