package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"golang.org/x/sync/errgroup"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyReadingSignals reads the reading facts that place a language's new words
// in tiers (spec #3261): every word's resolved Lookup count across the
// language's Books, the Current reading's upcoming word-token counts by
// effective vocabulary identity, and every other Started Book's counts. It
// reuses the reading-state projection for the buckets, the Last reads and the
// Current reading, and the resolved Position anchors for the reading position,
// all in one call. It reads no Read text: StudyReadText does, for the callers
// that quote or fingerprint it (#3452). No Device data changes Study progress
// or scheduling.
func (s *PostgresStore) StudyReadingSignals(ctx context.Context, owner, language string) (domain.StudyReadingSignals, error) {
	language = canonicalization.NormalizeLanguage(language)
	signals := domain.StudyReadingSignals{
		UpcomingCurrent: map[domain.StudyItem]int{},
		UpcomingForms:   map[domain.StudyItem]domain.StudyUpcomingFormSet{},
		LookupCounts:    map[domain.StudyItem]int{},
	}
	if language == "" {
		return signals, nil
	}
	// Tier 4 needs no Started Book: a Lookup in a Read or To Read Book still
	// counts.
	lookups, err := languageLookupCounts(ctx, s.dbtx(), owner, language)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	signals.LookupCounts = lookups
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	started, current := studyReadingBooks(projection, language)
	signals.CurrentBookID = current
	if len(started) == 0 {
		return signals, nil
	}
	starts, err := s.studyReadingStarts(ctx, owner, language, started)
	if err != nil {
		return domain.StudyReadingSignals{}, err
	}
	if err := s.appendUpcomingCounts(ctx, owner, language, started, current, starts, &signals); err != nil {
		return domain.StudyReadingSignals{}, err
	}
	return signals, nil
}

// studyUpcomingStart is where a Started Book's upcoming text starts: its
// Book-absolute offset and the sentence ordinal the token read resumes at, so a
// page never begins in already-read text.
type studyUpcomingStart struct {
	Offset   int64
	Sentence int64
}

// upcomingMinPage is the fewest tokens a page reads while the horizon has room:
// a page's fixed cost is the same however few rows it returns, so the tail of
// the horizon is read in one page, not a run of ever smaller ones.
const upcomingMinPage = 5000

// upcomingPageSize is how many tokens one page reads while the horizon still has
// room for the given number of word tokens. Some tokens do not count (a
// person's name, an exclusion, a stopword), so a page reads a quarter past the
// room, which usually reaches the horizon in one page. A page never reads a fixed
// 20,000 tokens: the Primer's span sets the room, so even its longest span
// reads under 19,000 (#3677, ADR 0190 §2).
func upcomingPageSize(room int) int {
	return max(room+room/4, upcomingMinPage)
}

// upcomingReadConcurrency is how many Started Books' upcoming text is read at
// once. The reads are independent and each waits on the database, so a request
// pays for the slowest Book, not the sum (#3677).
const upcomingReadConcurrency = 4

// BookUpcomingText is one Book's upcoming text read: where it starts and each
// effective word's count and earliest first occurrence there.
type BookUpcomingText struct {
	StartOffset, StartSentence int64
	Words                      map[domain.StudyItem]domain.StudyUpcomingWord
}

// BookUpcomingWords reads one Book's upcoming text through the same start and
// counting read StudyReadingSignals uses. A Book with no current analysis and
// ready counts has no upcoming text.
func (s *PostgresStore) BookUpcomingWords(ctx context.Context, owner, language, bookID string) (BookUpcomingText, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" || bookID == "" {
		return BookUpcomingText{Words: map[domain.StudyItem]domain.StudyUpcomingWord{}}, nil
	}
	starts, err := s.studyReadingStarts(ctx, owner, language, []studyStartedBook{{BookID: bookID}})
	if err != nil {
		return BookUpcomingText{}, err
	}
	start, ok := starts[bookID]
	if !ok {
		return BookUpcomingText{Words: map[domain.StudyItem]domain.StudyUpcomingWord{}}, nil
	}
	read, err := s.countUpcomingBook(ctx, owner, language, bookID, start)
	if err != nil {
		return BookUpcomingText{}, err
	}
	words := make(map[domain.StudyItem]domain.StudyUpcomingWord, len(read.counts))
	for item, count := range read.counts {
		words[item] = domain.StudyUpcomingWord{Count: count, First: read.first[item]}
	}
	return BookUpcomingText{StartOffset: start.Offset, StartSentence: start.Sentence, Words: words}, nil
}

