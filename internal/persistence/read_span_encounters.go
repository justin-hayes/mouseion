package persistence

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"
	"strings"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookEncounters is how many times the learner met each effective vocabulary
// identity while reading the Book, keyed by that identity in the study
// language. It counts the words that start inside a placed piece of one of the
// Book's linked Read spans in its current analysis, applies the Book's Lemma
// corrections and Occurrence exclusions as the word list does, and runs the
// Encounter rules over the spans. It reads once for the whole Book, and the
// result is Book-scoped and display only: it never changes Study. Headword is
// not part of an identity, so the keys leave it empty.
func (s *PostgresStore) BookEncounters(ctx context.Context, owner, language, bookID string) (map[domain.LookupIdentity]int64, error) {
	return bookEncounterCounts(ctx, s.pool, owner, language, bookID)
}

// IdentityEncounters is what the learner's reading gave each of the asked-for
// effective vocabulary identities across all Books: every Encounter, the number
// of Books, the first and last time, and the last time each occurrence was met.
// It reads the placed pieces of the Books' linked Read spans in their current
// analyses and the occurrences in them once, applies Lemma corrections and
// Occurrence exclusions as the word list does, and runs the Encounter rules over
// the spans. The result is keyed like the input identities; Headword is not part
// of an identity, so it is ignored when the two are compared. Identities with no
// Encounter are absent. It never changes Study.
func (s *PostgresStore) IdentityEncounters(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	return identityEncounterStats(ctx, s.dbtx(), owner, identities)
}

// LemmaEncounters is what the learner's reading gave every effective vocabulary
// identity a lemma lookup of term matches, across all Books: the whole-lookup
// history the Concordance reads for that lookup, keyed by identity with no
// Headword. upos, when given, keeps only that part of speech. A caller passes
// it to ListVocabularyConcordance as the lookup's Encounters, so reading many
// pages of the lookup reads the history once (#3441). It never changes Study.
func (s *PostgresStore) LemmaEncounters(ctx context.Context, owner, language, term string, upos domain.UPOS) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	language = canonicalization.NormalizeLanguage(language)
	lemma, err := LemmaLookupKey(language, term)
	if err != nil {
		return nil, err
	}
	stats, _, _, _, err := lemmaEncounterStats(ctx, s.pool, owner, language, lemma, upos)
	return stats, err
}

// LemmaLookupKey is the lemma a lemma lookup of term matches: the language's
// canonical form of it, as the Concordance and LemmaEncounters key it. A word
// stored before its spelling's canonical form changed has a different key.
func LemmaLookupKey(language, term string) (string, error) {
	lemma, _, err := concordanceTerms(canonicalization.NormalizeLanguage(language), term)
	return lemma, err
}

// IdentityEncounterForms is what the learner's reading gave each of the
// asked-for effective vocabulary identities across all Books, by form: the
// latest time each written form was met in an Encounter. It runs the same
// Encounter derivation as IdentityEncounters, so the two agree. Identities with
// no Encounter are absent, and Headword is not part of an identity. It never
// changes Study.
func (s *PostgresStore) IdentityEncounterForms(ctx context.Context, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.ReviewContextFormTimes, error) {
	return identityEncounterForms(ctx, s.pool, owner, identities)
}

// markEncounteredWords sets EncounterCount on the page's rows: how many times
// the learner met each row's effective vocabulary identity while reading the
// asked-for Books, summed over them. Each Book derives its Encounters
// separately, over its own placed spans and decisions, and only the page's
// identities are read and counted. It reads once for the whole page, never per
// word, and leaves the page alone while its counts are not ready, so a withheld
// word list shows no marks.
func markEncounteredWords(ctx context.Context, db sqlcgen.DBTX, owner, language string, bookIDs []string, page *domain.VocabularyBrowsePage) error {
	if len(bookIDs) == 0 || len(page.Rows) == 0 || page.BrowseCountsUpdating || page.BrowseCountsUnavailable {
		return nil
	}
	requested, lemmas := pageEncounterIdentities(language, page.Rows)
	if len(requested) == 0 {
		return nil
	}
	q := sqlcgen.New(db)
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: bookIDs})
	if err != nil {
		return fmt.Errorf("read the placed Read spans of the Books: %w", err)
	}
	if len(pieces) == 0 {
		return nil
	}
	rows, err := q.ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Books: bookIDs, Languages: []string{language}, Lemmas: lemmas,
	})
	if err != nil {
		return fmt.Errorf("read the occurrences inside the Read spans of the Books: %w", err)
	}
	if len(rows) == 0 {
		return nil
	}
	counts, err := markedBookEncounterCounts(ctx, db, owner, requested, pieces, rows)
	if err != nil {
		return err
	}
	for i := range page.Rows {
		row := &page.Rows[i]
		row.EncounterCount = counts[domain.LookupIdentity{
			Language: language, CanonicalLemma: row.CanonicalLemma, UPOS: row.UPOS, LexicalDiscriminator: row.LexicalDiscriminator,
		}]
	}
	return nil
}

