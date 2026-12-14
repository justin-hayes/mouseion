package dictionary

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/cardpolicy"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	_ "modernc.org/sqlite"
)

var ErrInvalidIndex = errors.New("dictionary: invalid index")

// wiktionarySource is the source recorded on Wiktionary-derived evidence that
// does not carry a source of its own.
const wiktionarySource = "wiktionary"

// Index is a read-only SQLite-backed lexical provider. It is safe for
// concurrent lookups and should be closed with the server.
type Index struct {
	db      *sql.DB
	name    string
	version string

	// greekEntries maps each Ancient Greek entry's ancient-greek/1 key to the
	// source entries that share it. The key is computed here rather than stored
	// in the index, and the source entries are never merged: two homographs
	// that share a key and part of speech both survive.
	greekEntries map[string][]greekEntry
	// greekAvailable is true when the index format carries greek_entries, so an
	// older index reports grc as unavailable instead of merely empty.
	greekAvailable bool
	// greekNounForms maps an Ancient Greek noun's ancient-greek/1 key to its
	// head-template genitive and gender when every matching source entry agrees
	// (issue #3478). Empty for an index built before the table.
	greekNounForms map[string]greekNounForms
	// greekAdjectiveForms is the same for an Ancient Greek adjective's feminine
	// and neuter (issue #3482). Empty for an index built before the table.
	greekAdjectiveForms map[string]greekAdjectiveForms
	// greekVerbForms maps an Ancient Greek verb's ancient-greek/1 key to its five
	// principal parts after the present (a missing part is empty) when every
	// matching source entry agrees (issue #3481). Empty for an index built before
	// the table.
	greekVerbForms map[string][]string
	// skippedGreekHeadwords counts source headwords whose ancient-greek/1 key
	// was not admissible and were therefore not indexed.
	skippedGreekHeadwords int

	// germanAdjectivalNouns maps a German weak -e lemma to the masculine -er
	// entry its Adjectival-noun lookup reads, and whether a female equivalent
	// exists (issue #3575, ADR 0172). Empty for an index built before the table.
	germanAdjectivalNouns map[string]germanAdjectivalNoun

	// lsjEntries maps each LSJ main entry's ancient-greek/1 key to the source
	// entries that share it. A key with exactly one competing entry is an
	// unambiguous match; a key with none or several is never matched.
	lsjEntries map[string][]lsjEntry
	// lsjAvailable is true when the index format carries the LSJ table, so an
	// older index reports no LSJ entry rather than an empty dictionary.
	lsjAvailable bool
	// lsjPin and lsPin are the pinned revisions the LSJ and Lewis & Short tables
	// were derived from; empty while the table is unavailable.
	lsjPin, lsPin string
	// skippedLSJHeadwords counts LSJ source headwords whose ancient-greek/1 key
	// was not admissible and were therefore not indexed.
	skippedLSJHeadwords int

	// lsEntries maps each Lewis & Short entry's latin key to every entry that
	// shares it, in entry id order. Latin returns all of them.
	lsEntries map[string][]enrichment.LatinLSEntry
	// lsAvailable is true when the index carries the Lewis & Short table.
	lsAvailable bool
	// skippedLSHeadwords counts Lewis & Short headwords whose latin key was not
	// admissible and were therefore not indexed.
	skippedLSHeadwords int

	// hStatusAvailable is true when the index carries the French h_status
	// column, so a lookup can report aspirated-h evidence rather than silently
	// dropping it.
	hStatusAvailable bool

	// idiomAvailable is true when the index carries the word-to-multi-word
	// idiom lookup. An older index reports no idiom candidates rather than
	// failing the whole index.
	idiomAvailable bool
	// idiomPlaceholders is true when the index records which German headword
	// words are Idiom placeholders. An index from before the column treats
	// every word as a matched word.
	idiomPlaceholders bool
	// idiomReflexives is true when the index records which French or Greek
	// headword words are clitic word-class positions (ADR 0187 §2, ADR 0188 §5).
	// An index from before the column matches only the clitic's own surface.
	idiomReflexives bool
	// digestOnce guards the remembered idiom digest.
	digestOnce sync.Once
	digest     string
	digestErr  error
}

