package persistence

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"

	"github.com/jackc/pgx/v5"
	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/checked"
	"github.com/justin-hayes/mouseion/internal/domain"
	"golang.org/x/text/unicode/norm"
)

// concordanceTerms normalizes one submitted term for lemma and form matching.
// The lemma key follows the language's canonical-lemma profile so it equals
// stored effective lemmas; the form key only folds case (and Greek final
// sigma) so accents and other spelling distinctions stay meaningful. A
// dedicated-profile language never falls back to the language-neutral profile:
// an unresolved one is reported as unsupported instead, and its form key is the
// profile key that is compared against the stored Go-computed search key rather
// than SQL case folding.
func concordanceTerms(language, term string) (lemma, form string, err error) {
	term = norm.NFC.String(strings.TrimSpace(term))
	profile, err := canonicalization.For(language)
	dedicated := canonicalization.DedicatedProfileLanguage(language)
	if err != nil {
		if dedicated {
			return "", "", err
		}
		profile = canonicalization.LanguageNeutral()
	}
	lemma = profile.Canonical(term)
	form = strings.ReplaceAll(strings.ToLower(term), "ς", "σ")
	if dedicated {
		form = profile.Canonical(term)
	}
	return lemma, form, nil
}

// ListVocabularyConcordance returns one page of effective-lemma or literal
// word-form matches from current analyses. An unspecified interpretation is
// recognized first: an evidenced effective lemma wins and expands its observed
// forms; otherwise only the typed source form matches. Fetching one extra row
// determines whether a next page exists without inventing a total.
func (s *PostgresStore) ListVocabularyConcordance(ctx context.Context, owner, language string, lookup domain.ConcordanceLookup) (pageResult domain.ConcordanceResult, errResult error) {
	language = canonicalization.NormalizeLanguage(language)
	if lookup.Page < 1 {
		lookup.Page = 1
	}
	tx, err := s.pool.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.RepeatableRead, AccessMode: pgx.ReadOnly})
	if err != nil {
		return domain.ConcordanceResult{}, err
	}
	defer func() {
		if err := tx.Rollback(ctx); !errors.Is(err, pgx.ErrTxClosed) {
			errResult = errors.Join(errResult, err)
		}
	}()
	if lookup.Match == domain.ConcordanceMatchConstruction {
		return s.listConstructionConcordance(ctx, tx, owner, language, lookup)
	}
	revision, err := concordanceRevision(ctx, tx, owner, language, lookup.ReadByYou)
	if err != nil {
		return domain.ConcordanceResult{}, err
	}
	if lookup.Revision != "" && lookup.Revision != revision {
		return domain.ConcordanceResult{Page: lookup.Page, HasPrevious: lookup.Page > 1, Revision: revision, Stale: true}, nil
	}
	queries := sqlcgen.New(tx)
	interpretation, err := recognizeConcordanceMatch(ctx, queries, owner, language, lookup)
	if err != nil {
		return domain.ConcordanceResult{}, err
	}
	result := domain.ConcordanceResult{Page: lookup.Page, HasPrevious: lookup.Page > 1, Revision: revision, Match: interpretation.match, Term: interpretation.term}
	priority, err := loadConcordancePriority(ctx, queries, owner, language, lookup.Priority)
	if err != nil {
		return domain.ConcordanceResult{}, err
	}
	result.PriorityBookID, result.PriorityTitle = priority.bookID, priority.title
	if priority.invalid {
		result.InvalidPriority = true
		return result, nil
	}
	const maxConcordancePage = int((1<<31-1)/25 + 1)
	if lookup.Page > maxConcordancePage {
		return concordancePastTheLastPage(ctx, tx, result, priority)
	}
	page, structures, err := loadConcordancePage(ctx, tx, queries, owner, language, lookup, interpretation, result.PriorityBookID)
	if err != nil {
		return domain.ConcordanceResult{}, err
	}
	result.PriorityState = concordancePriorityState(result.PriorityBookID, priority.analyzed, page.priorityMatched)
	result.Occurrences = projectConcordanceOccurrences(page.rows, structures)
	attachConcordanceEncounters(&result, language, page)
	if err := applyConcordancePage(&result, language, page, interpretation); err != nil {
		return domain.ConcordanceResult{}, err
	}
	return result, nil
}

// concordancePastTheLastPage is the result of a page number no lookup can reach:
// no rows, and a way back.
func concordancePastTheLastPage(ctx context.Context, tx pgx.Tx, result domain.ConcordanceResult, priority concordancePriority) (domain.ConcordanceResult, error) {
	if err := tx.Commit(ctx); err != nil {
		return domain.ConcordanceResult{}, err
	}
	result.HasPrevious = true
	result.PriorityState = concordancePriorityState(result.PriorityBookID, priority.analyzed, false)
	return result, nil
}

// applyConcordancePage copies what the page's rows said about the whole lookup
// onto the result: whether it continues or has more, the matches a table of
// contents hid, and the forms the lemma was found in.
func applyConcordancePage(result *domain.ConcordanceResult, language string, page concordanceRowPage, interpretation concordanceInterpretation) error {
	result.HasNext, result.Continued, result.TocHidden = page.hasNext, page.continued, page.tocHidden
	forms, err := concordanceForms(language, page.forms, interpretation.form)
	result.Forms = forms
	return err
}

