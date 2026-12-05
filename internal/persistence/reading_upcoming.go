package persistence

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	sqlcgen "github.com/justin-hayes/mouseion/gen/sqlc"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
)

// StudyReadingSignals reads the reading facts that place a language's new words
// in tiers (spec #3261): every word's resolved Lookup count across the
// language's Books, the Current reading's upcoming word-token counts by
// effective vocabulary identity, every other Started Book's counts, and where
// every Started Book's unread part starts. It reuses the reading-state projection
// for the buckets, the Last reads and the Current reading, and the resolved
// Position anchors for the reading position, all in one call. No Device data
// changes Study progress or scheduling.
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
	lookups, err := languageLookupCounts(ctx, s.pool, owner, language)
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
	if err := s.appendUpcomingCounts(ctx, owner, language, started, current, &signals); err != nil {
		return domain.StudyReadingSignals{}, err
	}
	return signals, nil
}

// upcomingPageSize is how many raw tokens one keyset page reads per Book.
// Effective word tokens are a subset of raw ones, so 20,000 raw tokens carry the
// 15,000-token horizon with headroom; a Book of mostly non-vocabulary text
// simply reads another page (spec #3261, Further Notes).
const upcomingPageSize = 20000

// studyUpcomingStart is where a Started Book's upcoming and unread text starts:
// its Book-absolute offset and the sentence ordinal the token read resumes at,
// so a page never begins in already-read text.
type studyUpcomingStart struct {
	Offset   int64
	Sentence int64
}

// appendUpcomingCounts adds every Started Book's unread part and upcoming word
// counts to the signals, reading each Book only as far as its horizon.
func (s *PostgresStore) appendUpcomingCounts(ctx context.Context, owner, language string, started []studyStartedBook, current string, signals *domain.StudyReadingSignals) error {
	starts, err := s.appendStudyUnreadParts(ctx, owner, language, started, signals)
	if err != nil {
		return err
	}
	for _, book := range started {
		start, ok := starts[book.BookID]
		if !ok {
			// No current completed analysis with ready counts yet.
			continue
		}
		counts := signals.UpcomingCurrent
		if book.BookID != current {
			counts = map[domain.StudyItem]int{}
		}
		if err := s.countUpcomingBook(ctx, owner, language, book.BookID, start, counts, signals.UpcomingForms); err != nil {
			return err
		}
		if book.BookID != current {
			signals.UpcomingOther = append(signals.UpcomingOther, domain.StudyBookUpcoming{BookID: book.BookID, LastRead: book.LastRead, Counts: counts})
		}
	}
	return nil
}

// StudyTierBook is the Book that earned an item's reading tier (spec #3261):
// the Current reading for tiers 1 and 2, the Book whose upcoming text placed a
// tier-3 item, and "" when the item's tier has no Book preference. It reads the
// same signals and placement the stream orders by, so the Book matches the
// reason the card shows.
func (s *PostgresStore) StudyTierBook(ctx context.Context, owner string, item domain.StudyItem) (string, error) {
	if item.IsIdiom() {
		return "", nil
	}
	signals, err := s.StudyReadingSignals(ctx, owner, item.Language)
	if err != nil {
		return "", err
	}
	return domain.StudyPlacementOf(item, signals).BookID, nil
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

// StudyUnreadParts reads every Started Book's unread-part start in the
// language, with no horizon: the part after the Book's Reading position, which
// Study material must not quote (spec #3261). A Started Book with no placed
// anchor in its current analysis is unread in full. Only a Started Book
// contributes: an On hold, Read or To Read Book is unrestricted.
func (s *PostgresStore) StudyUnreadParts(ctx context.Context, owner, language string) ([]domain.StudyUnreadPart, error) {
	language = canonicalization.NormalizeLanguage(language)
	if language == "" {
		return nil, nil
	}
	projection, err := s.ReadingProjection(ctx, owner)
	if err != nil {
		return nil, err
	}
	started, _ := studyReadingBooks(projection, language)
	if len(started) == 0 {
		return nil, nil
	}
	parts, _, err := s.studyUnreadStarts(ctx, owner, language, started)
	return parts, err
}

// appendStudyUnreadParts reads every Started Book's upcoming start and adds its
// unread part to the signals. It returns each Book's start, by Book ID.
func (s *PostgresStore) appendStudyUnreadParts(ctx context.Context, owner, language string, started []studyStartedBook, signals *domain.StudyReadingSignals) (map[string]studyUpcomingStart, error) {
	parts, startByBook, err := s.studyUnreadStarts(ctx, owner, language, started)
	if err != nil {
		return nil, err
	}
	signals.Unread = append(signals.Unread, parts...)
	return startByBook, nil
}

// studyUnreadStarts reads the reading-order start of each Started Book's
// upcoming and unread text, and the same starts by Book.
func (s *PostgresStore) studyUnreadStarts(ctx context.Context, owner, language string, started []studyStartedBook) ([]domain.StudyUnreadPart, map[string]studyUpcomingStart, error) {
	books := make([]string, len(started))
	for i, book := range started {
		books[i] = book.BookID
	}
	starts, err := s.queries().ListStudyReadingStarts(ctx, sqlcgen.ListStudyReadingStartsParams{Owner: owner, Language: language, Books: books})
	if err != nil {
		return nil, nil, fmt.Errorf("read the Started Books' reading positions: %w", err)
	}
	parts := make([]domain.StudyUnreadPart, 0, len(starts))
	startByBook := make(map[string]studyUpcomingStart, len(starts))
	for _, start := range starts {
		startByBook[start.BookID] = studyUpcomingStart{Offset: start.StartBookOffset, Sentence: start.StartSentenceOrdinal}
		parts = append(parts, domain.StudyUnreadPart{BookID: start.BookID, StartBookOffset: start.StartBookOffset})
	}
	return parts, startByBook, nil
}

// countUpcomingBook counts one Book's upcoming words from its reading start. It
// reads the Book in keyset pages and stops as soon as the horizon's word tokens
// are counted, so it never reads the unread rest of the Book.
func (s *PostgresStore) countUpcomingBook(ctx context.Context, owner, language, bookID string, start studyUpcomingStart, counts map[domain.StudyItem]int, forms map[domain.StudyItem]domain.StudyUpcomingFormSet) error {
	var structure domain.SnapshotStructure
	loaded := false
	afterSentence, afterToken := int64(-1), int64(-1)
	tokens := 0
	prefixes := map[upcomingPrefix]struct{}{}
	var pending []upcomingFormOccurrence
	// A prefix may follow its verb on a later page, so forms are built after
	// the Book's read with every prefix it saw, not while counting.
	defer func() { addUpcomingForms(forms, pending, prefixes) }()
	for tokens < domain.UpcomingHorizon {
		rows, err := s.upcomingPage(ctx, owner, language, bookID, start, afterSentence, afterToken)
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return nil
		}
		if !loaded {
			if structure, err = bookLookupStructure(ctx, s.pool, owner, bookID); err != nil {
				return err
			}
			loaded = true
		}
		tokens = countUpcomingRows(counts, language, structure, rows, tokens, prefixes, &pending)
		last := rows[len(rows)-1]
		afterSentence, afterToken = last.SentenceOrdinal, last.TokenOrdinal
		if len(rows) < upcomingPageSize {
			return nil
		}
	}
	return nil
}