type evidenceIdentity struct {
	Language string   `json:"language"`
	Lemma    string   `json:"lemma"`
	UPOS     string   `json:"upos"`
	Gloss    string   `json:"gloss"`
	Phrase   string   `json:"phrase"`
	Examples []string `json:"examples"`
	Topics   []string `json:"topics"`
	Tags     []string `json:"tags"`
}

var _ enrichment.LexicalProvider = (*Index)(nil)

func OpenIndex(ctx context.Context, path string) (*Index, error) {
	path = strings.TrimSpace(path)
	if path == "" {
		return nil, fmt.Errorf("%w: path is empty", ErrInvalidIndex)
	}
	absolute, err := filepath.Abs(path)
	if err != nil {
		return nil, fmt.Errorf("%w: resolve path: %w", ErrInvalidIndex, err)
	}
	info, err := os.Stat(absolute)
	if err != nil {
		return nil, fmt.Errorf("%w: stat index: %w", ErrInvalidIndex, err)
	}
	if info.IsDir() {
		return nil, fmt.Errorf("%w: %s is a directory, not a SQLite file (a missing Docker bind-mount source is created as a directory)", ErrInvalidIndex, absolute)
	}
	db, err := sql.Open("sqlite", "file:"+filepath.ToSlash(absolute)+"?mode=ro&_query_only=1")
	if err != nil {
		return nil, fmt.Errorf("%w: open: %w", ErrInvalidIndex, err)
	}
	db.SetMaxOpenConns(8)
	index := &Index{db: db, name: "kaikki", version: ""}
	if err = db.PingContext(ctx); err != nil {
		return nil, fmt.Errorf("%w: ping: %w", ErrInvalidIndex, errors.Join(err, db.Close()))
	}
	if err = db.QueryRowContext(ctx, `SELECT value FROM metadata WHERE key = 'provider_version'`).Scan(&index.version); err != nil || strings.TrimSpace(index.version) == "" {
		if err == nil {
			err = errors.New("provider_version is empty")
		}
		err = errors.Join(err, db.Close())
		return nil, fmt.Errorf("%w: metadata: %w", ErrInvalidIndex, err)
	}
	if _, err = db.ExecContext(ctx, `SELECT language, lemma, upos, senses_json, gender, article, plural, ipa, principal_parts FROM entries LIMIT 0`); err != nil {
		return nil, fmt.Errorf("%w: schema: %w", ErrInvalidIndex, errors.Join(err, db.Close()))
	}
	loaders := []func(context.Context) error{
		index.loadHStatusAvailability,
		index.loadIdiomAvailability,
		index.loadGreekEntries,
		index.loadGreekNounForms,
		index.loadGreekAdjectiveForms,
		index.loadGreekVerbForms,
		index.loadGermanAdjectivalNouns,
		index.loadAncientGreekLSJ,
		index.loadLatinLS,
	}
	for _, load := range loaders {
		if err = load(ctx); err != nil {
			return nil, errors.Join(err, db.Close())
		}
	}
	return index, nil
}

// indexFormatWithFrenchHStatus is the index format that first carried the
// French aspirated-h evidence column. A lower or missing format reports no
// h-status, so an older index falls back to the conservative unknown-h rule
// (ADR 0102) instead of failing to open.
const indexFormatWithFrenchHStatus = 3

// loadHStatusAvailability records whether the index carries the French
// aspirated-h evidence column, so a lookup selects it only when the format
// provides it and otherwise reports unknown h.
func (i *Index) loadHStatusAvailability(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	i.hStatusAvailable = ok && version >= indexFormatWithFrenchHStatus
	return nil
}

func (i *Index) Name() string {
	if i == nil || i.name == "" {
		return "kaikki"
	}
	return i.name
}

func (i *Index) Version() string {
	if i == nil {
		return ""
	}
	return i.version
}

func (i *Index) Close() error {
	if i == nil || i.db == nil {
		return nil
	}
	return i.db.Close()
}

