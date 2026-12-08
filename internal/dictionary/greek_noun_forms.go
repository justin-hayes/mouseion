package dictionary

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"golang.org/x/text/unicode/norm"

	"github.com/justin-hayes/mouseion/internal/enrichment"
)

// indexFormatWithGreekNounForms is the index format that first carried the
// greek_noun_forms table (issue #3478, ADR 0168). An older index has no such
// data, so an Ancient Greek card shows no forms line and no error.
const indexFormatWithGreekNounForms = 11

// greekNounForms is one Ancient Greek noun's head-template forms.
type greekNounForms struct {
	genitives  []string
	genders    []string
	pluralOnly bool
}

func (f greekNounForms) equal(other greekNounForms) bool {
	return f.pluralOnly == other.pluralOnly && slices.Equal(f.genitives, other.genitives) && slices.Equal(f.genders, other.genders)
}

// loadGreekNounForms reads the per-noun head-template forms and keys them like
// the Ancient Greek entries. Source entries that share a key (separate
// etymologies) collapse into one record when they agree; when they disagree the
// key is left out, so its card shows no line rather than a guess. An index
// without the table leaves the forms unavailable.
func (i *Index) loadGreekNounForms(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	if !ok || version < indexFormatWithGreekNounForms {
		return nil
	}
	rows, err := i.db.QueryContext(ctx, `SELECT headword, genitives_json, genders_json, plural_only FROM greek_noun_forms ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("%w: greek noun forms schema: %w", ErrInvalidIndex, err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable load failures.
	byKey := make(map[string][]greekNounForms)
	for rows.Next() {
		var headword, genitivesJSON, gendersJSON string
		var pluralOnly int
		if err = rows.Scan(&headword, &genitivesJSON, &gendersJSON, &pluralOnly); err != nil {
			return fmt.Errorf("%w: greek noun forms row: %w", ErrInvalidIndex, err)
		}
		key, admitted := ancientGreekKey(headword)
		if !admitted {
			continue
		}
		forms, decodeErr := decodeGreekNounForms(genitivesJSON, gendersJSON, pluralOnly != 0)
		if decodeErr != nil {
			return decodeErr
		}
		byKey[key] = append(byKey[key], forms)
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("%w: greek noun forms rows: %w", ErrInvalidIndex, err)
	}
	i.greekNounForms = make(map[string]greekNounForms, len(byKey))
	for key, group := range byKey {
		if agreed, ok := agreedGreekNounForms(group); ok {
			i.greekNounForms[key] = agreed
		}
	}
	return nil
}

// decodeGreekNounForms reads one stored row: the genitives with their length
// marks stripped, and the genders under their Study names.
func decodeGreekNounForms(genitivesJSON, gendersJSON string, pluralOnly bool) (greekNounForms, error) {
	forms := greekNounForms{pluralOnly: pluralOnly}
	var genitives, genders []string
	if err := json.Unmarshal([]byte(genitivesJSON), &genitives); err != nil {
		return greekNounForms{}, fmt.Errorf("%w: greek noun genitives: %w", ErrInvalidIndex, err)
	}
	if err := json.Unmarshal([]byte(gendersJSON), &genders); err != nil {
		return greekNounForms{}, fmt.Errorf("%w: greek noun genders: %w", ErrInvalidIndex, err)
	}
	forms.genitives = stripGreekLengthMarksAll(genitives)
	forms.genders = greekGenders(genders)
	return forms, nil
}

// agreedGreekNounForms is the one record every row shares, or false when rows
// disagree on genitive or gender.
func agreedGreekNounForms(group []greekNounForms) (greekNounForms, bool) {
	for _, other := range group[1:] {
		if !group[0].equal(other) {
			return greekNounForms{}, false
		}
	}
	return group[0], true
}

// greekGenders maps Wiktionary's gender letters to the Study gender names.
func greekGenders(letters []string) []string {
	genders := make([]string, 0, len(letters))
	for _, letter := range letters {
		switch letter {
		case "m":
			genders = append(genders, "Masc")
		case "f":
			genders = append(genders, "Fem")
		case "n":
			genders = append(genders, "Neut")
		}
	}
	return genders
}

const (
	combiningMacron = "̄"
	combiningBreve  = "̆"
)

// stripGreekLengthMarks removes the vowel-length macron and breve Wiktionary
// writes on Ancient Greek forms, so a form matches the unmarked headword.
// Accents, breathings and the iota subscript are kept.
func stripGreekLengthMarks(form string) string {
	decomposed := norm.NFD.String(form)
	decomposed = strings.ReplaceAll(decomposed, combiningMacron, "")
	decomposed = strings.ReplaceAll(decomposed, combiningBreve, "")
	return norm.NFC.String(decomposed)
}

func stripGreekLengthMarksAll(forms []string) []string {
	stripped := make([]string, 0, len(forms))
	for _, form := range forms {
		if form = strings.TrimSpace(stripGreekLengthMarks(form)); form != "" {
			stripped = append(stripped, form)
		}
	}
	return stripped
}

// greekNounFormsFor returns the agreed forms of the noun the lemma names, or
// zero when none is known.
func (i *Index) greekNounFormsFor(lemma string) (greekNounForms, bool) {
	forms, ok := i.greekNounForms[lemma]
	return forms, ok
}

// attachGreekNounForms copies a noun's head-template forms onto the entry.
func (i *Index) attachGreekNounForms(entry *enrichment.LexicalEntry, lemma string) {
	if forms, ok := i.greekNounFormsFor(lemma); ok {
		entry.Genitives = slices.Clone(forms.genitives)
		entry.Genders = slices.Clone(forms.genders)
		entry.PluralOnly = forms.pluralOnly
	}
}
