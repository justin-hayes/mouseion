package persistence

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgtype"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyOccurrences returns the occurrences that resolve to the word's
// identity under current evidence: confirmed Lemma corrections, Occurrence
// exclusions, the occurrence eligibility rule and the published analyses of
// the learner's Books. An excluded occurrence, one in speaker-label text, one
// whose effective lexical discriminator is another word's, and one
// domain.OccurrenceEligible rejects (such as a separable particle) are not the
// identity's.
func (s *PostgresStore) ListStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem) ([]domain.StudyOccurrenceRef, error) {
	if identity.IsIdiom() {
		return nil, nil // an Idiom's occurrences are not words'; defined with Idiom material
	}
	identity = normalizedStudyIdentity(identity)
	var refs []domain.StudyOccurrenceRef
	for page := 1; ; page++ {
		result, err := s.ListVocabularyConcordance(ctx, owner, identity.Language, domain.ConcordanceLookup{
			Language: identity.Language, Term: identity.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: identity.UPOS, Priority: domain.ConcordancePriorityNone, Page: page, OmitLookupCounts: true, OmitEncounters: true,
		})
		if err != nil {
			return nil, err
		}
		found, err := s.studyOccurrencesOnPage(ctx, owner, identity, result.Occurrences)
		if err != nil {
			return nil, err
		}
		refs = append(refs, found...)
		if !result.HasNext {
			return refs, nil
		}
	}
}

// FindStudyOccurrences returns what ReviewStudyEvidence needs of the word's
// occurrences without listing them all: the introducing occurrence in the
// Book's current analysis when it still resolves to the identity, found by key,
// else the first Eligible occurrence of the identity. The source key keeps the
// common case independent of how often the word occurs (#2705). When the source
// does not resolve, the fallback scans Concordance pages and loads their
// sentences until it finds one, so its cost can grow with the word's frequency;
// SQL may not filter on eligibility (ADR 0180 §2). source should carry its
// locator, so an occurrence an Analysis update re-published is found in its new
// run.
func (s *PostgresStore) FindStudyOccurrences(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	if identity.IsIdiom() {
		return nil, nil
	}
	identity = normalizedStudyIdentity(identity)
	if refs, err := s.studySourceOccurrence(ctx, owner, identity, source); err != nil || len(refs) > 0 {
		return refs, err
	}
	for page := 1; ; page++ {
		result, err := s.ListVocabularyConcordance(ctx, owner, identity.Language, domain.ConcordanceLookup{
			Language: identity.Language, Term: identity.CanonicalLemma, Match: domain.ConcordanceMatchLemma,
			UPOS: identity.UPOS, Priority: domain.ConcordancePriorityNone, Page: page, OmitLookupCounts: true, OmitEncounters: true,
		})
		if err != nil {
			return nil, err
		}
		found, err := s.studyOccurrencesOnPage(ctx, owner, identity, result.Occurrences)
		if err != nil {
			return nil, err
		}
		if len(found) > 0 {
			return found[:1], nil
		}
		if !result.HasNext {
			return nil, nil
		}
	}
}