func (i *Index) Lookup(ctx context.Context, request enrichment.LexicalLookupRequest) (enrichment.LexicalEntry, bool, error) {
	if i == nil || i.db == nil {
		return enrichment.LexicalEntry{}, false, nil
	}
	language := canonicalization.NormalizeLanguage(request.Language)
	lemma := normalizeLemma(language, request.CanonicalLemma)
	upos := domain.UPOS(strings.ToUpper(strings.TrimSpace(string(request.UPOS))))
	if language == "" || lemma == "" {
		return enrichment.LexicalEntry{}, false, nil
	}
	match, err := i.matchLookupEntries(ctx, language, lemma, request.TargetWord, upos)
	if err != nil {
		return enrichment.LexicalEntry{}, false, err
	}
	if !match.foundExact && len(match.weakSenses) == 0 {
		return enrichment.LexicalEntry{}, false, nil
	}
	senses, err := finalizeLookupSenses(combineSenses(match.exactSenses, match.weakSenses), language, lemma, upos, i.version)
	if err != nil {
		return enrichment.LexicalEntry{}, false, err
	}
	orderedExact, orderedWeak := splitSensesByMatchStrength(senses)
	ordered := combineSenses(enrichment.OrderSenses(request, orderedExact), enrichment.OrderSenses(request, orderedWeak))
	result := enrichment.LexicalEntry{Senses: ordered, CandidateSenses: append([]enrichment.LexicalSense(nil), senses...), IPA: match.morphology.ipa, PrincipalParts: match.morphology.principalParts, HStatus: match.morphology.hStatus}
	if match.isAdjectival {
		result.AdjectivalNoun = true
		result.HasFemaleEquivalent = match.adjectival.hasFemaleEquivalent
	}
	if language == "el" {
		result.Gender, result.Article, result.Plural = match.morphology.gender, match.morphology.article, match.morphology.plural
	} else if len(ordered) > 0 {
		result.Gender, result.Article, result.Plural = ordered[0].Gender, ordered[0].Article, ordered[0].Plural
	}
	if language == ancientGreekLanguage {
		switch upos {
		case domain.UPOSNoun:
			i.attachGreekNounForms(&result, lemma)
		case domain.UPOSAdjective:
			i.attachGreekAdjectiveForms(&result, lemma)
		case domain.UPOSVerb:
			i.attachGreekVerbForms(&result, lemma)
		case domain.UPOSAdposition, domain.UPOSAdverb, domain.UPOSAuxiliaryVerb,
			domain.UPOSCoordinatingConjunction, domain.UPOSDeterminer, domain.UPOSInterjection,
			domain.UPOSNumeral, domain.UPOSParticle, domain.UPOSPronoun, domain.UPOSProperNoun,
			domain.UPOSPunctuation, domain.UPOSSubordinatingConjunction, domain.UPOSSymbol, domain.UPOSOther:
		default:
		}
	}
	return result, true, nil
}

// lookupMatch is everything matchLookupEntries resolves for one lookup: the
// candidate rows, the morphology attached to them, and whether a linked German
// Adjectival noun redirected the read.
type lookupMatch struct {
	exactSenses  []enrichment.LexicalSense
	weakSenses   []enrichment.LexicalSense
	morphology   lookupMorphology
	foundExact   bool
	adjectival   germanAdjectivalNoun
	isAdjectival bool
}

