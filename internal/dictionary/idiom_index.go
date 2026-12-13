package dictionary

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"strings"

	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/enrichment"
	"github.com/justin-hayes/mouseion/internal/idiom"
)

// indexFormatWithIdiomEntries is the first non-LSJ index format carrying the
// word-to-multi-word idiom lookup (ticket #2361). LSJ indexes start at format
// 7. The table probe, not the version alone, is authoritative: a historical
// format-6 LSJ index has a number at or above the threshold but no tables.
const indexFormatWithIdiomEntries = 5

// loadIdiomAvailability records whether the index carries both idiom lookup
// tables. A missing table or an older format reports no idiom candidates
// rather than failing the whole index.
func (i *Index) loadIdiomAvailability(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	if !ok || version < indexFormatWithIdiomEntries {
		return nil
	}
	var available, placeholders, reflexives bool
	err = i.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'idiom_entries')
		AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'idiom_words'),
		EXISTS(SELECT 1 FROM pragma_table_info('idiom_entries') WHERE name = 'placeholder_positions_json'),
		EXISTS(SELECT 1 FROM pragma_table_info('idiom_entries') WHERE name = 'reflexive_positions_json')`).Scan(&available, &placeholders, &reflexives)
	if err != nil {
		return fmt.Errorf("%w: idiom schema: %w", ErrInvalidIndex, err)
	}
	i.idiomAvailable = available
	// The column itself, not the format number: an LSJ index numbers its
	// formats on a separate, higher scale, so an LSJ index from before the
	// column (format 8) would otherwise pass for non-LSJ format 6.
	i.idiomPlaceholders = available && placeholders
	i.idiomReflexives = available && reflexives
	return nil
}

// HasIdiomEntries reports whether the index carries both idiom lookup tables.
// Without them IdiomEntries returns nothing, so no idiom card can be frozen.
func (i *Index) HasIdiomEntries() bool {
	return i != nil && i.idiomAvailable
}

// finalizeIdiomSenses gives each stored idiom sense the evidence identity and
// provider defaults a lemma sense gets at lookup, with the headword standing in
// for the lemma. The derived index stores idiom senses without evidence IDs,
// and the idiom prompt can confirm only a sense it can cite.
func finalizeIdiomSenses(senses []enrichment.LexicalSense, language, headword string, upos domain.UPOS, source, version string) ([]enrichment.LexicalSense, error) {
	for index := range senses {
		if senses[index].Source == "" {
			senses[index].Source = source
		}
	}
	return finalizeLookupSenses(senses, language, headword, upos, version)
}

// IdiomEntries returns the multi-word entries containing word for a language.
// The word is normalized with the language's canonicalization profile, so a
// surface form and its lemma reach the same entries. Each entry carries its
// component words, senses, evidence source and version. An index without the
// idiom lookup returns no entries.
func (i *Index) IdiomEntries(ctx context.Context, language, word string) ([]idiom.Entry, error) {
	if i == nil || i.db == nil || !i.idiomAvailable {
		return nil, nil
	}
	language = canonicalization.NormalizeLanguage(language)
	word = normalizeLemma(language, word)
	if language == "" || word == "" {
		return nil, nil
	}
	rows, err := i.idiomEntryRows(ctx, language, word)
	if err != nil {
		return nil, fmt.Errorf("dictionary idiom lookup: %w", err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable lookup failures.
	entries := make([]idiom.Entry, 0, 2)
	for rows.Next() {
		entry, err := scanIdiomEntry(rows, language, i.idiomPlaceholders, i.idiomReflexives)
		if err != nil {
			return nil, err
		}
		entries = append(entries, entry)
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("dictionary idiom rows: %w", err)
	}
	return entries, nil
}

// scanIdiomEntry reads one entry row, including its placeholder and reflexive
// positions when the index records them.
func scanIdiomEntry(rows *sql.Rows, language string, withPlaceholders, withReflexives bool) (idiom.Entry, error) {
	var headword, upos, wordsJSON, sensesJSON, source, version, placeholdersJSON, reflexivesJSON string
	destinations := []any{&headword, &upos, &wordsJSON, &sensesJSON, &source, &version}
	if withPlaceholders {
		destinations = append(destinations, &placeholdersJSON)
	}
	if withReflexives {
		destinations = append(destinations, &reflexivesJSON)
	}
	if err := rows.Scan(destinations...); err != nil {
		return idiom.Entry{}, fmt.Errorf("dictionary idiom row: %w", err)
	}
	var words []string
	if err := json.Unmarshal([]byte(wordsJSON), &words); err != nil {
		return idiom.Entry{}, fmt.Errorf("dictionary idiom words: %w", err)
	}
	var senses []enrichment.LexicalSense
	if err := json.Unmarshal([]byte(sensesJSON), &senses); err != nil {
		return idiom.Entry{}, fmt.Errorf("dictionary idiom senses: %w", err)
	}
	placeholders, err := decodeIdiomPositions(placeholdersJSON, "placeholders")
	if err != nil {
		return idiom.Entry{}, err
	}
	reflexives, err := decodeIdiomPositions(reflexivesJSON, "reflexives")
	if err != nil {
		return idiom.Entry{}, err
	}
	if senses, err = finalizeIdiomSenses(senses, language, headword, domain.UPOS(upos), source, version); err != nil {
		return idiom.Entry{}, err
	}
	return idiom.Entry{
		Language:     language,
		Headword:     headword,
		UPOS:         domain.UPOS(upos),
		Words:        words,
		Placeholders: placeholders,
		Reflexives:   reflexives,
		Senses:       senses,
		Source:       source,
		Version:      version,
	}, nil
}

// idiomEntryRows reads the raw entry rows for one word. The placeholder and
// reflexive columns exist only in newer index formats, so each combination is a
// complete constant query: the lookup builds no SQL dynamically.
func (i *Index) idiomEntryRows(ctx context.Context, language, word string) (*sql.Rows, error) {
	switch {
	case i.idiomPlaceholders && i.idiomReflexives:
		return i.db.QueryContext(ctx, `SELECT e.headword, e.upos, e.words_json, e.senses_json, e.source, e.version, e.placeholder_positions_json, e.reflexive_positions_json
		FROM idiom_words AS w
		JOIN idiom_entries AS e
		  ON e.language = w.language
		 AND e.headword = w.headword
		 AND e.upos = w.upos
		 AND e.source = w.source
		WHERE w.language = ? AND w.word = ?
		ORDER BY e.headword, e.upos, e.source`, language, word)
	case i.idiomPlaceholders:
		return i.db.QueryContext(ctx, `SELECT e.headword, e.upos, e.words_json, e.senses_json, e.source, e.version, e.placeholder_positions_json
		FROM idiom_words AS w
		JOIN idiom_entries AS e
		  ON e.language = w.language
		 AND e.headword = w.headword
		 AND e.upos = w.upos
		 AND e.source = w.source
		WHERE w.language = ? AND w.word = ?
		ORDER BY e.headword, e.upos, e.source`, language, word)
	case i.idiomReflexives:
		return i.db.QueryContext(ctx, `SELECT e.headword, e.upos, e.words_json, e.senses_json, e.source, e.version, e.reflexive_positions_json
		FROM idiom_words AS w
		JOIN idiom_entries AS e
		  ON e.language = w.language
		 AND e.headword = w.headword
		 AND e.upos = w.upos
		 AND e.source = w.source
		WHERE w.language = ? AND w.word = ?
		ORDER BY e.headword, e.upos, e.source`, language, word)
	}
	return i.db.QueryContext(ctx, `SELECT e.headword, e.upos, e.words_json, e.senses_json, e.source, e.version
		FROM idiom_words AS w
		JOIN idiom_entries AS e
		  ON e.language = w.language
		 AND e.headword = w.headword
		 AND e.upos = w.upos
		 AND e.source = w.source
		WHERE w.language = ? AND w.word = ?
		ORDER BY e.headword, e.upos, e.source`, language, word)
}

// decodeIdiomPositions reads stored position lists. An empty value (an index
// from before the column) leaves every word matching.
func decodeIdiomPositions(raw, name string) ([]int, error) {
	if strings.TrimSpace(raw) == "" {
		return nil, nil
	}
	var positions []int
	if err := json.Unmarshal([]byte(raw), &positions); err != nil {
		return nil, fmt.Errorf("dictionary idiom %s: %w", name, err)
	}
	for _, position := range positions {
		if position < 0 {
			return nil, fmt.Errorf("dictionary idiom %s: negative position %d", name, position)
		}
	}
	return positions, nil
}

// IdiomDigest fingerprints the idiom evidence matching reads: every entry's
// language, headword, part of speech, source, version and component words, and
// the reviewed German function-word list's version, which decides which
// entries the derivation kept. The index's provider version names its dump, not
// its derivation, so an index rebuilt with a changed reviewed list can keep it;
// the digest changes whenever an entry or the function-word list does. An index
// without idiom lookup has the empty digest.
//
// The digest is computed once and remembered: the index is read-only.
func (i *Index) IdiomDigest(ctx context.Context) (string, error) {
	if i == nil || i.db == nil || !i.idiomAvailable {
		return "", nil
	}
	i.digestOnce.Do(func() { i.digest, i.digestErr = i.computeIdiomDigest(ctx) })
	return i.digest, i.digestErr
}

func (i *Index) computeIdiomDigest(ctx context.Context) (string, error) {
	digest := sha256.New()
	if err := i.writeIdiomEntryDigest(ctx, digest); err != nil {
		return "", err
	}
	// Matching finds entries through the word lookup, so it is part of the evidence.
	if err := i.writeIdiomWordDigest(ctx, digest); err != nil {
		return "", err
	}
	// The reviewed filters decide which German entries survived derivation, so
	// their versions and contents identify the evidence too: a changed denylist
	// or function-word list moves the digest even when no entry row changes. An
	// index from before a filter existed has no row and keeps the digest it had.
	for _, key := range idiomEvidenceMetadataKeys {
		value, err := i.idiomMetadataValue(ctx, key)
		if err != nil {
			return "", err
		}
		if value != "" {
			writeIdiomDigestFields(digest, key, value)
		}
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

// idiomEvidenceMetadataKeys are the metadata rows the derivation records for
// the reviewed German filters. The order is fixed so the digest is stable.
var idiomEvidenceMetadataKeys = []string{
	"german_function_words_version",
	"german_function_words_sha256",
	"reviewed_idioms_exclude_sha256",
}

func (i *Index) writeIdiomEntryDigest(ctx context.Context, digest hash.Hash) error {
	var rows *sql.Rows
	var err error
	switch {
	case i.idiomPlaceholders && i.idiomReflexives:
		rows, err = i.db.QueryContext(ctx, `SELECT language, headword, upos, source, version, words_json, placeholder_positions_json, reflexive_positions_json
			FROM idiom_entries ORDER BY language, headword, upos, source`)
	case i.idiomPlaceholders:
		rows, err = i.db.QueryContext(ctx, `SELECT language, headword, upos, source, version, words_json, placeholder_positions_json
			FROM idiom_entries ORDER BY language, headword, upos, source`)
	case i.idiomReflexives:
		rows, err = i.db.QueryContext(ctx, `SELECT language, headword, upos, source, version, words_json, reflexive_positions_json
			FROM idiom_entries ORDER BY language, headword, upos, source`)
	default:
		rows, err = i.db.QueryContext(ctx, `SELECT language, headword, upos, source, version, words_json
			FROM idiom_entries ORDER BY language, headword, upos, source`)
	}
	if err != nil {
		return fmt.Errorf("dictionary idiom digest: %w", err)
	}
	return writeIdiomEntryDigestRows(rows, digest, i.idiomPlaceholders, i.idiomReflexives)
}

func writeIdiomEntryDigestRows(rows *sql.Rows, digest hash.Hash, withPlaceholders, withReflexives bool) error {
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable failures.
	for rows.Next() {
		var fields [6]string
		destinations := make([]any, 0, len(fields)+2)
		for index := range fields {
			destinations = append(destinations, &fields[index])
		}
		var placeholders, reflexives string
		if withPlaceholders {
			destinations = append(destinations, &placeholders)
		}
		if withReflexives {
			destinations = append(destinations, &reflexives)
		}
		if err := rows.Scan(destinations...); err != nil {
			return fmt.Errorf("dictionary idiom digest row: %w", err)
		}
		writeIdiomDigestFields(digest, fields[:]...)
		if withPlaceholders {
			writeIdiomDigestFields(digest, placeholders)
		}
		if withReflexives {
			writeIdiomDigestFields(digest, reflexives)
		}
	}
	if err := rows.Err(); err != nil {
		return fmt.Errorf("dictionary idiom digest rows: %w", err)
	}
	return nil
}

func (i *Index) writeIdiomWordDigest(ctx context.Context, digest hash.Hash) error {
	rows, err := i.db.QueryContext(ctx, `SELECT language, word, headword, upos, source FROM idiom_words
		ORDER BY language, word, headword, upos, source`)
	if err != nil {
		return fmt.Errorf("dictionary idiom word digest: %w", err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable failures.
	for rows.Next() {
		var fields [5]string
		if err = rows.Scan(&fields[0], &fields[1], &fields[2], &fields[3], &fields[4]); err != nil {
			return fmt.Errorf("dictionary idiom word digest row: %w", err)
		}
		writeIdiomDigestFields(digest, fields[:]...)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("dictionary idiom word digest rows: %w", err)
	}
	return nil
}

func writeIdiomDigestFields(digest hash.Hash, fields ...string) {
	for _, field := range fields {
		digest.Write([]byte(field))
		digest.Write([]byte{0})
	}
}

// IdiomFunctionWordsVersion reads the reviewed German function-word list
// version the derivation recorded, or empty for an index built before the list.
// It names the filter an operator can see and is part of the index version
// string the counts are stamped with.
func (i *Index) IdiomFunctionWordsVersion(ctx context.Context) (string, error) {
	if i == nil || i.db == nil || !i.idiomAvailable {
		return "", nil
	}
	return i.idiomMetadataValue(ctx, "german_function_words_version")
}

// idiomMetadataValue reads one metadata row, or empty when the row is absent.
func (i *Index) idiomMetadataValue(ctx context.Context, key string) (string, error) {
	var value string
	err := i.db.QueryRowContext(ctx,
		`SELECT value FROM metadata WHERE key = ?`, key).Scan(&value)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("dictionary idiom metadata %s: %w", key, err)
	}
	return value, nil
}
