package epub

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

const koreaderProbeCaptureDirectory = "testfixtures/koreader-probe.capture/v2026.07.2"

// koreaderProbeSpine is the package spine order (titel, kapitel-eins,
// anmerkungen, kapitel-zwei); DocFragment[n] is the n-th entry, 1-based, and
// the non-linear item counts.
var koreaderProbeSpine = []string{"titel", "kapitel-eins", "anmerkungen", "kapitel-zwei"}

type koreaderCapture struct {
	Preflight struct {
		KOReaderVersion string `json:"koreader_version"`
	} `json:"preflight"`
	Characters []struct {
		XPointer string  `json:"xpointer"`
		Char     *string `json:"char"`
	} `json:"characters"`
	Stop struct {
		LastXPointer string `json:"last_xpointer"`
	} `json:"stop"`
	Markers map[string][]captureHit `json:"markers"`
	Phrases map[string]struct {
		Pattern string       `json:"pattern"`
		Hits    []captureHit `json:"hits"`
	} `json:"phrases"`
}

type captureHit struct {
	Pos0        string `json:"pos0"`
	Pos1        string `json:"pos1"`
	MatchedText string `json:"matched_text"`
}

var (
	docFragmentPattern = regexp.MustCompile(`^/body/DocFragment\[(\d+)\]/`)
	probeMarkerPattern = regexp.MustCompile(`\[P\d+\]`)
)

func ptrValue(value *string) string {
	if value == nil {
		return ""
	}
	return *value
}

func docFragmentOf(t *testing.T, xpointer string) int {
	t.Helper()
	match := docFragmentPattern.FindStringSubmatch(xpointer)
	require.NotNil(t, match, "xpointer %q has no DocFragment", xpointer)
	n, err := strconv.Atoi(match[1])
	require.NoError(t, err)
	return n
}

func loadKoreaderCapture(t *testing.T) koreaderCapture {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(koreaderProbeCaptureDirectory, "capture.json"))
	require.NoError(t, err)
	var capture koreaderCapture
	require.NoError(t, json.Unmarshal(data, &capture))
	return capture
}

// The committed capture is raw device output. This binds it to the fixture:
// every spine document's markers appear in that DocFragment's characters, and
// every search hit lies in the DocFragment the fixture says holds it. It does
// not assert any locator or offset; those belong to the locator ticket.
func TestKoreaderProbeCaptureMatchesFixture(t *testing.T) {
	capture := loadKoreaderCapture(t)
	assert.Equal(t, filepath.Base(koreaderProbeCaptureDirectory), capture.Preflight.KOReaderVersion, "directory name carries the KOReader version")
	require.NotEmpty(t, capture.Characters)

	fragmentText := map[int]string{}
	for _, character := range capture.Characters {
		fragment := docFragmentOf(t, character.XPointer)
		fragmentText[fragment] += ptrValue(character.Char)
	}
	assert.Len(t, fragmentText, len(koreaderProbeSpine), "one DocFragment per spine item, including the non-linear one")

	markerFragment := map[string]int{}
	for index, name := range koreaderProbeSpine {
		fragment := index + 1
		source, err := os.ReadFile(filepath.Join("testfixtures", "koreader-probe", "OPS", "Text", name+".xhtml")) //nolint:gosec // path is built from the committed spine names
		require.NoError(t, err)
		markers := probeMarkerPattern.FindAllString(string(source), -1)
		require.NotEmpty(t, markers, "%s must carry capture markers", name)
		require.Contains(t, fragmentText, fragment, "DocFragment[%d] (%s) missing from the capture", fragment, name)
		for _, marker := range markers {
			assert.Contains(t, fragmentText[fragment], marker, "DocFragment[%d] (%s)", fragment, name)
			markerFragment[marker] = fragment
		}
	}

	require.Len(t, capture.Markers, len(markerFragment), "one search per marker")
	for marker, hits := range capture.Markers {
		require.Len(t, hits, 1, "marker %s must be found once", marker)
		assert.Equal(t, marker, hits[0].MatchedText)
		assert.Equal(t, markerFragment[marker], docFragmentOf(t, hits[0].Pos0), "marker %s start", marker)
		assert.Equal(t, markerFragment[marker], docFragmentOf(t, hits[0].Pos1), "marker %s end", marker)
	}

	for name, phrase := range capture.Phrases {
		require.NotEmpty(t, phrase.Hits, "phrase %s must be found", name)
		for _, hit := range phrase.Hits {
			assert.Equal(t, phrase.Pattern, hit.MatchedText, "phrase %s", name)
			assert.Equal(t, docFragmentOf(t, hit.Pos0), docFragmentOf(t, hit.Pos1), "phrase %s stays in one DocFragment", name)
		}
	}

	sidecar, err := os.ReadFile(filepath.Join(koreaderProbeCaptureDirectory, "metadata.epub.lua")) //nolint:gosec // committed capture
	require.NoError(t, err)
	assert.Contains(t, string(sidecar), `["identifiers"] = "urn:mouseion:koreader-probe"`, "sidecar belongs to the probe book")
	assert.Contains(t, string(sidecar), `["last_xpointer"] = "`+capture.Stop.LastXPointer+`"`, "sidecar holds the stop's last_xpointer")
}