// concordanceReading is what the learner's reading gave a lookup before its
// rows are paged: a lemma lookup's whole identity set with summaries, or a
// filtered form lookup's occurrence keys (and markers). occurrenceKeys is the
// exact occurrence-key encoding the page query filters on.
type concordanceReading struct {
	stats          map[domain.LookupIdentity]domain.EncounterStats
	order          []domain.LookupIdentity
	headwords      map[domain.LookupIdentity]string
	occurrenceKeys []string
}

// concordanceEncounterReading loads the reading a lookup needs before paging.
// A lemma lookup always reads its whole-lookup history, because its summary
// covers every matched identity whichever page it appears on. A form lookup
// reads it only for the Read by you filter, whose membership is "has an
// Encounter": its identities are not the ones the word list and Study name, so
// it shows no summary. A construction lookup keeps its own path. A lemma
// lookup whose caller already read its history (the lookup's Encounters) reads
// nothing and shows no summary: it has no summary order or headwords.
func concordanceEncounterReading(ctx context.Context, db sqlcgen.DBTX, owner, language string, interpretation concordanceInterpretation, lookup domain.ConcordanceLookup) (concordanceReading, bool, error) {
	switch {
	case interpretation.match == domain.ConcordanceMatchLemma && lookup.Encounters != nil:
		return concordanceReading{stats: lookup.Encounters, occurrenceKeys: encounterOccurrenceKeys(lookup.Encounters)}, true, nil
	case interpretation.match == domain.ConcordanceMatchLemma:
		stats, order, headwords, keys, err := lemmaEncounterStats(ctx, db, owner, language, interpretation.term, interpretation.upos)
		if err != nil {
			return concordanceReading{}, false, err
		}
		return concordanceReading{stats: stats, order: order, headwords: headwords, occurrenceKeys: keys}, true, nil
	case interpretation.match == domain.ConcordanceMatchForm && lookup.ReadByYou:
		stats, order, headwords, keys, err := formEncounterStats(ctx, db, owner, language, interpretation.term, interpretation.formOnKey)
		if err != nil {
			return concordanceReading{}, false, err
		}
		return concordanceReading{stats: stats, order: order, headwords: headwords, occurrenceKeys: keys}, true, nil
	}
	return concordanceReading{}, false, nil
}

// concordancePageReadingState says how a page gets its encounter reading.
type concordancePageReadingState int

const (
	// concordancePageReadingOmitted reads no history and marks nothing.
	concordancePageReadingOmitted concordancePageReadingState = iota
	// concordancePageReadingPrePaged uses a reading that already covers the
	// whole lookup.
	concordancePageReadingPrePaged
	// concordancePageReadingPage reads the page's identities' history after
	// paging.
	concordancePageReadingPage
)

// loadConcordancePageReading is the encounter reading a page uses. A lookup
// that omits Encounters and is not filtered by ReadByYou reads no history and
// marks nothing; ReadByYou's membership needs the history, so it still reads it.
func loadConcordancePageReading(ctx context.Context, db sqlcgen.DBTX, owner, language string, lookup domain.ConcordanceLookup, interpretation concordanceInterpretation) (concordanceReading, concordancePageReadingState, error) {
	if lookup.OmitEncounters && !lookup.ReadByYou {
		return concordanceReading{}, concordancePageReadingOmitted, nil
	}
	reading, hasReading, err := concordanceEncounterReading(ctx, db, owner, language, interpretation, lookup)
	if err != nil {
		return concordanceReading{}, concordancePageReadingOmitted, err
	}
	if hasReading {
		return reading, concordancePageReadingPrePaged, nil
	}
	return concordanceReading{}, concordancePageReadingPage, nil
}

// loadConcordancePage fetches the page's rows and their snapshots' structure,
// then commits the read-only transaction. Structure is loaded before the
// commit so the page and its roles come from the same repeatable snapshot.
func loadConcordancePage(ctx context.Context, tx pgx.Tx, queries *sqlcgen.Queries, owner, language string, lookup domain.ConcordanceLookup, interpretation concordanceInterpretation, priorityBook string) (concordanceRowPage, map[concordanceStructureKey]domain.SnapshotStructure, error) {
	page := lookup.Page
	reading, readingState, err := loadConcordancePageReading(ctx, tx, owner, language, lookup, interpretation)
	if err != nil {
		return concordanceRowPage{}, nil, err
	}
	var occurrenceKeys []string
	if readingState == concordancePageReadingPrePaged {
		occurrenceKeys = reading.occurrenceKeys
	}
	rows, err := loadConcordanceRows(ctx, queries, owner, language, page, interpretation, priorityBook, lookup.ReadByYou, occurrenceKeys)
	if err != nil {
		return concordanceRowPage{}, nil, err
	}
	structures, err := loadConcordanceStructures(ctx, tx, owner, rows)
	if err != nil {
		return concordanceRowPage{}, nil, err
	}
	pageRows := trimConcordanceRows(rows, page)
	// Every lookup marks the occurrences the learner met. A pre-paged reading
	// already covers the whole lookup; otherwise (an unfiltered form lookup)
	// the page identities are read now, once. An omitted reading skips both.
	switch readingState {
	case concordancePageReadingPrePaged:
		pageRows.encounters = reading.stats
		pageRows.summaryOrder = reading.order
		pageRows.headwords = reading.headwords
	case concordancePageReadingPage:
		if err := loadPageEncounterHistory(ctx, tx, owner, language, &pageRows); err != nil {
			return concordanceRowPage{}, nil, err
		}
	case concordancePageReadingOmitted:
	}
	if !lookup.OmitLookupCounts && readingState == concordancePageReadingPrePaged && interpretation.match == domain.ConcordanceMatchLemma && len(reading.order) > 0 {
		lookups, err := identityLookupCounts(ctx, tx, owner, language, reading.order)
		if err != nil {
			return concordanceRowPage{}, nil, err
		}
		pageRows.lookups = lookups
	}
	if err := tx.Commit(ctx); err != nil {
		return concordanceRowPage{}, nil, err
	}
	return pageRows, structures, nil
}

