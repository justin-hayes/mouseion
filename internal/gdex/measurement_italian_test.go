// Measurement harness for #3887: how the Italian GDEX overlay — the pro-drop
// subject rule and the Italian deictic openers — changes acceptance and the
// Representative sentence choice against the generic rubric.
//
// The test skips unless GDEX_MEASUREMENT_ANALYSIS names a normalized-corpus
// proto JSON produced by the real NLP producer. The committed report under
// doc/evidence/ records the samples, the producer command and the result.
package gdex_test

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"

	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/gdex"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

type italianCandidate struct {
	lemma          string
	target         string
	sentence       analyzer.Sentence
	genericQuality sentencequality.SentenceQuality
	overlayQuality sentencequality.SentenceQuality
}

func TestMeasureItalianOverlay(t *testing.T) {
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
	require.Equal(t, "it", result.Language, "the measurement needs an Italian analysis")

	report, err := measureItalianOverlay(result)
	require.NoError(t, err)
	t.Log("\n" + report)
}

func hasReason(quality sentencequality.SentenceQuality, reason string) bool {
	return slices.Contains(quality.Reasons, reason)
}

func measureItalianOverlay(result analyzer.Result) (string, error) {
	candidates, sentences, tokens, lemmas := italianCandidates(result)

	germanRejected, italianRejected := 0, 0
	for _, sentence := range result.Sentences {
		if !gdex.ScoreSentenceQuality(sentence, nil).Accepted {
			germanRejected++
		}
		if !gdex.ScoreItalianSentenceQuality(sentence, nil).Accepted {
			italianRejected++
		}
	}

	genericAccepted, overlayAccepted, deicticCandidates := 0, 0, 0
	for _, candidate := range candidates {
		if candidate.genericQuality.Accepted {
			genericAccepted++
		}
		if candidate.overlayQuality.Accepted {
			overlayAccepted++
		}
		if hasReason(candidate.overlayQuality, "deictic context") {
			deicticCandidates++
		}
	}

	choices := italianChoices(candidates)
	var acceptedBoth, changed, dropped, deicticDriven int
	var changedRows, droppedRows strings.Builder
	for _, choice := range choices {
		switch {
		case choice.genericOK == choice.overlayOK:
			if choice.genericOK {
				acceptedBoth++
			}
			if choice.genericOK && choice.generic.sentence.Location.StartOffset != choice.overlay.sentence.Location.StartOffset {
				changed++
				if hasReason(choice.generic.overlayQuality, "deictic context") && !hasReason(choice.overlay.overlayQuality, "deictic context") {
					deicticDriven++
				}
				fmt.Fprintf(&changedRows, "| %s | %d / %s | %.3f / %s |\n",
					choice.lemma,
					choice.generic.genericQuality.Score, quote(choice.generic.sentence.Text),
					choice.overlay.overlayQuality.GDEXScore, quote(choice.overlay.sentence.Text))
			}
		case choice.genericOK && !choice.overlayOK:
			dropped++
			fmt.Fprintf(&droppedRows, "| %s | %d / %s | %s |\n",
				choice.lemma, choice.generic.genericQuality.Score, quote(choice.generic.sentence.Text),
				strings.Join(choice.generic.overlayQuality.Reasons, ", "))
		default:
			return "", fmt.Errorf("lemma %q gained an accepted sentence under the overlay", choice.lemma)
		}
	}

	var b strings.Builder
	b.WriteString("| Measure | Value |\n| --- | ---: |\n")
	fmt.Fprintf(&b, "| Sentences | %d |\n| Tokens | %d |\n", sentences, tokens)
	fmt.Fprintf(&b, "| Sentences rejected by the German knock-out | %d |\n", germanRejected)
	fmt.Fprintf(&b, "| Sentences rejected by the Italian knock-out | %d |\n", italianRejected)
	fmt.Fprintf(&b, "| Eligible target lemmas | %d |\n", lemmas)
	fmt.Fprintf(&b, "| Candidate occurrences | %d |\n", len(candidates))
	fmt.Fprintf(&b, "| Candidates accepted by the generic rubric | %d |\n", genericAccepted)
	fmt.Fprintf(&b, "| Candidates accepted by the overlay | %d |\n", overlayAccepted)
	fmt.Fprintf(&b, "| Candidate sentences the overlay marks deictic | %d |\n", deicticCandidates)
	fmt.Fprintf(&b, "| Lemmas with an accepted Representative under both rubrics | %d |\n", acceptedBoth)
	fmt.Fprintf(&b, "| Lemmas whose Representative was dropped by the overlay | %d |\n", dropped)
	fmt.Fprintf(&b, "| Lemmas whose Representative sentence changed | %d |\n", changed)
	fmt.Fprintf(&b, "| Changed choices that drop a deictic generic sentence | %d |\n", deicticDriven)

	b.WriteString("\n## Lemmas whose Representative sentence changed\n\n")
	if changed == 0 {
		b.WriteString("No lemma's Representative sentence changed on this sample.\n")
	} else {
		b.WriteString("| Lemma | Generic: score / sentence | Overlay: GDEX / sentence |\n")
		b.WriteString("| --- | --- | --- |\n")
		b.WriteString(changedRows.String())
	}

	b.WriteString("\n## Lemmas whose Representative was dropped\n\n")
	if dropped == 0 {
		b.WriteString("No lemma lost its Representative sentence on this sample.\n")
	} else {
		b.WriteString("| Lemma | Generic: score / sentence | Overlay reasons |\n")
		b.WriteString("| --- | --- | --- |\n")
		b.WriteString(droppedRows.String())
	}
	return b.String(), nil
}

