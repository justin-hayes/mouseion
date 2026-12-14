package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyCandidates returns the effective vocabulary identities Study could
// offer as new words from the Corpus (the analysed Books, Read Books included,
// whatever their reading-state bucket), unordered: the domain owns the stream
// order. Known and Reserved vocabulary are not consulted.
func (s *PostgresStore) ListStudyCandidates(ctx context.Context, owner, language string) ([]domain.StudyCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	rows, err := sqlcgen.New(s.pool).ListStudyCandidates(ctx, sqlcgen.ListStudyCandidatesParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("list study candidates: %w", err)
	}
	candidates := make([]domain.StudyCandidate, 0, len(rows))
	for _, row := range rows {
		candidates = append(candidates, studyCandidateFromRow(language, row))
	}
	return candidates, nil
}

// studyCandidateFromRow maps one ListStudyCandidates row to a candidate.
func studyCandidateFromRow(language string, row sqlcgen.ListStudyCandidatesRow) domain.StudyCandidate {
	return domain.StudyCandidate{
		StudyItem:   domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator),
		Occurrences: row.Occurrences,
	}
}

// ListStudyCandidatesAmong is ListStudyCandidates for the given identities
// only. It reads just their rows, so its cost follows the identities asked for
// and not the library. An identity that is not a candidate is absent.
func (s *PostgresStore) ListStudyCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	wanted := make(map[domain.StudyItem]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue // only words are candidates in the stream
		}
		identity.Language = language
		if !wanted[identity] {
			wanted[identity] = true
			lemmas = append(lemmas, identity.CanonicalLemma)
		}
	}
	if len(lemmas) == 0 {
		return nil, nil
	}
	rows, err := s.queries().ListStudyCandidatesAmong(ctx, sqlcgen.ListStudyCandidatesAmongParams{Owner: owner, Language: language, Lemmas: lemmas})
	if err != nil {
		return nil, fmt.Errorf("list study candidates among: %w", err)
	}
	candidates := make([]domain.StudyCandidate, 0, len(rows))
	for _, row := range rows {
		candidate := studyCandidateFromRow(language, sqlcgen.ListStudyCandidatesRow(row))
		if wanted[candidate.StudyItem] {
			candidates = append(candidates, candidate)
		}
	}
	return candidates, nil
}

// StudyFrequencyTable returns the language's frequency table from the store's
// source: the committed, embedded tables unless a caller supplied a small one
// (spec #3375 Testing Decisions). A language the source does not cover has no
// table, so it has no floor.
func (s *PostgresStore) StudyFrequencyTable(language string) domain.StudyFrequencyTable {
	if s.studyFrequencies != nil {
		return s.studyFrequencies(language)
	}
	return domain.StudyFrequencyTableFor(language)
}

// WithStudyFrequencies supplies the source of the Study frequency tables,
// defaulting to the embedded ones. A test supplies a small table so its
// fixtures state their own numbers instead of reading real wordfreq data
// (spec #3375 Testing Decisions).
func (s *PostgresStore) WithStudyFrequencies(source domain.StudyFrequencySource) *PostgresStore {
	s.studyFrequencies = source
	return s
}

// ListStudyFrequencyForms returns the distinct Corpus surface forms of each
// given effective vocabulary identity, so the Study frequency floor can sum
// them with the canonical lemma (ADR 0160). It reads only the identities asked
// for, and its eligibility is the candidates' eligible Corpus. Only vocabulary
// evidence counts: a speaker label and an uncorrected person-entity word are
// excluded in SQL, and domain.OccurrenceEligible applies here so a separable
// particle, an inadmissible lemma or a function word contributes no surface
// (ADR 0087). An Idiom has no forms to read here.
func (s *PostgresStore) ListStudyFrequencyForms(ctx context.Context, owner, language string, identities []domain.StudyItem) (map[domain.StudyItem][]string, error) {
	language = canonicalization.NormalizeLanguage(language)
	wanted := make(map[domain.StudyItem]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	uposes := make([]string, 0, len(identities))
	discriminators := make([]string, 0, len(identities))
	for _, identity := range identities {
		if identity.IsIdiom() {
			continue
		}
		identity.Language = language
		if wanted[identity] {
			continue
		}
		wanted[identity] = true
		lemmas = append(lemmas, identity.CanonicalLemma)
		uposes = append(uposes, string(identity.UPOS))
		discriminators = append(discriminators, identity.LexicalDiscriminator)
	}
	forms := make(map[domain.StudyItem][]string, len(wanted))
	if len(lemmas) == 0 {
		return forms, nil
	}
	rows, err := s.queries().ListStudyFrequencyForms(ctx, sqlcgen.ListStudyFrequencyFormsParams{
		Owner: owner, Language: language, Lemmas: lemmas, Uposes: uposes, Discriminators: discriminators,
	})
	if err != nil {
		return nil, fmt.Errorf("list study frequency forms: %w", err)
	}
	for _, row := range rows {
		identity := domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)
		if !wanted[identity] {
			continue
		}
		if !domain.OccurrenceEligible(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.Dependency) {
			continue // not vocabulary evidence: a separable particle or a function word
		}
		forms[identity] = append(forms[identity], row.Surface)
	}
	return forms, nil
}