// loadPageEncounterHistory reads, once for the page, what the learner's reading
// gave the page's identities. It is used when no whole-lookup reading preceded
// paging, so an unfiltered form lookup still marks its met occurrences.
func loadPageEncounterHistory(ctx context.Context, db sqlcgen.DBTX, owner, language string, page *concordanceRowPage) error {
	identities := concordancePageIdentities(language, page.rows)
	if len(identities) == 0 {
		return nil
	}
	encounters, err := identityEncounterStats(ctx, db, owner, identities)
	if err != nil {
		return err
	}
	page.encounters = encounters
	return nil
}

// concordancePageIdentities lists the effective vocabulary identities the page's
// rows match, once each, in page order.
func concordancePageIdentities(language string, rows []sqlcgen.ListVocabularyConcordanceRow) []domain.LookupIdentity {
	seen := make(map[domain.LookupIdentity]struct{}, len(rows))
	identities := make([]domain.LookupIdentity, 0, len(rows))
	for _, row := range rows {
		identity := concordanceRowIdentity(language, row)
		if _, ok := seen[identity]; ok {
			continue
		}
		seen[identity] = struct{}{}
		identities = append(identities, identity)
	}
	return identities
}

// concordanceRowIdentity is the effective vocabulary identity a page row
// renders. A correction that changes the lemma carries no discriminator, as
// selection.Effective gives it.
func concordanceRowIdentity(language string, row sqlcgen.ListVocabularyConcordanceRow) domain.LookupIdentity {
	discriminator := strings.TrimSpace(row.LexicalDiscriminator)
	if strings.TrimSpace(row.CanonicalLemma) != strings.TrimSpace(row.EffectiveLemma) {
		discriminator = ""
	}
	return domain.LookupIdentity{
		Language:             language,
		CanonicalLemma:       strings.TrimSpace(row.EffectiveLemma),
		UPOS:                 domain.UPOS(strings.ToUpper(strings.TrimSpace(row.Upos))),
		LexicalDiscriminator: discriminator,
	}
}

// attachConcordanceEncounters sets each occurrence's last Encounter. A lemma
// lookup also gets one summary line per matched identity the learner has met,
// for the whole lookup, in a stable identity order. An identity met nowhere
// keeps no line, and the markers stay on it too.
func attachConcordanceEncounters(result *domain.ConcordanceResult, language string, page concordanceRowPage) {
	if len(page.encounters) == 0 {
		return
	}
	for index, row := range page.rows {
		if index >= len(result.Occurrences) {
			continue
		}
		identity := concordanceRowIdentity(language, row)
		stat, met := page.encounters[identity]
		if !met {
			continue
		}
		if last, ok := stat.OccurrenceLast[domain.EncounterOccurrenceKey{
			BookID: row.BookID, UnitID: row.UnitID, Start: row.UnitStartOffset, End: row.UnitEndOffset,
		}]; ok {
			result.Occurrences[index].LastMet = last
		}
	}
	for _, identity := range page.summaryOrder {
		stat := page.encounters[identity]
		if stat.Count == 0 {
			continue
		}
		identity.Headword = page.headwords[identity]
		result.EncounterSummaries = append(result.EncounterSummaries, domain.ConcordanceEncounterSummary{
			Identity: identity, Count: stat.Count, BookCount: stat.BookCount,
			First: stat.First, Last: stat.Last, Lookups: page.lookups[identity],
		})
	}
}

// concordanceStructureKey identifies one exact snapshot that a page's
// occurrences resolve through.
type concordanceStructureKey struct{ source, snapshot string }

