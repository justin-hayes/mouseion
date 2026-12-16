package canonicalization

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const frozenCanonicalFixturePath = "../../nlp/testdata/canonicalization_frozen.jsonl"

// frozenCanonicalRow is one committed input and the canonical output every
// registered profile version keeps for it. The producer reads the same file in
// nlp/tests/test_canonicalization_frozen.py.
type frozenCanonicalRow struct {
	Language  string `json:"language"`
	Profile   string `json:"profile"`
	Version   string `json:"version"`
	Raw       string `json:"raw"`
	Canonical string `json:"canonical"`
	Note      string `json:"note,omitempty"`
}

func loadFrozenCanonicalFixture(t *testing.T) []frozenCanonicalRow {
	t.Helper()
	file, err := os.Open(frozenCanonicalFixturePath)
	require.NoError(t, err)
	t.Cleanup(func() { require.NoError(t, file.Close()) })

	var rows []frozenCanonicalRow
	scanner := bufio.NewScanner(file)
	scanner.Buffer(make([]byte, 1024*1024), 1024*1024)
	for scanner.Scan() {
		if len(scanner.Bytes()) == 0 {
			continue
		}
		var row frozenCanonicalRow
		require.NoError(t, json.Unmarshal(scanner.Bytes(), &row))
		rows = append(rows, row)
	}
	require.NoError(t, scanner.Err())
	require.NotEmpty(t, rows)
	return rows
}

// frozenCanonicalMismatches checks every fixture row through lookup, returning
// a readable message for each row whose output or profile changed.
func frozenCanonicalMismatches(rows []frozenCanonicalRow, lookup func(language, version string) (Profile, error)) []string {
	var mismatches []string
	for _, row := range rows {
		profile, err := lookup(row.Language, row.Version)
		if err != nil {
			mismatches = append(mismatches, fmt.Sprintf("%s/%s raw %q: lookup: %v", row.Language, row.Version, row.Raw, err))
			continue
		}
		if row.Profile != "" && profile.Name() != row.Profile {
			mismatches = append(mismatches, fmt.Sprintf("%s/%s raw %q: profile = %q, want %q", row.Language, row.Version, row.Raw, profile.Name(), row.Profile))
			continue
		}
		if got := profile.Canonical(row.Raw); got != row.Canonical {
			mismatches = append(mismatches, fmt.Sprintf("%s/%s raw %q: canonical = %q, want %q", row.Language, row.Version, row.Raw, got, row.Canonical))
		}
	}
	return mismatches
}

// TestFrozenCanonicalFixtureMatchesEveryRegisteredProfileVersion holds that
// every stored analysis keeps the canonical lemma its profile version produced
// when it shipped. Changing a registered version's output fails here.
func TestFrozenCanonicalFixtureMatchesEveryRegisteredProfileVersion(t *testing.T) {
	rows := loadFrozenCanonicalFixture(t)
	mismatches := frozenCanonicalMismatches(rows, Lookup)
	if len(mismatches) > 0 {
		const shown = 20
		if len(mismatches) > shown {
			mismatches = append(mismatches[:shown], fmt.Sprintf("... and %d more", len(mismatches)-shown))
		}
		t.Fatalf("frozen canonical output changed:\n%s", strings.Join(mismatches, "\n"))
	}
}

// TestFrozenCanonicalCheckDetectsAChangedHistoricalOutput is the fixture
// check's self-test: altering one historical profile's output fails it.
func TestFrozenCanonicalCheckDetectsAChangedHistoricalOutput(t *testing.T) {
	rows := loadFrozenCanonicalFixture(t)
	alteredLookup := func(language, version string) (Profile, error) {
		profile, err := Lookup(language, version)
		if err != nil {
			return nil, err
		}
		if language == "el" && version == "12" {
			return alteredFrozenProfile{Profile: profile}, nil
		}
		return profile, nil
	}
	mismatches := frozenCanonicalMismatches(rows, alteredLookup)
	require.NotEmpty(t, mismatches, "a changed historical output must fail the fixture check")
	assert.Contains(t, strings.Join(mismatches, "\n"), "el/12 raw ")
}