// studySourceOccurrence reads the introducing occurrence's token by key, in its
// own run or at its locator in the Book's current run, and keeps it when it
// resolves to the identity under the same rules the concordance applies,
// including occurrence eligibility.
func (s *PostgresStore) studySourceOccurrence(ctx context.Context, owner string, identity domain.StudyItem, source domain.StudyOccurrenceRef) ([]domain.StudyOccurrenceRef, error) {
	if !validUUID(source.BookID) || !validUUID(source.AnalysisRunID) {
		return nil, nil
	}
	term, _, err := concordanceTerms(identity.Language, identity.CanonicalLemma)
	if err != nil {
		return nil, err
	}
	rows, err := sqlcgen.New(s.pool).ListStudySourceTokens(ctx, sqlcgen.ListStudySourceTokensParams{
		Owner: owner, Language: identity.Language, Book: source.BookID, AnalysisRun: source.AnalysisRunID,
		SentenceOrdinal: source.SentenceOrdinal, TokenOrdinal: source.TokenOrdinal,
		UnitID: source.UnitID, StartOffset: source.StartOffset, EndOffset: source.EndOffset,
	})
	if err != nil {
		return nil, fmt.Errorf("list study source tokens: %w", err)
	}
	// The introducing occurrence itself outranks a token found by its locator.
	slices.SortStableFunc(rows, func(a, b sqlcgen.ListStudySourceTokensRow) int {
		return cmp.Or(cmp.Compare(studySourceRank(a, source), studySourceRank(b, source)),
			cmp.Compare(a.SentenceOrdinal, b.SentenceOrdinal), cmp.Compare(a.TokenOrdinal, b.TokenOrdinal))
	})
	for _, row := range rows {
		if !studySourceTokenResolves(row, identity, term) {
			continue
		}
		occurrence, err := s.studySourceOccurrenceOf(ctx, owner, row)
		if err != nil {
			return nil, err
		}
		refs, err := s.studyOccurrencesOnPage(ctx, owner, identity, []domain.ConcordanceResultOccurrence{occurrence})
		if err != nil || len(refs) > 0 {
			return refs, err
		}
	}
	return nil, nil
}

// studySourceRank is 0 for the source's own token and 1 for one found by locator.
func studySourceRank(row sqlcgen.ListStudySourceTokensRow, source domain.StudyOccurrenceRef) int {
	if row.AnalysisRunID == source.AnalysisRunID && row.SentenceOrdinal == source.SentenceOrdinal && row.TokenOrdinal == source.TokenOrdinal {
		return 0
	}
	return 1
}

// studySourceTokenResolves applies the concordance's lemma match to a token: it
// is not excluded, its effective lemma is the term and its part of speech is
// the identity's.
func studySourceTokenResolves(row sqlcgen.ListStudySourceTokensRow, identity domain.StudyItem, term string) bool {
	effective := row.CanonicalLemma
	if row.DecisionLemma.Valid {
		effective = row.DecisionLemma.String
	}
	return !row.DecisionExcluded && effective == term && (identity.UPOS == "" || row.Upos == string(identity.UPOS))
}

// studySourceOccurrenceOf projects a token row the way the concordance does,
// with the speaker-label restrictions of its snapshot.
func (s *PostgresStore) studySourceOccurrenceOf(ctx context.Context, owner string, row sqlcgen.ListStudySourceTokensRow) (domain.ConcordanceResultOccurrence, error) {
	structure, err := LoadSnapshotStructure(ctx, s.pool, owner, row.SourceMaterialID, row.SnapshotID)
	if err != nil {
		return domain.ConcordanceResultOccurrence{}, err
	}
	effectiveLemma := row.CanonicalLemma
	if row.DecisionLemma.Valid {
		effectiveLemma = row.DecisionLemma.String
	}
	occurrence := domain.ConcordanceResultOccurrence{ //nolint:modernize // the embedded occurrence keeps its fields grouped below
		RawLemma:         row.RawLemma,
		EffectiveLemma:   effectiveLemma,
		Corrected:        row.DecisionLemma.Valid && !row.DecisionExcluded,
		Excluded:         row.DecisionExcluded,
		SpeakerLabel:     speakerLabelOverlap(structure, row.UnitID, row.UnitStartOffset, row.UnitEndOffset),
		StudyUnavailable: speakerLabelOverlap(structure, row.UnitID, row.SentenceUnitStartOffset, row.SentenceUnitEndOffset),
	}
	occurrence.ConcordanceOccurrence = domain.ConcordanceOccurrence{
		Surface: row.Surface, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
		SentenceText: row.SentenceText, BookStartOffset: row.BookStartOffset, BookEndOffset: row.BookEndOffset,
		BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID, UnitID: row.UnitID,
		SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
		UnitStartOffset: row.UnitStartOffset, UnitEndOffset: row.UnitEndOffset,
		Citations: row.SentenceCitations,
	}
	return occurrence, nil
}

