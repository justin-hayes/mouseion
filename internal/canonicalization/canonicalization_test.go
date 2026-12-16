package canonicalization

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type testProfile struct{ version, suffix string }

func (p testProfile) Name() string                  { return "test-german" }
func (p testProfile) Version() string               { return p.version }
func (p testProfile) Language() string              { return "de" }
func (p testProfile) Canonical(lemma string) string { return Lemma(lemma) + p.suffix }

func TestLemma(t *testing.T) {
	assert.Equal(t, "haus", Lemma("  Haus "))
}

func TestNormalizeLanguageUsesCanonicalBaseForm(t *testing.T) {
	tests := map[string]string{"de_DE": "de", "de-de": "de", "de": "de", "  PT  ": "pt"}
	for raw, want := range tests {
		assert.Equal(t, want, NormalizeLanguage(raw), raw)
	}
}

func TestGermanPost1996Fixtures(t *testing.T) {
	tests := []struct{ name, raw, want string }{
		{"historical dass", "daß", "dass"},
		{"historical muss casing", "  MUẞ  ", "muss"},
		{"historical hass", "Haß", "hass"},
		{"historical esszimmer", "Eßzimmer", "esszimmer"},
		{"historical th", "Thür", "tür"},
		{"modern spelling", "Schluss", "schluss"},
		{"diacritic retained", "Grüßen", "grüßen"},
		{"modern sharp s retained", "Straße", "straße"},
		{"ambiguous form", "Maße", "maße"},
		{"regional form unchanged", "Bub", "bub"},
		{"attached closing quote", "Souveränität›", "souveränität"},
		{"leading slash", "/oder", "oder"},
		{"internal punctuation", "O'Neill-like", "o'neill-like"},
	}
	profile := GermanPost1996()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, profile.Canonical(tt.raw), tt.raw)
		})
	}
}

func TestGermanPost1996StripsEdgeSymbolsAndKeepsEdgeApostrophes(t *testing.T) {
	tests := []struct{ name, raw, want string }{
		{"leading currency symbol is stripped", "$Haus", "haus"},
		{"trailing currency symbol is stripped", "Haus€", "haus"},
		{"leading apostrophe is preserved", "'Haus", "'haus"},
		{"trailing apostrophe is preserved", "Haus’", "haus’"},
		{"a lemma that is only decoration is returned unchanged", "//", "//"},
	}
	profile := GermanPost1996()
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			assert.Equal(t, tt.want, profile.Canonical(tt.raw), tt.raw)
		})
	}
}

func TestGermanPost1996DoesNotCollapseDistinctLexemes(t *testing.T) {
	profile := GermanPost1996()
	for _, pair := range [][2]string{{"Maße", "Masse"}, {"Bus", "Buß"}, {"weisen", "weißen"}} {
		left, right := profile.Canonical(pair[0]), profile.Canonical(pair[1])
		assert.NotEqual(t, left, right, "distinct lemmas %q and %q", pair[0], pair[1])
	}
}

func TestRegistryActiveAndVersionedLookup(t *testing.T) {
	registry := NewRegistry()
	require.NoError(t, registry.Register(GermanPost1996(), true))
	got, err := registry.For("de-DE")
	require.NoError(t, err)
	assert.Equal(t, GermanProfileName, got.Name())
	assert.Equal(t, GermanProfileVersion, got.Version())
	assert.Equal(t, "de", got.Language())
	versioned, err := registry.Lookup("de_DE", GermanProfileVersion)
	require.NoError(t, err)
	assert.Equal(t, got, versioned)
}

func TestGermanProfileIdentity(t *testing.T) {
	profile, err := For("de")
	require.NoError(t, err)
	assert.Equal(t, GermanProfileName, profile.Name())
	assert.Equal(t, GermanProfileVersion, profile.Version())
	assert.Equal(t, germanLanguage, profile.Language())

	versioned, err := Lookup("de", GermanProfileVersion)
	require.NoError(t, err)
	assert.Equal(t, GermanProfileName, versioned.Name())
	assert.Equal(t, GermanProfileVersion, versioned.Version())
}