// pageEncounterIdentities is the page's identities and their distinct lemmas,
// which bound the Reads whose counts the page needs.
func pageEncounterIdentities(language string, rows []domain.VocabularyBrowseRow) (map[domain.LookupIdentity]struct{}, []string) {
	requested := make(map[domain.LookupIdentity]struct{}, len(rows))
	lemmas := make([]string, 0, len(rows))
	for _, row := range rows {
		if row.CanonicalLemma == "" {
			continue
		}
		identity := domain.LookupIdentity{
			Language: language, CanonicalLemma: row.CanonicalLemma, UPOS: row.UPOS, LexicalDiscriminator: row.LexicalDiscriminator,
		}
		requested[identity] = struct{}{}
		if !slices.Contains(lemmas, identity.CanonicalLemma) {
			lemmas = append(lemmas, identity.CanonicalLemma)
		}
	}
	return requested, lemmas
}

// markedBookEncounterCounts derives each Book's Encounters separately from its
// placed pieces and the matching occurrences, summing the page's identities.
func markedBookEncounterCounts(ctx context.Context, db sqlcgen.DBTX, owner string, requested map[domain.LookupIdentity]struct{}, pieces []sqlcgen.ListReadSpanEncounterPiecesForBooksRow, rows []sqlcgen.ListReadSpanEncounterOccurrencesRow) (map[domain.LookupIdentity]int64, error) {
	spans := encounterSpansByBook(pieces)
	rowsByBook, bookOrder := groupEncounterRows(rows)
	counts := make(map[domain.LookupIdentity]int64)
	for _, bookID := range bookOrder {
		occurrences, err := markedBookEncountersOccurrences(ctx, db, owner, bookID, rowsByBook[bookID], requested)
		if err != nil {
			return nil, err
		}
		for _, encounter := range domain.DeriveEncounters(spans[bookID], occurrences) {
			identity := encounter.Identity
			identity.Headword = ""
			counts[identity]++
		}
	}
	return counts, nil
}

// markedBookEncountersOccurrences applies one Book's decisions and satisfies
// only the page's effective identities.
func markedBookEncountersOccurrences(ctx context.Context, db sqlcgen.DBTX, owner, bookID string, rows []sqlcgen.ListReadSpanEncounterOccurrencesRow, requested map[domain.LookupIdentity]struct{}) ([]domain.EncounterOccurrence, error) {
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return nil, err
	}
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		occurrences = appendIdentityEncounterOccurrence(occurrences, bookID, row.UnitID, row.TokenStart, row.TokenEnd, row.Surface, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		}, structure, func(identity domain.LookupIdentity) bool {
			identity.Headword = ""
			_, ok := requested[identity]
			return ok
		})
	}
	return occurrences, nil
}

// bookEncounterCounts loads the Book's placed pieces and the occurrences in
// them once and derives the Encounters they give.
func bookEncounterCounts(ctx context.Context, db sqlcgen.DBTX, owner, language, bookID string) (map[domain.LookupIdentity]int64, error) {
	q := sqlcgen.New(db)
	pieces, err := q.ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: []string{bookID}})
	if err != nil {
		return nil, fmt.Errorf("read the placed Read spans of Book %s: %w", bookID, err)
	}
	if len(pieces) == 0 {
		return map[domain.LookupIdentity]int64{}, nil
	}
	rows, err := q.ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Books: []string{bookID}, Languages: []string{language}, AnyTerm: true,
	})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the Read spans of Book %s: %w", bookID, err)
	}
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return nil, err
	}
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		occurrences = appendIdentityEncounterOccurrence(occurrences, bookID, row.UnitID, row.TokenStart, row.TokenEnd, row.Surface, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		}, structure, func(identity domain.LookupIdentity) bool { return identity.Language == language })
	}
	counts := make(map[domain.LookupIdentity]int64)
	for _, encounter := range domain.DeriveEncounters(encounterSpansByBook(pieces)[bookID], occurrences) {
		identity := encounter.Identity
		identity.Headword = ""
		counts[identity]++
	}
	return counts, nil
}

