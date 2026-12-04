package persistence

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/txcleanup"
)

// StartStudyBoost boosts a Book (ADR 0141): it records a Boost of up to
// domain.BoostSize of the Book's most frequent Study items that are not in
// study, held by a report or already on the Book's other active Boosts. Idioms
// are listed only when idiomIndexVersion names the language's Idiom index (the
// idiom switch is on) and the Book's Idiom counts are ready for it; otherwise
// the Boost lists words only. A refusal writes nothing: the domain.ErrBoost*
// error says why.
func (s *PostgresStore) StartStudyBoost(ctx context.Context, owner, bookID, idiomIndexVersion string, now time.Time) (boost domain.Boost, err error) {
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return domain.Boost{}, err
	}
	defer func() { err = errors.Join(err, txcleanup.Rollback(ctx, tx)) }()
	q := sqlcgen.New(tx)
	// The learner-state lock orders a Boost against a correction or an
	// exclusion, and the Book lock against its removal from Reading.
	if err := lockLemmaReviewLearnerState(ctx, tx, owner); err != nil {
		return domain.Boost{}, err
	}
	if err := lockBookForUpdate(ctx, q, owner, bookID); err != nil {
		return domain.Boost{}, err
	}
	facts, err := q.GetStudyBoostBookFacts(ctx, sqlcgen.GetStudyBoostBookFactsParams{Owner: owner, Book: bookID})
	if err != nil {
		return domain.Boost{}, fmt.Errorf("get Boost Book facts: %w", err)
	}
	language := canonicalization.NormalizeLanguage(facts.LanguageTag)
	switch {
	case !facts.InReading:
		return domain.Boost{}, domain.ErrBoostNotInReading
	case facts.LanguageState != "chosen" || language == "":
		return domain.Boost{}, domain.ErrBoostNoLanguage
	case !facts.Analysed:
		return domain.Boost{}, domain.ErrBoostNoAnalysis
	}
	candidates, err := boostCandidates(ctx, q, owner, bookID, language, idiomIndexVersion)
	if err != nil {
		return domain.Boost{}, err
	}
	unavailable, err := q.ListStudyBoostUnavailableItems(ctx, sqlcgen.ListStudyBoostUnavailableItemsParams{Owner: owner, Language: language, Book: bookID})
	if err != nil {
		return domain.Boost{}, fmt.Errorf("list items a Boost cannot list: %w", err)
	}
	skip := make(map[domain.StudyItem]bool, len(unavailable))
	for _, row := range unavailable {
		skip[studyItemOf(language, row.ItemKind, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)] = true
	}
	items := domain.SelectBoostItems(candidates, skip)
	if len(items) == 0 {
		return domain.Boost{}, domain.ErrBoostNothingLeft
	}
	created, err := q.InsertStudyBoost(ctx, sqlcgen.InsertStudyBoostParams{Owner: owner, Language: language, Book: bookID, CreatedAt: now})
	if err != nil {
		return domain.Boost{}, fmt.Errorf("insert Boost: %w", err)
	}
	for rank, item := range items {
		if err := q.InsertStudyBoostItem(ctx, sqlcgen.InsertStudyBoostItemParams{
			Owner: owner, Boost: created.ID, Rank: rank + 1, ItemKind: item.ItemKind.String(), Language: language,
			CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS, LexicalDiscriminator: item.LexicalDiscriminator,
		}); err != nil {
			return domain.Boost{}, fmt.Errorf("insert Boost item: %w", err)
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return domain.Boost{}, err
	}
	return domain.Boost{ID: created.ID, OwnerID: owner, Language: language, BookID: bookID, CreatedAt: created.CreatedAt, Items: items}, nil
}

// boostCandidates are the Book's effective words and, when the Idiom index is
// named, its Idioms whose counts are ready, with their occurrences in the Book.
func boostCandidates(ctx context.Context, q *sqlcgen.Queries, owner, bookID, language, idiomIndexVersion string) ([]domain.BoostCandidate, error) {
	words, err := q.ListStudyBoostWordCounts(ctx, sqlcgen.ListStudyBoostWordCountsParams{Owner: owner, Book: bookID, Language: language})
	if err != nil {
		return nil, fmt.Errorf("list Book word counts: %w", err)
	}
	candidates := make([]domain.BoostCandidate, 0, len(words))
	for _, row := range words {
		candidates = append(candidates, domain.BoostCandidate{StudyItem: domain.WordItem(language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator), Occurrences: row.Occurrences})
	}
	if idiomIndexVersion == "" {
		return candidates, nil
	}
	idioms, err := q.ListStudyBoostIdiomCounts(ctx, sqlcgen.ListStudyBoostIdiomCountsParams{
		Owner: owner, Book: bookID, Language: language, BuilderVersion: IdiomCountBuilderVersion, IndexVersion: idiomIndexVersion,
	})
	if err != nil {
		return nil, fmt.Errorf("list Book Idiom counts: %w", err)
	}
	for _, row := range idioms {
		candidates = append(candidates, domain.BoostCandidate{StudyItem: domain.IdiomItem(language, row.Headword), Occurrences: row.Occurrences})
	}
	return candidates, nil
}

// studyItemOf is the Study item a stored kind and key name.
func studyItemOf(language, kind, lemma, upos, discriminator string) domain.StudyItem {
	if parsed, _ := domain.ParseStudyItemKind(kind); parsed == domain.StudyItemIdiom {
		return domain.IdiomItem(language, lemma)
	}
	return domain.WordItem(language, lemma, upos, discriminator)
}