// loadConcordanceStructures fetches the recorded structure of every distinct
// snapshot the page references. SQL supplies structural facts only; the Go
// projection decides speaker-label overlap and the Study restriction.
func loadConcordanceStructures(ctx context.Context, db sqlcgen.DBTX, owner string, rows []sqlcgen.ListVocabularyConcordanceRow) (map[concordanceStructureKey]domain.SnapshotStructure, error) {
	structures := make(map[concordanceStructureKey]domain.SnapshotStructure)
	for _, row := range rows {
		key := concordanceStructureKey{source: row.SourceMaterialID, snapshot: row.SnapshotID}
		if _, loaded := structures[key]; loaded {
			continue
		}
		structure, err := LoadSnapshotStructure(ctx, db, owner, key.source, key.snapshot)
		if err != nil {
			return nil, err
		}
		structures[key] = structure
	}
	return structures, nil
}

// concordanceRevision fingerprints the current analysis identity and occurrence
// corrections for the owner and study language, so a later page request can
// detect that the evidence it was built from changed. A Read by you lookup also
// fingerprints the Document links, Read spans and placements that decide its
// membership: linking, unlinking or placing a span between two pages is a
// change the Refresh path must offer.
func concordanceRevision(ctx context.Context, tx pgx.Tx, owner, language string, readByYou bool) (string, error) {
	var revision string
	err := tx.QueryRow(ctx, `
		SELECT md5(
		  COALESCE((SELECT jsonb_agg(jsonb_build_array(ca.book_id, ca.analysis_run_id, ca.corpus_id, b.title) ORDER BY ca.book_id)::text
		    FROM current_analysis_identity ca
		    JOIN books b ON b.owner_id=ca.owner_id AND b.id=ca.book_id
		    WHERE ca.owner_id=$1 AND b.language_tag=$2), '[]')
		  || '|' || COALESCE((SELECT jsonb_agg(jsonb_build_array(d.book_id, d.corpus_id, d.analysis_run_id,
		        d.source_document_id, d.start_offset, d.end_offset, d.canonical_lemma, d.excluded)
		        ORDER BY d.book_id, d.corpus_id, d.analysis_run_id, d.source_document_id, d.start_offset, d.end_offset)::text
		    FROM occurrence_lemma_corrections d
		    JOIN current_analysis_identity ca ON ca.owner_id=d.owner_id AND ca.book_id=d.book_id
		      AND ca.analysis_run_id=d.analysis_run_id AND ca.corpus_id=d.corpus_id
		    JOIN books b ON b.owner_id=ca.owner_id AND b.id=ca.book_id
		    WHERE d.owner_id=$1 AND b.language_tag=$2), '[]')
		  || CASE WHEN $3::boolean THEN
		    '|' || COALESCE((SELECT jsonb_agg(jsonb_build_array(k.book_id, k.document_digest) ORDER BY k.book_id, k.document_digest)::text
		      FROM document_links k
		      JOIN books b ON b.owner_id=k.owner_id AND b.id=k.book_id
		      WHERE k.owner_id=$1 AND b.language_tag=$2), '[]')
		    || '|' || COALESCE((SELECT jsonb_agg(jsonb_build_array(s.id, s.document_digest, s.device_id, s.started_at, s.duration_seconds)
		        ORDER BY s.id)::text
		      FROM read_spans s
		      JOIN document_links k ON k.owner_id=s.owner_id AND k.document_digest=s.document_digest
		      JOIN books b ON b.owner_id=k.owner_id AND b.id=k.book_id
		      WHERE s.owner_id=$1 AND b.language_tag=$2), '[]')
		    || '|' || COALESCE((SELECT jsonb_agg(jsonb_build_array(p.read_span_id, p.analysis_run_id, p.corpus_id,
		          p.unit_id, p.span_start, p.span_end, p.reason) ORDER BY p.read_span_id, p.unit_id)::text
		      FROM read_span_placements p
		      JOIN read_spans s ON s.id=p.read_span_id
		      JOIN document_links k ON k.owner_id=s.owner_id AND k.document_digest=s.document_digest
		      JOIN books b ON b.owner_id=k.owner_id AND b.id=k.book_id
		      WHERE s.owner_id=$1 AND b.language_tag=$2), '[]')
		    ELSE '' END
		)`, owner, language, readByYou).Scan(&revision)
	return revision, err
}

// concordanceInterpretation is a resolved lookup interpretation: the match mode,
// the UPOS filter (empty unless the match is the lemma), the term the query
// matches on, and whether a form match uses the stored dedicated-profile search
// key rather than SQL case folding.
type concordanceInterpretation struct {
	match     string
	upos      domain.UPOS
	term      string
	formOnKey bool
	// form is the key of the form a lemma lookup is narrowed to, or empty.
	form string
}

