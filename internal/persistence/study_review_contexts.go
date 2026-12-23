package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyReviewContexts returns the learner's Review contexts, oldest first:
// all of a language's when progressID is empty, or one word's. A disagreeing
// context is included as evidence; the card shows only agreeing, unused ones.
// An unused agreeing context is removed when its sentence changed under an
// Analysis update, its Learned meaning changed after it was created, its token
// no longer identifies the word or its current token is not Eligible
// vocabulary, so its occurrence can be assessed again (ADR 0157 §10, ADR 0180
// §1). A used context stays as
// history.
func (s *PostgresStore) ListStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	contexts, err := s.allStudyReviewContexts(ctx, owner, language, progressID)
	if err != nil {
		return nil, err
	}
	contexts, err = s.checkedStudyReviewContexts(ctx, owner, language, progressID, contexts)
	if err != nil {
		return nil, err
	}
	return s.retiredStudyReviewContexts(ctx, owner, contexts)
}

// listStudyReviewContextsForPlan reads the language's Review contexts for plan
// creation inside the caller's transaction, without the unused-context repair
// writes a Study page makes. Only used contexts need their current Book offset,
// because a Production sentence is chosen from used contexts.
func (s *PostgresStore) listStudyReviewContextsForPlan(ctx context.Context, owner, language string) ([]domain.ReviewContext, error) {
	contexts, err := s.allStudyReviewContexts(ctx, owner, language, "")
	if err != nil {
		return nil, err
	}
	if len(contexts) == 0 {
		return contexts, nil
	}
	sentences, err := s.studyReviewContextSentences(ctx, owner, language, "")
	if err != nil {
		return nil, err
	}
	for i := range contexts {
		if contexts[i].Used {
			contexts[i].BookStartOffset = usedContextBookStartOffset(sentences, contexts[i].ID)
		}
	}
	return s.retiredStudyReviewContexts(ctx, owner, contexts)
}

// retiredStudyReviewContexts marks the contexts whose sentence an
// Unsuitable-context report retired for the word (ADR 0157 §12), in every run
// the retirement is known in. It reads the retirements from the reports, so a
// sentence carried to a new analysis stays retired.
func (s *PostgresStore) retiredStudyReviewContexts(ctx context.Context, owner string, contexts []domain.ReviewContext) ([]domain.ReviewContext, error) {
	if len(contexts) == 0 {
		return contexts, nil
	}
	words := make([]string, 0, len(contexts))
	seen := map[string]bool{}
	for _, item := range contexts {
		if !seen[item.ProgressID] {
			seen[item.ProgressID] = true
			words = append(words, item.ProgressID)
		}
	}
	identities, err := s.studyProgressIdentities(ctx, owner, words)
	if err != nil {
		return nil, err
	}
	languages := map[string]bool{}
	for _, identity := range identities {
		languages[identity.Language] = true
	}
	retired := map[domain.StudyItem][]domain.StudyOccurrenceRef{}
	for language := range languages {
		byIdentity, err := s.retiredStudyOccurrencesByIdentity(ctx, owner, language)
		if err != nil {
			return nil, err
		}
		maps.Copy(retired, byIdentity)
	}
	for i := range contexts {
		identity, ok := identities[contexts[i].ProgressID]
		if !ok {
			continue
		}
		contexts[i].Retired = domain.RetiredStudyOccurrence(retired[identity], contexts[i].Source())
	}
	return contexts, nil
}

// studyProgressIdentities maps the named Study progress rows to their word
// identities, so retirement is looked up by identity rather than progress row
// (a report whose word's progress row is gone still retires its sentence).
func (s *PostgresStore) studyProgressIdentities(ctx context.Context, owner string, progressIDs []string) (map[string]domain.StudyItem, error) {
	rows, err := s.queries().ListStudyProgressIdentities(ctx, sqlcgen.ListStudyProgressIdentitiesParams{Owner: owner, Progress: progressIDs})
	if err != nil {
		return nil, fmt.Errorf("list study progress identities: %w", err)
	}
	identities := make(map[string]domain.StudyItem, len(rows))
	for _, row := range rows {
		identities[row.ProgressID] = domain.StudyItem{
			ItemKind: studyItemKind(row.ItemKind), Language: row.Language,
			CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
			LexicalDiscriminator: row.LexicalDiscriminator,
		}
	}
	return identities, nil
}