// upcomingBookRead is one Started Book's read: its effective identities' counts,
// the counted-token index of each word's earliest occurrence, and the
// occurrences whose forms are built once the whole read is done.
type upcomingBookRead struct {
	counts   map[domain.StudyItem]int
	first    map[domain.StudyItem]int
	pending  []upcomingFormOccurrence
	prefixes map[upcomingPrefix]struct{}
}

// appendUpcomingCounts adds every Started Book's upcoming word counts to the
// signals, reading each Book only as far as its horizon. The Books are read
// concurrently and merged in Started order, so the signals are the ones a
// sequential read gives.
func (s *PostgresStore) appendUpcomingCounts(ctx context.Context, owner, language string, started []studyStartedBook, current string, starts map[string]studyUpcomingStart, signals *domain.StudyReadingSignals) error {
	reads := make([]*upcomingBookRead, len(started))
	group, ctx := errgroup.WithContext(ctx)
	group.SetLimit(upcomingReadConcurrency)
	for i, book := range started {
		start, ok := starts[book.BookID]
		if !ok {
			// No current completed analysis with ready counts yet.
			continue
		}
		group.Go(func() error {
			read, err := s.countUpcomingBook(ctx, owner, language, book.BookID, start)
			reads[i] = read
			return err
		})
	}
	if err := group.Wait(); err != nil {
		return err
	}
	maxWords := 0
	for _, read := range reads {
		if read != nil && len(read.counts) > maxWords {
			maxWords = len(read.counts)
		}
	}
	if maxWords > 0 {
		signals.UpcomingForms = make(map[domain.StudyItem]domain.StudyUpcomingFormSet, maxWords)
	}
	featuresByMorphology := &upcomingMorphology{decoded: map[string]map[string]string{}}
	for i, book := range started {
		read := reads[i]
		if read == nil {
			continue
		}
		addUpcomingForms(signals.UpcomingForms, book.BookID, read.pending, read.prefixes, featuresByMorphology)
		if book.BookID == current {
			signals.UpcomingCurrent = read.counts
			continue
		}
		signals.UpcomingOther = append(signals.UpcomingOther, domain.StudyBookUpcoming{BookID: book.BookID, LastRead: book.LastRead, Counts: read.counts})
	}
	return nil
}

// StudyTierBook is the Book that earned an item's reading tier (spec #3261):
// the Current reading for tiers 1 and 2, the Book whose upcoming text placed a
// tier-3 item, and "" when the item's tier has no Book preference. It reads the
// same placement the stream orders by, without building every word's counts or
// upcoming forms.
func (s *PostgresStore) StudyTierBook(ctx context.Context, owner string, item domain.StudyItem) (string, error) {
	if item.IsIdiom() {
		return "", nil
	}
	placement, err := s.StudyPlacement(ctx, owner, item)
	if err != nil {
		return "", err
	}
	return placement.BookID, nil
}

// studyStartedBook is one Started Book in the Study language, with the Last read
// that breaks a tier-3 tie.
type studyStartedBook struct {
	BookID   string
	LastRead *time.Time
}

// studyReadingBooks are the Started Books in the language and the Current
// reading when it is in that language, from the reading-state projection. The
// Current reading is one across every study language (ADR 0155), and it orders
// only in its own (ADR 0156): while it is in another language, current is ""
// and every Started Book in this language falls in tier 3.
func studyReadingBooks(projection domain.ReadingProjection, language string) (started []studyStartedBook, current string) {
	for _, book := range projection.Books {
		if book.Language == language && book.Bucket == domain.ReadingBucketStarted {
			started = append(started, studyStartedBook{BookID: book.BookID, LastRead: book.LastRead})
		}
	}
	if reading := projection.CurrentAcrossLanguages; reading != nil && reading.Language == language {
		current = reading.BookID
	}
	return started, current
}

// StudyCurrentAnalyses reads the current analysis of every Book in the language
// that can supply a Study sentence, so a waiting item is tried again when the
// analysed Books change (spec #3261, issue #3314). Only an active member of
// Reading contributes, and its Browse counts must be ready: a newly published
// analysis becomes evidence exactly when its counts are built, which is when
// planning is queued for it.
func (s *PostgresStore) StudyCurrentAnalyses(ctx context.Context, owner, language string) ([]domain.StudyAnalysisRef, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	rows, err := s.queries().ListStudyCurrentAnalyses(ctx, sqlcgen.ListStudyCurrentAnalysesParams{Owner: owner, Language: language})
	if err != nil {
		return nil, fmt.Errorf("read the language's current analyses: %w", err)
	}
	analyses := make([]domain.StudyAnalysisRef, 0, len(rows))
	for _, row := range rows {
		analyses = append(analyses, domain.StudyAnalysisRef{BookID: row.BookID, AnalysisRunID: row.AnalysisRunID, CorpusID: row.CorpusID})
	}
	return analyses, nil
}