// identityEncounterStats loads every Book's placed pieces and the asked-for
// occurrences in them once and derives each Book's Encounters separately, since
// the "newly shows" rule works per Document digest.
func identityEncounterStats(ctx context.Context, db sqlcgen.DBTX, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.EncounterStats, error) {
	requested, lemmas, languages := requestedEncounterIdentities(identities)
	if len(requested) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil
	}
	rows, err := sqlcgen.New(db).ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Languages: languages, Lemmas: lemmas,
	})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the Read spans of the learner's Books: %w", err)
	}
	if len(rows) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil
	}
	stats, _, _, _, err := encounterHistory(ctx, db, owner, rows, func(identity domain.LookupIdentity) (domain.LookupIdentity, bool) {
		original, ok := requested[identity]
		return original, ok
	})
	return stats, err
}

// lemmaEncounterStats is what the learner's reading gave every effective
// vocabulary identity a lemma lookup matches, across all Books: the same
// aggregate IdentityEncounters returns, but the identities are discovered from
// the term's met occurrences instead of being asked for. A lookup's summary is
// therefore about the whole lookup, not only the identities on one page. upos,
// when given, keeps only that part of speech. The returned order is stable and
// occurrenceKeys is the exact key set the Read by you page filter uses.
func lemmaEncounterStats(ctx context.Context, db sqlcgen.DBTX, owner, language, lemma string, upos domain.UPOS) (map[domain.LookupIdentity]domain.EncounterStats, []domain.LookupIdentity, map[domain.LookupIdentity]string, []string, error) {
	lemma = strings.TrimSpace(lemma)
	upos = domain.UPOS(strings.TrimSpace(string(upos)))
	if lemma == "" {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil, nil, nil, nil
	}
	rows, err := sqlcgen.New(db).ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Languages: []string{language}, Lemmas: []string{lemma},
	})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read the occurrences of %s inside the learner's Read spans: %w", lemma, err)
	}
	if len(rows) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil, nil, nil, nil
	}
	return encounterHistory(ctx, db, owner, rows, func(identity domain.LookupIdentity) (domain.LookupIdentity, bool) {
		return identity, identity.Language == language && identity.CanonicalLemma == lemma &&
			(upos == "" || identity.UPOS == upos)
	})
}

// formEncounterStats is what the learner's reading gave every occurrence whose
// written form matches a form lookup's term, across all Books. It marks the met
// occurrences and supplies the exact key set the Read by you filter pages on.
// It never supplies a summary.
func formEncounterStats(ctx context.Context, db sqlcgen.DBTX, owner, language, form string, formOnKey bool) (map[domain.LookupIdentity]domain.EncounterStats, []domain.LookupIdentity, map[domain.LookupIdentity]string, []string, error) {
	form = strings.TrimSpace(form)
	if form == "" {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil, nil, nil, nil
	}
	rows, err := sqlcgen.New(db).ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Languages: []string{language}, Form: form, FormOnKey: formOnKey,
	})
	if err != nil {
		return nil, nil, nil, nil, fmt.Errorf("read the occurrences of form %s inside the learner's Read spans: %w", form, err)
	}
	if len(rows) == 0 {
		return map[domain.LookupIdentity]domain.EncounterStats{}, nil, nil, nil, nil
	}
	return encounterHistory(ctx, db, owner, rows, func(identity domain.LookupIdentity) (domain.LookupIdentity, bool) {
		return identity, identity.Language == language
	})
}

