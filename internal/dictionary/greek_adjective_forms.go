package dictionary

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// indexFormatWithGreekAdjectiveForms is the index format that first carried the
// greek_adjective_forms table (issue #3482, ADR 0170). An older index has no such
// data, so an Ancient Greek adjective card shows no forms line and no error.
const indexFormatWithGreekAdjectiveForms = 12

// greekAdjectiveForms is one Ancient Greek adjective's head-template feminine
// and neuter forms. A two-ending adjective has no feminines.
type greekAdjectiveForms struct {
	feminines []string
	neuters   []string
}

func (f greekAdjectiveForms) equal(other greekAdjectiveForms) bool {
	return slices.Equal(f.feminines, other.feminines) && slices.Equal(f.neuters, other.neuters)
}

// loadGreekAdjectiveForms reads the per-adjective head-template forms and keys
// them like the Ancient Greek entries. Source templates that share a key
// (separate entries, or one entry with a two-ending and a three-ending
// template) collapse into one record when they agree after stripping length
// marks; when they disagree the key is left out, so its card shows no line
// rather than a guess. An index without the table leaves the forms unavailable.
func (i *Index) loadGreekAdjectiveForms(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	if !ok || version < indexFormatWithGreekAdjectiveForms {
		return nil
	}
	rows, err := i.db.QueryContext(ctx, `SELECT headword, feminines_json, neuters_json FROM greek_adjective_forms ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("%w: greek adjective forms schema: %w", ErrInvalidIndex, err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable load failures.
	byKey := make(map[string][]greekAdjectiveForms)
	for rows.Next() {
		var headword, femininesJSON, neutersJSON string
		if err = rows.Scan(&headword, &femininesJSON, &neutersJSON); err != nil {
			return fmt.Errorf("%w: greek adjective forms row: %w", ErrInvalidIndex, err)
		}
		key, admitted := ancientGreekKey(stripGreekLengthMarks(headword))
		if !admitted {
			continue
		}
		forms, decodeErr := decodeGreekAdjectiveForms(femininesJSON, neutersJSON)
		if decodeErr != nil {
			return decodeErr
		}
		byKey[key] = append(byKey[key], forms)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("%w: greek adjective forms rows: %w", ErrInvalidIndex, err)
	}
	i.greekAdjectiveForms = make(map[string]greekAdjectiveForms, len(byKey))
	for key, group := range byKey {
		if agreed, ok := agreedGreekAdjectiveForms(group); ok {
			i.greekAdjectiveForms[key] = agreed
		}
	}
	return nil
}

// decodeGreekAdjectiveForms reads one stored row, stripping length marks from
// every form.
func decodeGreekAdjectiveForms(femininesJSON, neutersJSON string) (greekAdjectiveForms, error) {
	var feminines, neuters []string
	if err := json.Unmarshal([]byte(femininesJSON), &feminines); err != nil {
		return greekAdjectiveForms{}, fmt.Errorf("%w: greek adjective feminines: %w", ErrInvalidIndex, err)
	}
	if err := json.Unmarshal([]byte(neutersJSON), &neuters); err != nil {
		return greekAdjectiveForms{}, fmt.Errorf("%w: greek adjective neuters: %w", ErrInvalidIndex, err)
	}
	return greekAdjectiveForms{feminines: stripGreekLengthMarksAll(feminines), neuters: stripGreekLengthMarksAll(neuters)}, nil
}

// agreedGreekAdjectiveForms is the one record every row shares, or false when
// rows disagree on the feminine or the neuter, or when no neuter is left.
func agreedGreekAdjectiveForms(group []greekAdjectiveForms) (greekAdjectiveForms, bool) {
	for _, other := range group[1:] {
		if !group[0].equal(other) {
			return greekAdjectiveForms{}, false
		}
	}
	return group[0], len(group[0].neuters) > 0
}

// attachGreekAdjectiveForms copies an adjective's head-template forms onto the entry.
func (i *Index) attachGreekAdjectiveForms(entry *enrichment.LexicalEntry, lemma string) {
	if forms, ok := i.greekAdjectiveForms[lemma]; ok {
		entry.Feminines = slices.Clone(forms.feminines)
		entry.Neuters = slices.Clone(forms.neuters)
	}
}