// studyReadingStarts reads the reading-order start of each Started Book's
// upcoming text, by Book. A Book the query cannot place has no entry.
func (s *PostgresStore) studyReadingStarts(ctx context.Context, owner, language string, started []studyStartedBook) (map[string]studyUpcomingStart, error) {
	if len(started) == 0 {
		return map[string]studyUpcomingStart{}, nil
	}
	books := make([]string, len(started))
	for i, book := range started {
		books[i] = book.BookID
	}
	starts, err := s.queries().ListStudyReadingStarts(ctx, sqlcgen.ListStudyReadingStartsParams{Owner: owner, Language: language, Books: books})
	if err != nil {
		return nil, fmt.Errorf("read the Started Books' reading positions: %w", err)
	}
	startByBook := make(map[string]studyUpcomingStart, len(starts))
	for _, start := range starts {
		startByBook[start.BookID] = studyUpcomingStart{Offset: start.StartBookOffset, Sentence: start.StartSentenceOrdinal}
	}
	return startByBook, nil
}

// countUpcomingBook counts one Book's upcoming words from its reading start. It
// reads the Book in keyset pages and stops as soon as the horizon's word tokens
// are counted, so it never reads the rest of the Book.
func (s *PostgresStore) countUpcomingBook(ctx context.Context, owner, language, bookID string, start studyUpcomingStart) (*upcomingBookRead, error) {
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	read := &upcomingBookRead{counts: map[domain.StudyItem]int{}, first: map[domain.StudyItem]int{}, prefixes: map[upcomingPrefix]struct{}{}}
	for tokens < domain.UpcomingHorizon {
		pageSize := upcomingPageSize(domain.UpcomingHorizon - tokens)
		rows, err := s.upcomingPage(ctx, owner, language, bookID, start, afterSentence, afterToken, pageSize)
		if err != nil {
			return nil, err
		}
		if len(rows) == 0 {
			return read, nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.dbtx(), owner, bookID); err != nil {
				return nil, err
			}
			loaded = true
		}
		tokens = countUpcomingRows(read.counts, read.first, language, structure, rows, tokens, read.prefixes, &read.pending)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < pageSize {
			return read, nil
		}
	}
	return read, nil
}

// upcomingPage reads one keyset page of a Book's upcoming tokens.
func (s *PostgresStore) upcomingPage(ctx context.Context, owner, language, bookID string, start studyUpcomingStart, afterSentence, afterToken int64, pageSize int) ([]sqlcgen.ListStudyUpcomingOccurrencePageRow, error) {
	// The vocabulary UPOS tags come from the domain rule. Passing them from Go
	// keeps the eligibility rule in one place while letting PostgreSQL skip
	// non-vocabulary tokens such as punctuation and determiners inside the scan
	// (#3677).
	rows, err := s.queries().ListStudyUpcomingOccurrencePage(ctx, sqlcgen.ListStudyUpcomingOccurrencePageParams{
		Owner: owner, Book: bookID, Language: language,
		FromOffset: start.Offset, FromSentence: start.Sentence,
		AfterSentence: afterSentence, AfterToken: afterToken,
		Uposes: domain.VocabularyPartsOfSpeech(), PrefixDependency: domain.SeparablePrefixDependency,
		PageSize: pageSize,
	})
	if err != nil {
		return nil, fmt.Errorf("read the Started Books' upcoming text: %w", err)
	}
	return rows, nil
}

// upcomingPrefix is the sentence and head of a separable verb's prefix token.
// A verb whose prefix is this token's head is split from it in the form
// (studyContextFormOf reads the same relation from a sentence).
type upcomingPrefix struct {
	sentence, head int64
}

// upcomingFormOccurrence is one counted upcoming token whose form is built once
// every prefix the Book read has been seen.
type upcomingFormOccurrence struct {
	item       domain.StudyItem
	surface    string
	morphology string
	sentence   int64
	token      int64
}