// recognizeConcordanceMatch resolves the requested interpretation. An explicit
// match is honored; an unspecified one is recognized from evidence, preferring
// an evidenced effective lemma over the literal source form.
func recognizeConcordanceMatch(ctx context.Context, queries *sqlcgen.Queries, owner, language string, lookup domain.ConcordanceLookup) (concordanceInterpretation, error) {
	lemmaTerm, formTerm, err := concordanceTerms(language, lookup.Term)
	if err != nil {
		return concordanceInterpretation{}, err
	}
	interpretation := concordanceInterpretation{
		match: lookup.Match, upos: lookup.UPOS,
		formOnKey: canonicalization.DedicatedProfileLanguage(language),
	}
	if interpretation.match == "" {
		evidenced, matchErr := queries.ConcordanceLemmaEvidenced(ctx, sqlcgen.ConcordanceLemmaEvidencedParams{
			Owner: owner, Language: language, Term: lemmaTerm,
		})
		if matchErr != nil {
			return concordanceInterpretation{}, matchErr
		}
		interpretation.match = domain.ConcordanceMatchForm
		if evidenced {
			interpretation.match = domain.ConcordanceMatchLemma
		}
	}
	if interpretation.match != domain.ConcordanceMatchLemma {
		interpretation.upos = ""
	}
	interpretation.term = formTerm
	if interpretation.match == domain.ConcordanceMatchLemma {
		interpretation.term = lemmaTerm
		if strings.TrimSpace(lookup.Form) != "" {
			_, interpretation.form, err = concordanceTerms(language, lookup.Form)
			if err != nil {
				return concordanceInterpretation{}, err
			}
		}
	}
	return interpretation, nil
}

// concordancePriority is a captured priority Book after validation. An invalid
// identity (malformed, unowned, or in another language) is reported rather than
// treated as the explicit absence of a priority.
type concordancePriority struct {
	bookID   string
	title    string
	analyzed bool
	invalid  bool
}

