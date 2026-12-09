package dictionary

import (
	"context"
	"fmt"
)

// indexFormatWithGermanAdjectivalNouns is the index format that first carried
// the german_adjectival_nouns table (issue #3575, ADR 0172). An older index has
// no such data, so a weak-form lookup is read as today.
const indexFormatWithGermanAdjectivalNouns = 14

// germanAdjectivalNoun maps one weak -e lemma to the masculine -er entry a
// German Adjectival noun is looked up under, and whether Kaikki records a
// female equivalent of it.
type germanAdjectivalNoun struct {
	masculine           string
	hasFemaleEquivalent bool
}

// loadGermanAdjectivalNouns reads the weak-to-masculine links by weak lemma.
// An index without the table leaves every lookup as it is.
func (i *Index) loadGermanAdjectivalNouns(ctx context.Context) error {
	version, ok, err := i.indexFormat(ctx)
	if err != nil {
		return err
	}
	if !ok || version < indexFormatWithGermanAdjectivalNouns {
		return nil
	}
	rows, err := i.db.QueryContext(ctx, `SELECT weak, masculine, female_equivalent FROM german_adjectival_nouns ORDER BY rowid`)
	if err != nil {
		return fmt.Errorf("%w: german adjectival nouns schema: %w", ErrInvalidIndex, err)
	}
	defer rows.Close() //nolint:errcheck // Rows.Err below reports actionable load failures.
	byWeak := make(map[string]germanAdjectivalNoun)
	for rows.Next() {
		var weak, masculine string
		var femaleEquivalent int
		if err = rows.Scan(&weak, &masculine, &femaleEquivalent); err != nil {
			return fmt.Errorf("%w: german adjectival nouns row: %w", ErrInvalidIndex, err)
		}
		byWeak[weak] = germanAdjectivalNoun{masculine: masculine, hasFemaleEquivalent: femaleEquivalent != 0}
	}
	if err = rows.Err(); err != nil {
		return fmt.Errorf("%w: german adjectival nouns rows: %w", ErrInvalidIndex, err)
	}
	i.germanAdjectivalNouns = byWeak
	return nil
}