// countUpcomingRows counts a page's effective word tokens, starting from the
// tokens already counted, and returns the new count. It stops at the horizon.
// first records each word's earliest counted-token index. prefixes accumulates
// every separable prefix seen so far in the Book, since a page may begin inside
// a sentence, and pending holds the counted occurrences whose forms are built
// after the read.
func countUpcomingRows(counts, first map[domain.StudyItem]int, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens int, prefixes map[upcomingPrefix]struct{}, pending *[]upcomingFormOccurrence) int {
	for _, occurrence := range rows {
		if occurrence.Dependency == domain.SeparablePrefixDependency {
			prefixes[upcomingPrefix{sentence: occurrence.SentenceOrdinal, head: occurrence.Head}] = struct{}{}
		}
	}
	for _, occurrence := range rows {
		if tokens >= domain.UpcomingHorizon {
			break
		}
		item, counted := countUpcomingOccurrence(counts, language, structure, occurrence)
		if !counted {
			continue
		}
		if first != nil {
			if _, seen := first[item]; !seen {
				first[item] = tokens
			}
		}
		*pending = append(*pending, upcomingFormOccurrence{
			item: item, surface: occurrence.Surface, morphology: occurrence.Morphology,
			sentence: occurrence.SentenceOrdinal, token: occurrence.TokenOrdinal,
		})
		tokens++
	}
	return tokens
}

// countUpcomingOccurrence counts one upcoming token's effective vocabulary
// identity. A token that does not count (an exclusion, a non-vocabulary token, a
// person entity without a correction, a speaker label) does not use the horizon
// up; the returned bool says whether it counted.
func countUpcomingOccurrence(counts map[domain.StudyItem]int, language string, structure domain.SnapshotStructure, occurrence sqlcgen.ListStudyUpcomingOccurrencePageRow) (domain.StudyItem, bool) {
	item, counted := upcomingOccurrenceIdentity(language, structure, occurrence)
	if !counted {
		return domain.StudyItem{}, false
	}
	counts[item]++
	return item, true
}

// upcomingOccurrenceIdentity is one upcoming token's effective vocabulary
// identity. A token that does not count (an exclusion, a non-vocabulary token, a
// person entity without a correction, a speaker label) has none. The counting
// read and the Primer-horizon read share it, so they count the same occurrences.
func upcomingOccurrenceIdentity(language string, structure domain.SnapshotStructure, occurrence sqlcgen.ListStudyUpcomingOccurrencePageRow) (domain.StudyItem, bool) {
	identity := lookupIdentity(structure, lookupOccurrence{
		Unit: occurrence.UnitID, TokenStart: occurrence.TokenStart, TokenEnd: occurrence.TokenEnd,
		Language: language, CanonicalLemma: occurrence.CanonicalLemma, UPOS: domain.UPOS(occurrence.Upos),
		Dependency: occurrence.Dependency, LexicalDiscriminator: occurrence.LexicalDiscriminator,
		CorrectedLemma: occurrence.CorrectedLemma, Excluded: occurrence.Excluded, InPersonEntity: occurrence.InPersonEntity,
	})
	if identity == nil || identity.Language != language {
		return domain.StudyItem{}, false
	}
	return domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator), true
}

// addUpcomingForms records the forms the Book's counted occurrences take, and
// each Book's count of them, so a Review context can prefer a form in the
// upcoming text and a Review context can name where a Distinct form is coming up. It
// runs after the read so a separable prefix on a later page still splits its
// verb. morphology decodes each distinct stored feature set once for the whole
// language-wide read.
func addUpcomingForms(forms map[domain.StudyItem]domain.StudyUpcomingFormSet, bookID string, pending []upcomingFormOccurrence, prefixes map[upcomingPrefix]struct{}, morphology *upcomingMorphology) {
	if forms == nil {
		return
	}
	for _, occurrence := range pending {
		byForm := forms[occurrence.item]
		if byForm == nil {
			byForm = domain.StudyUpcomingFormSet{}
			forms[occurrence.item] = byForm
		}
		_, split := prefixes[upcomingPrefix{sentence: occurrence.sentence, head: occurrence.token}]
		byForm.Add(domain.NewStudyContextForm(occurrence.surface, morphology.of(occurrence.morphology), split), bookID)
	}
}

// upcomingMorphology decodes the stored features the upcoming read builds forms
// from, remembering each distinct stored value so repeated morphological
// bundles are parsed once.
type upcomingMorphology struct {
	decoded map[string]map[string]string
}

// of returns a token's decoded features. A value the analyzer's string map
// cannot represent contributes no features rather than failing the whole
// upcoming read.
func (m *upcomingMorphology) of(stored string) map[string]string {
	if features, ok := m.decoded[stored]; ok {
		return features
	}
	// The overwhelmingly common case is a token with no features; skip the
	// decoder for the stored empty object so the language-wide read stays fast.
	features := map[string]string{}
	if stored != "" && stored != "{}" {
		if err := json.Unmarshal([]byte(stored), &features); err != nil {
			features = map[string]string{}
		}
	}
	m.decoded[stored] = features
	return features
}
