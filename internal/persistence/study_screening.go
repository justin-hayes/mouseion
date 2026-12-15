package persistence

import (
	"context"
	"fmt"
	"maps"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgtype"
	"golang.org/x/sync/errgroup"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// ListStudyScreeningCandidates reads the words a Screening page may offer
// (ADR 0179 §3): the effective vocabulary identities with at least one
// occurrence in the language's Read text, with their Personal analyzed-Book
// occurrences and the surface forms the Study frequency floor sums. A word the
// learner answered Not yet is left out. It reads no ordering; the domain orders
// the words.
//
// Read text is the rule domain.StudyReadTextOf applies to the same store
// inputs Study material uses, tested per sentence against the merged pieces
// of the counting Read spans (domain.StudyReadPieces), so Screening and
// material cannot disagree about what the learner has read (ADR 0159). An
// identity that occurs only outside Read text is absent.
func (s *PostgresStore) ListStudyScreeningCandidates(ctx context.Context, owner, language string) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	params := sqlcgen.ListStudyScreeningIdentitiesParams{Owner: owner, Language: language}
	rows, err := s.screeningIdentitiesInReadText(ctx, params)
	if err != nil || len(rows) == 0 {
		return nil, err
	}
	return s.screeningCandidatesMet(ctx, owner, language, screeningMetIdentities(language, rows), false)
}

// screeningCandidatesAmong is ListStudyScreeningCandidates for the given
// identities only (#3828): it reads just their occurrences in the sentences
// the learner's Read spans cover, and their candidate facts, so
// confirming a page costs that page's words and not the learner's whole
// candidate list or Read text. An identity that is not a candidate, an Idiom,
// or one in another language is absent.
func (s *PostgresStore) screeningCandidatesAmong(ctx context.Context, owner, language string, identities []domain.StudyItem) ([]domain.StudyScreeningCandidate, error) {
	language = canonicalization.NormalizeLanguage(language)
	wanted := make(map[domain.StudyItem]bool, len(identities))
	params := sqlcgen.ListStudyScreeningIdentitiesParams{Owner: owner, Language: language, OnlyIdentities: true}
	for _, identity := range identities {
		identity = normalizedStudyIdentity(identity)
		if identity.IsIdiom() || identity.Language != language || wanted[identity] {
			continue
		}
		wanted[identity] = true
		params.Lemmas = append(params.Lemmas, identity.CanonicalLemma)
		params.Uposes = append(params.Uposes, string(identity.UPOS))
		params.Discriminators = append(params.Discriminators, identity.LexicalDiscriminator)
	}
	if language == "" || len(wanted) == 0 {
		return nil, nil
	}
	rows, err := s.screeningIdentitiesInReadText(ctx, params)
	if err != nil {
		return nil, err
	}
	met := screeningMetIdentities(language, rows)
	asked := make([]domain.StudyItem, 0, len(met))
	for _, identity := range met {
		if wanted[identity] {
			asked = append(asked, identity)
		}
	}
	return s.screeningCandidatesMet(ctx, owner, language, asked, true)
}

// screeningIdentitiesInReadText runs the Screening identity read with the
// language's counting Read span pieces: each Book's merged ranges per unit
// (domain.StudyReadPieces). A sentence is Read text exactly when one of its
// unit's pieces holds it, so neither the whole list nor a confirmed page needs
// every sentence the learner has read. With no Book in the language nothing is
// read.
func (s *PostgresStore) screeningIdentitiesInReadText(ctx context.Context, params sqlcgen.ListStudyScreeningIdentitiesParams) ([]sqlcgen.ListStudyScreeningIdentitiesRow, error) {
	pieceBooks, pieceUnits, pieceStarts, pieceEnds, err := s.studyReadTextPieces(ctx, params.Owner, params.Language)
	if err != nil {
		return nil, err
	}
	if len(pieceBooks) == 0 {
		return nil, nil
	}
	params.PieceBooks, params.PieceUnits, params.PieceStarts, params.PieceEnds = pieceBooks, pieceUnits, pieceStarts, pieceEnds
	rows, err := s.queries().ListStudyScreeningIdentities(ctx, params)
	if err != nil {
		return nil, fmt.Errorf("list Screening identities in Read text: %w", err)
	}
	return rows, nil
}

