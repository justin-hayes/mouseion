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
	rows, err := s.queries().ListStudyProgress(ctx, sqlcgen.ListStudyProgressParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language), ID: ""})
	if err != nil {
		return nil, fmt.Errorf("list study progress: %w", err)
	}
	progress := make([]domain.StudyProgress, 0, len(rows))
	for _, row := range rows {
		progress = append(progress, studyProgressFromListRow(row))
	}
	return progress, nil
}

// studyProgressFromListRow maps one ListStudyProgress row, with both hold flags
// read together in that statement.
func studyProgressFromListRow(row sqlcgen.ListStudyProgressRow) domain.StudyProgress {
	item := studyProgressFromRow(row.StudyProgress)
	item.Reintroducing = row.Reintroducing
	item.AwaitingFirstMaterial = row.AwaitingFirstMaterial
	item.Held = row.Held
	item.RecognitionOnlyHold = row.RecognitionOnlyHold
	if row.ContextReportedAt.Unix() != 0 {
		item.ContextReportedAt = row.ContextReportedAt
	}
	return item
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

// StudyPlanningTarget is one learner and Study language with a Book or progress.
// The Study-day rollover plans each one.
type StudyPlanningTarget struct {
	Owner, Language string
}

// ListStudyPlanningTargets returns every learner and Study language with a Book
// or Study progress, whatever its Study status, so the Study-day rollover can
// plan each one without Today being opened.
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
		if err := lockStudyActionScopeForProgressTx(ctx, q, owner, record.ProgressID); err != nil {
			return err
		}
		row, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: record.ProgressID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("lock study progress: %w", err)
		}
		before := studyProgressFromRow(row)
		if err := refuseStaleStudyGrade(ctx, q, owner, before, record.ExpectedReps, record.MaterialID); err != nil {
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
		return answerStudyDayPlanItemTx(ctx, q, owner, before, studyPlanAnswer{
			PlanID: record.PlanID, PlanItemID: record.PlanItemID, Kind: record.PlanItemKind,
			StudyDay: record.StudyDay, AnsweredAt: record.ReviewedAt,
			Complete: record.Grade == domain.StudyGradeGotIt,
		}, day)
	}
	return nil
}

// refuseStaleStudyGrade rejects a grade of a card already graded, of a
// withdrawn word, of a card whose material is unknown or belongs to another
// word, or of a word an open Wrong-word report holds: a report made as the card
// was answered wins. A material naming the same word is accepted only when a
// refresh moved the word onto another one; one replaced by a report or
// correction is stale.
func refuseStaleStudyGrade(ctx context.Context, q *sqlcgen.Queries, owner string, word domain.StudyProgress, expectedReps int64, materialID string) error {
	if domain.StudyCardStale(word, expectedReps, "", domain.StudyCardMaterialExact, false, false) {
		return domain.ErrStudyStale
	}
	sameWord, replaced, err := studyMaterialFacts(ctx, q, owner, word, materialID)
	if err != nil {
		return err
	}
	if domain.StudyCardStale(word, expectedReps, materialID, domain.StudyCardMaterialSameWordAfterRefresh, sameWord, replaced) {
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

// refuseStaleStudyAnswerMaterial rejects materialID when its shown material is
// unknown, belongs to another word, or was replaced by a report or correction
// rather than a refresh; a word whose current material was replaced has no
// card to grade either. A material naming the same word after a real refresh is
// accepted. Grades, Discard and Mark as known share this material rule.
func refuseStaleStudyAnswerMaterial(ctx context.Context, q *sqlcgen.Queries, owner string, word domain.StudyProgress, materialID string) error {
	sameWord, replaced, err := studyMaterialFacts(ctx, q, owner, word, materialID)
	if err != nil {
		return err
	}
	if domain.StudyMaterialStale(word, materialID, domain.StudyCardMaterialSameWordAfterRefresh, sameWord, replaced) {
		return domain.ErrStudyStale
	}
	return nil
}

// studyMaterialFacts reads the two facts callers supply to the shared material
// rule: whether the shown material names the same word, read only when it can
// count, and whether the word's current material was replaced by a report or
// correction.
func studyMaterialFacts(ctx context.Context, q *sqlcgen.Queries, owner string, word domain.StudyProgress, materialID string) (sameWord, replaced bool, err error) {
	if materialID != "" && materialID != word.MaterialID && !word.Corrected() {
		sameWord, err = studyMaterialNamesWord(ctx, q, owner, word, materialID)
		if err != nil {
			return false, false, err
		}
	}
	if domain.StudyMaterialStale(word, materialID, domain.StudyCardMaterialSameWordAfterRefresh, sameWord, false) {
		return sameWord, false, nil
	}
	replaced, err = q.StudyMaterialIsSuperseded(ctx, sqlcgen.StudyMaterialIsSupersededParams{Owner: owner, ID: word.ID})
	if err != nil {
		return false, false, fmt.Errorf("check study material: %w", err)
	}
	return sameWord, replaced, nil
}

// studyMaterialNamesWord reports whether the supplied material belongs to the
// learner and names the same word identity as the progress row: an answer
// counts for the card shown after a refresh moves the word onto another
// material of the same word. An unknown, foreign or another word's material
// reports false.
func studyMaterialNamesWord(ctx context.Context, q *sqlcgen.Queries, owner string, word domain.StudyProgress, materialID string) (bool, error) {
	if !validUUID(materialID) {
		return false, nil
	}
	row, err := q.GetStudyMaterial(ctx, sqlcgen.GetStudyMaterialParams{Owner: owner, ID: materialID})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("get study material: %w", err)
	}
	return row.ItemKind == word.ItemKind.String() && row.Language == word.Language &&
		row.CanonicalLemma == word.CanonicalLemma && row.Upos == string(word.UPOS) &&
		row.LexicalDiscriminator == word.LexicalDiscriminator, nil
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
	materialID := record.MaterialID
	if materialID == "" {
		materialID = before.MaterialID
	}
	rows, err := q.AppendStudyReviewLog(ctx, sqlcgen.AppendStudyReviewLogParams{
		Owner: owner, Progress: record.ProgressID, Material: materialID, Grade: string(record.Grade),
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

// GetStudyProgress returns one word's Study progress, with whether it is held
// and whether its hold is recognition-only, read together in one statement so
// the two flags agree (ADR 0207 §2). ErrNotFound when the owner has none with
// that ID.
func (s *PostgresStore) GetStudyProgress(ctx context.Context, owner, id string) (domain.StudyProgress, error) {
	if !validUUID(id) {
		return domain.StudyProgress{}, ErrNotFound
	}
	rows, err := sqlcgen.New(s.pool).ListStudyProgress(ctx, sqlcgen.ListStudyProgressParams{Owner: owner, ID: id})
	if err != nil {
		return domain.StudyProgress{}, fmt.Errorf("get study progress: %w", err)
	}
	if len(rows) == 0 {
		return domain.StudyProgress{}, ErrNotFound
	}
	return studyProgressFromListRow(rows[0]), nil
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
