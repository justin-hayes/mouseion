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

	"github.com/justin-hayes/mouseion/internal/canonicalization"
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
	var available bool
	err = i.db.QueryRowContext(ctx, `SELECT
		EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'idiom_entries')
		AND EXISTS(SELECT 1 FROM sqlite_master WHERE type = 'table' AND name = 'idiom_words')`).Scan(&available)
	if err != nil {
		return fmt.Errorf("%w: idiom schema: %w", ErrInvalidIndex, err)
	}
	i.idiomAvailable = available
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
func finalizeIdiomSenses(senses []enrichment.LexicalSense, language, headword, upos, source, version string) ([]enrichment.LexicalSense, error) {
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
	rows, err := i.db.QueryContext(ctx, `SELECT e.headword, e.upos, e.words_json, e.senses_json, e.source, e.version
		FROM idiom_words AS w
		JOIN idiom_entries AS e
		  ON e.language = w.language
		 AND e.headword = w.headword
		 AND e.upos = w.upos
		 AND e.source = w.source
		WHERE w.language = ? AND w.word = ?
		ORDER BY e.headword, e.upos, e.source`, language, word)
	if err != nil {
		return nil, fmt.Errorf("dictionary idiom lookup: %w", err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable lookup failures.
	entries := make([]idiom.Entry, 0, 2)
	for rows.Next() {
		var headword, upos, wordsJSON, sensesJSON, source, version string
		if err = rows.Scan(&headword, &upos, &wordsJSON, &sensesJSON, &source, &version); err != nil {
			return nil, fmt.Errorf("dictionary idiom row: %w", err)
		}
		var words []string
		if err = json.Unmarshal([]byte(wordsJSON), &words); err != nil {
			return nil, fmt.Errorf("dictionary idiom words: %w", err)
		}
		var senses []enrichment.LexicalSense
		if err = json.Unmarshal([]byte(sensesJSON), &senses); err != nil {
			return nil, fmt.Errorf("dictionary idiom senses: %w", err)
		}
		if senses, err = finalizeIdiomSenses(senses, language, headword, upos, source, version); err != nil {
			return nil, err
		}
		entries = append(entries, idiom.Entry{
			Language: language,
			Headword: headword,
			UPOS:     upos,
			Words:    words,
			Senses:   senses,
			Source:   source,
			Version:  version,
		})
	}
	if err = rows.Err(); err != nil {
		return nil, fmt.Errorf("dictionary idiom rows: %w", err)
	}
	return entries, nil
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
	// The reviewed function-word list decides which German entries survived
	// derivation, so its version identifies the evidence too. An index from
	// before the list existed has no row and keeps the digest it had.
	functionWordsVersion, err := i.idiomFunctionWordsVersion(ctx)
	if err != nil {
		return "", err
	}
	if functionWordsVersion != "" {
		writeIdiomDigestFields(digest, "german-function-words", functionWordsVersion)
	}
	return hex.EncodeToString(digest.Sum(nil)), nil
}

func (i *Index) writeIdiomEntryDigest(ctx context.Context, digest hash.Hash) error {
	rows, err := i.db.QueryContext(ctx, `SELECT language, headword, upos, source, version, words_json
		FROM idiom_entries ORDER BY language, headword, upos, source`)
	if err != nil {
		return fmt.Errorf("dictionary idiom digest: %w", err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable failures.
	for rows.Next() {
		var fields [6]string
		if err = rows.Scan(&fields[0], &fields[1], &fields[2], &fields[3], &fields[4], &fields[5]); err != nil {
			return fmt.Errorf("dictionary idiom digest row: %w", err)
		}
		writeIdiomDigestFields(digest, fields[:]...)
	}
	if err = rows.Err(); err != nil {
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

// idiomFunctionWordsVersion reads the reviewed German function-word list
// version the derivation recorded, or empty for an index built before the list.
func (i *Index) idiomFunctionWordsVersion(ctx context.Context) (string, error) {
	var version string
	err := i.db.QueryRowContext(ctx,
		`SELECT value FROM metadata WHERE key = 'german_function_words_version'`).Scan(&version)
	switch {
	case errors.Is(err, sql.ErrNoRows):
		return "", nil
	case err != nil:
		return "", fmt.Errorf("dictionary idiom function-word version: %w", err)
	}
	return version, nil
}