// studyOccurrencesOnPage keeps the page's occurrences that resolve to the
// identity.
func (s *PostgresStore) studyOccurrencesOnPage(ctx context.Context, owner string, identity domain.StudyItem, occurrences []domain.ConcordanceResultOccurrence) ([]domain.StudyOccurrenceRef, error) {
	usable := make([]domain.ConcordanceResultOccurrence, 0, len(occurrences))
	ordinals := map[string][]int64{}
	for _, occurrence := range occurrences {
		if occurrence.Excluded || occurrence.StudyUnavailable || occurrence.SpeakerLabel {
			continue
		}
		usable = append(usable, occurrence)
		ordinals[occurrence.CorpusID] = append(ordinals[occurrence.CorpusID], occurrence.SentenceOrdinal)
	}
	sentences := make(map[string]map[int64]analyzer.Sentence, len(ordinals))
	for corpusID, list := range ordinals {
		loaded, err := s.ListCorpusSentences(ctx, owner, corpusID, list)
		if err != nil {
			return nil, err
		}
		sentences[corpusID] = loaded
	}
	var refs []domain.StudyOccurrenceRef
	for _, occurrence := range usable {
		sentence, ok := sentences[occurrence.CorpusID][occurrence.SentenceOrdinal]
		if !ok || effectiveStudyDiscriminator(occurrence, sentence) != identity.LexicalDiscriminator {
			continue
		}
		if !domain.OccurrenceEligible(identity.Language, occurrence.EffectiveLemma, occurrence.UPOS, sentence.TokenDependency(occurrence.TokenOrdinal)) {
			continue
		}
		refs = append(refs, domain.StudyOccurrenceRef{
			BookID: occurrence.BookID, AnalysisRunID: occurrence.AnalysisRunID, CorpusID: occurrence.CorpusID,
			SentenceOrdinal: occurrence.SentenceOrdinal, TokenOrdinal: occurrence.TokenOrdinal,
			UnitID: occurrence.UnitID, StartOffset: occurrence.UnitStartOffset, EndOffset: occurrence.UnitEndOffset,
		})
	}
	return refs, nil
}

// effectiveStudyDiscriminator is the lexical discriminator an occurrence
// counts under: none after a Lemma correction, otherwise its token's.
func effectiveStudyDiscriminator(occurrence domain.ConcordanceResultOccurrence, sentence analyzer.Sentence) string {
	if occurrence.Corrected || occurrence.TokenOrdinal < 0 || occurrence.TokenOrdinal >= int64(len(sentence.Tokens)) {
		return ""
	}
	return sentence.Tokens[occurrence.TokenOrdinal].LexicalDiscriminator
}

// StudyMaterialSentence is the current analysis's view of one current ready
// Study material record: the occurrence it was prepared from, the same token in
// the Book's current analysis found by its locator, the sentence holding it
// there, and the token's effective lemma, part of speech, dependency and
// exclusion. A token the current analysis does not hold has no entry.
type StudyMaterialSentence struct {
	Source, Current domain.StudyOccurrenceRef
	// CurrentBookStartOffset is where the current occurrence sits in its Book's
	// reading order, to test it against Read text.
	CurrentBookStartOffset int64
	CurrentSentence        string
	EffectiveLemma         string
	UPOS                   domain.UPOS
	Dependency             string
	Excluded               bool
}