// GetStudyStream is what orders the Study stream for the language: every
// candidate and the reading signals.
func (s *PostgresStore) GetStudyStream(ctx context.Context, owner, language string) (domain.StudyStream, error) {
	candidates, err := s.ListStudyCandidates(ctx, owner, language)
	if err != nil {
		return domain.StudyStream{}, err
	}
	return s.studyStream(ctx, owner, language, candidates)
}

// GetStudyStreamAmong is GetStudyStream for the given identities only: it reads
// just their candidates, so its cost follows the identities asked for.
func (s *PostgresStore) GetStudyStreamAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) (domain.StudyStream, error) {
	language = canonicalization.NormalizeLanguage(language)
	// The reading signals stay language-wide even though only some candidates
	// are read, so a tier's counts are the same as on the full stream.
	candidates, err := s.ListStudyCandidatesAmong(ctx, owner, language, identities)
	if err != nil {
		return domain.StudyStream{}, err
	}
	return s.studyStream(ctx, owner, language, candidates)
}

// studyStream pairs the candidates just read with the reading signals, the one
// place a stream's ordering input is assembled.
func (s *PostgresStore) studyStream(ctx context.Context, owner, language string, candidates []domain.StudyCandidate) (domain.StudyStream, error) {
	signals, err := s.StudyReadingSignals(ctx, owner, language)
	if err != nil {
		return domain.StudyStream{}, err
	}
	return domain.StudyStream{Candidates: candidates, Signals: signals}, nil
}

// ListCurrentStudyMaterial returns every word's current Study material in the
// study language.
func (s *PostgresStore) ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error) {
	return listCurrentStudyMaterial(ctx, s.queries(), owner, language)
}

// listCurrentStudyMaterial is ListCurrentStudyMaterial on the caller's query
// layer, so a transaction reads the material it is about to change.
func listCurrentStudyMaterial(ctx context.Context, q *sqlcgen.Queries, owner, language string) ([]domain.StudyMaterial, error) {
	rows, err := q.ListCurrentStudyMaterial(ctx, sqlcgen.ListCurrentStudyMaterialParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study material: %w", err)
	}
	material := make([]domain.StudyMaterial, 0, len(rows))
	for _, row := range rows {
		item, err := studyMaterialFromRow(row.ID, row.ItemKind, row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator, row.State, row.OmissionReason,
			row.BookID, row.AnalysisRunID, row.CorpusID, row.SentenceOrdinal, row.TokenOrdinal, row.Sentence, row.TargetWord, row.Gloss, row.SentenceTranslation, row.SentenceTranslationTargets)
		if err != nil {
			return nil, err
		}
		item.EvidenceFingerprint, item.ReadingEvidenceFingerprint, item.OmissionDictionaryPin = row.EvidenceFingerprint, row.ReadingEvidenceFingerprint, row.OmissionDictionaryPin
		item.Cited = domain.StudyCitations{SenseIDs: row.CitedSenseIds, EntryIDs: row.CitedEntryIds, DictionaryPin: row.DictionaryPin}
		item.Passage = domain.StudyPassage{Text: row.PassageContext, Citation: row.PassageCitation, TranslationPin: row.PassageTranslationPin}
		item.MatchedTokenOrdinals = matchedTokenOrdinals(row.MatchedTokenOrdinals)
		item.RefreshOfID = row.RefreshOfID
		item.OwnerID = owner
		item.CreatedAt, item.UpdatedAt = row.CreatedAt, row.UpdatedAt
		material = append(material, item)
	}
	return material, nil
}