// encounterHistory derives each Book's Encounters from the placed-span
// occurrence rows and keeps the identities keep accepts, mapped to the key the
// caller answers with. The returned order is stable, headwords holds each
// identity's citation form, and occurrenceKeys is the encoded key set the Read
// by you page filter uses.
func encounterHistory(ctx context.Context, db sqlcgen.DBTX, owner string, rows []sqlcgen.ListReadSpanEncounterOccurrencesRow, keep func(domain.LookupIdentity) (domain.LookupIdentity, bool)) (map[domain.LookupIdentity]domain.EncounterStats, []domain.LookupIdentity, map[domain.LookupIdentity]string, []string, error) {
	stats := make(map[domain.LookupIdentity]domain.EncounterStats)
	books := make(map[domain.LookupIdentity]map[string]struct{})
	headwords, err := deriveBookEncounters(ctx, db, owner, rows, keep, func(bookID string, original domain.LookupIdentity, encounter domain.Encounter) {
		recordIdentityEncounter(stats, books, bookID, original, encounter)
	})
	if err != nil {
		return nil, nil, nil, nil, err
	}
	for identity, stat := range stats {
		stat.BookCount = len(books[identity])
		stats[identity] = stat
	}
	return stats, sortedEncounterIdentities(stats), headwords, encounterOccurrenceKeys(stats), nil
}

// identityEncounterForms is what the learner's reading gave each asked-for
// identity, by form: the latest time each written form was met in an Encounter.
// It derives the Encounters the same way as encounterHistory and keeps them by
// form instead of by occurrence.
func identityEncounterForms(ctx context.Context, db sqlcgen.DBTX, owner string, identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.ReviewContextFormTimes, error) {
	requested, lemmas, languages := requestedEncounterIdentities(identities)
	if len(requested) == 0 {
		return map[domain.LookupIdentity]domain.ReviewContextFormTimes{}, nil
	}
	rows, err := sqlcgen.New(db).ListReadSpanEncounterOccurrences(ctx, sqlcgen.ListReadSpanEncounterOccurrencesParams{
		Owner: owner, Languages: languages, Lemmas: lemmas,
	})
	if err != nil {
		return nil, fmt.Errorf("read the occurrences inside the learner's Read spans: %w", err)
	}
	if len(rows) == 0 {
		return map[domain.LookupIdentity]domain.ReviewContextFormTimes{}, nil
	}
	forms := make(map[domain.LookupIdentity]domain.ReviewContextFormTimes)
	_, err = deriveBookEncounters(ctx, db, owner, rows, func(identity domain.LookupIdentity) (domain.LookupIdentity, bool) {
		original, ok := requested[identity]
		return original, ok
	}, func(_ string, original domain.LookupIdentity, encounter domain.Encounter) {
		times := forms[original]
		if times == nil {
			times = domain.ReviewContextFormTimes{}
			forms[original] = times
		}
		times.Add(encounter.Occurrence.Surface, encounter.Span.Start)
	})
	if err != nil {
		return nil, err
	}
	return forms, nil
}

// deriveBookEncounters loads the placed spans of the rows' Books and derives
// each Book's Encounters, calling visit for every Encounter with the identity
// the caller asked for. It returns each occurrence's headword.
func deriveBookEncounters(ctx context.Context, db sqlcgen.DBTX, owner string, rows []sqlcgen.ListReadSpanEncounterOccurrencesRow, keep func(domain.LookupIdentity) (domain.LookupIdentity, bool), visit func(bookID string, original domain.LookupIdentity, encounter domain.Encounter)) (map[domain.LookupIdentity]string, error) {
	rowsByBook, bookIDs := groupEncounterRows(rows)
	pieces, err := sqlcgen.New(db).ListReadSpanEncounterPiecesForBooks(ctx, sqlcgen.ListReadSpanEncounterPiecesForBooksParams{Owner: owner, Books: bookIDs})
	if err != nil {
		return nil, fmt.Errorf("read the placed Read spans of the learner's Books: %w", err)
	}
	spans := encounterSpansByBook(pieces)
	headwords := make(map[domain.LookupIdentity]string)
	for _, bookID := range bookIDs {
		occurrences, err := encounterOccurrencesForBook(ctx, db, owner, bookID, rowsByBook[bookID], keep)
		if err != nil {
			return nil, err
		}
		maps.Copy(headwords, occurrenceHeadwords(occurrences))
		for _, encounter := range domain.DeriveEncounters(spans[bookID], occurrences) {
			identity := encounter.Identity
			identity.Headword = ""
			original, ok := keep(identity)
			if !ok {
				continue
			}
			visit(bookID, original, encounter)
		}
	}
	return headwords, nil
}