// retiredStudyOccurrencesByIdentity reads the retirements of the owner's words
// in one study language, keyed by the word's vocabulary identity: the
// Unsuitable-context reports not ended as undone, in every run each sentence
// is known in.
func (s *PostgresStore) retiredStudyOccurrencesByIdentity(ctx context.Context, owner, language string) (map[domain.StudyItem][]domain.StudyOccurrenceRef, error) {
	rows, err := s.queries().ListRetiredStudyReportsOfLanguage(ctx, sqlcgen.ListRetiredStudyReportsOfLanguageParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, wrapRetiredReports(err)
	}
	byIdentity := map[domain.StudyItem][]domain.StudyReport{}
	for _, report := range studyReportsFromRows(rows) {
		byIdentity[report.StudyItem] = append(byIdentity[report.StudyItem], report)
	}
	retired := make(map[domain.StudyItem][]domain.StudyOccurrenceRef, len(byIdentity))
	for identity, list := range byIdentity {
		retired[identity] = s.locatedReportSources(ctx, owner, list)
	}
	return retired, nil
}

// allStudyReviewContexts lists every stored context, as it was written.
func (s *PostgresStore) allStudyReviewContexts(ctx context.Context, owner, language, progressID string) ([]domain.ReviewContext, error) {
	rows, err := s.queries().ListStudyReviewContexts(ctx, sqlcgen.ListStudyReviewContextsParams{
		Owner: owner, Language: language, Progress: progressID,
	})
	if err != nil {
		return nil, fmt.Errorf("list study review contexts: %w", err)
	}
	contexts := make([]domain.ReviewContext, 0, len(rows))
	for _, row := range rows {
		item := domain.ReviewContext{
			ID: row.ID, OwnerID: owner, ProgressID: row.ProgressID, ItemKind: studyItemKind(row.ItemKind),
			Agreement: domain.LearnedMeaningAgreement(row.Agreement), Reason: domain.LearnedMeaningReason(row.Reason),
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
			Sentence: row.Sentence, TargetWord: row.TargetWord, Gloss: row.Gloss, SentenceTranslation: row.SentenceTranslation,
			Form:                 domain.StudyContextForm{Surface: row.FormSurface, Features: row.FormFeatures, Split: row.FormSplit},
			MatchedTokenOrdinals: matchedTokenOrdinals(row.MatchedTokenOrdinals),
			RankingStep:          row.RankingStep,
			Cited:                domain.StudyCitations{SenseIDs: row.CitedSenseIds, EntryIDs: row.CitedEntryIds, DictionaryPin: row.DictionaryPin},
			Used:                 row.Used,
			CreatedAt:            row.CreatedAt,
		}
		if err := json.Unmarshal(row.SentenceTranslationTargets, &item.SentenceTranslationTargets); err != nil {
			return nil, fmt.Errorf("decode review context targets: %w", err)
		}
		contexts = append(contexts, item)
	}
	return contexts, nil
}

// checkedStudyReviewContexts removes an unused agreeing context when its
// stored sentence no longer holds its token in the Book's current analysis,
// when its agreement was judged against a Learned meaning that changed after it
// was created, when its token no longer identifies the word or when its current
// token is not Eligible vocabulary (ADR 0157 §10, ADR 0180 §1). Removing it
// frees the occurrence to be assessed again. A used context is kept exactly as it was written, but where its
// sentence sits in the Book's reading order is still derived on read, so a
// Production card can keep it inside Read text.
func (s *PostgresStore) checkedStudyReviewContexts(ctx context.Context, owner, language, progressID string, contexts []domain.ReviewContext) ([]domain.ReviewContext, error) {
	if len(contexts) == 0 {
		return contexts, nil
	}
	sentences, err := s.studyReviewContextSentences(ctx, owner, language, progressID)
	if err != nil {
		return nil, err
	}
	kept := contexts[:0]
	for i := range contexts {
		item := &contexts[i]
		if item.Used || item.Agreement != domain.LearnedMeaningAgrees {
			item.BookStartOffset = usedContextBookStartOffset(sentences, item.ID)
			kept = append(kept, *item)
			continue
		}
		current, ok := sentences[item.ID]
		if !ok {
			kept = append(kept, *item)
			continue
		}
		remove, err := s.checkStudyReviewContext(ctx, owner, item, current)
		if err != nil {
			return nil, err
		}
		if !remove {
			kept = append(kept, *item)
		}
	}
	return kept, nil
}