// GetStudyMaterial returns one Study material record, ErrNotFound when the
// owner has none with that ID.
func (s *PostgresStore) GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error) {
	if !validUUID(id) {
		return domain.StudyMaterial{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyMaterial(ctx, sqlcgen.GetStudyMaterialParams{Owner: owner, ID: id})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyMaterial{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyMaterial{}, fmt.Errorf("get study material: %w", err)
	}
	item, err := studyMaterialFromRow(row.ID, row.ItemKind, row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator, row.State, row.OmissionReason,
		row.BookID, row.AnalysisRunID, row.CorpusID, row.SentenceOrdinal, row.TokenOrdinal, row.Sentence, row.TargetWord, row.Gloss, row.SentenceTranslation, row.SentenceTranslationTargets)
	if err != nil {
		return domain.StudyMaterial{}, err
	}
	item.EvidenceFingerprint, item.ReadingEvidenceFingerprint, item.OmissionDictionaryPin = row.EvidenceFingerprint, row.ReadingEvidenceFingerprint, row.OmissionDictionaryPin
	item.Cited = domain.StudyCitations{SenseIDs: row.CitedSenseIds, EntryIDs: row.CitedEntryIds, DictionaryPin: row.DictionaryPin}
	item.Passage = domain.StudyPassage{Text: row.PassageContext, Citation: row.PassageCitation, TranslationPin: row.PassageTranslationPin}
	item.MatchedTokenOrdinals = matchedTokenOrdinals(row.MatchedTokenOrdinals)
	item.RefreshOfID = row.RefreshOfID
	item.OwnerID = owner
	item.CreatedAt, item.UpdatedAt = row.CreatedAt, row.UpdatedAt
	return item, nil
}

func studyMaterialFromRow(id, itemKind, language, lemma string, upos domain.UPOS, discriminator, state, reason, bookID, runID, corpusID string, sentenceOrdinal, tokenOrdinal int64, sentence, target, gloss, translation string, targets []byte) (domain.StudyMaterial, error) {
	item := domain.StudyMaterial{
		ID:       id,
		ItemKind: studyItemKind(itemKind), Language: language, CanonicalLemma: lemma, UPOS: upos, LexicalDiscriminator: discriminator,
		State: domain.StudyMaterialState(state), OmissionReason: reason,
		BookID: bookID, AnalysisRunID: runID, CorpusID: corpusID, SentenceOrdinal: sentenceOrdinal, TokenOrdinal: tokenOrdinal,
		Sentence: sentence, TargetWord: target, Gloss: gloss, SentenceTranslation: translation,
	}
	if err := json.Unmarshal(targets, &item.SentenceTranslationTargets); err != nil {
		return domain.StudyMaterial{}, fmt.Errorf("decode study material targets: %w", err)
	}
	return item, nil
}

// CountStudyMaterial reports how many words have ready, pending and
// unpreparable current material.
func (s *PostgresStore) CountStudyMaterial(ctx context.Context, owner, language string) (domain.StudyMaterialCounts, error) {
	rows, err := sqlcgen.New(s.pool).CountCurrentStudyMaterial(ctx, sqlcgen.CountCurrentStudyMaterialParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return domain.StudyMaterialCounts{}, fmt.Errorf("count study material: %w", err)
	}
	var counts domain.StudyMaterialCounts
	for _, row := range rows {
		switch domain.StudyMaterialState(row.State) {
		case domain.StudyMaterialReady:
			counts.Ready = int(row.Total)
		case domain.StudyMaterialPending:
			counts.Preparing = int(row.Total)
		case domain.StudyMaterialUnpreparable:
			counts.Unpreparable = int(row.Total)
		}
	}
	return counts, nil
}

// CountOfferableStudyMaterial reports, by kind, the words and Idioms whose
// current material is ready and that a future batch could still offer: none in
// study, held by an open Wrong-word report or Discarded. Idioms count only when
// idioms is true. It is one aggregate read.
func (s *PostgresStore) CountOfferableStudyMaterial(ctx context.Context, owner, language string, idioms bool) (domain.StudyWaitingCounts, error) {
	rows, err := sqlcgen.New(s.pool).CountOfferableStudyMaterial(ctx, sqlcgen.CountOfferableStudyMaterialParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language), Idioms: idioms})
	if err != nil {
		return domain.StudyWaitingCounts{}, fmt.Errorf("count offerable study material: %w", err)
	}
	var counts domain.StudyWaitingCounts
	for _, row := range rows {
		if studyItemKind(row.ItemKind) == domain.StudyItemIdiom {
			counts.Idioms = int(row.Total)
		} else {
			counts.Words = int(row.Total)
		}
	}
	return counts, nil
}

