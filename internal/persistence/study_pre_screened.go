package persistence

import (
	"context"
	"fmt"
	"sort"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// preScreenedOccurrenceReadBatch bounds how many Pre-screened words one
// Read-text occurrence read asks about. Priming may pre-screen a whole span, so
// the read is batched rather than one query per word.
const preScreenedOccurrenceReadBatch = 1000

// ListStudyPreScreenedWords reads every word a Primer card first answered
// Already known, with the facts planning decides entry on (ADR 0190 §5): Study
// progress, a cancelling resolved Lookup, and the word's occurrences in Read
// text. The rule itself is domain.StudyPreScreenedEnters. Nothing is seeded from
// the upcoming span: only what the learner has already read carries the claim.
func (s *PostgresStore) ListStudyPreScreenedWords(ctx context.Context, owner, language string) ([]domain.StudyPreScreenedWord, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	rows, err := s.queries().ListStudyPrimerAlreadyKnownWords(ctx, sqlcgen.ListStudyPrimerAlreadyKnownWordsParams{
		Owner: owner, Language: language,
	})
	if err != nil {
		return nil, fmt.Errorf("list Pre-screened words: %w", err)
	}
	identities := make([]domain.StudyItem, 0, len(rows))
	for _, row := range rows {
		identities = append(identities, domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator))
	}
	if len(identities) == 0 {
		return nil, nil
	}
	inStudy, err := s.StudyWordsInStudy(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	lookups, err := s.IdentityLookupCounts(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	occurrences, err := s.studyPreScreenedOccurrencesAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	words := make([]domain.StudyPreScreenedWord, 0, len(identities))
	for _, identity := range identities {
		words = append(words, domain.StudyPreScreenedWord{
			StudyItem:         identity,
			InStudy:           inStudy[identity],
			HasResolvedLookup: lookups[identity] > 0,
			Occurrences:       occurrences[identity],
		})
	}
	return words, nil
}

// studyPreScreenedOccurrencesAmong reads the asked-for words' occurrences in
// Read text, keyed by identity: each occurrence whose sentence the language's
// merged counting Read span pieces cover entirely, and whose effective identity
// is still vocabulary evidence (ADR 0159, ADR 0190 §5). A corrected token is
// read under its decision's lemma, and an excluded occurrence, a person entity
// and a speaker label contribute nothing, as the Encounter rule decides.
func (s *PostgresStore) studyPreScreenedOccurrencesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]domain.StudyOccurrenceRef, error) {
	occurrences := make(map[domain.StudyItem][]domain.StudyOccurrenceRef, len(identities))
	wanted, asked := preScreenedWanted(identities, language)
	if len(asked) == 0 {
		return occurrences, nil
	}
	pieceBooks, pieceUnits, pieceStarts, pieceEnds, err := s.studyReadTextPieces(ctx, owner, language)
	if err != nil || len(pieceBooks) == 0 {
		return occurrences, err
	}
	seen := make(map[domain.StudyItem]map[domain.StudyOccurrenceRef]bool, len(asked))
	for start := 0; start < len(asked); start += preScreenedOccurrenceReadBatch {
		end := min(start+preScreenedOccurrenceReadBatch, len(asked))
		if err := s.readPreScreenedOccurrenceBatch(ctx, owner, language, asked[start:end], wanted, occurrences, seen,
			sqlcgen.ListStudyPrimerReadTextOccurrencesParams{
				PieceBooks: pieceBooks, PieceUnits: pieceUnits, PieceStarts: pieceStarts, PieceEnds: pieceEnds,
			}); err != nil {
			return nil, err
		}
	}
	return occurrences, nil
}