// ListStudyMaterialSentences reads every current ready Study material record of
// the learner's words in the language with the facts that decide whether its
// source occurrence still holds, what sentence now holds it, and the current
// token's dependency for eligibility (ADR 0154, ADR 0180). It is one set-based
// read, so planning never queries per word.
func (s *PostgresStore) ListStudyMaterialSentences(ctx context.Context, owner, language string) (map[string]StudyMaterialSentence, error) {
	language = canonicalization.NormalizeLanguage(language)
	rows, err := s.queries().ListStudyMaterialCurrentSentences(ctx, sqlcgen.ListStudyMaterialCurrentSentencesParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("list study material current sentences: %w", err)
	}
	result := make(map[string]StudyMaterialSentence, len(rows))
	for _, row := range rows {
		result[row.MaterialID] = StudyMaterialSentence{
			Source: domain.StudyOccurrenceRef{
				BookID: row.BookID, AnalysisRunID: row.SourceAnalysisRunID, CorpusID: row.SourceCorpusID,
				SentenceOrdinal: row.SourceSentenceOrdinal, TokenOrdinal: row.SourceTokenOrdinal,
				UnitID: row.SourceUnitID, StartOffset: row.SourceStartOffset, EndOffset: row.SourceEndOffset,
			},
			Current: domain.StudyOccurrenceRef{
				BookID: row.BookID, AnalysisRunID: row.CurrentAnalysisRunID, CorpusID: row.CurrentCorpusID,
				SentenceOrdinal: row.CurrentSentenceOrdinal, TokenOrdinal: row.CurrentTokenOrdinal,
				UnitID: row.CurrentUnitID, StartOffset: row.CurrentStartOffset, EndOffset: row.CurrentEndOffset,
			},
			CurrentBookStartOffset: row.CurrentBookStartOffset,
			CurrentSentence:        row.CurrentSentenceText,
			EffectiveLemma:         row.EffectiveLemma,
			UPOS:                   domain.UPOS(row.Upos),
			Dependency:             row.Dependency,
			Excluded:               row.Excluded,
		}
	}
	return result, nil
}

// ListStudyMaterialPositions reads where each current ready Study material's
// introducing occurrence now sits in its Book's reading order, by material ID,
// so the page can check it against Read text (spec #3261, #3349). It is one
// set-based read, never one per word.
func (s *PostgresStore) ListStudyMaterialPositions(ctx context.Context, owner, language string) (map[string]domain.StudyMaterialPosition, error) {
	language = canonicalization.NormalizeLanguage(language)
	rows, err := s.queries().ListStudyMaterialCurrentSentences(ctx, sqlcgen.ListStudyMaterialCurrentSentencesParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("list study material positions: %w", err)
	}
	result := make(map[string]domain.StudyMaterialPosition, len(rows))
	for _, row := range rows {
		result[row.MaterialID] = domain.StudyMaterialPosition{BookID: row.BookID, BookStartOffset: row.CurrentBookStartOffset}
	}
	return result, nil
}

// SupersedeStudyMaterial replaces a word's current Study material after a
// correction: the record is kept for the review log, and the word has no
// current material until new material is prepared. A refresh already preparing
// the same sentence is discarded with it: the correction replaced its evidence.
// A record that is missing, foreign or already superseded is ErrNotFound.
func (s *PostgresStore) SupersedeStudyMaterial(ctx context.Context, owner, materialID string) error {
	if !validUUID(materialID) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		updated, err := q.SupersedeStudyMaterial(ctx, sqlcgen.SupersedeStudyMaterialParams{Owner: owner, ID: materialID})
		if err != nil {
			return fmt.Errorf("supersede study material: %w", err)
		}
		if updated == 0 {
			return ErrNotFound
		}
		if err := q.DeleteStudyRefreshesOfMaterial(ctx, sqlcgen.DeleteStudyRefreshesOfMaterialParams{Owner: owner, Material: materialID}); err != nil {
			return fmt.Errorf("discard refreshed study material: %w", err)
		}
		return nil
	})
}