// ReserveStudyMaterial starts a word's material as pending. It reports false
// with no ID when the word already has current material.
func (s *PostgresStore) ReserveStudyMaterial(ctx context.Context, owner string, identity domain.StudyItem) (string, bool, error) {
	return reserveStudyMaterial(ctx, sqlcgen.New(s.pool), owner, identity)
}

// ReserveStudyMaterialTx is ReserveStudyMaterial inside the caller's
// transaction, so the study job package enqueues the preparation job in the
// same transaction as the pending record it prepares (ADR 0010).
func (s *PostgresStore) ReserveStudyMaterialTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem) (string, bool, error) {
	return reserveStudyMaterial(ctx, sqlcgen.New(tx), owner, identity)
}

func reserveStudyMaterial(ctx context.Context, q *sqlcgen.Queries, owner string, identity domain.StudyItem) (string, bool, error) {
	identity = normalizedStudyIdentity(identity)
	if identity.Language == "" || identity.CanonicalLemma == "" || (identity.UPOS == "") != identity.IsIdiom() || (identity.IsIdiom() && identity.LexicalDiscriminator != "") {
		return "", false, fmt.Errorf("reserve study material: %w", domain.ErrInvalidStudyMaterial)
	}
	id, err := q.ReserveStudyMaterial(ctx, sqlcgen.ReserveStudyMaterialParams{
		Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language, CanonicalLemma: identity.CanonicalLemma, Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reserve study material: %w", err)
	}
	return id, true, nil
}

// ReserveStudyRefresh starts a replacement for a word's current material,
// pinned to the occurrence it is prepared from. It reports false with no ID when
// the material already has a refresh in flight, or when the word is held by an
// open Wrong-word report or a discard at the moment of the reservation. The
// earlier material stays current (ADR 0154).
func (s *PostgresStore) ReserveStudyRefresh(ctx context.Context, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error) {
	return reserveStudyRefresh(ctx, sqlcgen.New(s.pool), owner, identity, refreshOf, ref)
}

// ReserveStudyRefreshTx is ReserveStudyRefresh inside the caller's transaction,
// so the study job package enqueues the preparation job in the same transaction
// as the pending record it prepares (ADR 0010).
func (s *PostgresStore) ReserveStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error) {
	return reserveStudyRefresh(ctx, sqlcgen.New(tx), owner, identity, refreshOf, ref)
}

func reserveStudyRefresh(ctx context.Context, q *sqlcgen.Queries, owner string, identity domain.StudyItem, refreshOf string, ref domain.StudyOccurrenceRef) (string, bool, error) {
	identity = normalizedStudyIdentity(identity)
	if identity.Language == "" || identity.CanonicalLemma == "" || (identity.UPOS == "") != identity.IsIdiom() || (identity.IsIdiom() && identity.LexicalDiscriminator != "") {
		return "", false, fmt.Errorf("reserve study refresh: %w", domain.ErrInvalidStudyMaterial)
	}
	if !validUUID(refreshOf) || !validUUID(ref.BookID) || !validUUID(ref.AnalysisRunID) || !validUUID(ref.CorpusID) {
		return "", false, fmt.Errorf("reserve study refresh: %w", domain.ErrInvalidStudyMaterial)
	}
	id, err := q.ReserveStudyRefresh(ctx, sqlcgen.ReserveStudyRefreshParams{
		Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language, CanonicalLemma: identity.CanonicalLemma,
		Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator, RefreshOf: refreshOf,
		Book: ref.BookID, AnalysisRun: ref.AnalysisRunID, Corpus: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return "", false, nil
	}
	if err != nil {
		return "", false, fmt.Errorf("reserve study refresh: %w", err)
	}
	return id, true, nil
}

// StudyItemHeld reports whether the Word or Idiom is held by an open Wrong-word
// report or a discard (ADR 0146 §5), read now rather than from an earlier read
// of Study progress, so a refresh job queued before the hold prepares nothing.
func (s *PostgresStore) StudyItemHeld(ctx context.Context, owner string, identity domain.StudyItem) (bool, error) {
	identity = normalizedStudyIdentity(identity)
	held, err := sqlcgen.New(s.pool).IsStudyItemHeld(ctx, sqlcgen.IsStudyItemHeldParams{
		Owner: owner, ItemKind: identity.ItemKind.String(), Language: identity.Language, CanonicalLemma: identity.CanonicalLemma,
		Upos: string(identity.UPOS), LexicalDiscriminator: identity.LexicalDiscriminator,
	})
	if err != nil {
		return false, fmt.Errorf("check study hold: %w", err)
	}
	return held, nil
}

// ListStudyRefreshes returns the in-flight replacements of the learner's Study
// material in the language: pending or unpreparable records that point at the
// material they replace. A completed replacement is not among them.
func (s *PostgresStore) ListStudyRefreshes(ctx context.Context, owner, language string) ([]domain.StudyRefresh, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyRefreshes(ctx, sqlcgen.ListStudyRefreshesParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study refreshes: %w", err)
	}
	refreshes := make([]domain.StudyRefresh, 0, len(rows))
	for _, row := range rows {
		refreshes = append(refreshes, domain.StudyRefresh{
			ID: row.ID, MaterialID: row.RefreshOfID, State: domain.StudyMaterialState(row.State),
			EvidenceFingerprint: row.EvidenceFingerprint, OmissionReason: row.OmissionReason, OmissionDictionaryPin: row.OmissionDictionaryPin,
		})
	}
	return refreshes, nil
}

// DeleteStudyRefresh discards an in-flight replacement that can never be used.
// The earlier material stays current. A missing or foreign record is
// domain.ErrNotFound.
func (s *PostgresStore) DeleteStudyRefresh(ctx context.Context, owner, id string) error {
	return deleteStudyRefresh(ctx, sqlcgen.New(s.pool), owner, id)
}

// DeleteStudyRefreshTx is DeleteStudyRefresh inside the caller's transaction.
func (s *PostgresStore) DeleteStudyRefreshTx(ctx context.Context, tx pgx.Tx, owner, id string) error {
	return deleteStudyRefresh(ctx, sqlcgen.New(tx), owner, id)
}

func deleteStudyRefresh(ctx context.Context, q *sqlcgen.Queries, owner, id string) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	deleted, err := q.DeleteStudyRefresh(ctx, sqlcgen.DeleteStudyRefreshParams{Owner: owner, ID: id})
	if err != nil {
		return fmt.Errorf("delete study refresh: %w", err)
	}
	if deleted == 0 {
		return ErrNotFound
	}
	return nil
}

