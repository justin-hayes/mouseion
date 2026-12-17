package canonicalization

import (
	"encoding/json"
	"os"
	"sort"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// producerProfileManifestPath is kept current with the producer by
// nlp/tests/test_normalization_profiles.py.
const producerProfileManifestPath = "../../nlp/testdata/normalization_profiles.json"

type producerProfileStamp struct {
	Profile string `json:"profile"`
	Version string `json:"version"`
}

// TestEveryStampedNormalizationProfileResolves fails when a language's
// producer-stamped profile is missing from the Go registry. A producer bump
// updates the manifest through its test, so forgetting Go fails here.
func TestEveryStampedNormalizationProfileResolves(t *testing.T) {
	data, err := os.ReadFile(producerProfileManifestPath)
	require.NoError(t, err)
	var stamps map[string]producerProfileStamp
	require.NoError(t, json.Unmarshal(data, &stamps))
	require.NotEmpty(t, stamps)

	languages := make([]string, 0, len(stamps))
	for language := range stamps {
		languages = append(languages, language)
	}
	sort.Strings(languages)
	for _, language := range languages {
		stamp := stamps[language]
		t.Run(language, func(t *testing.T) {
			profile, err := Lookup(language, stamp.Version)
			require.NoError(t, err, "register %s %s/%s in the Go registry", language, stamp.Profile, stamp.Version)
			assert.Equal(t, stamp.Profile, profile.Name())
			assert.Equal(t, stamp.Version, profile.Version())

			active, err := For(language)
			require.NoError(t, err)
			assert.Equal(t, stamp.Profile, active.Name())
			assert.Equal(t, stamp.Version, active.Version())
		})
	}
}
