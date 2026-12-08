package dictionary

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// indexFormatWithGreekVerbForms is the index format that first carried the
// greek_verb_forms table (issue #3481, ADR 0170). An older index has no such
// data, so an Ancient Greek verb card shows no forms line and no error.
const indexFormatWithGreekVerbForms = 12

// greekVerbParts is the number of principal parts after the present: future,
// aorist, perfect active, perfect middle/passive and aorist passive.
const greekVerbParts = 5

// loadGreekVerbForms reads the per-verb principal parts and keys them like the
// Ancient Greek entries. Source entries that share a key (separate etymologies)
// collapse into one record when their parts agree; when they disagree the key
// is left out, so its card shows no line rather than a guess. An index without
// the table leaves the parts unavailable.
func (i *Index) loadGreekVerbForms(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	if !ok || version < indexFormatWithGreekVerbForms {
		return nil
	}
	rows, err := i.db.QueryContext(ctx, `SELECT headword, future, aorist, perfect_active, perfect_middle_passive, aorist_passive FROM greek_verb_forms ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("%w: greek verb forms schema: %w", ErrInvalidIndex, err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable load failures.
	byKey := make(map[string][][]string)
	for rows.Next() {
		var headword string
		parts := make([]string, greekVerbParts)
		if err = rows.Scan(&headword, &parts[0], &parts[1], &parts[2], &parts[3], &parts[4]); err != nil {
			return fmt.Errorf("%w: greek verb forms row: %w", ErrInvalidIndex, err)
		}
		key, admitted := ancientGreekKey(stripGreekLengthMarks(headword))
		if !admitted {
			continue
		}
		for slot, part := range parts {
			parts[slot] = strings.TrimSpace(stripGreekLengthMarks(part))
		}
		byKey[key] = append(byKey[key], parts)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("%w: greek verb forms rows: %w", ErrInvalidIndex, err)
	}
	i.greekVerbForms = make(map[string][]string, len(byKey))
	for key, group := range byKey {
		if agreed, ok := agreedGreekVerbForms(group); ok {
			i.greekVerbForms[key] = agreed
		}
	}
	return nil
}

// agreedGreekVerbForms is the one record every row shares, or false when rows
// disagree on any part.
func agreedGreekVerbForms(group [][]string) ([]string, bool) {
	for _, other := range group[1:] {
		if !slices.Equal(group[0], other) {
			return nil, false
		}
	}
	return group[0], true
}

// attachGreekVerbForms copies a verb's principal parts onto the entry.
func (i *Index) attachGreekVerbForms(entry *enrichment.LexicalEntry, lemma string) {
	if parts, ok := i.greekVerbForms[lemma]; ok {
		entry.GreekVerbParts = slices.Clone(parts)
	}
}