// CompleteStudyRefreshes moves each word whose refreshed material is ready onto
// it in one transaction: the earlier material is superseded, the refresh
// becomes current, and the progress takes the new Gloss as learned meaning with
// its cited senses, entries and pin. A Gloss that differs from the earlier
// Learned meaning records when it changed, so the next card can note it. The
// FSRS state, due time, introduction and correction time are untouched
// (ADR 0154).
func (s *PostgresStore) CompleteStudyRefreshes(ctx context.Context, owner, language string, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if _, err := q.CompleteStudyRefreshes(ctx, sqlcgen.CompleteStudyRefreshesParams{Owner: owner, Language: language, Now: now.UTC()}); err != nil {
			return fmt.Errorf("complete study refreshes: %w", err)
		}
		if _, err := q.SupersedeRefreshedStudyMaterial(ctx, sqlcgen.SupersedeRefreshedStudyMaterialParams{Owner: owner, Language: language}); err != nil {
			return fmt.Errorf("supersede refreshed study material: %w", err)
		}
		if _, err := q.SettleStudyRefreshes(ctx, sqlcgen.SettleStudyRefreshesParams{Owner: owner, Language: language}); err != nil {
			return fmt.Errorf("settle study refreshes: %w", err)
		}
		return nil
	})
}

// nonNilStrings returns a slice a NOT NULL array column accepts: a nil slice
// would be written as NULL.
func nonNilStrings(values []string) []string {
	if values == nil {
		return []string{}
	}
	return values
}

// studyItemKind reads a stored item kind. The column's check admits only the
// two kinds, so any other text cannot occur.
func studyItemKind(text string) domain.StudyItemKind {
	kind, _ := domain.ParseStudyItemKind(text)
	return kind
}

func normalizedStudyIdentity(identity domain.StudyItem) domain.StudyItem {
	identity.Language = canonicalization.NormalizeLanguage(identity.Language)
	identity.CanonicalLemma = strings.TrimSpace(identity.CanonicalLemma)
	identity.UPOS = domain.UPOS(strings.ToUpper(strings.TrimSpace(string(identity.UPOS))))
	identity.LexicalDiscriminator = strings.TrimSpace(identity.LexicalDiscriminator)
	return identity
}