// italianCandidates scores every eligible occurrence against the generic rubric
// and the production overlay. It mirrors selection: an occurrence counts only
// when its lemma is eligible and no person entity holds the target.
func italianCandidates(result analyzer.Result) (candidates []italianCandidate, sentences, tokens, lemmas int) {
	knownLemmas := make(map[string]bool)
	for _, sentence := range result.Sentences {
		sentences++
		tokens += len(sentence.Tokens)
		seen := make(map[string]bool)
		for ordinal, token := range sentence.Tokens {
			lemma := strings.TrimSpace(token.CanonicalLemma)
			if lemma == "" || !containsLetter(lemma) || !domain.OccurrenceEligible(result.Language, lemma, token.UPOS, token.Dependency) {
				continue
			}
			if inPersonEntity(sentence, ordinal) {
				continue
			}
			key := fmt.Sprintf("%d/%s", sentence.Location.StartOffset, token.Surface)
			if seen[key] {
				continue
			}
			seen[key] = true
			knownLemmas[lemma] = true
			candidates = append(candidates, italianCandidate{
				lemma:          lemma,
				target:         token.Surface,
				sentence:       sentence,
				genericQuality: sentencequality.ScoreGenericSentenceQuality(result.Language, token.Surface, 0, sentence),
				overlayQuality: sentencequality.ScoreSentenceQuality(result.Language, token.Surface, 0, sentence),
			})
		}
	}
	return candidates, sentences, tokens, len(knownLemmas)
}

func inPersonEntity(sentence analyzer.Sentence, ordinal int) bool {
	for _, entity := range sentence.Entities {
		if entity.Type == analyzer.NamedEntityPerson && ordinal >= int(entity.FirstWord) && ordinal <= int(entity.LastWord) {
			return true
		}
	}
	return false
}

type italianChoice struct {
	lemma     string
	generic   italianCandidate
	overlay   italianCandidate
	genericOK bool
	overlayOK bool
}

// italianChoices returns each lemma's Representative under both rubrics: the
// generic score then source order, and the production overlay's GDEX score,
// gate score then source order.
func italianChoices(candidates []italianCandidate) []italianChoice {
	byLemma := make(map[string][]italianCandidate)
	for _, candidate := range candidates {
		byLemma[candidate.lemma] = append(byLemma[candidate.lemma], candidate)
	}
	lemmas := make([]string, 0, len(byLemma))
	for lemma := range byLemma {
		lemmas = append(lemmas, lemma)
	}
	sort.Strings(lemmas)

	choices := make([]italianChoice, 0, len(lemmas))
	for _, lemma := range lemmas {
		generic, genericOK := bestItalian(byLemma[lemma], false)
		overlay, overlayOK := bestItalian(byLemma[lemma], true)
		choices = append(choices, italianChoice{
			lemma: lemma, generic: generic, overlay: overlay,
			genericOK: genericOK, overlayOK: overlayOK,
		})
	}
	return choices
}

func bestItalian(candidates []italianCandidate, overlay bool) (italianCandidate, bool) {
	return bestAccepted(candidates,
		func(candidate italianCandidate) sentencequality.SentenceQuality {
			return italianQualityOf(candidate, overlay)
		},
		func(candidate italianCandidate) uint64 { return candidate.sentence.Location.StartOffset },
		func(candidate italianCandidate) string { return candidate.sentence.Text },
	)
}

func italianQualityOf(candidate italianCandidate, overlay bool) sentencequality.SentenceQuality {
	if overlay {
		return candidate.overlayQuality
	}
	return candidate.genericQuality
}