func TestRegisterModernGreekHistoricalVersionsPanicsOnDuplicate(t *testing.T) {
	t.Parallel()

	registry := NewRegistry()
	registerModernGreekHistoricalVersions(registry)

	assert.Panics(t, func() { registerModernGreekHistoricalVersions(registry) })
}

func TestNormalizePreservesRawLemmaAndRecordsProfile(t *testing.T) {
	got, err := Normalize("de", "  Daß  ")
	require.NoError(t, err)
	assert.Equal(t, "  Daß  ", got.RawLemma)
	assert.Equal(t, "dass", got.CanonicalLemma)
	assert.Equal(t, GermanProfileName, got.ProfileName)
	assert.Equal(t, GermanProfileVersion, got.ProfileVersion)
}

func TestGermanNormalizationLeavesFullLexemesUnchanged(t *testing.T) {
	for _, raw := range []string{"stehen", "aufstehen", "wiederherstellen"} {
		got, err := Normalize("de", raw)
		require.NoError(t, err)
		assert.Equal(t, raw, got.RawLemma)
		assert.Equal(t, raw, got.CanonicalLemma)
		assert.Equal(t, GermanProfileName, got.ProfileName)
		assert.Equal(t, GermanProfileVersion, got.ProfileVersion)
	}
}

func TestGermanV6SelectsFirstUsablePipeLemmaAndRetainsPriorVersions(t *testing.T) {
	got, err := Normalize("de", "  | geleiten | leiten ")
	require.NoError(t, err)
	assert.Equal(t, "  | geleiten | leiten ", got.RawLemma)
	assert.Equal(t, "geleiten", got.CanonicalLemma)
	assert.Equal(t, GermanProfileVersion, got.ProfileVersion)
	historical, err := Lookup("de", "2")
	require.NoError(t, err)
	assert.Equal(t, "geleiten|leiten", historical.Canonical("geleiten|leiten"))
	historical, err = Lookup("de", "3")
	require.NoError(t, err)
	assert.Equal(t, "geleiten", historical.Canonical("geleiten|leiten"))
	assert.Equal(t, "souveränität›", historical.Canonical("Souveränität›"))
	historical, err = Lookup("de", "4")
	require.NoError(t, err)
	assert.Equal(t, "souveränität", historical.Canonical("Souveränität›"))
	historical, err = Lookup("de", "5")
	require.NoError(t, err)
	assert.Equal(t, "haß", historical.Canonical("Haß"))
	assert.Equal(t, "hass", GermanPost1996().Canonical("Haß"))

	// Versions 6 through the active version share the v6 canonical rules, so a
	// historical analysis in any later producer version keeps the same
	// canonicalization rules in Go.
	for _, version := range germanHistoricalVersions {
		if version == "2" || version == "3" || version == "4" || version == "5" {
			continue
		}
		stamped, err := Lookup("de", version)
		require.NoError(t, err)
		assert.Equal(t, "geleiten", stamped.Canonical("  | geleiten | leiten "), "version %s", version)
		assert.Equal(t, "hass", stamped.Canonical("Haß"), "version %s", version)
	}
}

func TestModernGreekCanonicalizationPreservesAccentsAndFoldsSigma(t *testing.T) {
	profile := ModernGreek()
	tests := map[string]string{
		"uppercase":                   "ΟΔΟΣ",
		"final sigma":                 "οδός",
		"medial sigma":                "οδοσ",
		"unaccented remains distinct": "που",
	}
	// Keep the decomposed form visibly equivalent to the precomposed accented
	// form without making the table itself depend on source-file normalization.
	tests["decomposed tonos"] = "που\u0301"
	want := map[string]string{
		"uppercase":                   "οδοσ",
		"final sigma":                 "οδόσ",
		"medial sigma":                "οδοσ",
		"decomposed tonos":            "πού",
		"unaccented remains distinct": "που",
	}
	for name, raw := range tests {
		t.Run(name, func(t *testing.T) {
			got := profile.Canonical(raw)
			assert.Equal(t, want[name], got)
			assert.Equal(t, got, profile.Canonical(got), "canonicalization must be idempotent")
		})
	}
	assert.NotEqual(t, profile.Canonical("πού"), profile.Canonical("που"))
}