// RecordStudyMaterialReady stores a pending word's prepared material. It
// returns ErrNotFound when the record is missing or no longer pending.
func (s *PostgresStore) RecordStudyMaterialReady(ctx context.Context, owner, id string, content domain.StudyMaterialReadyContent) error {
	if !content.Complete() {
		return fmt.Errorf("record study material: %w", domain.ErrInvalidStudyMaterial)
	}
	if !validUUID(id) || !validUUID(content.BookID) || !validUUID(content.AnalysisRunID) || !validUUID(content.CorpusID) {
		return ErrNotFound
	}
	targets := content.SentenceTranslationTargets
	if targets == nil {
		targets = []string{}
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return fmt.Errorf("encode study material targets: %w", err)
	}
	updated, err := sqlcgen.New(s.pool).MarkStudyMaterialReady(ctx, sqlcgen.MarkStudyMaterialReadyParams{
		Owner: owner, ID: id,
		Book: uuidArg(content.BookID), AnalysisRun: uuidArg(content.AnalysisRunID), Corpus: uuidArg(content.CorpusID),
		SentenceOrdinal: pgtype.Int8{Int64: content.SentenceOrdinal, Valid: true}, TokenOrdinal: pgtype.Int8{Int64: content.TokenOrdinal, Valid: true},
		Sentence: content.Sentence, TargetWord: content.TargetWord, Gloss: content.Gloss,
		SentenceTranslation: content.SentenceTranslation, SentenceTranslationTargets: encoded,
		CitedSenseIds: nonNilStrings(content.Cited.SenseIDs), CitedEntryIds: nonNilStrings(content.Cited.EntryIDs),
		DictionaryPin:  strings.TrimSpace(content.Cited.DictionaryPin),
		PassageContext: content.Passage.Text, PassageCitation: content.Passage.Citation, PassageTranslationPin: content.Passage.TranslationPin,
		MatchedTokenOrdinals: matchedOrdinalsArg(content.MatchedTokenOrdinals),
	})
	if err != nil {
		return fmt.Errorf("record study material: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordStudyMaterialUnpreparable marks a pending word unpreparable with its
// reason. It returns ErrNotFound when the record is missing or no longer
// pending.
func (s *PostgresStore) RecordStudyMaterialUnpreparable(ctx context.Context, owner, id, reason string) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	if strings.TrimSpace(reason) == "" {
		return fmt.Errorf("record study material omission: %w", domain.ErrInvalidStudyMaterial)
	}
	updated, err := sqlcgen.New(s.pool).MarkStudyMaterialUnpreparable(ctx, sqlcgen.MarkStudyMaterialUnpreparableParams{Owner: owner, ID: id, Reason: strings.TrimSpace(reason)})
	if err != nil {
		return fmt.Errorf("record study material omission: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// RecordStudyMaterialNoDictionaryEntry marks a pending source-evidence word
// unpreparable because the dictionary has no entry for it, recording the pin of
// the dictionary that was asked. It returns ErrNotFound when the record is
// missing or no longer pending.
func (s *PostgresStore) RecordStudyMaterialNoDictionaryEntry(ctx context.Context, owner, id, pin string) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	updated, err := sqlcgen.New(s.pool).MarkStudyMaterialNoDictionaryEntry(ctx, sqlcgen.MarkStudyMaterialNoDictionaryEntryParams{Owner: owner, ID: id, Pin: strings.TrimSpace(pin)})
	if err != nil {
		return fmt.Errorf("record study material omission: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// ReopenStudyMaterialNoDictionaryEntry makes a no-dictionary-entry omission
// pending again when pin differs from the pin it was recorded against, so the
// word is prepared against the new dictionary. It returns ErrNotFound when the
// record is missing, is not such an omission or was made against pin.
func (s *PostgresStore) ReopenStudyMaterialNoDictionaryEntry(ctx context.Context, owner, id, pin string) error {
	if !validUUID(id) {
		return ErrNotFound
	}
	updated, err := sqlcgen.New(s.pool).ReopenStudyMaterialNoDictionaryEntry(ctx, sqlcgen.ReopenStudyMaterialNoDictionaryEntryParams{Owner: owner, ID: id, Pin: strings.TrimSpace(pin)})
	if err != nil {
		return fmt.Errorf("reopen study material: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// matchedTokenOrdinals reads the stored matched token ordinals; a word has none.
func matchedTokenOrdinals(stored []int) []int {
	if len(stored) == 0 {
		return nil
	}
	return append([]int(nil), stored...)
}

// matchedOrdinalsArg is the matched token ordinals as the NOT NULL array
// column takes them: a word's are empty, never NULL.
func matchedOrdinalsArg(ordinals []int) []int {
	return append([]int{}, ordinals...)
}