// usedContextBookStartOffset is where a used context's sentence sits in its
// Book's reading order now, or -1 when the current analysis no longer holds it.
// -1 lies outside every Read text, so a Production card never shows a sentence
// whose place in the current analysis is unknown (CONTEXT.md, Read text, spec
// #3505).
func usedContextBookStartOffset(sentences map[string]studyReviewContextSentence, id string) int64 {
	current, ok := sentences[id]
	if !ok || !current.found() {
		return -1
	}
	return current.currentBookStartOffset
}

// checkStudyReviewContext decides one unused agreeing context against the
// sentence holding its token now and the meaning it was judged against, moving
// an unchanged sentence onto the new analysis, or reporting that the context
// must be removed so its occurrence can be assessed again.
func (s *PostgresStore) checkStudyReviewContext(ctx context.Context, owner string, item *domain.ReviewContext, current studyReviewContextSentence) (bool, error) {
	if current.meaningStale() || !current.found() || !current.identifies() || !current.eligible() {
		// The Learned meaning changed after the context was judged, the
		// current analysis does not hold the token at all, the token no
		// longer belongs to the word (a Lemma correction, an Occurrence
		// exclusion or an Analysis update changed its identity), or the token
		// is not Eligible vocabulary (a separable verb particle). Either way
		// the context is stale.
		return true, s.removeStudyReviewContext(ctx, owner, item.ID)
	}
	ref, action := domain.ReviewStudySentence(current.evidence(item.Sentence))
	switch action {
	case domain.StudyRefreshNone:
		item.BookStartOffset = current.currentBookStartOffset
		return false, nil
	case domain.StudyRefreshRefresh:
		return true, s.removeStudyReviewContext(ctx, owner, item.ID)
	case domain.StudyRefreshRelocate:
		if err := s.RelocateStudyReviewContext(ctx, owner, item.ID, ref); err != nil {
			return false, err
		}
		item.AnalysisRunID, item.CorpusID = ref.AnalysisRunID, ref.CorpusID
		item.SentenceOrdinal, item.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
		item.BookStartOffset = current.currentBookStartOffset
	}
	return false, nil
}

// removeStudyReviewContext deletes one unused context so its occurrence can be
// assessed again. A used context is never removed.
func (s *PostgresStore) removeStudyReviewContext(ctx context.Context, owner, id string) error {
	if _, err := sqlcgen.New(s.pool).DeleteStudyReviewContext(ctx, sqlcgen.DeleteStudyReviewContextParams{Owner: owner, ID: id}); err != nil {
		return fmt.Errorf("delete study review context: %w", err)
	}
	return nil
}

// studyReviewContextSentence is one stored context's place in the current
// analysis, read for every context at once. The query omits the Book and source
// run, which the context item already carries.
type studyReviewContextSentence struct {
	agreement          domain.LearnedMeaningAgreement
	createdAt          time.Time
	meaningRefreshedAt time.Time
	correctedAt        time.Time
	sentence           string
	source             domain.StudyOccurrenceRef
	current            domain.StudyOccurrenceRef
	currentSentence    string
	// currentBookStartOffset is where the current token sits in its Book's
	// reading order, so the card can keep the context inside Read text.
	currentBookStartOffset int64
	// item is the word the context belongs to; effectiveLemma, upos,
	// dependency and excluded are the current token's identity and facts under
	// current decisions.
	item           domain.StudyItem
	effectiveLemma string
	upos           domain.UPOS
	dependency     string
	excluded       bool
}

// identifies reports whether the current token still belongs to the context's
// word, by the rule Study material is held to.
func (row studyReviewContextSentence) identifies() bool {
	return domain.StudyOccurrenceIdentifies(row.item, row.excluded, row.effectiveLemma, row.upos)
}

// eligible reports whether the current token is Eligible vocabulary for the
// context's word, by the one domain rule (ADR 0180 §1). An Idiom's occurrence
// is a matched word, not a vocabulary identity, so eligibility leaves it alone.
func (row studyReviewContextSentence) eligible() bool {
	if row.item.IsIdiom() {
		return true
	}
	return domain.OccurrenceEligible(row.item.Language, row.effectiveLemma, row.upos, row.dependency)
}

// found reports whether the current analysis holds the context's token, found
// by its locator. A token it does not hold is left to the correction check.
func (row studyReviewContextSentence) found() bool { return row.current.AnalysisRunID != "" }