func TestSearchKeyIgnoresAccentsCaseAndFinalSigma(t *testing.T) {
	assert.Equal(t, SearchKey("ιλιασ"), SearchKey("Ἰλιάς"))
	assert.Equal(t, SearchKey("αναβασισ"), SearchKey("Ἀνάβασις"))
	assert.Equal(t, "homer", SearchKey("Hómēr"))
	assert.Equal(t, SearchKey("ΟΔΟΣ"), SearchKey("οδός"))
	assert.Equal(t, SearchKey("που"), SearchKey("πού"), "search folds accents that identity keeps distinct")
	assert.Equal(t, SearchKey("Ἰλιάς"), SearchKey(SearchKey("Ἰλιάς")), "search key must be idempotent")
}

func TestModernGreekNormalizationPreservesRawLemmaAndProfile(t *testing.T) {
	raw := "ΟΔΟΣ"
	got, err := Normalize("el", raw)
	require.NoError(t, err)
	assert.Equal(t, raw, got.RawLemma)
	assert.Equal(t, "οδοσ", got.CanonicalLemma)
	assert.Equal(t, ModernGreekProfileName, got.ProfileName)
	assert.Equal(t, ModernGreekProfileVersion, got.ProfileVersion)
}

func TestUnknownLanguageUsesUnicodeCasefoldFallback(t *testing.T) {
	got, err := Normalize("es", "CITTÀ")
	require.NoError(t, err)
	assert.Equal(t, "città", got.CanonicalLemma)
	assert.Equal(t, UnicodeCasefoldProfile, got.ProfileName)
	assert.Equal(t, UnicodeCasefoldVersion, got.ProfileVersion)
}

func TestActivatingNewVersionDoesNotMutatePriorResult(t *testing.T) {
	registry := NewRegistry()
	v1 := testProfile{version: "1", suffix: "-v1"}
	v2 := testProfile{version: "2", suffix: "-v2"}
	require.NoError(t, registry.Register(v1, true))
	persisted := NormalizeWith(v1, "Haus")
	require.NoError(t, registry.Register(v2, true))
	active, err := registry.For("de")
	require.NoError(t, err)
	newItem := NormalizeWith(active, "Haus")
	assert.Equal(t, "haus-v1", persisted.CanonicalLemma)
	assert.Equal(t, "1", persisted.ProfileVersion)
	assert.Equal(t, "haus-v2", newItem.CanonicalLemma)
	assert.Equal(t, "2", newItem.ProfileVersion)
}

func TestRegistryErrors(t *testing.T) {
	registry := NewRegistry()
	_, err := registry.For("it")
	require.NoError(t, err)
	t.Run("unknown profile version is not found", func(t *testing.T) {
		_, err := registry.Lookup("de", "99")
		require.ErrorIs(t, err, ErrProfileNotFound)
	})
	require.NoError(t, registry.Register(GermanPost1996(), true))
	assert.ErrorIs(t, registry.Register(GermanPost1996(), false), ErrDuplicateProfile)
}

func TestWithoutCombiningMarks(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name   string
		value  string
		marks  []rune
		wanted string
	}{
		{"an acute is removed and the word recomposed", "γράφω", []rune{'\u0301'}, "γραφω"},
		{"a cedilla is removed", "garçon", []rune{'\u0327'}, "garcon"},
		{"an umlaut not listed is kept", "schön", []rune{'\u0301'}, "schön"},
		{"no marks still recomposes the text", "e\u0301", nil, "é"},
		{"another mark beside a removed one is kept", "ä\u0301", []rune{'\u0301'}, "ä"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, test.wanted, WithoutCombiningMarks(test.value, test.marks))
		})
	}
}