// loadConcordancePriority validates a captured priority Book identity and loads
// its title and analysis state. A malformed identity or one that is not the
// owner's Book in the study language is invalid; it never opens another owner's
// Book.
func loadConcordancePriority(ctx context.Context, queries *sqlcgen.Queries, owner, language, priority string) (concordancePriority, error) {
	if priority == "" || priority == domain.ConcordancePriorityNone {
		return concordancePriority{}, nil
	}
	if !concordanceBookIDPattern.MatchString(priority) {
		return concordancePriority{invalid: true}, nil
	}
	book, err := queries.GetConcordancePriorityBook(ctx, sqlcgen.GetConcordancePriorityBookParams{
		Owner: owner, Book: priority, Language: language,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return concordancePriority{invalid: true}, nil
	}
	if err != nil {
		return concordancePriority{}, err
	}
	return concordancePriority{bookID: priority, title: book.Title, analyzed: book.Analyzed}, nil
}

// loadConcordanceRows fetches the page's rows. Later pages start one row early
// so the preceding row can say whether the first Book group is a continuation.
func loadConcordanceRows(ctx context.Context, queries *sqlcgen.Queries, owner, language string, page int, interpretation concordanceInterpretation, priorityBook string, readByYou bool, occurrenceKeys []string) ([]sqlcgen.ListVocabularyConcordanceRow, error) {
	offset := (int64(page) - 1) * 25
	if page > 1 {
		offset--
	}
	return queries.ListVocabularyConcordance(ctx, sqlcgen.ListVocabularyConcordanceParams{
		Owner: owner, Language: language, Match: interpretation.match, Term: interpretation.term, Upos: string(interpretation.upos),
		PriorityBook: priorityBook, FormOnKey: interpretation.formOnKey, Offset: offset,
		ReadByYou: readByYou, ReadOccurrences: occurrenceKeys, Form: interpretation.form,
	})
}

// concordanceRowPage is one requested page after trimming the extra row that
// proves a next page and the leading row that carries the previous page's Book
// identity.
type concordanceRowPage struct {
	rows            []sqlcgen.ListVocabularyConcordanceRow
	priorityMatched bool
	// tocHidden is how many matches of the whole lookup sit in a table of
	// contents and were left out; every row carries it, so it is zero only
	// when the page has no rows.
	tocHidden int64
	forms     []byte
	hasNext   bool
	continued bool
	// encounters and lookups are the page identities' reading history, read in
	// the page's snapshot. A lemma lookup's encounters cover every identity the
	// whole lookup matches, and summaryOrder lists them deterministically;
	// headwords carries each summary identity's citation form.
	encounters   map[domain.LookupIdentity]domain.EncounterStats
	lookups      map[domain.LookupIdentity]int64
	summaryOrder []domain.LookupIdentity
	headwords    map[domain.LookupIdentity]string
}

// trimConcordanceRows turns the one-extra-row fetch into a page: on later pages
// the leading row reconstructs whether the first Book group continues, and a
// row beyond the page size proves a next page without inventing a total.
func trimConcordanceRows(rows []sqlcgen.ListVocabularyConcordanceRow, page int) concordanceRowPage {
	pageRows := concordanceRowPage{priorityMatched: len(rows) > 0 && rows[0].PriorityMatched}
	if len(rows) > 0 {
		pageRows.tocHidden, pageRows.forms = rows[0].TocHidden, rows[0].Forms
	}
	var previousBookID string
	if page > 1 && len(rows) > 0 {
		previousBookID, rows = rows[0].BookID, rows[1:]
	}
	if len(rows) > 25 {
		pageRows.hasNext = true
		rows = rows[:25]
	}
	pageRows.rows = rows
	pageRows.continued = len(rows) > 0 && rows[0].BookID == previousBookID
	return pageRows
}

// projectConcordanceOccurrences maps result rows to the occurrence fields the
// page renders, applying the recorded snapshot structure to the Study rule.
func projectConcordanceOccurrences(rows []sqlcgen.ListVocabularyConcordanceRow, structures map[concordanceStructureKey]domain.SnapshotStructure) []domain.ConcordanceResultOccurrence {
	var occurrences []domain.ConcordanceResultOccurrence
	for _, row := range rows {
		structure := structures[concordanceStructureKey{source: row.SourceMaterialID, snapshot: row.SnapshotID}]
		occurrences = append(occurrences, domain.ConcordanceResultOccurrence{
			ConcordanceOccurrence: concordanceOccurrenceFromFields(
				row.Surface, row.CanonicalLemma, domain.UPOS(row.Upos), row.Headword, row.Dependency,
				row.HeadOrdinal, pgText(row.HeadSurface), row.SentenceText,
				row.SentenceStartOffset, row.SentenceEndOffset, row.UnitStartOffset,
				row.UnitEndOffset, row.BookStartOffset, row.BookEndOffset,
				row.BookID, row.BookTitle, row.SourceMaterialID, row.AnalysisRunID,
				row.CorpusID, row.UnitID, row.ChapterTitle, row.UnitOrder,
				row.SentenceOrdinal, row.TokenOrdinal, row.SentenceCitations,
			),
			RawLemma: row.RawLemma, EffectiveLemma: row.EffectiveLemma,
			Corrected: row.Corrected, Excluded: row.Excluded,
			SpeakerLabel:     speakerLabelOverlap(structure, row.UnitID, row.UnitStartOffset, row.UnitEndOffset),
			StudyUnavailable: speakerLabelOverlap(structure, row.UnitID, row.SentenceUnitStartOffset, row.SentenceUnitEndOffset),
			Attribution:      sourceAttributionAt(structure, row.UnitID, row.UnitText, row.SentenceUnitStartOffset, row.SentenceUnitEndOffset),
		})
	}
	return occurrences
}

// speakerLabelOverlap applies a recorded snapshot's speaker labels to one
// occurrence or sentence span. Invalid stored offsets derive no restriction
// rather than failing the whole page or read.
func speakerLabelOverlap(structure domain.SnapshotStructure, unitID string, start, end int64) bool {
	startOffset, startErr := checked.Uint64FromInt64(start)
	endOffset, endErr := checked.Uint64FromInt64(end)
	if startErr != nil || endErr != nil {
		return false
	}
	return structure.OverlapsSpeakerLabel(unitID, startOffset, endOffset)
}

// sourceAttributionAt derives the quiet metadata shown above an exact source
// span from the snapshot's recorded roles. Invalid stored offsets leave the
// slot absent rather than failing the read or inventing a speaker.
func sourceAttributionAt(structure domain.SnapshotStructure, unitID, unitText string, start, end int64) domain.SourceAttribution {
	startOffset, startErr := checked.Uint64FromInt64(start)
	endOffset, endErr := checked.Uint64FromInt64(end)
	if startErr != nil || endErr != nil {
		return domain.SourceAttribution{}
	}
	return structure.AttributionAt(domain.ExtractedUnit{ID: unitID, Text: unitText}, startOffset, endOffset)
}

// concordanceBookIDPattern is the canonical text form of a Book identity; any
// other captured priority is malformed before it reaches a uuid column.
var concordanceBookIDPattern = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// concordancePriorityState separates a priority Book with no matches from one
// whose current analysis is unavailable, so a missing analysis is never
// reported as zero occurrences.
func concordancePriorityState(priorityBookID string, analyzed, matched bool) string {
	switch {
	case priorityBookID == "":
		return ""
	case !analyzed:
		return domain.ConcordancePriorityUnavailable
	case matched:
		return domain.ConcordancePriorityMatches
	default:
		return domain.ConcordancePriorityNoMatches
	}
}

// GetVocabularySentenceStudy returns the complete token-level analyzer parse
// for one sentence in the Book's still-current analysis.
func (s *PostgresStore) GetVocabularySentenceStudy(ctx context.Context, owner, book, run, corpus, unit string, sentence, target int64, targetSurface string) (domain.SentenceStudy, error) {
	rows, err := s.queries().GetVocabularySentenceStudy(ctx, sqlcgen.GetVocabularySentenceStudyParams{
		Owner: owner, Book: book, AnalysisRun: run, Corpus: corpus, UnitID: unit,
		SentenceOrdinal: sentence, TargetOrdinal: target,
	})
	if err != nil {
		return domain.SentenceStudy{}, err
	}
	if len(rows) == 0 {
		return domain.SentenceStudy{}, pgx.ErrNoRows
	}
	first := rows[0]
	study := domain.SentenceStudy{
		AnalysisRunID: run, BookID: first.BookID, BookTitle: first.BookTitle,
		ChapterTitle: domain.UnitDisplayTitle(first.ChapterTitle, first.TitleSource, first.ManifestID, int(first.UnitOrder)+1),
		Citations:    first.SentenceCitations, SentenceText: first.SentenceText,
		UnitText:            first.UnitText,
		SentenceStartOffset: first.SentenceStartOffset,
		SentenceEndOffset:   first.SentenceEndOffset,
		SentenceOrdinal:     first.SentenceOrdinal, TargetOrdinal: first.TargetOrdinal,
		TargetSurface: targetSurface,
		// SyntaxState carries the run's recorded syntax state. An imported run
		// records native_agdt or absent; consumers show "Syntax unavailable"
		// for absent, and never the stored non-committal skeleton.
		SyntaxState: first.SyntaxState,
		// NativeTagScheme names the run's Native tagset, empty when the run
		// recorded none.
		NativeTagScheme: first.NativeTagScheme,
		Tokens:          make([]domain.SentenceStudyToken, 0, len(rows)),
	}
	structure, err := LoadSnapshotStructure(ctx, s.pool, owner, first.SourceMaterialID, first.SnapshotID)
	if err != nil {
		return domain.SentenceStudy{}, err
	}
	study.SpeakerLabelOverlap = speakerLabelOverlap(structure, first.UnitID, first.SentenceStartOffset, first.SentenceEndOffset)
	study.Attribution = sourceAttributionAt(structure, first.UnitID, first.UnitText, first.SentenceStartOffset, first.SentenceEndOffset)
	for _, row := range rows {
		if row.TokenOrdinal < 0 {
			continue // A sentence may be valid source text with no syntax tokens.
		}
		study.Language = row.Language
		morphology := make(map[string]string)
		if len(row.Morphology) > 0 {
			if err := json.Unmarshal(row.Morphology, &morphology); err != nil {
				// A stored value the analyzer's string map cannot represent
				// contributes no features rather than failing the whole
				// sentence-study read. Missing features are shown honestly.
				morphology = map[string]string{}
			}
		}
		study.Tokens = append(study.Tokens, domain.SentenceStudyToken{
			Surface:  row.Surface,
			RawLemma: row.RawLemma, EffectiveLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos),
			Dependency: row.Dependency, HeadSurface: row.HeadSurface,
			Ordinal: row.TokenOrdinal, HeadOrdinal: row.Head,
			StartOffset: row.StartOffset, EndOffset: row.EndOffset,
			Headword:          row.Headword,
			NativeTag:         row.NativeTag,
			HeadUnprintedNode: row.HeadUnprintedNode,
			Morphology:        morphology,
		})
	}
	if err := s.loadNativeSentenceStudy(ctx, &study, owner, run, corpus, sentence); err != nil {
		return domain.SentenceStudy{}, err
	}
	if study.MultiwordTokens, err = s.sentenceStudyMultiwordTokens(ctx, owner, run, corpus, sentence); err != nil {
		return domain.SentenceStudy{}, err
	}
	decisions, err := s.queries().GetSentenceStudyDecisions(ctx, sqlcgen.GetSentenceStudyDecisionsParams{
		Owner: owner, Book: book, AnalysisRun: run, Corpus: corpus, UnitID: unit,
		SentenceStart: first.SentenceStartOffset, SentenceEnd: first.SentenceEndOffset,
		Language: study.Language,
	})
	if err != nil {
		return domain.SentenceStudy{}, err
	}
	attributeSentenceStudyDecisions(&study, decisions)
	return study, nil
}