// meaningStale reports whether the context's agreement was judged against a
// Learned meaning that changed after it was created. A refresh and a corrected
// re-introduction each time the change; the later of the two decides. Only
// agreeing contexts are shown; a disagreeing one stays as evidence.
func (row studyReviewContextSentence) meaningStale() bool {
	if row.agreement != domain.LearnedMeaningAgrees {
		return false
	}
	changedAt := row.meaningRefreshedAt
	if row.correctedAt.After(changedAt) {
		changedAt = row.correctedAt
	}
	return !changedAt.IsZero() && row.createdAt.Before(changedAt)
}

// evidence is this context's sentence with the occurrence the current analysis
// holds for it.
func (row studyReviewContextSentence) evidence(sentence string) domain.StudySentenceEvidence {
	return domain.StudySentenceEvidence{
		Source: row.source, Current: row.current, Sentence: sentence, CurrentSentence: row.currentSentence,
	}
}

// studyReviewContextSentences reads every context's current sentence in one
// set-based query, for the whole language or for one word's contexts.
func (s *PostgresStore) studyReviewContextSentences(ctx context.Context, owner, language, progressID string) (map[string]studyReviewContextSentence, error) {
	rows, err := s.queries().ListStudyReviewContextCurrentSentences(ctx, sqlcgen.ListStudyReviewContextCurrentSentencesParams{
		Owner: owner, Language: language, Progress: progressID,
	})
	if err != nil {
		return nil, fmt.Errorf("list study review context sentences: %w", err)
	}
	result := make(map[string]studyReviewContextSentence, len(rows))
	for _, row := range rows {
		result[row.ContextID] = studyReviewContextSentence{
			agreement:          domain.LearnedMeaningAgreement(row.Agreement),
			createdAt:          row.CreatedAt,
			meaningRefreshedAt: epochAsZero(row.MeaningRefreshedAt),
			correctedAt:        epochAsZero(row.CorrectedAt),
			sentence:           row.Sentence,
			source: domain.StudyOccurrenceRef{
				BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
				SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
				UnitID: row.SourceUnitID, StartOffset: row.SourceStartOffset, EndOffset: row.SourceEndOffset,
			},
			current: domain.StudyOccurrenceRef{
				BookID: row.BookID, AnalysisRunID: row.CurrentAnalysisRunID, CorpusID: row.CurrentCorpusID,
				SentenceOrdinal: row.CurrentSentenceOrdinal, TokenOrdinal: row.CurrentTokenOrdinal,
				UnitID: row.CurrentUnitID, StartOffset: row.CurrentStartOffset, EndOffset: row.CurrentEndOffset,
			},
			currentSentence:        row.CurrentSentenceText,
			currentBookStartOffset: row.CurrentBookStartOffset,
			item: domain.StudyItem{
				ItemKind: studyItemKind(row.ItemKind), Language: row.ItemLanguage,
				CanonicalLemma: row.ItemLemma, UPOS: domain.UPOS(row.ItemUpos),
			},
			effectiveLemma: row.EffectiveLemma,
			upos:           domain.UPOS(row.CurrentUpos),
			dependency:     row.CurrentDependency,
			excluded:       row.Excluded,
		}
	}
	return result, nil
}

// RelocateStudyReviewContext names the occurrence a context's unchanged
// sentence now comes from in the Book's current analysis. The sentence, Gloss
// and translation are kept. A target occurrence the word already has a context
// for keeps the earlier row.
func (s *PostgresStore) RelocateStudyReviewContext(ctx context.Context, owner, contextID string, ref domain.StudyOccurrenceRef) error {
	if !validUUID(contextID) || !validUUID(ref.AnalysisRunID) || !validUUID(ref.CorpusID) {
		return ErrNotFound
	}
	_, err := sqlcgen.New(s.pool).RelocateStudyReviewContext(ctx, sqlcgen.RelocateStudyReviewContextParams{
		Owner: owner, ID: contextID, AnalysisRun: ref.AnalysisRunID, Corpus: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
	})
	if err != nil {
		return fmt.Errorf("relocate study review context: %w", err)
	}
	return nil
}

// NextStudyReviewContext returns the next usable Review context of a word:
// ready (agreeing, unused, not retired) and in Read text now
// (ADR 0157 §5, spec #3349), in rank order (domain.NextReadyReviewContext). ok
// is false when the word has none.
func (s *PostgresStore) NextStudyReviewContext(ctx context.Context, owner string, progress domain.StudyProgress, language string) (domain.ReviewContext, bool, error) {
	contexts, err := s.ListStudyReviewContexts(ctx, owner, "", progress.ID)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	read, err := s.StudyReadText(ctx, owner, language)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	shown, err := s.studyWordEvidenceForms(ctx, owner, progress)
	if err != nil {
		return domain.ReviewContext{}, false, err
	}
	next, ok := domain.NextReadyReviewContext(language, contexts, read, shown)
	return next, ok, nil
}