// groupEncounterRows indexes the occurrence rows by Book and lists the Books in
// first-seen order.
func groupEncounterRows(rows []sqlcgen.ListReadSpanEncounterOccurrencesRow) (map[string][]sqlcgen.ListReadSpanEncounterOccurrencesRow, []string) {
	rowsByBook := make(map[string][]sqlcgen.ListReadSpanEncounterOccurrencesRow)
	bookIDs := make([]string, 0, len(rows))
	for _, row := range rows {
		if _, seen := rowsByBook[row.BookID]; !seen {
			bookIDs = append(bookIDs, row.BookID)
		}
		rowsByBook[row.BookID] = append(rowsByBook[row.BookID], row)
	}
	return rowsByBook, bookIDs
}

// encounterOccurrencesForBook applies one Book's decisions and speaker labels to
// the occurrences its Read spans cover.
func encounterOccurrencesForBook(ctx context.Context, db sqlcgen.DBTX, owner, bookID string, rows []sqlcgen.ListReadSpanEncounterOccurrencesRow, keep func(domain.LookupIdentity) (domain.LookupIdentity, bool)) ([]domain.EncounterOccurrence, error) {
	structure, err := bookLookupStructure(ctx, db, owner, bookID)
	if err != nil {
		return nil, err
	}
	occurrences := make([]domain.EncounterOccurrence, 0, len(rows))
	for _, row := range rows {
		occurrences = appendIdentityEncounterOccurrence(occurrences, row.BookID, row.UnitID, row.TokenStart, row.TokenEnd, row.Surface, lookupOccurrence{
			Unit: row.UnitID, TokenStart: row.TokenStart, TokenEnd: row.TokenEnd,
			Language: row.Language, CanonicalLemma: row.CanonicalLemma, UPOS: domain.UPOS(row.Upos), Dependency: row.Dependency,
			LexicalDiscriminator: row.LexicalDiscriminator, Headword: row.Headword, CorrectedLemma: row.CorrectedLemma,
			Excluded: row.Excluded, InPersonEntity: row.InPersonEntity,
		}, structure, func(identity domain.LookupIdentity) bool {
			_, ok := keep(identity)
			return ok
		})
	}
	return occurrences, nil
}

// occurrenceHeadwords is each identity's citation form, when its occurrences
// carry one. Headword is not part of an identity.
func occurrenceHeadwords(occurrences []domain.EncounterOccurrence) map[domain.LookupIdentity]string {
	headwords := make(map[domain.LookupIdentity]string, len(occurrences))
	for _, occurrence := range occurrences {
		if occurrence.Identity == nil || occurrence.Identity.Headword == "" {
			continue
		}
		key := *occurrence.Identity
		key.Headword = ""
		headwords[key] = occurrence.Identity.Headword
	}
	return headwords
}

// sortedEncounterIdentities lists the identities in a stable order.
func sortedEncounterIdentities(stats map[domain.LookupIdentity]domain.EncounterStats) []domain.LookupIdentity {
	order := make([]domain.LookupIdentity, 0, len(stats))
	for identity := range stats {
		order = append(order, identity)
	}
	slices.SortFunc(order, func(a, b domain.LookupIdentity) int {
		if c := strings.Compare(a.CanonicalLemma, b.CanonicalLemma); c != 0 {
			return c
		}
		if c := strings.Compare(string(a.UPOS), string(b.UPOS)); c != 0 {
			return c
		}
		return strings.Compare(a.LexicalDiscriminator, b.LexicalDiscriminator)
	})
	return order
}

// encounterOccurrenceKeys is the encoded set of occurrences with an Encounter,
// the exact membership the Read by you page filter applies before paging. The
// encoding matches the SQL expression in ListVocabularyConcordance.
func encounterOccurrenceKeys(stats map[domain.LookupIdentity]domain.EncounterStats) []string {
	seen := make(map[string]struct{})
	keys := make([]string, 0)
	for _, stat := range stats {
		for key := range stat.OccurrenceLast {
			encoded := key.BookID + "\x1f" + key.UnitID + "\x1f" + strconv.FormatInt(key.Start, 10) + "\x1f" + strconv.FormatInt(key.End, 10)
			if _, ok := seen[encoded]; ok {
				continue
			}
			seen[encoded] = struct{}{}
			keys = append(keys, encoded)
		}
	}
	slices.Sort(keys)
	return keys
}