// matchLookupEntries resolves the entries a lookup reads. A linked German
// Adjectival noun reads its masculine entry instead of its weak -e lemma; every
// other lookup reads its own language's entries. A link whose masculine entry
// is absent from the index falls back to the weak lemma's own row, as an index
// without the link would, and reports no Adjectival-noun fact.
func (i *Index) matchLookupEntries(ctx context.Context, language, lemma, targetWord string, upos domain.UPOS) (lookupMatch, error) {
	adjectival, isAdjectival := i.germanAdjectivalNoun(language, lemma, upos)
	entryLemma := lemma
	if isAdjectival {
		entryLemma = adjectival.masculine
	}
	exactSenses, weakSenses, morphology, foundExact, err := i.matchEntries(ctx, language, entryLemma, targetWord, upos)
	if err != nil {
		return lookupMatch{}, err
	}
	if !isAdjectival || foundExact || len(weakSenses) > 0 {
		return lookupMatch{
			exactSenses:  exactSenses,
			weakSenses:   weakSenses,
			morphology:   morphology,
			foundExact:   foundExact,
			adjectival:   adjectival,
			isAdjectival: isAdjectival,
		}, nil
	}
	exactSenses, weakSenses, morphology, foundExact, err = i.matchEntries(ctx, language, lemma, targetWord, upos)
	if err != nil {
		return lookupMatch{}, err
	}
	return lookupMatch{
		exactSenses: exactSenses,
		weakSenses:  weakSenses,
		morphology:  morphology,
		foundExact:  foundExact,
	}, nil
}

// germanAdjectivalNoun returns the masculine entry a German NOUN lookup reads
// in place of a linked weak -e lemma (ADR 0172).
func (i *Index) germanAdjectivalNoun(language, lemma string, upos domain.UPOS) (germanAdjectivalNoun, bool) {
	if language != "de" || upos != "NOUN" {
		return germanAdjectivalNoun{}, false
	}
	adjectival, ok := i.germanAdjectivalNouns[lemma]
	return adjectival, ok
}

// matchEntries resolves the candidate rows for one lookup. Ancient Greek uses
// the in-memory key index; every other language uses the stored-normalized
// entries query, unchanged.
func (i *Index) matchEntries(ctx context.Context, language, lemma, targetWord string, upos domain.UPOS) (exactSenses, weakSenses []enrichment.LexicalSense, morphology lookupMorphology, foundExact bool, err error) {
	switch cardpolicy.For(language).DictionaryLookup {
	case cardpolicy.LookupExactlyOne:
		if !i.greekAvailable {
			return nil, nil, lookupMorphology{}, false, nil
		}
		exact, weak, found := i.ancientGreekRows(lemma, upos)
		return exact, weak, lookupMorphology{}, found, nil
	case cardpolicy.LookupEveryEntry:
		// Lewis & Short entries are frozen whole through LookupLatinLS; they
		// carry no generic lexical senses, and the Greek index is never read.
		return nil, nil, lookupMorphology{}, false, nil
	case cardpolicy.LookupStored:
	}
	return lookupEntryRows(ctx, i.db, language, lemma, targetWord, upos, i.hStatusAvailable)
}

// lookupMorphology carries the morphology columns of an exact-identity row.
type lookupMorphology struct {
	gender, article, plural, ipa, principalParts, hStatus string
}

// lookupEntryRows runs the candidate query and separates rows that match the
// requested part of speech from lemma-only fallbacks, keeping the exact row's
// morphology. withHStatus selects the French aspirated-h evidence column only
// when the index format carries it. French has two cross-POS fallbacks, ADV to
// ADP and participial ADJ to its participle or verb.
func lookupEntryRows(ctx context.Context, db *sql.DB, language, lemma, targetWord string, upos domain.UPOS, withHStatus bool) (exactSenses, weakSenses []enrichment.LexicalSense, morphology lookupMorphology, foundExact bool, err error) {
	exactSenses, weakSenses, morphology, foundExact, err = readEntryRows(ctx, db, language, lemma, upos, upos, withHStatus)
	if err != nil {
		return nil, nil, lookupMorphology{}, false, err
	}
	// An exact or untagged row already answers the lookup, so the French
	// cross-POS fallbacks are weak evidence only when neither exists.
	if language != "fr" || foundExact || len(weakSenses) > 0 {
		return exactSenses, weakSenses, morphology, foundExact, nil
	}
	weakSenses, err = lookupFrenchCrossPOSFallback(ctx, db, lemma, targetWord, upos, withHStatus)
	if err != nil {
		return nil, nil, lookupMorphology{}, false, err
	}
	return exactSenses, weakSenses, morphology, foundExact, nil
}