// studyReadTextPieces reads the language's counting Read span pieces as the
// parallel arrays the Read-text queries take: each Book's merged ranges per unit
// (domain.StudyReadPieces). Books without a current analysis contribute no
// pieces, so a language with none reads nothing.
func (s *PostgresStore) studyReadTextPieces(ctx context.Context, owner, language string) (books, units []string, starts, ends []int64, err error) {
	analyses, err := s.queries().ListStudyReadTextBooks(ctx, sqlcgen.ListStudyReadTextBooksParams{Owner: owner, Language: language})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read the language's current analyses: %w", err)
	}
	if len(analyses) == 0 {
		return nil, nil, nil, nil, nil
	}
	bookIDs := make([]string, 0, len(analyses))
	for _, analysis := range analyses {
		bookIDs = append(bookIDs, analysis.BookID)
	}
	pieces, err := s.queries().ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{
		Owner: owner, Books: bookIDs,
	})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read the placed Read spans of the language's Books: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	for _, book := range bookIDs {
		for unit, ranges := range domain.StudyReadPieces(spans[book]) {
			for _, read := range ranges {
				books = append(books, book)
				units = append(units, unit)
				starts = append(starts, read.Start)
				ends = append(ends, read.End)
			}
		}
	}
	return books, units, starts, ends, nil
}

// screeningMetIdentities is the distinct vocabulary identities of the Read-text
// rows, in row order. A row that is not vocabulary evidence is left out.
func screeningMetIdentities(language string, rows []sqlcgen.ListStudyScreeningIdentitiesRow) []domain.StudyItem {
	identities := make([]domain.StudyItem, 0, len(rows))
	seen := make(map[domain.StudyItem]bool, len(rows))
	for _, row := range rows {
		if !domain.OccurrenceEligible(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.Dependency) {
			continue // not vocabulary evidence: a separable particle or a function word
		}
		identity := domain.WordItem(language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)
		if seen[identity] {
			continue
		}
		seen[identity] = true
		identities = append(identities, identity)
	}
	return identities
}

// screeningCandidatesMet reads the candidate facts of identities met in Read
// text: their Personal analyzed-Book occurrences, the surface forms the floor
// sums, and their lemma's occurrences under every part of speech. lookup says
// the identities are one page's few words, whose lemma totals are looked up
// rather than counted across the library.
func (s *PostgresStore) screeningCandidatesMet(ctx context.Context, owner, language string, identities []domain.StudyItem, lookup bool) ([]domain.StudyScreeningCandidate, error) {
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
	forms, lemmaTotals, err := s.screeningFormsAndLemmaTotals(ctx, owner, language, wanted, lookup)
	if err != nil {
		return nil, err
	}
	screening := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		screening = append(screening, domain.StudyScreeningCandidate{
			StudyItem: candidate.StudyItem, Occurrences: candidate.Occurrences,
			LemmaOccurrences: lemmaTotals[candidate.CanonicalLemma],
			Forms:            forms[candidate.StudyItem], InReadText: true,
		})
	}
	return s.screeningWithoutPreScreened(ctx, owner, language, screening)
}