// recordIdentityEncounter adds one derived Encounter to its identity's running
// stats.
func recordIdentityEncounter(stats map[domain.LookupIdentity]domain.EncounterStats, books map[domain.LookupIdentity]map[string]struct{}, bookID string, original domain.LookupIdentity, encounter domain.Encounter) {
	stat := stats[original]
	if stat.OccurrenceLast == nil {
		stat.OccurrenceLast = make(map[domain.EncounterOccurrenceKey]time.Time)
	}
	stat.Count++
	if stat.First.IsZero() || encounter.Span.Start.Before(stat.First) {
		stat.First = encounter.Span.Start
	}
	if encounter.Span.Start.After(stat.Last) {
		stat.Last = encounter.Span.Start
	}
	occurrence := encounter.Occurrence.Key
	if last, exists := stat.OccurrenceLast[occurrence]; !exists || encounter.Span.Start.After(last) {
		stat.OccurrenceLast[occurrence] = encounter.Span.Start
	}
	stats[original] = stat
	if books[original] == nil {
		books[original] = map[string]struct{}{}
	}
	books[original][bookID] = struct{}{}
}

// requestedEncounterIdentities normalizes the asked-for identities, returning
// each normalized identity's original key and the distinct lemmas and languages
// the occurrence query prefilters on. Headword is not part of an identity, so it
// is left out of the normalized key.
func requestedEncounterIdentities(identities []domain.LookupIdentity) (map[domain.LookupIdentity]domain.LookupIdentity, []string, []string) {
	requested := make(map[domain.LookupIdentity]domain.LookupIdentity, len(identities))
	lemmas := make([]string, 0, len(identities))
	languages := make([]string, 0, len(identities))
	for _, identity := range identities {
		original := identity
		identity.Language = strings.TrimSpace(identity.Language)
		identity.CanonicalLemma = strings.TrimSpace(identity.CanonicalLemma)
		identity.UPOS = domain.UPOS(strings.TrimSpace(string(identity.UPOS)))
		identity.LexicalDiscriminator = strings.TrimSpace(identity.LexicalDiscriminator)
		identity.Headword = ""
		if identity.CanonicalLemma == "" || identity.Language == "" {
			continue
		}
		requested[identity] = original
		if !slices.Contains(lemmas, identity.CanonicalLemma) {
			lemmas = append(lemmas, identity.CanonicalLemma)
		}
		if !slices.Contains(languages, identity.Language) {
			languages = append(languages, identity.Language)
		}
	}
	return requested, lemmas, languages
}

// appendIdentityEncounterOccurrence adds the row's occurrence when its effective
// identity counts and keep accepts it. The occurrence's key uses the Book and
// the token's half-open unit span, matching what the Concordance renders.
func appendIdentityEncounterOccurrence(occurrences []domain.EncounterOccurrence, bookID, unitID string, start, end int64, surface string, occurrence lookupOccurrence, structure domain.SnapshotStructure, keep func(domain.LookupIdentity) bool) []domain.EncounterOccurrence {
	identity := lookupIdentity(structure, occurrence)
	if identity == nil {
		return occurrences
	}
	key := *identity
	key.Headword = ""
	if !keep(key) {
		return occurrences
	}
	return append(occurrences, domain.EncounterOccurrence{
		Unit: unitID, Start: start, Surface: surface, Identity: identity,
		Key: domain.EncounterOccurrenceKey{BookID: bookID, UnitID: unitID, Start: start, End: end},
	})
}

// encounterSpansByBook groups the placed pieces by Book, then by Read span, in
// start order as the derivation requires. A span with no placed piece still
// appears, with no pieces, so it resets "newly shows" as the Encounter rule
// says. The query orders a Book's spans, and a span's rows, together.
func encounterSpansByBook(rows []sqlcgen.ListReadSpanEncounterPiecesForBooksRow) map[string][]domain.EncounterSpan {
	spans := make(map[string][]domain.EncounterSpan)
	last := make(map[string]string)
	for _, row := range rows {
		book := spans[row.BookID]
		if len(book) == 0 || last[row.BookID] != row.SpanID {
			book = append(book, domain.EncounterSpan{
				Digest: row.DocumentDigest, DeviceID: row.DeviceID, Start: row.StartedAt, Duration: int(row.DurationSeconds),
			})
			spans[row.BookID] = book
			last[row.BookID] = row.SpanID
		}
		span := &spans[row.BookID][len(spans[row.BookID])-1]
		if row.Placed {
			span.Pieces = append(span.Pieces, domain.EncounterPiece{Unit: row.UnitID, Start: row.SpanStart, End: row.SpanEnd})
		}
	}
	return spans
}