// upcomingPage reads one keyset page of a Book's upcoming tokens.
func (s *PostgresStore) upcomingPage(ctx context.Context, owner, language, bookID string, start studyUpcomingStart, afterSentence, afterToken int64) ([]sqlcgen.ListStudyUpcomingOccurrencePageRow, error) {
	rows, err := s.queries().ListStudyUpcomingOccurrencePage(ctx, sqlcgen.ListStudyUpcomingOccurrencePageParams{
		Owner: owner, Book: bookID, Language: language,
		FromOffset: start.Offset, FromSentence: start.Sentence,
		AfterSentence: afterSentence, AfterToken: afterToken, PageSize: upcomingPageSize,
	})
	if err != nil {
		return nil, fmt.Errorf("read the Started Books' upcoming text: %w", err)
	}
	return rows, nil
}

// upcomingPrefix is the sentence and head of a separable verb's prefix token.
// A verb whose prefix is this token's head is split from it in the form
// (fluencyFormOf reads the same relation from a sentence).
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
// prefixes accumulates every separable prefix seen so far in the Book, since a
// page may begin inside a sentence, and pending holds the counted occurrences
// whose forms are built after the read.
func countUpcomingRows(counts map[domain.StudyItem]int, language string, structure domain.SnapshotStructure, rows []sqlcgen.ListStudyUpcomingOccurrencePageRow, tokens int, prefixes map[upcomingPrefix]struct{}, pending *[]upcomingFormOccurrence) int {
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
	identity := lookupIdentity(structure, lookupOccurrence{
		Unit: occurrence.UnitID, TokenStart: occurrence.TokenStart, TokenEnd: occurrence.TokenEnd,
		Language: occurrence.Language, CanonicalLemma: occurrence.CanonicalLemma, UPOS: occurrence.Upos,
		Dependency: occurrence.Dependency, LexicalDiscriminator: occurrence.LexicalDiscriminator,
		Headword: occurrence.Headword, CorrectedLemma: occurrence.CorrectedLemma,
		Excluded: occurrence.Excluded, InPersonEntity: occurrence.InPersonEntity,
	})
	if identity == nil || identity.Language != language {
		return domain.StudyItem{}, false
	}
	item := domain.WordItem(language, identity.CanonicalLemma, identity.UPOS, identity.LexicalDiscriminator)
	counts[item]++
	return item, true
}

// addUpcomingForms records the forms the Book's counted occurrences take, so a
// Review context can prefer a form in the upcoming text. It runs after the read
// so a separable prefix on a later page still splits its verb.
func addUpcomingForms(forms map[domain.StudyItem]domain.StudyUpcomingFormSet, pending []upcomingFormOccurrence, prefixes map[upcomingPrefix]struct{}) {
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
		byForm.Add(domain.NewFluencyForm(occurrence.surface, upcomingMorphology(occurrence.morphology), split))
	}
}

// upcomingMorphology decodes a token's stored features. A value the analyzer's
// string map cannot represent contributes no features rather than failing the
// whole upcoming read.
func upcomingMorphology(stored string) map[string]string {
	// The overwhelmingly common case is a token with no features; skip the
	// decoder for the stored empty object so the language-wide read stays fast.
	if len(stored) == 2 && stored[0] == '{' && stored[1] == '}' {
		return nil
	}
	morphology := map[string]string{}
	if len(stored) > 0 {
		if err := json.Unmarshal([]byte(stored), &morphology); err != nil {
			return map[string]string{}
		}
	}
	return morphology
}