// readPreScreenedOccurrenceBatch reads one batch's Read-text occurrences and
// adds the asked identities' distinct refs to occurrences.
func (s *PostgresStore) readPreScreenedOccurrenceBatch(ctx context.Context, owner, language string, asked []domain.StudyItem, wanted map[domain.StudyItem]bool, occurrences map[domain.StudyItem][]domain.StudyOccurrenceRef, seen map[domain.StudyItem]map[domain.StudyOccurrenceRef]bool, params sqlcgen.ListStudyPrimerReadTextOccurrencesParams) error {
	params.Owner, params.Language = owner, language
	for _, identity := range asked {
		params.Lemmas = append(params.Lemmas, identity.CanonicalLemma)
		params.Uposes = append(params.Uposes, string(identity.UPOS))
		params.Discriminators = append(params.Discriminators, identity.LexicalDiscriminator)
	}
	rows, err := s.queries().ListStudyPrimerReadTextOccurrences(ctx, params)
	if err != nil {
		return fmt.Errorf("list Pre-screened words' Read-text occurrences: %w", err)
	}
	for _, row := range rows {
		identity := domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)
		// A correction can return a token for a lemma this batch asked about
		// under another part of speech; only the asked identities count.
		if !wanted[identity] || !domain.OccurrenceEligible(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.Dependency) {
			continue
		}
		ref := domain.StudyOccurrenceRef{
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
		}
		if seen[identity] == nil {
			seen[identity] = make(map[domain.StudyOccurrenceRef]bool)
		}
		if seen[identity][ref] {
			continue
		}
		seen[identity][ref] = true
		occurrences[identity] = append(occurrences[identity], ref)
	}
	return nil
}

// preScreenedWanted normalizes and deduplicates the asked words for the language,
// returning the wanted set and the order to ask in.
func preScreenedWanted(identities []domain.StudyItem, language string) (map[domain.StudyItem]bool, []domain.StudyItem) {
	wanted := make(map[domain.StudyItem]bool, len(identities))
	asked := make([]domain.StudyItem, 0, len(identities))
	for _, identity := range identities {
		identity = normalizedStudyIdentity(identity)
		if identity.IsIdiom() || identity.Language != language || wanted[identity] {
			continue
		}
		wanted[identity] = true
		asked = append(asked, identity)
	}
	return wanted, asked
}

// RecordStudyPreScreenedEntrances stores the Pre-screened words that now enter
// study, in one transaction (ADR 0190 §5–§6). It rechecks every word against
// live state: the Primer answer is still Already known, there is no Study
// progress (withdrawn included), no resolved Lookup cancels the pre-screen, the
// word is not Discarded, and Read text still holds an occurrence. Each eligible
// word gets Screening's write shape: a superseded unpreparable placeholder,
// Mature progress at the shared first-review spread's due time, and an
// Already-known event with source priming. The write takes the same
// per-owner/language lock Screening's page write takes before reading the
// review load, so Screening and Priming cannot both claim the day's places. A
// word whose current ready material already quotes Read text keeps it, so the
// first review can show the read sentence.
func (s *PostgresStore) RecordStudyPreScreenedEntrances(ctx context.Context, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" || len(identities) == 0 {
		return nil, nil
	}
	var entrances []domain.StudyPreScreenedEntrance
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		var err error
		entrances, err = s.recordPreScreenedEntrancesTx(ctx, tx, owner, language, identities, now)
		return err
	})
	if err != nil {
		return nil, err
	}
	return entrances, nil
}

// recordPreScreenedEntrancesTx is RecordStudyPreScreenedEntrances inside its
// transaction.
func (s *PostgresStore) recordPreScreenedEntrancesTx(ctx context.Context, tx pgx.Tx, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyPreScreenedEntrance, error) {
	if err := lockScreeningFirstReviews(ctx, tx, owner, language); err != nil {
		return nil, err
	}
	q := sqlcgen.New(tx)
	txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
	eligible, err := txStore.preScreenedEligibleAmong(ctx, owner, language, identities)
	if err != nil || len(eligible) == 0 {
		return nil, err
	}
	material, err := listCurrentStudyMaterial(ctx, q, owner, language)
	if err != nil {
		return nil, err
	}
	current := make(map[domain.StudyItem]domain.StudyMaterial, len(material))
	for _, item := range material {
		current[item.StudyItem] = item
	}
	load, err := screeningReviewLoad(ctx, q, owner, language)
	if err != nil {
		return nil, err
	}
	due := domain.SpreadStudyScreeningFirstReviews(len(eligible), load, now)
	day := pgtype.Date{Time: domain.StudyDayStart(now), Valid: true}
	entrances := make([]domain.StudyPreScreenedEntrance, 0, len(eligible))
	for i, word := range eligible {
		entrance, err := writePreScreenedEntrance(ctx, q, owner, language, day, word, due[i], now, current[word.StudyItem])
		if err != nil {
			return nil, err
		}
		entrances = append(entrances, entrance)
	}
	return entrances, nil
}