// readExactEntryRows returns the senses of the rows whose part of speech
// exactly matches upos, ignoring untagged rows.
func readExactEntryRows(ctx context.Context, db *sql.DB, language, lemma string, upos domain.UPOS, withHStatus bool) ([]enrichment.LexicalSense, error) {
	exactSenses, _, _, _, err := readEntryRows(ctx, db, language, lemma, upos, upos, withHStatus)
	return exactSenses, err
}

// markWeakEvidence records that a row answered a different identity than the
// one requested, matching the existing lemma-only fallback strength.
func markWeakEvidence(senses []enrichment.LexicalSense) {
	for senseIndex := range senses {
		senses[senseIndex].MatchStrength = "lemma_only_missing_pos"
	}
}

// readEntryRows queries the candidate rows for one index part of speech and
// scans them against requestedUPOS. Only an exact requestedUPOS row is strong
// evidence; untagged and cross-POS rows stay weak.
func readEntryRows(ctx context.Context, db *sql.DB, language, lemma string, requestedUPOS, entryUPOS domain.UPOS, withHStatus bool) (exactSenses, weakSenses []enrichment.LexicalSense, morphology lookupMorphology, foundExact bool, err error) {
	// Two constant queries rather than one assembled column list: the h_status
	// column exists only in the newer index format, and a literal statement
	// keeps the lookup free of any dynamically built SQL. The ORDER BY keeps
	// exact rows ahead of untagged rows.
	var rows *sql.Rows
	if withHStatus {
		rows, err = db.QueryContext(ctx, `SELECT upos, senses_json, gender, article, plural, ipa, principal_parts, h_status FROM entries WHERE language = ? AND lemma = ? AND (upos = ? OR upos = '') ORDER BY CASE WHEN upos = ? THEN 0 ELSE 1 END`, language, lemma, string(entryUPOS), string(entryUPOS))
	} else {
		rows, err = db.QueryContext(ctx, `SELECT upos, senses_json, gender, article, plural, ipa, principal_parts FROM entries WHERE language = ? AND lemma = ? AND (upos = ? OR upos = '') ORDER BY CASE WHEN upos = ? THEN 0 ELSE 1 END`, language, lemma, string(entryUPOS), string(entryUPOS))
	}
	if err != nil {
		return nil, nil, lookupMorphology{}, false, fmt.Errorf("dictionary lookup: %w", err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable lookup failures.
	exactSenses, weakSenses, morphology, foundExact, err = scanEntryRows(rows, requestedUPOS, withHStatus)
	if err != nil {
		return nil, nil, lookupMorphology{}, false, err
	}
	return exactSenses, weakSenses, morphology, foundExact, nil
}

// scanEntryRows reads the candidate rows and separates exact part-of-speech
// matches from lemma-only fallbacks, keeping the exact row's morphology.
func scanEntryRows(rows *sql.Rows, upos domain.UPOS, withHStatus bool) (exactSenses, weakSenses []enrichment.LexicalSense, morphology lookupMorphology, foundExact bool, err error) {
	for rows.Next() {
		var entryUPOS, sensesJSON, rowGender, rowArticle, rowPlural, rowIPA, rowPrincipalParts, rowHStatus string
		destinations := []any{&entryUPOS, &sensesJSON, &rowGender, &rowArticle, &rowPlural, &rowIPA, &rowPrincipalParts}
		if withHStatus {
			destinations = append(destinations, &rowHStatus)
		}
		if err = rows.Scan(destinations...); err != nil {
			return nil, nil, lookupMorphology{}, false, fmt.Errorf("dictionary lookup row: %w", err)
		}
		var senses []enrichment.LexicalSense
		if err = json.Unmarshal([]byte(sensesJSON), &senses); err != nil {
			return nil, nil, lookupMorphology{}, false, fmt.Errorf("dictionary senses: %w", err)
		}
		if entryUPOS == string(upos) && upos != "" {
			foundExact = true
			morphology = lookupMorphology{gender: rowGender, article: rowArticle, plural: rowPlural, ipa: rowIPA, principalParts: rowPrincipalParts, hStatus: rowHStatus}
			exactSenses = append(exactSenses, senses...)
			continue
		}
		markWeakEvidence(senses)
		weakSenses = append(weakSenses, senses...)
	}
	if err = rows.Err(); err != nil {
		return nil, nil, lookupMorphology{}, false, fmt.Errorf("dictionary lookup rows: %w", err)
	}
	return exactSenses, weakSenses, morphology, foundExact, nil
}

// finalizeLookupSenses fills each sense's evidence identity and provider
// defaults, then drops senses that collapse onto one evidence identity.
func finalizeLookupSenses(senses []enrichment.LexicalSense, language, lemma string, upos domain.UPOS, version string) ([]enrichment.LexicalSense, error) {
	seenEvidenceIDs := make(map[string]struct{}, len(senses))
	for index := 0; index < len(senses); {
		sense := &senses[index]
		if err := finalizeSense(sense, language, lemma, upos, version); err != nil {
			return nil, err
		}
		if _, duplicate := seenEvidenceIDs[sense.EvidenceID]; duplicate {
			senses = append(senses[:index], senses[index+1:]...)
			continue
		}
		seenEvidenceIDs[sense.EvidenceID] = struct{}{}
		index++
	}
	return senses, nil
}

// finalizeSense computes a sense's stable evidence identity when it has none
// and fills the provider defaults, leaving explicit values untouched.
func finalizeSense(sense *enrichment.LexicalSense, language, lemma string, upos domain.UPOS, version string) error {
	if sense.EvidenceID == "" {
		evidenceID, err := lookupEvidenceID(sense, language, lemma, upos)
		if err != nil {
			return err
		}
		sense.EvidenceID = evidenceID
	}
	if sense.Source == "" {
		sense.Source = wiktionarySource
	}
	if sense.Kind == "" {
		sense.Kind = "meaning"
	}
	if sense.Origin == "" {
		sense.Origin = "Kaikki.org Wiktextract enwiktionary"
	}
	if sense.Version == "" {
		sense.Version = version
	}
	if sense.MatchStrength == "" {
		sense.MatchStrength = "exact_lemma_pos"
	}
	return nil
}

// lookupEvidenceID derives the evidence identity for a sense without one. A
// lemma-only sense names no part of speech in its evidence.
func lookupEvidenceID(sense *enrichment.LexicalSense, language, lemma string, upos domain.UPOS) (string, error) {
	evidenceUPOS := string(upos)
	if sense.MatchStrength == "lemma_only_missing_pos" {
		evidenceUPOS = ""
	}
	identity, err := json.Marshal(evidenceIdentity{Language: language, Lemma: lemma, UPOS: evidenceUPOS, Gloss: sense.Gloss, Phrase: sense.Phrase, Examples: sense.Examples, Topics: sense.Topics, Tags: sense.Tags})
	if err != nil {
		return "", fmt.Errorf("dictionary evidence identity: %w", err)
	}
	digest := sha256.Sum256(identity)
	return "wiktionary:" + hex.EncodeToString(digest[:]), nil
}

// splitSensesByMatchStrength separates senses that match the requested identity
// from lemma-only fallbacks so each group can be ordered independently.
func splitSensesByMatchStrength(senses []enrichment.LexicalSense) (exact, weak []enrichment.LexicalSense) {
	for _, sense := range senses {
		if sense.MatchStrength == "lemma_only_missing_pos" {
			weak = append(weak, sense)
		} else {
			exact = append(exact, sense)
		}
	}
	return exact, weak
}

// combineSenses concatenates two sense lists without writing into first's
// backing array: the capacity cap forces append to copy whenever second is
// non-empty, and an empty second returns first unchanged as before.
func combineSenses(first, second []enrichment.LexicalSense) []enrichment.LexicalSense {
	return append(slices.Clip(first), second...)
}

func normalizeLemma(language, lemma string) string {
	normalized, err := canonicalization.Normalize(language, lemma)
	if err != nil {
		return ""
	}
	return normalized.CanonicalLemma
}