// attributeSentenceStudyDecisions applies each decision only to the single
// persisted analyzed word its exact owner/Book/analysis/source-document/span
// addresses: the span's first word, which the query names by ordinal
// (ADR 0150). A decision that addresses no word, more than one, or a word the
// selected sentence does not present is recorded as unresolved and applied to
// no word: a narrowed presentation subset never proves uniqueness, and no
// sibling is chosen by lemma, part of speech or surface.
func attributeSentenceStudyDecisions(study *domain.SentenceStudy, decisions []sqlcgen.GetSentenceStudyDecisionsRow) {
	type addressedWord struct{ start, end, ordinal int64 }
	wordAt := make(map[addressedWord]int, len(study.Tokens))
	for index, token := range study.Tokens {
		wordAt[addressedWord{token.StartOffset, token.EndOffset, token.Ordinal}] = index
	}
	for _, decision := range decisions {
		index, matched := wordAt[addressedWord{decision.StartOffset, decision.EndOffset, decision.WordOrdinal}]
		// A decision with no addressed word, more than one, or a correction
		// with no proposed lemma (missing evidence) cannot be attributed.
		if !matched || decision.AddressedWords != 1 || (!decision.Excluded && decision.CanonicalLemma == "") {
			study.UnresolvedDecisions = append(study.UnresolvedDecisions, domain.SentenceStudyDecision{
				StartOffset: decision.StartOffset, EndOffset: decision.EndOffset,
				CanonicalLemma: decision.CanonicalLemma, Excluded: decision.Excluded,
				AddressedWords: decision.AddressedWords,
			})
			continue
		}
		token := &study.Tokens[index]
		if decision.Excluded {
			token.Excluded = true
			continue
		}
		token.Corrected = true
		token.EffectiveLemma = decision.CanonicalLemma
		token.CorrectedHeadword = decision.Headword
	}
}