// writePreScreenedEntrance stores one word's entry. A current material whose
// sentence the learner read is kept; any other is superseded so the
// first-material lane prepares one from Read text.
func writePreScreenedEntrance(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, word domain.StudyPreScreenedWord, due, now time.Time, existing domain.StudyMaterial) (domain.StudyPreScreenedEntrance, error) {
	kept := domain.StudyPreScreenedKeepsMaterial(existing, word.Occurrences)
	if !kept && existing.ID != "" {
		if _, err := q.SupersedeStudyMaterial(ctx, sqlcgen.SupersedeStudyMaterialParams{
			Owner: owner, ID: existing.ID,
		}); err != nil {
			return domain.StudyPreScreenedEntrance{}, fmt.Errorf("supersede a Pre-screened word's material: %w", err)
		}
	}
	if err := screeningWriteAlreadyKnown(ctx, q, owner, language, day, word.StudyItem, due, now, domain.StudyAlreadyKnownPriming); err != nil {
		return domain.StudyPreScreenedEntrance{}, err
	}
	return domain.StudyPreScreenedEntrance{StudyItem: word.StudyItem, MaterialKept: kept}, nil
}

// preScreenedEligibleAmong rechecks the given words inside the entry
// transaction. It reads the raw Primer answers, Study progress, resolved
// Lookups, discards and Read-text occurrences once each, then applies the one
// domain rule.
func (s *PostgresStore) preScreenedEligibleAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyPreScreenedWord, error) {
	_, asked := preScreenedWanted(identities, language)
	if len(asked) == 0 {
		return nil, nil
	}
	answers, err := s.studyPrimerAlreadyKnownAmong(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	inStudy, err := s.StudyWordsInStudy(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	lookups, err := s.IdentityLookupCounts(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	occurrences, err := s.studyPreScreenedOccurrencesAmong(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	discarded := make(map[domain.StudyItem]bool, len(discards))
	for _, discard := range discards {
		discarded[normalizedStudyIdentity(discard.StudyItem)] = true
	}
	eligible := make([]domain.StudyPreScreenedWord, 0, len(asked))
	for _, identity := range asked {
		word := domain.StudyPreScreenedWord{
			StudyItem:         identity,
			InStudy:           inStudy[identity],
			HasResolvedLookup: lookups[identity] > 0,
			Occurrences:       occurrences[identity],
		}
		if answers[identity] && !discarded[identity] && domain.StudyPreScreenedEnters(word) {
			eligible = append(eligible, word)
		}
	}
	sort.SliceStable(eligible, func(i, j int) bool {
		return domain.StudyItemBefore(eligible[i].StudyItem, eligible[j].StudyItem)
	})
	return eligible, nil
}

// studyPreScreenedAmong is the Pre-screened words among the given identities,
// read on the caller's store (inside its transaction for a batch write): the raw
// Primer answers, Study progress and resolved Lookups, with
// domain.StudyPreScreened the rule (ADR 0190 §5). Occurrences are not read: they
// decide entry, not whether a word is Pre-screened.
func (s *PostgresStore) studyPreScreenedAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem]bool, error) {
	_, asked := preScreenedWanted(identities, language)
	preScreened := make(map[domain.StudyItem]bool, len(asked))
	if len(asked) == 0 {
		return preScreened, nil
	}
	answers, err := s.studyPrimerAlreadyKnownAmong(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	inStudy, err := s.StudyWordsInStudy(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	lookups, err := s.IdentityLookupCounts(ctx, owner, language, asked)
	if err != nil {
		return nil, err
	}
	for _, identity := range asked {
		if domain.StudyPreScreened(domain.StudyPreScreenedFacts{
			AlreadyKnownAnswer: answers[identity],
			InStudy:            inStudy[identity],
			HasResolvedLookup:  lookups[identity] > 0,
		}) {
			preScreened[identity] = true
		}
	}
	return preScreened, nil
}

// screeningFirstReviewsLockSalt namespaces the per-owner/language advisory lock
// that serialises Screening's page write and a Pre-screened entry, so the two
// writers cannot both claim the same first-review places (ADR 0179 §7,
// ADR 0190 §6).
const screeningFirstReviewsLockSalt = 195

// lockScreeningFirstReviews takes the transaction-scoped lock both writers of
// the shared first-review spread take before reading its load. It releases with
// the transaction.
func lockScreeningFirstReviews(ctx context.Context, tx pgx.Tx, owner, language string) error {
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtextextended($1, $2))`,
		owner+":"+language, screeningFirstReviewsLockSalt); err != nil {
		return fmt.Errorf("lock Screening first reviews: %w", err)
	}
	return nil
}