// SupersedeUnintroducedStudyMaterial replaces a word's current Study material
// after planning found its current occurrence is not an Eligible occurrence,
// only while the word is still unintroduced: no Study progress row names its
// identity. A learner who started or graded the word after planning read
// progress keeps its material and this reports false, so the correction check
// owns it (spec #4401, ADR 0134 §6). A refresh already preparing the same
// sentence is discarded with the replaced material. A material that is
// missing, foreign or already superseded is ErrNotFound.
func (s *PostgresStore) SupersedeUnintroducedStudyMaterial(ctx context.Context, owner, materialID string) (bool, error) {
	if !validUUID(materialID) {
		return false, ErrNotFound
	}
	superseded := false
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		got, err := q.SupersedeUnintroducedStudyMaterial(ctx, sqlcgen.SupersedeUnintroducedStudyMaterialParams{Owner: owner, ID: materialID})
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNotFound
		}
		if err != nil {
			return fmt.Errorf("supersede unintroduced study material: %w", err)
		}
		superseded = got
		if !superseded {
			return nil
		}
		if err := q.DeleteStudyRefreshesOfMaterial(ctx, sqlcgen.DeleteStudyRefreshesOfMaterialParams{Owner: owner, Material: materialID}); err != nil {
			return fmt.Errorf("discard refreshed study material: %w", err)
		}
		return nil
	})
	return superseded, err
}

// RestoreStudyMaterial returns a word whose material was replaced to that
// material, ending any replacement it has: the word is reviewed in the record
// it was introduced in again. Its progress and learned meaning were never
// touched, so nothing else changes. A material that is current already is
// left as it is; a missing or foreign word is ErrNotFound.
//
// The word is locked first, as an Undo of a report locks it, and restored only
// while its progress still names word.MaterialID: a word an Undo or a
// completed re-introduction moved on since it was read is left as it is.
func (s *PostgresStore) RestoreStudyMaterial(ctx context.Context, owner string, word domain.StudyProgress) error {
	if !validUUID(word.ID) || !validUUID(word.MaterialID) {
		return ErrNotFound
	}
	return retryCurrentStudyMaterialConflict(func() error {
		return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
			q := sqlcgen.New(tx)
			locked, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: word.ID})
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			if err != nil {
				return fmt.Errorf("lock study progress: %w", err)
			}
			if locked.MaterialID != word.MaterialID {
				return nil
			}
			return makeStudyMaterialCurrent(ctx, q, owner, word.StudyItem, word.MaterialID)
		})
	})
}

// makeStudyMaterialCurrent makes the Study item's material materialID its
// current material again, superseding any other current material of the item.
//
// Preparation may reserve a replacement between the two statements: the
// reservation is not visible to the first, and the second then collides with
// it on study_material_current_word_idx. The caller's transaction fails, and
// retryCurrentStudyMaterialConflict runs it again, when the replacement is
// visible and superseded (#3143).
func makeStudyMaterialCurrent(ctx context.Context, q *sqlcgen.Queries, owner string, item domain.StudyItem, materialID string) error {
	if _, err := q.SupersedeOtherCurrentStudyMaterialOfWord(ctx, sqlcgen.SupersedeOtherCurrentStudyMaterialOfWordParams{
		Owner: owner, ItemKind: item.ItemKind.String(), Language: item.Language, CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS),
		LexicalDiscriminator: item.LexicalDiscriminator, Keep: materialID,
	}); err != nil {
		return fmt.Errorf("supersede replacement material: %w", err)
	}
	if _, err := q.UnsupersedeStudyMaterial(ctx, sqlcgen.UnsupersedeStudyMaterialParams{Owner: owner, ID: materialID}); err != nil {
		return fmt.Errorf("restore study material: %w", err)
	}
	return nil
}

// currentStudyMaterialAttempts bounds how often a restore runs again after a
// replacement was reserved meanwhile. Each attempt sees every reservation
// committed before it, so a second one fails only if yet another replacement
// is reserved in its own window.
const currentStudyMaterialAttempts = 3