func concordanceOccurrenceFromFields(
	surface, canonicalLemma string, upos domain.UPOS, headword, dependency string,
	headOrdinal int64, headSurface, sentenceText string,
	sentenceStartOffset, sentenceEndOffset, unitStartOffset, unitEndOffset,
	bookStartOffset, bookEndOffset int64,
	bookID, bookTitle, sourceMaterialID, analysisRunID, corpusID, unitID, chapterTitle string,
	unitOrder, sentenceOrdinal, tokenOrdinal int64, citations []string,
) domain.ConcordanceOccurrence {
	return domain.ConcordanceOccurrence{
		Surface: surface, CanonicalLemma: canonicalLemma, UPOS: upos, Headword: headword,
		Dependency: dependency, HeadOrdinal: headOrdinal, HeadSurface: headSurface,
		SentenceText:        sentenceText,
		SentenceStartOffset: sentenceStartOffset, SentenceEndOffset: sentenceEndOffset,
		UnitStartOffset: unitStartOffset, UnitEndOffset: unitEndOffset,
		BookStartOffset: bookStartOffset, BookEndOffset: bookEndOffset,
		BookID: bookID, BookTitle: bookTitle, SourceMaterialID: sourceMaterialID,
		AnalysisRunID: analysisRunID, CorpusID: corpusID, UnitID: unitID,
		ChapterTitle: chapterTitle, UnitOrder: unitOrder, SentenceOrdinal: sentenceOrdinal,
		TokenOrdinal: tokenOrdinal, Citations: citations,
	}
}

// loadNativeSentenceStudy reads what only a native_agdt run stores for a
// sentence: its unprinted syntax nodes and its current Construction occurrences.
// Any other syntax state stores neither, and the caller does not ask.
func (s *PostgresStore) loadNativeSentenceStudy(ctx context.Context, study *domain.SentenceStudy, owner, run, corpus string, sentence int64) (err error) {
	if study.SyntaxState != syntaxStateNativeAGDT {
		return nil
	}
	if study.UnprintedNodes, err = s.sentenceStudyUnprintedNodes(ctx, owner, run, corpus, sentence); err != nil {
		return err
	}
	study.Constructions, err = s.sentenceStudyConstructions(ctx, owner, run, corpus, sentence)
	return err
}

// sentenceStudyMultiwordTokens reads the Multiword tokens of one sentence, for
// a run of any syntax state.
func (s *PostgresStore) sentenceStudyMultiwordTokens(ctx context.Context, owner, run, corpus string, sentence int64) ([]domain.SentenceStudyMultiwordToken, error) {
	rows, err := s.queries().GetSentenceStudyMultiwordTokens(ctx, sqlcgen.GetSentenceStudyMultiwordTokensParams{
		Owner: owner, AnalysisRun: run, Corpus: corpus, SentenceOrdinal: sentence,
	})
	if err != nil {
		return nil, err
	}
	var multiwords []domain.SentenceStudyMultiwordToken
	for _, row := range rows {
		multiwords = append(multiwords, domain.SentenceStudyMultiwordToken{
			FirstWord: row.FirstWordOrdinal, LastWord: row.LastWordOrdinal,
			WrittenForm: row.WrittenForm, StartOffset: row.StartOffset, EndOffset: row.EndOffset,
		})
	}
	return multiwords, nil
}

// sentenceStudyUnprintedNodes reads the Unprinted syntax nodes of one sentence
// of a native_agdt run.
func (s *PostgresStore) sentenceStudyUnprintedNodes(ctx context.Context, owner, run, corpus string, sentence int64) ([]domain.UnprintedSyntaxNode, error) {
	rows, err := s.queries().GetSentenceStudyUnprintedNodes(ctx, sqlcgen.GetSentenceStudyUnprintedNodesParams{
		Owner: owner, AnalysisRun: run, Corpus: corpus, SentenceOrdinal: sentence,
	})
	if err != nil {
		return nil, err
	}
	var nodes []domain.UnprintedSyntaxNode
	for _, row := range rows {
		nodes = append(nodes, domain.UnprintedSyntaxNode{
			SourceID: row.SourceID, Dependency: row.Dependency,
			HeadTokenOrdinal: row.HeadTokenOrdinal.Int64, HasHeadToken: row.HeadTokenOrdinal.Valid,
			HeadUnprintedNode: row.HeadUnprintedNode,
		})
	}
	return nodes, nil
}

// concordanceForms decodes the forms a lemma lookup was found in and marks the
// one the lookup is narrowed to. A form is applied when it reads as the same key
// the filter compares on.
func concordanceForms(language string, raw []byte, applied string) ([]domain.ConcordanceForm, error) {
	if len(raw) == 0 {
		return nil, nil
	}
	var stored []struct {
		Form  string `json:"form"`
		Count int64  `json:"count"`
	}
	if err := json.Unmarshal(raw, &stored); err != nil {
		return nil, fmt.Errorf("decode Concordance forms: %w", err)
	}
	forms := make([]domain.ConcordanceForm, 0, len(stored))
	for _, form := range stored {
		_, key, err := concordanceTerms(language, form.Form)
		if err != nil {
			return nil, err
		}
		forms = append(forms, domain.ConcordanceForm{Surface: form.Form, Count: form.Count, Applied: applied != "" && key == applied})
	}
	return forms, nil
}
