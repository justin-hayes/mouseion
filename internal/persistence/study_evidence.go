package persistence

import (
	"context"
	"encoding/json"
	"fmt"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyEvidence is the Study evidence page's language-wide read: every
// Encounter and resolved Lookup of the learner's words in the study language,
// with when each happened and the written form the learner met, and each word's
// review history and the forms Study showed. It is computed on read from the
// current analyses and the append-only Study history; nothing is stored (#3272,
// spec #3261).
func (s *PostgresStore) StudyEvidence(ctx context.Context, owner, language string) (domain.StudyEvidenceFacts, error) {
	language = canonicalization.NormalizeLanguage(language)
	facts := domain.StudyEvidenceFacts{
		Histories:          map[domain.StudyItem]domain.StudyEvidenceHistory{},
		Forms:              domain.StudyEvidenceForms{},
		Primed:             domain.StudyEvidencePrimed{},
		PrimerAlreadyKnown: domain.StudyEvidencePrimerAlreadyKnown{},
	}
	for _, read := range []func(context.Context, *domain.StudyEvidenceFacts, string, string) error{
		s.addStudyEvidenceEncounters,
		s.addStudyEvidenceLookups,
		s.addStudyEvidenceForms,
		s.addStudyEvidencePrimed,
		s.addStudyEvidencePrimerAlreadyKnown,
		s.addStudyEvidenceWaitingWords,
	} {
		if err := read(ctx, &facts, owner, language); err != nil {
			return domain.StudyEvidenceFacts{}, err
		}
	}
	return facts, nil
}

// addStudyEvidenceForms adds every stored form Study has shown: graded
// reviews, Already-known answers and used Review contexts. The evidence page and
// Review-context preparation share it so their idea of a shown form agrees
// (ADR 0157 §4).
func (s *PostgresStore) addStudyEvidenceForms(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	for _, read := range []func(context.Context, *domain.StudyEvidenceFacts, string, string) error{
		s.addStudyEvidenceReviews,
		s.addStudyEvidenceAlreadyKnown,
		s.addStudyEvidenceReviewContexts,
	} {
		if err := read(ctx, facts, owner, language); err != nil {
			return err
		}
	}
	return nil
}

// StudyEvidenceForms is the forms Study has shown the learner in a language,
// built from the same sources as the evidence page. Review-context preparation
// reads it so the ranking counts a used Review context as shown.
func (s *PostgresStore) StudyEvidenceForms(ctx context.Context, owner, language string) (domain.StudyEvidenceForms, error) {
	language = canonicalization.NormalizeLanguage(language)
	facts := domain.StudyEvidenceFacts{Histories: map[domain.StudyItem]domain.StudyEvidenceHistory{}, Forms: domain.StudyEvidenceForms{}}
	if err := s.addStudyEvidenceForms(ctx, &facts, owner, language); err != nil {
		return nil, err
	}
	return facts.Forms, nil
}

// studyWordEvidenceForms is the forms Study has shown one word, from the same
// sources as StudyEvidenceForms: the target of material a graded review or an
// Already-known answer displayed (superseded material included), and the form
// a used Review context showed. Today reads it per card, so it reads one word
// instead of the language (ADR 0165 decision 3).
func (s *PostgresStore) studyWordEvidenceForms(ctx context.Context, owner string, progress domain.StudyProgress) ([]string, error) {
	rows, err := sqlcgen.New(s.pool).ListStudyWordEvidenceForms(ctx, sqlcgen.ListStudyWordEvidenceFormsParams{Owner: owner, Progress: progress.ID})
	if err != nil {
		return nil, fmt.Errorf("read the forms Study has shown a word: %w", err)
	}
	surfaces := make([]string, 0, len(rows))
	for _, surface := range rows {
		if surface != "" {
			surfaces = append(surfaces, surface)
		}
	}
	return surfaces, nil
}

// addStudyEvidenceWaitingWords counts the words that wait on exactly the
// language's current reading evidence: pending material that recorded an
// attempt, not in study, discarded or held, and not below the Study frequency
// floor (spec #3349, ADR 0160). It reads the reading evidence and the
// exclusions only when a pending item recorded an attempt, so a learner with
// nothing waiting pays one small read.
func (s *PostgresStore) addStudyEvidenceWaitingWords(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyWaitingMaterial(ctx, sqlcgen.ListStudyWaitingMaterialParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the material waiting on reading evidence: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	waiting := make([]domain.StudyMaterial, 0, len(rows))
	for _, row := range rows {
		waiting = append(waiting, domain.StudyMaterial{
			ItemKind: studyItemKind(row.ItemKind), Language: row.Language,
			CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
			LexicalDiscriminator:       row.LexicalDiscriminator,
			State:                      domain.StudyMaterialPending,
			ReadingEvidenceFingerprint: row.ReadingEvidenceFingerprint,
		})
	}
	readText, err := s.studyReadText(ctx, owner, language)
	if err != nil {
		return err
	}
	analyses, err := s.StudyCurrentAnalyses(ctx, owner, language)
	if err != nil {
		return err
	}
	evidence := domain.StudyReadingEvidenceFingerprint(readText, analyses)
	progress, err := s.ListStudyProgress(ctx, owner, language)
	if err != nil {
		return err
	}
	reports, err := s.ListOpenStudyReports(ctx, owner, language, domain.StudyReportWrongWord)
	if err != nil {
		return err
	}
	discards, err := s.ListStudyDiscards(ctx, owner, language)
	if err != nil {
		return err
	}
	tooRare, err := s.studyWaitingWordsTooRare(ctx, owner, language, waiting, evidence)
	if err != nil {
		return err
	}
	facts.WaitingWords = domain.StudyWaitingWords(waiting, evidence, progress, domain.StudyUnofferedIdentities(reports, discards), tooRare)
	return nil
}

// studyWaitingWordsTooRare builds the Study frequency floor decision for the
// words waiting on the current reading evidence (ADR 0160). It reads only those
// words' Corpus forms, in one batched read. A language without frequency data
// yields a decision that excludes nothing, so every waiting word counts there.
func (s *PostgresStore) studyWaitingWordsTooRare(ctx context.Context, owner, language string, waiting []domain.StudyMaterial, evidence string) (func(domain.StudyItem) bool, error) {
	neverTooRare := func(domain.StudyItem) bool { return false }
	table := s.StudyFrequencyTable(language)
	if table == nil {
		return neverTooRare, nil
	}
	identities := make([]domain.StudyItem, 0, len(waiting))
	for _, item := range waiting {
		if item.IsIdiom() || !item.WaitingOnReading(evidence) {
			continue
		}
		identities = append(identities, item.StudyItem)
	}
	if len(identities) == 0 {
		return neverTooRare, nil
	}
	forms, err := s.ListStudyFrequencyForms(ctx, owner, language, identities)
	if err != nil {
		return nil, err
	}
	return func(item domain.StudyItem) bool {
		return domain.StudyFrequencyBelowFloor(item, forms[item], table)
	}, nil
}

// addStudyEvidenceEncounters derives every Encounter of the language from the
// placed pieces of the Books' Read spans and the occurrences in them. It runs
// the same Encounter rules as the Book and cross-Book readers, one Book at a
// time because "newly shows" works per Document digest. It reads each unit
// with a placed piece once and filters the pieces in Go; joining every token
// to the placed range in SQL multiplies the text by the spans read over it,
// which months of reading turn from seconds into minutes.
func (s *PostgresStore) addStudyEvidenceEncounters(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	q := sqlcgen.New(s.pool)
	books, err := q.ListStudyEvidenceReadBooks(ctx, owner)
	if err != nil {
		return fmt.Errorf("read the Books the learner has read: %w", err)
	}
	if len(books) == 0 {
		return nil
	}
	analyses, err := q.ListStudyEvidenceAnalyses(ctx, sqlcgen.ListStudyEvidenceAnalysesParams{Owner: owner, Books: books})
	if err != nil {
		return fmt.Errorf("read the current analyses of the learner's Books: %w", err)
	}
	bookByRun := make(map[string]string, len(analyses))
	runs := make([]string, 0, len(analyses))
	for _, analysis := range analyses {
		bookByRun[analysis.AnalysisRunID] = analysis.BookID
		runs = append(runs, analysis.AnalysisRunID)
	}
	if len(runs) == 0 {
		return nil
	}
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: books})
	if err != nil {
		return fmt.Errorf("read the placed Read spans of the learner's Books: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	units := placedEncounterUnits(pieces)
	if len(units) == 0 {
		return nil
	}
	rows, err := q.ListStudyEvidenceOccurrences(ctx, sqlcgen.ListStudyEvidenceOccurrencesParams{
		Owner: owner, Languages: []string{language}, Runs: runs, Units: units,
	})
	if err != nil {
		return fmt.Errorf("read the occurrences inside the learner's Read spans: %w", err)
	}
	corrections, err := q.ListStudyEvidenceCorrections(ctx, sqlcgen.ListStudyEvidenceCorrectionsParams{Owner: owner, Runs: runs})
	if err != nil {
		return fmt.Errorf("read the learner's corrections in their Books: %w", err)
	}
	persons, err := q.ListStudyEvidencePersonEntities(ctx, sqlcgen.ListStudyEvidencePersonEntitiesParams{Owner: owner, Runs: runs})
	if err != nil {
		return fmt.Errorf("read the person entities of the learner's Books: %w", err)
	}
	decisions := newStudyEvidenceDecisions(rows, corrections, persons)
	occurrences, err := studyEvidenceOccurrences(rows, bookByRun, decisions, func(bookID string) (domain.SnapshotStructure, error) {
		return bookLookupStructure(ctx, s.pool, owner, bookID)
	}, language)
	if err != nil {
		return err
	}
	for _, bookID := range books {
		for _, encounter := range domain.DeriveEncounters(spans[bookID], occurrences[bookID]) {
			identity := encounter.Identity
			facts.Events = append(facts.Events, domain.StudyEvidenceEvent{
				Identity: domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
				Kind:     domain.StudyEvidenceEncounter,
				At:       encounter.Span.Start,
				Surface:  encounter.Occurrence.Surface,
			})
		}
	}
	return nil
}

// studyEvidenceOccurrences maps the token rows to their effective vocabulary
// occurrences. A word's effective identity depends on its analyzer facts and
// the learner's decision, not on where it occurs; months of reading repeat the
// same few thousand words, so resolve each combination once.
func studyEvidenceOccurrences(rows []sqlcgen.ListStudyEvidenceOccurrencesRow, bookByRun map[string]string, decisions *studyEvidenceDecisions, load func(string) (domain.SnapshotStructure, error), language string) (map[string][]domain.EncounterOccurrence, error) {
	occurrences := make(map[string][]domain.EncounterOccurrence)
	structures := make(map[string]domain.SnapshotStructure)
	identities := make(map[studyEvidenceIdentityKey]*domain.LookupIdentity)
	for _, row := range rows {
		bookID := bookByRun[row.AnalysisRunID]
		structure, loaded := structures[bookID]
		if !loaded {
			var err error
			structure, err = load(bookID)
			if err != nil {
				return nil, err
			}
			structures[bookID] = structure
		}
		correctedLemma, excluded := decisions.correction(row)
		key := studyEvidenceIdentityKey{
			language: language, lemma: row.CanonicalLemma, upos: domain.UPOS(row.Upos), dependency: row.Dependency,
			discriminator: row.LexicalDiscriminator, correctedLemma: correctedLemma, excluded: excluded,
			person: decisions.inPersonEntity(row),
		}
		identity, cached := identities[key]
		if !cached {
			identity = lookupIdentity(domain.SnapshotStructure{}, lookupOccurrence{
				Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
				Language: language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
				LexicalDiscriminator: row.LexicalDiscriminator, CorrectedLemma: correctedLemma,
				Excluded: excluded, InPersonEntity: key.person,
			})
			identities[key] = identity
		}
		if identity == nil || structure.OverlapsSpeakerLabel(row.UnitID, uint64Offset(row.TokenStart), uint64Offset(row.TokenEnd)) {
			continue
		}
		occurrences[bookID] = append(occurrences[bookID], domain.EncounterOccurrence{
			Unit: row.UnitID, Start: row.TokenStart, Surface: row.Surface, Identity: identity,
			Key: domain.EncounterOccurrenceKey{BookID: bookID, UnitID: row.UnitID, Start: row.TokenStart, End: row.TokenEnd},
		})
	}
	return occurrences, nil
}

// placedEncounterUnits lists the units with a placed Read span, in first-seen
// order, so the page reads their text once.
func placedEncounterUnits(rows []sqlcgen.ListReadSpanEncounterPiecesForBooksRow) []string {
	seen := make(map[string]struct{})
	units := make([]string, 0, len(rows))
	for _, row := range rows {
		if !row.Placed {
			continue
		}
		if _, ok := seen[row.UnitID]; ok {
			continue
		}
		seen[row.UnitID] = struct{}{}
		units = append(units, row.UnitID)
	}
	return units
}

// studyEvidenceIdentityKey is the input an effective vocabulary identity
// depends on, so repeated occurrences resolve once.
type studyEvidenceIdentityKey struct {
	language, lemma                           string
	upos                                      domain.UPOS
	dependency, discriminator, correctedLemma string
	excluded, person                          bool
}

// studyEvidenceCorrectionKey names a token in its Book's unit by its code-point
// span, the way a stored correction does.
type studyEvidenceCorrectionKey struct {
	run, unit  string
	start, end int64
}

// studyEvidenceCorrection is a stored Lemma correction or Occurrence exclusion.
type studyEvidenceCorrection struct {
	lemma    string
	excluded bool
}

// studyEvidencePersonKey names a sentence in a Book's current analysis.
type studyEvidencePersonKey struct {
	run      string
	sentence int64
}

// studyEvidencePersonRange is the token range of one person entity.
type studyEvidencePersonRange struct {
	first, last int64
}

// studyEvidenceDecisions applies the learner's Lemma corrections and the
// person entities of the Books' current analyses to the occurrence rows in Go,
// from small sets read once, instead of a correlated SQL lookup per token. A
// correction applies to the first word of a shared span only (ADR 0150); a
// person entity is not vocabulary evidence unless corrected (ADR 0148).
type studyEvidenceDecisions struct {
	corrections map[studyEvidenceCorrectionKey]studyEvidenceCorrection
	firstToken  map[studyEvidenceCorrectionKey]int64
	persons     map[studyEvidencePersonKey][]studyEvidencePersonRange
}

// newStudyEvidenceDecisions indexes the corrections and person entities, and
// finds each corrected shared span's first word among the rows.
func newStudyEvidenceDecisions(rows []sqlcgen.ListStudyEvidenceOccurrencesRow, corrections []sqlcgen.ListStudyEvidenceCorrectionsRow, persons []sqlcgen.ListStudyEvidencePersonEntitiesRow) *studyEvidenceDecisions {
	decisions := &studyEvidenceDecisions{
		corrections: make(map[studyEvidenceCorrectionKey]studyEvidenceCorrection, len(corrections)),
		firstToken:  make(map[studyEvidenceCorrectionKey]int64, len(corrections)),
		persons:     make(map[studyEvidencePersonKey][]studyEvidencePersonRange),
	}
	for _, correction := range corrections {
		decisions.corrections[studyEvidenceCorrectionKey{
			run: correction.AnalysisRunID, unit: correction.UnitID, start: correction.StartOffset, end: correction.EndOffset,
		}] = studyEvidenceCorrection{lemma: correction.CanonicalLemma, excluded: correction.Excluded}
	}
	if len(decisions.corrections) > 0 {
		for _, row := range rows {
			key := studyEvidenceCorrectionKey{run: row.AnalysisRunID, unit: row.UnitID, start: row.TokenStart, end: row.TokenEnd}
			if _, ok := decisions.corrections[key]; !ok {
				continue
			}
			if first, seen := decisions.firstToken[key]; !seen || row.TokenOrdinal < first {
				decisions.firstToken[key] = row.TokenOrdinal
			}
		}
	}
	for _, person := range persons {
		key := studyEvidencePersonKey{run: person.AnalysisRunID, sentence: person.SentenceOrdinal}
		decisions.persons[key] = append(decisions.persons[key], studyEvidencePersonRange{first: person.FirstWordOrdinal, last: person.LastWordOrdinal})
	}
	return decisions
}

// correction is the decision that applies to one occurrence row, if any.
func (d *studyEvidenceDecisions) correction(row sqlcgen.ListStudyEvidenceOccurrencesRow) (string, bool) {
	if len(d.corrections) == 0 {
		return "", false
	}
	key := studyEvidenceCorrectionKey{run: row.AnalysisRunID, unit: row.UnitID, start: row.TokenStart, end: row.TokenEnd}
	correction, ok := d.corrections[key]
	if !ok || d.firstToken[key] != row.TokenOrdinal {
		return "", false
	}
	return correction.lemma, correction.excluded
}

// inPersonEntity reports whether the occurrence is inside a person entity's
// token range.
func (d *studyEvidenceDecisions) inPersonEntity(row sqlcgen.ListStudyEvidenceOccurrencesRow) bool {
	if len(d.persons) == 0 {
		return false
	}
	for _, person := range d.persons[studyEvidencePersonKey{run: row.AnalysisRunID, sentence: row.SentenceOrdinal}] {
		if row.TokenOrdinal >= person.first && row.TokenOrdinal <= person.last {
			return true
		}
	}
	return false
}

// addStudyEvidenceLookups adds every occurrence a Lookup resolved against its
// Book's current analysis, with the occurrence's written surface and its newest
// Lookup's time.
func (s *PostgresStore) addStudyEvidenceLookups(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	return forEachResolvedLookup(ctx, s.pool, owner, language, func(row sqlcgen.ListResolvedLookupOccurrencesRow, identity domain.LookupIdentity) error {
		facts.Events = append(facts.Events, domain.StudyEvidenceEvent{
			Identity: domain.WordItem(identity.Language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator),
			Kind:     domain.StudyEvidenceLookup,
			At:       row.LookedUpAt,
			Surface:  row.Surface,
		})
		return nil
	})
}

// addStudyEvidenceReviews adds each word's graded reviews, with the scheduling
// state each left and the target surface of the material that showed it.
// Superseded material is read too: the review log points at what was displayed.
func (s *PostgresStore) addStudyEvidenceReviews(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceReviews(ctx, sqlcgen.ListStudyEvidenceReviewsParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the reviews of the learner's words: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		var before, after domain.StudyMemory
		if err := json.Unmarshal(row.StateBefore, &before); err != nil {
			return fmt.Errorf("decode review state before: %w", err)
		}
		if err := json.Unmarshal(row.StateAfter, &after); err != nil {
			return fmt.Errorf("decode review state after: %w", err)
		}
		grade, ok := domain.ParseStudyGrade(row.Grade)
		if !ok {
			return fmt.Errorf("decode review grade: unknown grade %q", row.Grade)
		}
		var kind domain.ReviewContextKind
		if row.ContextKind != "" {
			kind, ok = domain.ParseReviewContextKind(row.ContextKind)
			if !ok {
				return fmt.Errorf("decode review context kind: unknown kind %q", row.ContextKind)
			}
		}
		history := facts.Histories[item]
		history.Reviews = append(history.Reviews, domain.StudyEvidenceReview{
			At: row.ReviewedAt, Grade: grade, Before: before, After: after,
			ContextKind: kind, ReviewContextID: row.ReviewContextID,
		})
		facts.Histories[item] = history
		facts.Forms.Add(item, row.TargetWord, row.ReviewedAt)
	}
	return nil
}

// addStudyEvidenceAlreadyKnown adds each word's Already-known answers and the
// material they displayed.
func (s *PostgresStore) addStudyEvidenceAlreadyKnown(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceAlreadyKnown(ctx, sqlcgen.ListStudyEvidenceAlreadyKnownParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the learner's Already-known answers: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		history := facts.Histories[item]
		history.AlreadyKnown = append(history.AlreadyKnown, domain.StudyEvidenceAlreadyKnown{At: row.AnsweredAt})
		facts.Histories[item] = history
		facts.Forms.Add(item, row.TargetWord, row.AnsweredAt)
	}
	return nil
}

// addStudyEvidenceReviewContexts adds the form of every used Review context,
// with the time the learner reviewed it. A form belongs to the word whose
// context showed it.
func (s *PostgresStore) addStudyEvidenceReviewContexts(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidenceReviewContexts(ctx, sqlcgen.ListStudyEvidenceReviewContextsParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the used Review context forms: %w", err)
	}
	for _, row := range rows {
		item := studyEvidenceItem(row.ItemKind, row.Language, row.CanonicalLemma, row.Upos, row.LexicalDiscriminator)
		if item.ItemKind != domain.StudyItemWord {
			continue
		}
		facts.Forms.Add(item, row.Surface, row.ReviewedAt)
	}
	return nil
}

// addStudyEvidencePrimed adds every first answer of a Primer card in the
// language: a word was primed before an event when one of its cards was first
// answered before that moment (ADR 0178 decision 8). A later Again answer is not
// stored, so it adds no moment.
func (s *PostgresStore) addStudyEvidencePrimed(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	rows, err := sqlcgen.New(s.pool).ListStudyEvidencePrimedMoments(ctx, sqlcgen.ListStudyEvidencePrimedMomentsParams{Owner: owner, Language: language})
	if err != nil {
		return fmt.Errorf("read the Primer cards' first answers: %w", err)
	}
	for _, row := range rows {
		item := domain.WordItem(row.Language, row.CanonicalLemma, domain.UPOS(row.Upos), row.LexicalDiscriminator)
		facts.Primed.Add(item, row.FirstAnsweredAt.Time)
	}
	return nil
}

// addStudyEvidencePrimerAlreadyKnown adds the event words whose Primer card
// first answer is Already known: the raw answer that keeps a word out of both
// Not-in-study rows (ADR 0190 decision 11), even after a Lookup cancelled its
// pre-screen. Only event words can reach those rows, so the read is batched
// over them.
func (s *PostgresStore) addStudyEvidencePrimerAlreadyKnown(ctx context.Context, facts *domain.StudyEvidenceFacts, owner, language string) error {
	identities := make([]domain.StudyItem, 0, len(facts.Events))
	seen := make(map[domain.StudyItem]bool, len(facts.Events))
	for _, event := range facts.Events {
		if seen[event.Identity] {
			continue
		}
		seen[event.Identity] = true
		identities = append(identities, event.Identity)
	}
	if len(identities) == 0 {
		return nil
	}
	alreadyKnown, err := s.studyPrimerAlreadyKnownAmong(ctx, owner, language, identities)
	if err != nil {
		return err
	}
	facts.PrimerAlreadyKnown = alreadyKnown
	return nil
}

// studyEvidenceItem is a stored Study item's identity.
func studyEvidenceItem(kind, language, canonicalLemma, upos, lexicalDiscriminator string) domain.StudyItem {
	return domain.StudyItem{
		ItemKind: studyItemKind(kind), Language: language, CanonicalLemma: canonicalLemma,
		UPOS: domain.UPOS(upos), LexicalDiscriminator: lexicalDiscriminator,
	}
}