// retryCurrentStudyMaterialConflict runs a transaction that makes a Study
// material current again, and runs it again while it fails because a
// replacement was reserved meanwhile.
func retryCurrentStudyMaterialConflict(run func() error) error {
	for attempt := 1; ; attempt++ {
		err := run()
		if attempt == currentStudyMaterialAttempts || !isCurrentStudyMaterialConflict(err) {
			return err
		}
	}
}

// isCurrentStudyMaterialConflict reports whether err is a second current
// material of one Study item.
func isCurrentStudyMaterialConflict(err error) bool {
	var pgErr *pgconn.PgError
	return errors.As(err, &pgErr) && pgErr.Code == "23505" && pgErr.ConstraintName == "study_material_current_word_idx"
}

// SetStudyWordWithdrawn withdraws a word by a correction at now, or returns it
// when withdrawn is false. Its progress is kept either way, and a withdrawal
// removes the word's active entries from the day's daily plan (ADR 0193 §7). A
// word already in that state is left as it is; a missing or foreign word is
// ErrNotFound. A withdrawal queues the check of the learner's withdrawn words
// in the same transaction; see SetStudyWithdrawalReviewEnqueuer.
func (s *PostgresStore) SetStudyWordWithdrawn(ctx context.Context, owner, progressID string, withdrawn bool, now time.Time) error {
	if !validUUID(progressID) {
		return ErrNotFound
	}
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		progress, err := q.LockStudyProgress(ctx, sqlcgen.LockStudyProgressParams{Owner: owner, ID: progressID})
		if err != nil {
			if errors.Is(err, pgx.ErrNoRows) {
				return ErrNotFound
			}
			return fmt.Errorf("get study progress: %w", err)
		}
		stamp := pgtype.Timestamptz{Time: now.UTC(), Valid: withdrawn}
		changed, err := q.SetStudyProgressWithdrawn(ctx, sqlcgen.SetStudyProgressWithdrawnParams{Owner: owner, ID: progressID, WithdrawnAt: stamp})
		if err != nil {
			return fmt.Errorf("set study word withdrawn: %w", err)
		}
		if !withdrawn || changed == 0 {
			return nil
		}
		if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, progress.Language,
			studyItemOfPlanIdentity(progress.ItemKind, progress.Language, progress.CanonicalLemma, progress.Upos, progress.LexicalDiscriminator),
			domain.StudyDayPlanRemovedWithdrawn, now); err != nil {
			return err
		}
		return s.queueStudyWithdrawalReviewTx(ctx, tx, owner, progress.Language)
	})
}

// CompleteStudyReintroductions moves each word whose replacement Study
// material is ready onto it: the new Gloss becomes the learned meaning and the
// word is marked corrected at now, with its FSRS state untouched. A word whose
// replacement material cannot be prepared has no usable occurrence left and is
// withdrawn, its active daily plan entries leaving with reason withdrawn, and
// the check of the learner's withdrawn words is queued in the same transaction.
func (s *PostgresStore) CompleteStudyReintroductions(ctx context.Context, owner, language string, now time.Time) error {
	language = canonicalization.NormalizeLanguage(language)
	return withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		q := sqlcgen.New(tx)
		if _, err := q.CompleteStudyReintroductions(ctx, sqlcgen.CompleteStudyReintroductionsParams{Owner: owner, Language: language, Now: now.UTC()}); err != nil {
			return fmt.Errorf("complete study reintroductions: %w", err)
		}
		withdrawn, err := q.WithdrawUnpreparableStudyReintroductions(ctx, sqlcgen.WithdrawUnpreparableStudyReintroductionsParams{Owner: owner, Language: language, Now: now.UTC()})
		if err != nil {
			return fmt.Errorf("withdraw unpreparable study reintroductions: %w", err)
		}
		if len(withdrawn) == 0 {
			return nil
		}
		for _, row := range withdrawn {
			identity := studyItemOfPlanIdentity(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
			if err := removeStudyDayPlanItemsForIdentityTx(ctx, q, owner, row.Language, identity, domain.StudyDayPlanRemovedWithdrawn, now); err != nil {
				return err
			}
		}
		return s.queueStudyWithdrawalReviewTx(ctx, tx, owner, language)
	})
}

