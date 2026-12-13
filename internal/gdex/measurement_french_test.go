// Measurement harness for #3913: how the French GDEX overlay — the wider
// subject relations (nsubj:*, csubj:*, expl:subj) and the French deictic
// openers — changes acceptance and the Representative sentence choice against
// the generic rubric.
//
// The test skips unless GDEX_MEASUREMENT_ANALYSIS names a normalized-corpus
// proto JSON produced by the real NLP producer. The committed report under
// doc/evidence/ records the samples, the producer command and the result.
package gdex_test

import (
	"fmt"
	"os"
	"strings"
	"testing"

	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/gdex"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

func TestMeasureFrenchOverlay(t *testing.T) {
	analysisPath := os.Getenv("GDEX_MEASUREMENT_ANALYSIS")
	if analysisPath == "" {
		t.Skip("set GDEX_MEASUREMENT_ANALYSIS to a normalized-corpus proto JSON to measure")
	}
	payload, err := os.ReadFile(analysisPath) //nolint:gosec // GDEX_MEASUREMENT_ANALYSIS is the developer's own local input.
	require.NoError(t, err, "read analysis")
	corpus := new(mouseionv1.NormalizedCorpus)
	require.NoError(t, protojson.Unmarshal(payload, corpus), "decode analysis")
	result, err := analyzer.FromProto(corpus)
	require.NoError(t, err, "convert analysis")
	require.Equal(t, "fr", result.Language, "the measurement needs a French analysis")

	report, err := measureFrenchOverlay(result)
	require.NoError(t, err)
	t.Log("\n" + report)
}

func measureFrenchOverlay(result analyzer.Result) (string, error) {
	candidates, sentences, tokens, lemmas := overlayCandidates(result)

	germanRejected, frenchRejected := 0, 0
	var rescued strings.Builder
	for _, sentence := range result.Sentences {
		germanAccepts := gdex.ScoreSentenceQuality(sentence, nil).Accepted
		frenchAccepts := gdex.ScoreFrenchSentenceQuality(sentence, nil).Accepted
		if !germanAccepts {
			germanRejected++
			if frenchAccepts {
				fmt.Fprintf(&rescued, "| %s |\n", quote(sentence.Text))
			}
		}
		if !frenchAccepts {
			frenchRejected++
		}
	}

	tally, err := tallyOverlay(candidates)
	if err != nil {
		return "", err
	}

	var b strings.Builder
	b.WriteString("| Measure | Value |\n| --- | ---: |\n")
	fmt.Fprintf(&b, "| Sentences | %d |\n| Tokens | %d |\n", sentences, tokens)
	fmt.Fprintf(&b, "| Sentences rejected by the German knock-out | %d |\n", germanRejected)
	fmt.Fprintf(&b, "| Sentences rejected by the French knock-out | %d |\n", frenchRejected)
	fmt.Fprintf(&b, "| Eligible target lemmas | %d |\n", lemmas)
	fmt.Fprintf(&b, "| Candidate occurrences | %d |\n", len(candidates))
	fmt.Fprintf(&b, "| Candidates accepted by the generic rubric | %d |\n", tally.genericAccepted)
	fmt.Fprintf(&b, "| Candidates accepted by the overlay | %d |\n", tally.overlayAccepted)
	fmt.Fprintf(&b, "| Candidate sentences the overlay marks deictic | %d |\n", tally.deicticCandidates)
	fmt.Fprintf(&b, "| Lemmas with an accepted Representative under both rubrics | %d |\n", tally.acceptedBoth)
	fmt.Fprintf(&b, "| Lemmas whose Representative was dropped by the overlay | %d |\n", tally.dropped)
	fmt.Fprintf(&b, "| Lemmas whose Representative sentence changed | %d |\n", tally.changed)
	fmt.Fprintf(&b, "| Changed choices that drop a deictic generic sentence | %d |\n", tally.deicticDriven)

	b.WriteString("\n## Sentences the German knock-out rejects and the French overlay accepts\n\n")
	if rescued.Len() == 0 {
		b.WriteString("No sentence the German knock-out rejects is accepted by the French overlay.\n")
	} else {
		b.WriteString("| Sentence |\n| --- |\n")
		b.WriteString(rescued.String())
	}

	b.WriteString("\n## Lemmas whose Representative sentence changed\n\n")
	if tally.changed == 0 {
		b.WriteString("No lemma's Representative sentence changed on this sample.\n")
	} else {
		b.WriteString("| Lemma | Generic: score / sentence | Overlay: GDEX / sentence |\n")
		b.WriteString("| --- | --- | --- |\n")
		b.WriteString(tally.changedRows.String())
	}

	b.WriteString("\n## Lemmas whose Representative was dropped\n\n")
	if tally.dropped == 0 {
		b.WriteString("No lemma lost its Representative sentence on this sample.\n")
	} else {
		b.WriteString("| Lemma | Generic: score / sentence | Overlay reasons |\n")
		b.WriteString("| --- | --- | --- |\n")
		b.WriteString(tally.droppedRows.String())
	}
	return b.String(), nil
}