type alteredFrozenProfile struct{ Profile }

func (alteredFrozenProfile) Canonical(string) string { return "changed-historical-output" }

// TestFrozenCanonicalFixtureCoversEveryRegisteredProfileVersion fails when a
// registered profile version has no frozen rows, including when a new version
// is added to the default registry without adding its rows to the fixture.
func TestFrozenCanonicalFixtureCoversEveryRegisteredProfileVersion(t *testing.T) {
	rows := loadFrozenCanonicalFixture(t)
	covered := make(map[profileKey]int)
	for _, row := range rows {
		covered[profileKey{normalizeLanguage(row.Language), row.Version}]++
	}
	for key, profile := range defaultRegistry.profiles {
		assert.NotZero(t, covered[key], "%s profile %s version %s has no frozen rows in %s",
			key.language, profile.Name(), key.version, frozenCanonicalFixturePath)
	}
}

// TestFrozenCanonicalFixtureCoversEveryClosedTableEntry requires every entry
// of a version-introduced closed table to have a frozen row at the version
// that introduced it and at the previous version that did not apply it.
func TestFrozenCanonicalFixtureCoversEveryClosedTableEntry(t *testing.T) {
	rows := loadFrozenCanonicalFixture(t)
	index := make(map[frozenCanonicalKey]string, len(rows))
	for _, row := range rows {
		key := frozenCanonicalKey{language: normalizeLanguage(row.Language), version: row.Version, raw: row.Raw}
		_, duplicate := index[key]
		assert.False(t, duplicate, "duplicate frozen row %+v", key)
		index[key] = row.Canonical
	}

	type missingRow struct{ language, version, raw, want, got string }
	var missing []missingRow
	check := func(language, version, raw, want string) {
		got, ok := index[frozenCanonicalKey{language: language, version: version, raw: raw}]
		if !ok || got != want {
			missing = append(missing, missingRow{language, version, raw, want, got})
		}
	}

	// German version 6 adds the reviewed pre-1996 equivalences; version 5
	// reproduces its recorded output without them, and every later registered
	// version inherits the version 6 rules. The shared equivalences table
	// applies in every registered German version.
	germanVersions := append([]string{}, germanHistoricalVersions...)
	germanVersions = append(germanVersions, GermanProfileVersion)
	for _, version := range germanVersions {
		for raw, modern := range germanPost1996PolicyData.Equivalences {
			check("de", version, raw, modern)
		}
		for raw, modern := range germanPost1996PolicyData.V6Equivalences {
			want := raw
			if germanVersionAtLeast(version, germanV6EquivalencesVersion) {
				want = modern
			}
			check("de", version, raw, want)
		}
	}

	// French version 11 introduces the spelling-variant table; version 10
	// keeps the recorded spelling.
	for variant, main := range frenchSpellingVariantsPolicyData.Equivalences {
		check("fr", "10", variant, variant)
		check("fr", "11", variant, main)
	}

	// Italian version 11 introduces the accent table and version 13 the
	// apostrophe-apocope table; each previous version keeps the input.
	for raw, corrected := range italianAccentCorrections {
		check("it", "10", raw, raw)
		check("it", "11", raw, corrected)
	}
	for raw, full := range italianApostropheApocopes {
		check("it", "12", raw, raw)
		check("it", "13", raw, full)
	}

	// Modern Greek version 13 introduces the doublet table; version 12 keeps
	// the recorded headword.
	for variant, main := range greekDoubletsPolicyData.Doublets {
		check("el", "12", variant, variant)
		check("el", "13", variant, main)
	}

	if len(missing) > 0 {
		const shown = 20
		lines := make([]string, 0, min(len(missing), shown))
		for _, row := range missing[:min(len(missing), shown)] {
			lines = append(lines, fmt.Sprintf("%s/%s raw %q: got %q, want %q", row.language, row.version, row.raw, row.got, row.want))
		}
		t.Fatalf("%d closed-table entries lack frozen rows:\n%s", len(missing), strings.Join(lines, "\n"))
	}
}

type frozenCanonicalKey struct{ language, version, raw string }