// StudyOccurrenceLocator completes an occurrence with its locator: the unit and
// token span an Analysis update carries decisions across runs by. A token that
// no longer exists is ErrNotFound.
func (s *PostgresStore) StudyOccurrenceLocator(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error) {
	if !validUUID(ref.AnalysisRunID) || !validUUID(ref.CorpusID) {
		return domain.StudyOccurrenceRef{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyOccurrenceLocator(ctx, sqlcgen.GetStudyOccurrenceLocatorParams{
		Owner: owner, AnalysisRun: ref.AnalysisRunID, Corpus: ref.CorpusID, SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudyOccurrenceRef{}, ErrNotFound
	}
	if err != nil {
		return domain.StudyOccurrenceRef{}, fmt.Errorf("get study occurrence locator: %w", err)
	}
	ref.UnitID, ref.StartOffset, ref.EndOffset = row.UnitID, row.StartOffset, row.EndOffset
	return ref, nil
}

// StudyOccurrenceSentence returns the same token in the Book's current analysis
// with the sentence holding it, found by ref's locator: the unit and source span
// an Analysis update carries decisions across runs by (ADR 0126). A token the
// current analysis does not hold is ErrNotFound.
func (s *PostgresStore) StudyOccurrenceSentence(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudySentence, error) {
	if !validUUID(ref.BookID) || ref.UnitID == "" {
		return domain.StudySentence{}, ErrNotFound
	}
	row, err := sqlcgen.New(s.pool).GetStudyOccurrenceSentence(ctx, sqlcgen.GetStudyOccurrenceSentenceParams{
		Owner: owner, Book: ref.BookID, UnitID: ref.UnitID, StartOffset: ref.StartOffset, EndOffset: ref.EndOffset,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.StudySentence{}, ErrNotFound
	}
	if err != nil {
		return domain.StudySentence{}, fmt.Errorf("get study occurrence sentence: %w", err)
	}
	return domain.StudySentence{
		Occurrence: domain.StudyOccurrenceRef{
			BookID: ref.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
			UnitID: row.UnitID, StartOffset: row.StartOffset, EndOffset: row.EndOffset,
		},
		Text: row.SentenceText,
	}, nil
}

// GetStudyPinnedOccurrence returns the occurrence a refresh's pinned source
// names, in the Book's current analysis: the same token found by its locator,
// with the sentence holding it, its book offset, citations and speaker-label
// restrictions. A token the current analysis does not hold, or one no longer in
// a Book in the language, is ErrNotFound. It is what the material preparation
// job prepares a refresh from instead of choosing a Representative sentence
// (ADR 0154).
func (s *PostgresStore) GetStudyPinnedOccurrence(ctx context.Context, owner, language string, source domain.StudyOccurrenceRef) (domain.ConcordanceResultOccurrence, error) {
	located, err := s.StudyOccurrenceLocator(ctx, owner, source)
	if err != nil {
		return domain.ConcordanceResultOccurrence{}, err
	}
	if !validUUID(located.BookID) || located.UnitID == "" {
		return domain.ConcordanceResultOccurrence{}, ErrNotFound
	}
	language = canonicalization.NormalizeLanguage(language)
	rows, err := sqlcgen.New(s.pool).ListStudySourceTokens(ctx, sqlcgen.ListStudySourceTokensParams{
		Owner: owner, Language: language, Book: located.BookID, AnalysisRun: located.AnalysisRunID,
		SentenceOrdinal: located.SentenceOrdinal, TokenOrdinal: located.TokenOrdinal,
		UnitID: located.UnitID, StartOffset: located.StartOffset, EndOffset: located.EndOffset,
	})
	if err != nil {
		return domain.ConcordanceResultOccurrence{}, fmt.Errorf("list study source tokens: %w", err)
	}
	for _, row := range rows {
		if row.UnitID != located.UnitID || row.UnitStartOffset != located.StartOffset || row.UnitEndOffset != located.EndOffset {
			continue
		}
		return s.studySourceOccurrenceOf(ctx, owner, row)
	}
	return domain.ConcordanceResultOccurrence{}, ErrNotFound
}

// RelocateStudyMaterial names the occurrence a word's ready, current material
// now comes from, after an Analysis update re-published it in a new run. The
// sentence, Gloss and translation are kept.
func (s *PostgresStore) RelocateStudyMaterial(ctx context.Context, owner, materialID string, ref domain.StudyOccurrenceRef) error {
	if !validUUID(materialID) || !validUUID(ref.AnalysisRunID) || !validUUID(ref.CorpusID) {
		return ErrNotFound
	}
	updated, err := sqlcgen.New(s.pool).RelocateStudyMaterial(ctx, sqlcgen.RelocateStudyMaterialParams{
		Owner: owner, ID: materialID, AnalysisRun: uuidArg(ref.AnalysisRunID), Corpus: uuidArg(ref.CorpusID),
		SentenceOrdinal: pgtype.Int8{Int64: ref.SentenceOrdinal, Valid: true}, TokenOrdinal: pgtype.Int8{Int64: ref.TokenOrdinal, Valid: true},
	})
	if err != nil {
		return fmt.Errorf("relocate study material: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// ClearStudyMaterialReadingEvidenceTx marks a pending material as an attempt in
// progress: a retry that changed reading evidence triggered counts again in the
// preparation window until its job records a new outcome or waits again (spec
// #3261, issue #3315). It runs in the enqueueing transaction, so a failed
// enqueue cannot leave the record looking in progress.
func (s *PostgresStore) ClearStudyMaterialReadingEvidenceTx(ctx context.Context, tx pgx.Tx, owner, materialID string) error {
	updated, err := tx.Exec(ctx, `
UPDATE study_material
   SET reading_evidence_fingerprint = NULL, updated_at = now()
 WHERE owner_id = $1 AND id = $2 AND state = 'pending'`, owner, materialID)
	if err != nil {
		return fmt.Errorf("clear study material reading evidence: %w", err)
	}
	if updated.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStudyMaterialReadingEvidence records the reading evidence a preparation
// attempt was made against on a pending record whose only passing sentences lay
// outside Read text, so planning skips the waiting item while the evidence is
// unchanged (spec #3261, issue #3314). A record that is missing or no longer
// pending is ErrNotFound.
func (s *PostgresStore) SetStudyMaterialReadingEvidence(ctx context.Context, owner, materialID, evidence string) error {
	if !validUUID(materialID) {
		return ErrNotFound
	}
	updated, err := sqlcgen.New(s.pool).SetStudyMaterialReadingEvidence(ctx, sqlcgen.SetStudyMaterialReadingEvidenceParams{Owner: owner, ID: materialID, Evidence: pgtype.Text{String: evidence, Valid: true}})
	if err != nil {
		return fmt.Errorf("set study material reading evidence: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}

// SetStudyMaterialEvidence records the occurrences a preparation attempt saw
// on a pending record, before it is found unpreparable. A record that is
// missing or no longer pending is ErrNotFound.
func (s *PostgresStore) SetStudyMaterialEvidence(ctx context.Context, owner, materialID, evidence string) error {
	if !validUUID(materialID) {
		return ErrNotFound
	}
	updated, err := sqlcgen.New(s.pool).SetStudyMaterialEvidence(ctx, sqlcgen.SetStudyMaterialEvidenceParams{Owner: owner, ID: materialID, Evidence: evidence})
	if err != nil {
		return fmt.Errorf("set study material evidence: %w", err)
	}
	if updated == 0 {
		return ErrNotFound
	}
	return nil
}