// DatabaseNow returns the database clock's current time. A Review-context scan
// is dated with it, so the scan time and the Corpus change times it is compared
// with share one clock (#2820).
func (s *PostgresStore) DatabaseNow(ctx context.Context) (time.Time, error) {
	now, err := sqlcgen.New(s.pool).GetDatabaseNow(ctx)
	if err != nil {
		return time.Time{}, fmt.Errorf("get database now: %w", err)
	}
	return now, nil
}

// RecordStudyReviewContextExhausted records that a scan of the word, begun at
// scannedAt, found no unassessed Review-context candidate in the Corpus
// (ADR 0157 §9). It returns ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyReviewContextExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error {
	if !validUUID(progressID) {
		return ErrNotFound
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: progressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	if err := q.UpsertStudyReviewContextScan(ctx, sqlcgen.UpsertStudyReviewContextScanParams{Owner: owner, Progress: progressID, ExhaustedAt: scannedAt}); err != nil {
		return fmt.Errorf("record study review context exhausted: %w", err)
	}
	return nil
}

// ListStudyReviewContextScans returns the recorded Review-context scans of the
// learner's words in the study language, each with the word's last lapse (the
// zero time when it never lapsed).
func (s *PostgresStore) ListStudyReviewContextScans(ctx context.Context, owner, language string) ([]domain.ReviewContextScan, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyReviewContextScans(ctx, sqlcgen.ListStudyReviewContextScansParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study review context scans: %w", err)
	}
	scans := make([]domain.ReviewContextScan, 0, len(rows))
	for _, row := range rows {
		scans = append(scans, domain.ReviewContextScan{ProgressID: row.ProgressID, ExhaustedAt: row.ExhaustedAt, LastLapseAt: epochAsZero(row.LastLapseAt)})
	}
	return scans, nil
}

// RecordStudyReviewContext stores one assessed occurrence of a word. It returns
// domain.ErrReviewContextNotStored when the occurrence was already assessed,
// and ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyReviewContext(ctx context.Context, owner string, record domain.ReviewContextRecord) error {
	if !validUUID(record.ProgressID) || !validUUID(record.BookID) || !validUUID(record.AnalysisRunID) || !validUUID(record.CorpusID) {
		return ErrNotFound
	}
	if record.RankingStep < 1 || record.RankingStep > 4 {
		return fmt.Errorf("record study review context: ranking step %d is not 1-4", record.RankingStep)
	}
	reason, ok := domain.ParseLearnedMeaningReason(string(record.Reason))
	if !ok || reason.Agreement() != record.Agreement {
		return fmt.Errorf("record study review context: reason %q does not give agreement %q", record.Reason, record.Agreement)
	}
	targets := record.SentenceTranslationTargets
	if targets == nil {
		targets = []string{}
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return fmt.Errorf("encode review context targets: %w", err)
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: record.ProgressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	_, err = q.InsertStudyReviewContext(ctx, sqlcgen.InsertStudyReviewContextParams{
		Owner: owner, Progress: record.ProgressID, Agreement: string(record.Agreement), Reason: string(record.Reason),
		Book: record.BookID, AnalysisRun: record.AnalysisRunID, Corpus: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss, SentenceTranslation: record.SentenceTranslation,
		SentenceTranslationTargets: encoded,
		CitedSenseIds:              nonNilStrings(record.Cited.SenseIDs), CitedEntryIds: nonNilStrings(record.Cited.EntryIDs), DictionaryPin: record.Cited.DictionaryPin,
		FormSurface: record.Form.Surface, FormFeatures: record.Form.Features, FormSplit: record.Form.Split,
		MatchedTokenOrdinals: matchedOrdinalsArg(record.MatchedTokenOrdinals),
		RankingStep:          record.RankingStep,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrReviewContextNotStored
	}
	if err != nil {
		return fmt.Errorf("record study review context: %w", err)
	}
	return nil
}

func wrapRetiredReports(err error) error {
	if err != nil {
		return fmt.Errorf("list retired study reports: %w", err)
	}
	return nil
}