// screeningWithoutPreScreened drops the Pre-screened words from the candidates:
// the full Pre-screened-word definition, applied in the shared candidate read so
// Screening's listing and its confirmation agree (ADR 0190 §5, §10). A word is
// pre-screened when a Primer card's first answer is Already known and it has no
// Study progress and no resolved Lookup; a looked-up word is eligible again, and
// a word with Study progress is handled by the eligibility rule. The raw answers
// are read in one query over the candidates, and Lookups through the same
// resolution read the page uses.
func (s *PostgresStore) screeningWithoutPreScreened(ctx context.Context, owner, language string, candidates []domain.StudyScreeningCandidate) ([]domain.StudyScreeningCandidate, error) {
	if len(candidates) == 0 {
		return candidates, nil
	}
	identities := make([]domain.StudyItem, len(candidates))
	for i, candidate := range candidates {
		identities[i] = candidate.StudyItem
	}
	alreadyKnown, err := s.studyPrimerAlreadyKnownAmong(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	if len(alreadyKnown) == 0 {
		return candidates, nil
	}
	inStudy, err := s.StudyWordsInStudy(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	lookedUp, err := s.IdentityLookupCounts(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	kept := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if domain.StudyPreScreened(domain.StudyPreScreenedFacts{
			AlreadyKnownAnswer: alreadyKnown[candidate.StudyItem],
			InStudy:            inStudy[candidate.StudyItem],
			HasResolvedLookup:  lookedUp[candidate.StudyItem] > 0,
		}) {
			continue
		}
		kept = append(kept, candidate)
	}
	return kept, nil
}

// screeningFormsAndLemmaTotals reads the candidates' frequency forms and their
// lemmas' occurrences across every part of speech. The reads are independent
// and each waits on the database, so outside a transaction they run at once:
// the lemma occurrences and each half of the forms, whose read costs each
// word's forms and so splits exactly. The list then pays for the slowest read,
// not the sum (#3829). A transaction has one connection, so there the reads
// take turns.
func (s *PostgresStore) screeningFormsAndLemmaTotals(ctx context.Context, owner, language string, wanted []domain.StudyItem, lookup bool) (map[domain.StudyItem][]string, map[string]int64, error) {
	if s.tx != nil {
		forms, err := s.ListStudyFrequencyForms(ctx, owner, language, wanted)
		if err != nil {
			return nil, nil, err
		}
		lemmaTotals, err := s.screeningLemmaOccurrences(ctx, owner, language, wanted, lookup)
		return forms, lemmaTotals, err
	}
	halves := [][]domain.StudyItem{wanted[:len(wanted)/2], wanted[len(wanted)/2:]}
	formsByHalf := make([]map[domain.StudyItem][]string, len(halves))
	var lemmaTotals map[string]int64
	group, groupCtx := errgroup.WithContext(ctx)
	for i, half := range halves {
		group.Go(func() (err error) {
			formsByHalf[i], err = s.ListStudyFrequencyForms(groupCtx, owner, language, half)
			return err
		})
	}
	group.Go(func() (err error) {
		lemmaTotals, err = s.screeningLemmaOccurrences(groupCtx, owner, language, wanted, lookup)
		return err
	})
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	forms := make(map[domain.StudyItem][]string, len(wanted))
	for _, half := range formsByHalf {
		maps.Copy(forms, half)
	}
	return forms, lemmaTotals, nil
}

// screeningLemmaOccurrences reads the Personal analyzed-Book occurrences of each
// candidate's lemma under every part of speech (ADR 0181 §1), keyed by lemma.
// lookup finds one page's few lemmas through the token index (#3828); without
// it every lemma is counted in one scan of the library, which stays fast for a
// whole candidate list's thousands of lemmas.
func (s *PostgresStore) screeningLemmaOccurrences(ctx context.Context, owner, language string, identities []domain.StudyItem, lookup bool) (map[string]int64, error) {
	seen := make(map[string]bool, len(identities))
	lemmas := make([]string, 0, len(identities))
	for _, identity := range identities {
		if !seen[identity.CanonicalLemma] {
			seen[identity.CanonicalLemma] = true
			lemmas = append(lemmas, identity.CanonicalLemma)
		}
	}
	rows, err := s.queries().ListStudyScreeningLemmaOccurrences(ctx, sqlcgen.ListStudyScreeningLemmaOccurrencesParams{
		Owner: owner, Language: language, Lemmas: lemmas, Lookup: lookup,
	})
	if err != nil {
		return nil, fmt.Errorf("list Screening lemma occurrences: %w", err)
	}
	totals := make(map[string]int64, len(rows))
	for _, row := range rows {
		totals[row.CanonicalLemma] = row.Occurrences
	}
	return totals, nil
}

// RecordStudyScreeningPage stores a confirmed Screening page in one
// transaction (ADR 0179 §5, §7, §9): each still-eligible word the learner left
// Already known gets a superseded unpreparable placeholder, Mature Study
// progress with the spread's due time, and an Already-known event with source
// screening; each word turned to Not yet gets only its Not yet answer, which
// claims nothing; each word answered Discard gets the existing identity-keyed
// discard and no Study progress. No review-log row is written and the batch
// ledger is untouched. A submitted word that is no longer eligible is skipped
// and returned, and the rest of the page still confirms: a progress row
// appearing, a Discard, a hold, a Not yet answer, a lost Read-text occurrence or
// a fall below the floor all leave it out. A word answered both Not yet and
// Discard is Discarded. A page with no eligible word writes nothing.
func (s *PostgresStore) RecordStudyScreeningPage(ctx context.Context, owner, language string, answer domain.StudyScreeningAnswer) ([]domain.StudyItem, error) {
	language = canonicalization.NormalizeLanguage(language)
	if len(answer.Words) == 0 {
		return nil, nil
	}
	// The Study day's date is the calendar date of its Berlin start, so it
	// cannot fail the way parsing a stored day name can.
	day := pgtype.Date{Time: domain.StudyDayStart(answer.AnsweredAt), Valid: true}
	var skipped []domain.StudyItem
	err := withTx(ctx, s.pool, func(ctx context.Context, tx pgx.Tx) error {
		if err := lockScreeningFirstReviews(ctx, tx, owner, language); err != nil {
			return err
		}
		q := sqlcgen.New(tx)
		txStore := &PostgresStore{pool: s.pool, tx: tx, studyFrequencies: s.studyFrequencies}
		confirmed, pageSkipped, err := txStore.screeningPageWords(ctx, owner, language, answer.Words, answer.AnsweredAt)
		if err != nil {
			return err
		}
		skipped = pageSkipped
		submittedNotYet := screeningNormalizedItems(answer.NotYet, language)
		submittedDiscarded := screeningNormalizedItems(answer.Discarded, language)
		notYet := domain.StudyScreeningNotYetOnPage(confirmed, submittedNotYet)
		discarded := domain.StudyScreeningDiscardedOnPage(confirmed, submittedDiscarded)
		load, err := screeningReviewLoad(ctx, q, owner, language)
		if err != nil {
			return err
		}
		answered := make(map[domain.StudyItem]bool, len(notYet)+len(discarded))
		for item := range notYet {
			answered[item] = true
		}
		for item := range discarded {
			answered[item] = true
		}
		due := domain.SpreadStudyScreeningFirstReviews(len(confirmed)-len(answered), load, answer.AnsweredAt)
		return screeningWriteWords(ctx, q, owner, language, day, confirmed, notYet, discarded, due, answer.AnsweredAt)
	})
	if err != nil {
		return nil, err
	}
	return skipped, nil
}

// screeningNormalizedItems normalizes one submitted answer list's identities.
func screeningNormalizedItems(items []domain.StudyItem, language string) []domain.StudyItem {
	normalized := make([]domain.StudyItem, 0, len(items))
	for _, item := range items {
		item = normalizedStudyIdentity(item)
		item.Language = language
		normalized = append(normalized, item)
	}
	return normalized
}

// screeningPageWords re-checks a submitted page inside the transaction, so one
// shown before a change confirms only the words it still has. It reads only the
// submitted words. It returns the eligible words in Screening order and the
// skipped ones in submitted order.
func (s *PostgresStore) screeningPageWords(ctx context.Context, owner, language string, submitted []domain.StudyItem, now time.Time) (confirmed, skipped []domain.StudyItem, err error) {
	eligible, err := s.screeningEligibleAmong(ctx, owner, language, submitted, now)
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
// Not yet answer, which claims nothing (ADR 0179 §9); each Discard word gets
// only the existing identity-keyed discard, with no Study progress behind it
// (ADR 0146, ADR 0179 §10). A word answered both is Discarded. due holds one
// time per Already-known word, in Screening order. A confirmed page has no
// Undo; Restore is the remedy.
func screeningWriteWords(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, words []domain.StudyItem, notYet, discarded map[domain.StudyItem]bool, due []time.Time, answeredAt time.Time) error {
	dueAt := 0
	for _, item := range words {
		item.Language = language
		switch {
		case discarded[normalizedStudyIdentity(item)]:
			// Discard wins over Not yet: the learner's stronger answer leaves
			// the word out of Study and out of Screening.
			if err := screeningWriteDiscard(ctx, q, owner, language, item, answeredAt); err != nil {
				return err
			}
		case notYet[normalizedStudyIdentity(item)]:
			if err := screeningWriteNotYet(ctx, q, owner, language, item, answeredAt); err != nil {
				return err
			}
		default:
			if err := screeningWriteAlreadyKnown(ctx, q, owner, language, day, item, due[dueAt], answeredAt, domain.StudyAlreadyKnownScreening); err != nil {
				return err
			}
			dueAt++
		}
	}
	return nil
}

// screeningWriteNotYet stores one word's Not yet answer, which claims nothing
// (ADR 0179 §9).
func screeningWriteNotYet(ctx context.Context, q *sqlcgen.Queries, owner, language string, item domain.StudyItem, answeredAt time.Time) error {
	if err := q.InsertStudyScreeningNotYet(ctx, sqlcgen.InsertStudyScreeningNotYetParams{
		Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS),
		LexicalDiscriminator: item.LexicalDiscriminator, AnsweredAt: answeredAt.UTC(),
	}); err != nil {
		return fmt.Errorf("insert Screening Not yet answer: %w", err)
	}
	return nil
}

// screeningWriteDiscard stores one word's existing identity-keyed discard, with
// no Study progress behind it (ADR 0146, ADR 0179 §10).
func screeningWriteDiscard(ctx context.Context, q *sqlcgen.Queries, owner, language string, item domain.StudyItem, answeredAt time.Time) error {
	if _, err := q.InsertStudyDiscard(ctx, sqlcgen.InsertStudyDiscardParams{
		Owner: owner, ItemKind: domain.StudyItemWord.String(), Language: language,
		CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS), LexicalDiscriminator: item.LexicalDiscriminator,
		DiscardedAt: answeredAt.UTC(),
	}); err != nil {
		return fmt.Errorf("insert Screening discard: %w", err)
	}
	return nil
}

// screeningWriteAlreadyKnown stores one word's superseded placeholder, Mature
// progress at its spread due time, and its Already-known event (ADR 0179 §6-7).
// It is the write path Screening and a Pre-screened entry share; source says
// which claim the event records.
func screeningWriteAlreadyKnown(ctx context.Context, q *sqlcgen.Queries, owner, language string, day pgtype.Date, item domain.StudyItem, due, answeredAt time.Time, source domain.StudyAlreadyKnownSource) error {
	materialID, err := q.InsertStudyScreeningMaterial(ctx, sqlcgen.InsertStudyScreeningMaterialParams{
		Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS),
		LexicalDiscriminator: item.LexicalDiscriminator, AnsweredAt: answeredAt.UTC(),
	})
	if err != nil {
		return fmt.Errorf("insert Screening material: %w", err)
	}
	memory := domain.StudyAlreadyKnownMemory(domain.StudyMemory{}, answeredAt)
	memory.Due = due
	progressID, err := q.InsertStudyScreeningProgress(ctx, sqlcgen.InsertStudyScreeningProgressParams{
		Owner: owner, Language: language, CanonicalLemma: item.CanonicalLemma, Upos: string(item.UPOS),
		LexicalDiscriminator: item.LexicalDiscriminator, Material: materialID, AnsweredAt: answeredAt.UTC(),
		LearnedMeaning: item.CanonicalLemma, State: string(memory.State), Due: memory.Due.UTC(),
		Stability: memory.Stability, Difficulty: memory.Difficulty, ScheduledDays: memory.ScheduledDays,
		Reps: memory.Reps, Lapses: memory.Lapses, RemainingSteps: memory.RemainingSteps, LastReview: memory.LastReview.UTC(),
	})
	if err != nil {
		return fmt.Errorf("insert Screening progress: %w", err)
	}
	if err := q.InsertStudyAlreadyKnownEvent(ctx, sqlcgen.InsertStudyAlreadyKnownEventParams{
		Source: string(source), AnsweredAt: answeredAt.UTC(), StudyDay: day,
		Owner: owner, Progress: progressID,
	}); err != nil {
		return fmt.Errorf("insert Screening Already-known event: %w", err)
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

// screeningEligibleAmong is which of the given words are eligible Screening
// words, in Screening order, composing the candidate facts with the learner
// state exactly as the page does. It reads only the given words' facts and
// Study progress (#3828); the order is the page's, because a word's Screening
// order key depends on that word alone. The write calls it inside its
// transaction, so eligibility is decided and stored against one state.
//
//nolint:gocognit // one recheck combines candidate facts with live learner state.
func (s *PostgresStore) screeningEligibleAmong(ctx context.Context, owner, language string, identities []domain.StudyItem, now time.Time) ([]domain.StudyScreeningCandidate, error) {
	statuses, err := s.StudyLanguageStatuses(ctx, owner)
	if err != nil {
		return nil, err
	}
	status := domain.StudyStatusOf(statuses, language)
	table := s.StudyFrequencyTable(language)
	if status != domain.StudyStatusAcquiring || len(table) == 0 {
		return nil, nil
	}
	candidates, err := s.screeningCandidatesAmong(ctx, owner, language, identities)
	if err != nil || len(candidates) == 0 {
		return nil, err
	}
	met := make([]domain.StudyItem, 0, len(candidates))
	for _, candidate := range candidates {
		met = append(met, candidate.StudyItem)
	}
	inStudy, err := s.StudyWordsInStudy(ctx, owner, language, met)
	if err != nil {
		return nil, err
	}
	// Open Wrong-word reports and discards are the learner's own actions, few
	// whatever the size of the candidate list.
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return nil, err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return nil, err
	}
	held := make(map[domain.StudyItem]bool)
	for _, item := range domain.StudyHeldIdentities(reports) {
		held[item] = true
	}
	discarded := make(map[domain.StudyItem]bool)
	for _, item := range domain.StudyDiscardedIdentities(discards) {
		discarded[item] = true
	}
	reserved, err := s.activePlannedNewWordIdentities(ctx, owner, language, now)
	if err != nil {
		return nil, err
	}
	eligible := make([]domain.StudyScreeningCandidate, 0, len(candidates))
	for _, candidate := range candidates {
		if reserved[domain.WordItem(language, candidate.CanonicalLemma, candidate.UPOS, candidate.LexicalDiscriminator)] {
			continue
		}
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
