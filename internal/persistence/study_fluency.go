package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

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
		Owner: owner, ItemKind: item.ItemKind.String(), Language: item.Language, CanonicalLemma: item.CanonicalLemma, Upos: item.UPOS, LexicalDiscriminator: item.LexicalDiscriminator,
	})
	if err != nil {
		return domain.StudyProgress{}, fmt.Errorf("check study hold: %w", err)
	}
	item.Held = held
	return item, nil
}

// ListStudyFluencyContexts returns every shown Fluency context of the learner's
// words in the study language, with when each was last answered. A context in a
// sentence the learner retired, whose sentence an Analysis update changed, or
// whose agreement was judged against an earlier Learned meaning is left out and
// its slot freed. Contexts that disagree with the learned meaning are included;
// the domain shows only the agreeing ones.
func (s *PostgresStore) ListStudyFluencyContexts(ctx context.Context, owner, language string) ([]domain.FluencyContext, error) {
	contexts, err := s.allStudyFluencyContexts(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	return s.visibleFluencyContexts(ctx, owner, language, contexts)
}

// allStudyFluencyContexts lists every stored context, retired ones included.
func (s *PostgresStore) allStudyFluencyContexts(ctx context.Context, owner, language string) ([]domain.FluencyContext, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyFluencyContexts(ctx, sqlcgen.ListStudyFluencyContextsParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study fluency contexts: %w", err)
	}
	answers, err := sqlcgen.New(s.pool).ListStudyFluencyContextResponses(ctx, sqlcgen.ListStudyFluencyContextResponsesParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study fluency context responses: %w", err)
	}
	responses := map[string][]domain.FluencyResponseEvent{}
	for _, answer := range answers {
		responses[answer.ContextID] = append(responses[answer.ContextID], domain.FluencyResponseEvent{Response: domain.FluencyResponse(answer.Response), At: answer.RespondedAt})
	}
	contexts := make([]domain.FluencyContext, 0, len(rows))
	for _, row := range rows {
		item := domain.FluencyContext{
			ID: row.ID, OwnerID: owner, ProgressID: row.ProgressID, ItemKind: studyItemKind(row.ItemKind), Agreement: domain.FluencyAgreement(row.Agreement), Reason: domain.FluencyReason(row.Reason),
			BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID,
			SentenceOrdinal: row.SentenceOrdinal, TokenOrdinal: row.TokenOrdinal,
			Sentence: row.Sentence, TargetWord: row.TargetWord, Gloss: row.Gloss, SentenceTranslation: row.SentenceTranslation,
			Form:      domain.FluencyForm{Surface: row.FormSurface, Features: row.FormFeatures, Split: row.FormSplit},
			Cited:     domain.StudyCitations{SenseIDs: row.CitedSenseIds, EntryIDs: row.CitedEntryIds, DictionaryPin: row.DictionaryPin},
			CreatedAt: row.CreatedAt, Responses: responses[row.ID],
		}
		if err := json.Unmarshal(row.SentenceTranslationTargets, &item.SentenceTranslationTargets); err != nil {
			return nil, fmt.Errorf("decode fluency context targets: %w", err)
		}
		if row.LastResponseAt.Unix() != 0 {
			item.LastResponseAt = row.LastResponseAt
		}
		contexts = append(contexts, item)
	}
	return contexts, nil
}

// visibleFluencyContexts leaves out the contexts in a sentence the learner
// retired as the word's context (ADR 0135 §3), so a reported sentence is never
// asked about again; those whose sentence an Analysis update changed
// (ADR 0154 §6), so a fragment is never shown; and agreeing contexts whose
// meaning was judged against an earlier Learned meaning, so Fluency prepares
// contexts that agree with the meaning now in force. A context whose unchanged
// sentence moved to a new analysis is kept and names it. The contexts stay
// stored. Only the retirements of the words that have contexts are read, and
// every context's sentence comes from one set-based read.
func (s *PostgresStore) visibleFluencyContexts(ctx context.Context, owner, language string, contexts []domain.FluencyContext) ([]domain.FluencyContext, error) {
	var words []string
	seen := map[string]bool{}
	for _, item := range contexts {
		if !seen[item.ProgressID] {
			seen[item.ProgressID] = true
			words = append(words, item.ProgressID)
		}
	}
	if len(words) == 0 {
		return contexts, nil
	}
	retired, err := s.retiredFluencyContexts(ctx, owner, words)
	if err != nil {
		return nil, err
	}
	sentences, err := s.fluencyContextSentences(ctx, owner, language, "")
	if err != nil {
		return nil, err
	}
	kept := contexts[:0:0]
	for _, item := range contexts {
		current, ok := sentences[item.ID]
		if !ok {
			kept = append(kept, item)
			continue
		}
		visible, updated, err := s.visibleFluencyContext(ctx, owner, item, retired[item.ProgressID], current)
		if err != nil {
			return nil, err
		}
		if visible {
			kept = append(kept, updated)
		}
	}
	return kept, nil
}

// retiredFluencyContexts reads the retirements of the words that have contexts.
func (s *PostgresStore) retiredFluencyContexts(ctx context.Context, owner string, words []string) (map[string][]domain.StudyOccurrenceRef, error) {
	rows, err := sqlcgen.New(s.pool).ListRetiredStudyReportsOfWords(ctx, sqlcgen.ListRetiredStudyReportsOfWordsParams{Owner: owner, Progress: words})
	if err != nil {
		return nil, wrapRetiredReports(err)
	}
	byWord := map[string][]domain.StudyReport{}
	for _, report := range studyReportsFromRows(rows) {
		byWord[report.ProgressID] = append(byWord[report.ProgressID], report)
	}
	retired := make(map[string][]domain.StudyOccurrenceRef, len(byWord))
	for progress, list := range byWord {
		retired[progress] = s.locatedReportSources(ctx, owner, list)
	}
	return retired, nil
}

// visibleFluencyContext decides one context against its retirements, its
// meaning and the sentence holding its token now, moving an unchanged sentence
// onto the new analysis.
func (s *PostgresStore) visibleFluencyContext(ctx context.Context, owner string, item domain.FluencyContext, retired []domain.StudyOccurrenceRef, current fluencyContextSentence) (bool, domain.FluencyContext, error) {
	if domain.RetiredStudyOccurrence(retired, fluencyContextRef(item.BookID, item.AnalysisRunID, item.CorpusID, item.SentenceOrdinal, item.TokenOrdinal)) {
		return false, item, nil
	}
	if current.meaningStale() {
		return false, item, nil
	}
	if !current.found() {
		return true, item, nil
	}
	ref, action := domain.ReviewStudySentence(current.evidence(item.Sentence))
	if action == domain.StudyRefreshRefresh {
		return false, item, nil
	}
	if action == domain.StudyRefreshRelocate {
		if err := s.RelocateStudyFluencyContext(ctx, owner, item.ID, ref); err != nil {
			return false, item, err
		}
		item.AnalysisRunID, item.CorpusID = ref.AnalysisRunID, ref.CorpusID
		item.SentenceOrdinal, item.TokenOrdinal = ref.SentenceOrdinal, ref.TokenOrdinal
	}
	return true, item, nil
}

// fluencyContextSentence is one stored context's place in the current analysis,
// read for every context at once. The query omits the Book and source run,
// which the context item already carries.
type fluencyContextSentence struct {
	agreement          domain.FluencyAgreement
	createdAt          time.Time
	meaningRefreshedAt time.Time
	sentence           string
	source             domain.StudyOccurrenceRef
	current            domain.StudyOccurrenceRef
	currentSentence    string
}

// found reports whether the current analysis holds the context's token, found
// by its locator. A token it does not hold is left to the correction check.
func (row fluencyContextSentence) found() bool { return row.current.AnalysisRunID != "" }

// meaningStale reports whether the context's agreement was judged against a
// Learned meaning a refresh has since replaced. Only agreeing contexts are
// shown; a disagreeing one stays as evidence.
func (row fluencyContextSentence) meaningStale() bool {
	return row.agreement == domain.FluencyAgrees && !row.meaningRefreshedAt.IsZero() && row.createdAt.Before(row.meaningRefreshedAt)
}

// evidence is this context's sentence with the occurrence the current analysis
// holds for it.
func (row fluencyContextSentence) evidence(sentence string) domain.StudySentenceEvidence {
	return domain.StudySentenceEvidence{
		Source: row.source, Current: row.current, Sentence: sentence, CurrentSentence: row.currentSentence,
	}
}

// fluencyContextSentences reads every context's current sentence in one
// set-based query, for the whole language or for one word's contexts.
func (s *PostgresStore) fluencyContextSentences(ctx context.Context, owner, language, progressID string) (map[string]fluencyContextSentence, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyFluencyContextCurrentSentences(ctx, sqlcgen.ListStudyFluencyContextCurrentSentencesParams{
		Owner: owner, Language: canonicalization.NormalizeLanguage(language), Progress: progressID,
	})
	if err != nil {
		return nil, fmt.Errorf("list study fluency context sentences: %w", err)
	}
	result := make(map[string]fluencyContextSentence, len(rows))
	for _, row := range rows {
		result[row.ContextID] = fluencyContextSentence{
			agreement:          domain.FluencyAgreement(row.Agreement),
			createdAt:          row.CreatedAt,
			meaningRefreshedAt: epochAsZero(row.MeaningRefreshedAt),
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
			currentSentence: row.CurrentSentenceText,
		}
	}
	return result, nil
}

// RelocateStudyFluencyContext names the occurrence a context's unchanged
// sentence now comes from in the Book's current analysis. The sentence, Gloss
// and translation are kept; its earlier answers stay with it. A target
// occurrence the word already has a context for keeps the earlier row.
func (s *PostgresStore) RelocateStudyFluencyContext(ctx context.Context, owner, contextID string, ref domain.StudyOccurrenceRef) error {
	if !validUUID(contextID) || !validUUID(ref.AnalysisRunID) || !validUUID(ref.CorpusID) {
		return ErrNotFound
	}
	_, err := sqlcgen.New(s.pool).RelocateStudyFluencyContext(ctx, sqlcgen.RelocateStudyFluencyContextParams{
		Owner: owner, ID: contextID, AnalysisRun: ref.AnalysisRunID, Corpus: ref.CorpusID,
		SentenceOrdinal: ref.SentenceOrdinal, TokenOrdinal: ref.TokenOrdinal,
	})
	if err != nil {
		return fmt.Errorf("relocate study fluency context: %w", err)
	}
	return nil
}

func wrapRetiredReports(err error) error {
	if err != nil {
		return fmt.Errorf("list retired study reports: %w", err)
	}
	return nil
}

func fluencyContextRef(book, run, corpus string, sentence, token int64) domain.StudyOccurrenceRef {
	return domain.StudyOccurrenceRef{BookID: book, AnalysisRunID: run, CorpusID: corpus, SentenceOrdinal: sentence, TokenOrdinal: token}
}

// hiddenAgreeingFluencyContexts counts the word's agreeing contexts that a
// retired sentence, a changed sentence, or an earlier Learned meaning hides.
// They do not count towards the word's limit, so the slot can be refilled. It
// reads the word's own contexts and retirements, and its sentences in one
// set-based read.
func (s *PostgresStore) hiddenAgreeingFluencyContexts(ctx context.Context, owner, progressID string) (int, error) {
	retired, err := s.ListRetiredStudyOccurrences(ctx, owner, progressID)
	if err != nil {
		return 0, err
	}
	sentences, err := s.fluencyContextSentences(ctx, owner, "", progressID)
	if err != nil {
		return 0, err
	}
	hidden := 0
	for _, row := range sentences {
		if row.agreement != domain.FluencyAgrees {
			continue
		}
		if row.meaningStale() || domain.RetiredStudyOccurrence(retired, row.source) {
			hidden++
			continue
		}
		if row.found() && domain.FluencyContextNeedsRefresh(row.evidence(row.sentence)) {
			hidden++
		}
	}
	return hidden, nil
}

// RecordStudyFluencyContext stores one assessed occurrence of a mature word. It
// returns domain.ErrFluencyContextNotStored when the word already has its
// domain.FluencyContextsPerWord agreeing contexts, or the occurrence was
// already assessed, and ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyFluencyContext(ctx context.Context, owner string, record domain.FluencyContextRecord) error {
	if !validUUID(record.ProgressID) || !validUUID(record.BookID) || !validUUID(record.AnalysisRunID) || !validUUID(record.CorpusID) {
		return ErrNotFound
	}
	if err := checkFluencyReason(record); err != nil {
		return err
	}
	targets := record.SentenceTranslationTargets
	if targets == nil {
		targets = []string{}
	}
	encoded, err := json.Marshal(targets)
	if err != nil {
		return fmt.Errorf("encode fluency context targets: %w", err)
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: record.ProgressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	hidden, err := s.hiddenAgreeingFluencyContexts(ctx, owner, record.ProgressID)
	if err != nil {
		return err
	}
	_, err = q.InsertStudyFluencyContext(ctx, sqlcgen.InsertStudyFluencyContextParams{
		Owner: owner, Progress: record.ProgressID, Agreement: string(record.Agreement), Reason: string(record.Reason),
		Book: record.BookID, AnalysisRun: record.AnalysisRunID, Corpus: record.CorpusID,
		SentenceOrdinal: record.SentenceOrdinal, TokenOrdinal: record.TokenOrdinal,
		Sentence: record.Sentence, TargetWord: record.TargetWord, Gloss: record.Gloss, SentenceTranslation: record.SentenceTranslation,
		SentenceTranslationTargets: encoded,
		FormSurface:                record.Form.Surface, FormFeatures: record.Form.Features, FormSplit: record.Form.Split,
		CitedSenseIds: nonNilStrings(record.Cited.SenseIDs), CitedEntryIds: nonNilStrings(record.Cited.EntryIDs), DictionaryPin: record.Cited.DictionaryPin,
		PerWord: domain.FluencyContextsPerWord + hidden,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return domain.ErrFluencyContextNotStored
	}
	if err != nil {
		return fmt.Errorf("record study fluency context: %w", err)
	}
	return nil
}

// RecordStudyFluencyResponse appends the learner's answer to one of their
// agreeing Fluency contexts. It writes nothing else: Study progress and the
// review log are untouched. ErrNotFound means the context is missing, foreign
// or does not agree with the learned meaning.
func (s *PostgresStore) RecordStudyFluencyResponse(ctx context.Context, owner string, record domain.FluencyResponseRecord) error {
	if !validUUID(record.ContextID) {
		return ErrNotFound
	}
	if _, ok := domain.ParseFluencyResponse(string(record.Response)); !ok {
		return fmt.Errorf("record study fluency response: unknown response %q", record.Response)
	}
	_, err := sqlcgen.New(s.pool).AppendStudyFluencyResponse(ctx, sqlcgen.AppendStudyFluencyResponseParams{
		Owner: owner, Context: record.ContextID, Response: string(record.Response), RespondedAt: record.RespondedAt.UTC(),
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	}
	if err != nil {
		return fmt.Errorf("record study fluency response: %w", err)
	}
	return nil
}

// StudyFluencyResponse is one stored answer, for tests and evidence readers.
type StudyFluencyResponse struct {
	ID, ContextID string
	Response      domain.FluencyResponse
	RespondedAt   time.Time
}

// ListStudyFluencyResponses returns a context's answers, oldest first.
func (s *PostgresStore) ListStudyFluencyResponses(ctx context.Context, owner, contextID string) ([]StudyFluencyResponse, error) {
	if !validUUID(contextID) {
		return nil, nil
	}
	rows, err := sqlcgen.New(s.pool).ListStudyFluencyResponses(ctx, sqlcgen.ListStudyFluencyResponsesParams{Owner: owner, Context: contextID})
	if err != nil {
		return nil, fmt.Errorf("list study fluency responses: %w", err)
	}
	responses := make([]StudyFluencyResponse, 0, len(rows))
	for _, row := range rows {
		responses = append(responses, StudyFluencyResponse{ID: row.ID, ContextID: row.ContextID, Response: domain.FluencyResponse(row.Response), RespondedAt: row.RespondedAt})
	}
	return responses, nil
}

// checkFluencyReason refuses a record whose reason is unknown or does not match
// its agreement.
func checkFluencyReason(record domain.FluencyContextRecord) error {
	reason, ok := domain.ParseFluencyReason(string(record.Reason))
	if !ok || reason.Agreement() != record.Agreement {
		return fmt.Errorf("record study fluency context: reason %q does not give agreement %q", record.Reason, record.Agreement)
	}
	return nil
}

// StudyBookInCorpus reports whether the Book is an active member of the
// learner's My Books, so it is in the Corpus new Fluency contexts draw from.
func (s *PostgresStore) StudyBookInCorpus(ctx context.Context, owner, bookID string) (bool, error) {
	if !validUUID(bookID) {
		return false, nil
	}
	inCorpus, err := sqlcgen.New(s.pool).StudyBookInLibrary(ctx, sqlcgen.StudyBookInLibraryParams{Owner: owner, Book: bookID})
	if err != nil {
		return false, fmt.Errorf("study book in corpus: %w", err)
	}
	return inCorpus, nil
}

// RecordStudyFluencyExhausted records that a scan of the word, begun at
// scannedAt, found no unassessed candidate in the Corpus (#2817). It returns
// ErrNotFound when the word is not the learner's.
func (s *PostgresStore) RecordStudyFluencyExhausted(ctx context.Context, owner, progressID string, scannedAt time.Time) error {
	if !validUUID(progressID) {
		return ErrNotFound
	}
	q := sqlcgen.New(s.pool)
	if _, err := q.GetStudyProgress(ctx, sqlcgen.GetStudyProgressParams{Owner: owner, ID: progressID}); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return fmt.Errorf("get study progress: %w", err)
	}
	if err := q.UpsertStudyFluencyScan(ctx, sqlcgen.UpsertStudyFluencyScanParams{Owner: owner, Progress: progressID, ExhaustedAt: scannedAt}); err != nil {
		return fmt.Errorf("record study fluency exhausted: %w", err)
	}
	return nil
}

// ListStudyFluencyScans returns the recorded scans of the learner's words in
// the study language, each with the word's last lapse (the zero time when it
// never lapsed).
func (s *PostgresStore) ListStudyFluencyScans(ctx context.Context, owner, language string) ([]domain.FluencyScan, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyFluencyScans(ctx, sqlcgen.ListStudyFluencyScansParams{Owner: owner, Language: canonicalization.NormalizeLanguage(language)})
	if err != nil {
		return nil, fmt.Errorf("list study fluency scans: %w", err)
	}
	scans := make([]domain.FluencyScan, 0, len(rows))
	for _, row := range rows {
		scans = append(scans, domain.FluencyScan{ProgressID: row.ProgressID, ExhaustedAt: row.ExhaustedAt, LastLapseAt: epochAsZero(row.LastLapseAt)})
	}
	return scans, nil
}

// StudyCorpusChangedAt is when the Corpus of the study language last changed: a
// Book of the language added to or removed from My Books, or one of its
// analysis runs completed. The zero time means it never has.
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
