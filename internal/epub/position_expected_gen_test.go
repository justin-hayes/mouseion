package epub

import (
	"encoding/json"
	"os"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

type expectedOffset struct {
	Name     string `json:"name"`
	XPointer string `json:"xpointer"`
	Unit     string `json:"unit"`
	Offset   int    `json:"offset"`
}

const expectedOffsetsFile = "testfixtures/koreader-probe.expected-offsets.json"

// The expected offsets are the code-point positions of the captured words in
// the fixture's unit text, found by searching the text for the words the device
// matched (so independent of the locator), and checked by hand for the cases in
// TestLocatePositionHandCheckedOffsets. Only words that occur once in their unit
// are listed; a hit across a line break or soft hyphen is left to the
// character-by-character test. Set REGENERATE_EXPECTED_OFFSETS=1 to rewrite.
func TestLocatePositionAgainstExpectedOffsets(t *testing.T) {
	units, data := probeUnits(t)
	capture := loadKoreaderCapture(t)
	if os.Getenv("REGENERATE_EXPECTED_OFFSETS") != "" {
		var out []expectedOffset
		add := func(name string, hit captureHit) {
			unit, ok := units[docFragmentOf(t, hit.Pos0)]
			if !ok || strings.Count(unit.Text, hit.MatchedText) != 1 {
				return
			}
			start := runeIndex(unit.Text, hit.MatchedText)
			length := len([]rune(hit.MatchedText))
			out = append(out,
				expectedOffset{name + " pos0", hit.Pos0, unit.ID, start},
				expectedOffset{name + " pos1", hit.Pos1, unit.ID, start + length})
		}
		for name, hits := range capture.Markers {
			add(name, hits[0])
		}
		for name, phrase := range capture.Phrases {
			add(name, phrase.Hits[0])
		}
		payload, err := json.MarshalIndent(out, "", "  ")
		require.NoError(t, err)
		require.NoError(t, os.WriteFile(expectedOffsetsFile, append(payload, '\n'), 0o600))
	}
	raw, err := os.ReadFile(expectedOffsetsFile)
	require.NoError(t, err)
	var expected []expectedOffset
	require.NoError(t, json.Unmarshal(raw, &expected))
	require.Greater(t, len(expected), 30)
	for _, want := range expected {
		unit := units[docFragmentOf(t, want.XPointer)]
		require.Equal(t, want.Unit, unit.ID)
		location := locateProbe(t, data, unit, want.XPointer)
		require.Equal(t, want.Offset, location.Offset, want.Name)
	}
}