// ListStudyBoostsForBook returns the Book's active Boosts, most recent first,
// each with how many of its items are done. A complete Boost is not listed.
func (s *PostgresStore) ListStudyBoostsForBook(ctx context.Context, owner, bookID string, idiomsActive func(string) bool) ([]domain.BoostProgress, error) {
	if !validUUID(bookID) {
		return nil, nil
	}
	statuses, err := s.listStudyBoostStatuses(ctx, sqlcgen.ListStudyBoostItemStatusesParams{Owner: owner, Book: uuidArg(bookID)})
	if err != nil {
		return nil, err
	}
	boosts := domain.ActiveBoostProgress(domain.WithIdiomSwitch(statuses, idiomsActive))
	for i := range boosts {
		boosts[i].BookTitle = ""
	}
	return boosts, nil
}

// GetStudyBoostBook is the Book of the most recent active Boost that lists the
// item, the Book its material is introduced in; "" when no active Boost lists
// it.
func (s *PostgresStore) GetStudyBoostBook(ctx context.Context, owner string, item domain.StudyItem) (string, error) {
	bookID, err := sqlcgen.New(s.pool).GetStudyBoostBook(ctx, sqlcgen.GetStudyBoostBookParams{
		Owner: owner, Language: item.Language, ItemKind: item.ItemKind.String(),
		CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS, LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("get Boost Book: %w", err)
	}
	return bookID, nil
}

// ListStudyBoosts returns the language's active Boosts, most recent first, each
// with its Book's title and how many of its items are done. A complete Boost is
// not listed.
func (s *PostgresStore) ListStudyBoosts(ctx context.Context, owner, language string, idiomsActive func(string) bool) ([]domain.BoostProgress, error) {
	statuses, err := s.listStudyBoostStatuses(ctx, sqlcgen.ListStudyBoostItemStatusesParams{Owner: owner, Language: pgtype.Text{String: language, Valid: true}})
	if err != nil {
		return nil, err
	}
	return domain.ActiveBoostProgress(domain.WithIdiomSwitch(statuses, idiomsActive)), nil
}

// EndStudyBoost ends the language's active Boost as removed (ADR 0141 §4). Its
// words already in study stay there; the rest return to the usual order. A Boost
// that is not active, of another language or of another learner, or whose ID is
// not an ID, is domain.ErrNotFound.
func (s *PostgresStore) EndStudyBoost(ctx context.Context, owner, language, boostID string, now time.Time) error {
	if !validUUID(boostID) {
		return domain.ErrNotFound
	}
	ended, err := sqlcgen.New(s.pool).EndStudyBoost(ctx, sqlcgen.EndStudyBoostParams{Owner: owner, Boost: boostID, Language: language, EndedAt: pgTimeArgPtr(&now), EndReason: string(domain.BoostEndRemoved)})
	if err != nil {
		return fmt.Errorf("end Boost: %w", err)
	}
	if ended == 0 {
		return domain.ErrNotFound
	}
	return nil
}

// StudyBoostItems lists the items on the language's active Boosts, done ones
// included, in Boost order. A card introduced from a Boost shows no New-word
// reason even once the item is in study and no longer remaining.
func (s *PostgresStore) StudyBoostItems(ctx context.Context, owner, language string) ([]domain.StudyItem, error) {
	statuses, err := s.listStudyBoostStatuses(ctx, sqlcgen.ListStudyBoostItemStatusesParams{Owner: owner, Language: pgtype.Text{String: language, Valid: true}})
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

// listActiveStudyBoosts returns the language's Boosts as the stream takes them,
// the most recent first, each as its remaining items in rank order. A complete
// Boost contributes nothing.
func (s *PostgresStore) listActiveStudyBoosts(ctx context.Context, owner, language string) ([][]domain.StudyItem, error) {
	statuses, err := s.listStudyBoostStatuses(ctx, sqlcgen.ListStudyBoostItemStatusesParams{Owner: owner, Language: pgtype.Text{String: language, Valid: true}})
	if err != nil {
		return nil, err
	}
	return domain.RemainingBoostItems(statuses), nil
}

// listStudyBoostStatuses reads the items of the learner's active Boosts, the
// most recent Boost first, with what decides whether each is done. It is the one
// read every Boost list and the stream derive completion from.
func (s *PostgresStore) listStudyBoostStatuses(ctx context.Context, params sqlcgen.ListStudyBoostItemStatusesParams) ([]domain.BoostStatus, error) {
	params.IdiomBuilderVersion = IdiomCountBuilderVersion
	rows, err := sqlcgen.New(s.pool).ListStudyBoostItemStatuses(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list Boost items: %w", err)
	}
	var boosts []domain.BoostStatus
	for _, row := range rows {
		if len(boosts) == 0 || boosts[len(boosts)-1].ID != row.BoostID {
			boosts = append(boosts, domain.BoostStatus{ID: row.BoostID, Language: row.Language, BookID: row.BookID, BookTitle: row.BookTitle, CreatedAt: row.CreatedAt})
		}
		boost := &boosts[len(boosts)-1]
		boost.Items = append(boost.Items, domain.BoostItemStatus{
			StudyItem: studyItemOf(row.Language, row.ItemKind, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator),
			InStudy:   row.InStudy, Dropped: row.Dropped, Unpreparable: row.Unpreparable, Held: row.Held, Discarded: row.Discarded,
		})
	}
	return boosts, nil
}
