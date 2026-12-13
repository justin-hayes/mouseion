// Measurement harness for #3946: how the Modern Greek GDEX overlay — the shared
// pro-drop subject rule and the clitic-aware deictic factors — changes
// acceptance and the Representative sentence choice against the generic rubric.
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

type greekCandidate struct {
	lemma          string
	target         string
	ordinal        int
	sentence       analyzer.Sentence
	genericQuality sentencequality.SentenceQuality
	overlayQuality sentencequality.SentenceQuality
}

func TestMeasureGreekOverlay(t *testing.T) {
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
	require.Equal(t, "el", result.Language, "the measurement needs a Greek analysis")

	report, err := measureGreekOverlay(result)
	require.NoError(t, err)
	t.Log("\n" + report)
}

func measureGreekOverlay(result analyzer.Result) (string, error) {
	candidates, sentences, tokens, lemmas := greekCandidates(result)

	var germanRejected, greekRejected, germanDeictic, greekDeictic, pronounDriven int
	for _, sentence := range result.Sentences {
		german := gdex.ScoreSentenceQuality(sentence, nil)
		greek := gdex.ScoreGreekSentenceQuality(sentence, nil)
		if !german.Accepted {
			germanRejected++
		}
		if !greek.Accepted {
			greekRejected++
			continue
		}
		germanMarks := slices.Contains(german.Reasons, "deictic context")
		greekMarks := slices.Contains(greek.Reasons, "deictic context")
		if germanMarks {
			germanDeictic++
			if !greekMarks && hasPersonalPronoun(sentence) {
				pronounDriven++
			}
		}
		if greekMarks {
			greekDeictic++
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
		if hasDeicticReason(candidate.overlayQuality) {
			deicticCandidates++
		}
	}

	choices := greekChoices(candidates)
	var acceptedBoth, changed, dropped, deicticDriven int
	var mainClauseGained, mainClauseLost, optimalLengthGained, optimalLengthLost int
	var changedRows, droppedRows strings.Builder
	for _, choice := range choices {
		switch {
		case choice.genericOK == choice.overlayOK:
			if choice.genericOK {
				acceptedBoth++
			}
			if choice.genericOK && choice.generic.sentence.Location.StartOffset != choice.overlay.sentence.Location.StartOffset {
				changed++
				if hasDeicticReason(choice.generic.overlayQuality) && !hasDeicticReason(choice.overlay.overlayQuality) {
					deicticDriven++
				}
				genericSubordinate := inSubordinateClause(choice.generic.sentence.Tokens, choice.generic.ordinal)
				overlaySubordinate := inSubordinateClause(choice.overlay.sentence.Tokens, choice.overlay.ordinal)
				switch {
				case genericSubordinate && !overlaySubordinate:
					mainClauseGained++
				case !genericSubordinate && overlaySubordinate:
					mainClauseLost++
				}
				genericOptimal := isOptimalLength(len(choice.generic.sentence.Tokens))
				overlayOptimal := isOptimalLength(len(choice.overlay.sentence.Tokens))
				switch {
				case !genericOptimal && overlayOptimal:
					optimalLengthGained++
				case genericOptimal && !overlayOptimal:
					optimalLengthLost++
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
	fmt.Fprintf(&b, "| Sentences rejected by the Greek knock-out | %d |\n", greekRejected)
	fmt.Fprintf(&b, "| Sentences the German deixis marks deictic | %d |\n", germanDeictic)
	fmt.Fprintf(&b, "| Sentences the Greek deixis marks deictic | %d |\n", greekDeictic)
	fmt.Fprintf(&b, "| Sentences the German deixis marks through a pronoun that the Greek deixis leaves alone | %d |\n", pronounDriven)
	fmt.Fprintf(&b, "| Eligible target lemmas | %d |\n", lemmas)
	fmt.Fprintf(&b, "| Candidate occurrences | %d |\n", len(candidates))
	fmt.Fprintf(&b, "| Candidates accepted by the generic rubric | %d |\n", genericAccepted)
	fmt.Fprintf(&b, "| Candidates accepted by the overlay | %d |\n", overlayAccepted)
	fmt.Fprintf(&b, "| Candidate sentences the overlay marks deictic | %d |\n", deicticCandidates)
	fmt.Fprintf(&b, "| Lemmas with an accepted Representative under both rubrics | %d |\n", acceptedBoth)
	fmt.Fprintf(&b, "| Lemmas whose Representative was dropped by the overlay | %d |\n", dropped)
	fmt.Fprintf(&b, "| Lemmas whose Representative sentence changed | %d |\n", changed)
	fmt.Fprintf(&b, "| Changed choices whose target moved from a subordinate clause to a main clause | %d |\n", mainClauseGained)
	fmt.Fprintf(&b, "| Changed choices whose target moved from a main clause to a subordinate clause | %d |\n", mainClauseLost)
	fmt.Fprintf(&b, "| Changed choices whose sentence moved into the optimal length window | %d |\n", optimalLengthGained)
	fmt.Fprintf(&b, "| Changed choices whose sentence moved out of the optimal length window | %d |\n", optimalLengthLost)
	fmt.Fprintf(&b, "| Changed choices that replace a deictic generic sentence | %d |\n", deicticDriven)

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

// hasPersonalPronoun reports whether a sentence writes a personal pronoun. It is
// the coarse control for the weak clitics the German deixis counts and the
// Greek deixis deliberately does not.
func hasPersonalPronoun(sentence analyzer.Sentence) bool {
	for _, token := range sentence.Tokens {
		if strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PRON") &&
			strings.EqualFold(strings.TrimSpace(token.Morphology["PronType"]), "Prs") {
			return true
		}
	}
	return false
}

// greekSubordinateDependencies mirrors the GDEX subordinate set. The
// measurement reads it only to report whether a target sits in a clause that
// makes a poorer vocabulary example than a main-clause occurrence.
var greekSubordinateDependencies = map[string]struct{}{
	"acl": {}, "advcl": {}, "ccomp": {}, "csubj": {},
}

// inSubordinateClause reports whether the target attaches below a subordinate
// dependency.
func inSubordinateClause(tokens []analyzer.Token, index int) bool {
	seen := make(map[int]bool)
	for index >= 0 && index < len(tokens) && !seen[index] {
		seen[index] = true
		if _, ok := greekSubordinateDependencies[strings.ToLower(strings.TrimSpace(tokens[index].Dependency))]; ok {
			return true
		}
		head := int(tokens[index].Head)
		if head == index || head < 0 || head >= len(tokens) {
			break
		}
		index = head
	}
	return false
}

// isOptimalLength reports whether the sentence sits in the GDEX optimal length
// window, the gradual factor most changes follow.
func isOptimalLength(length int) bool {
	return length >= 10 && length <= 20
}

// greekCandidates scores every eligible occurrence against the generic rubric
// and the production overlay. It mirrors selection: an occurrence counts only
// when its lemma is eligible and no person entity holds the target.
func greekCandidates(result analyzer.Result) (candidates []greekCandidate, sentences, tokens, lemmas int) {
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
			candidates = append(candidates, greekCandidate{
				lemma:          lemma,
				target:         token.Surface,
				ordinal:        ordinal,
				sentence:       sentence,
				genericQuality: sentencequality.ScoreGenericSentenceQuality(result.Language, token.Surface, 0, sentence),
				overlayQuality: sentencequality.ScoreSentenceQuality(result.Language, token.Surface, 0, sentence),
			})
		}
	}
	return candidates, sentences, tokens, len(knownLemmas)
}

type greekChoice struct {
	lemma     string
	generic   greekCandidate
	overlay   greekCandidate
	genericOK bool
	overlayOK bool
}

// greekChoices returns each lemma's Representative under both rubrics: the
// generic score then source order, and the production overlay's GDEX score,
// gate score then source order.
func greekChoices(candidates []greekCandidate) []greekChoice {
	byLemma := make(map[string][]greekCandidate)
	for _, candidate := range candidates {
		byLemma[candidate.lemma] = append(byLemma[candidate.lemma], candidate)
	}
	lemmas := make([]string, 0, len(byLemma))
	for lemma := range byLemma {
		lemmas = append(lemmas, lemma)
	}
	sort.Strings(lemmas)

	choices := make([]greekChoice, 0, len(lemmas))
	for _, lemma := range lemmas {
		generic, genericOK := bestGreek(byLemma[lemma], false)
		overlay, overlayOK := bestGreek(byLemma[lemma], true)
		choices = append(choices, greekChoice{
			lemma: lemma, generic: generic, overlay: overlay,
			genericOK: genericOK, overlayOK: overlayOK,
		})
	}
	return choices
}

func bestGreek(candidates []greekCandidate, overlay bool) (greekCandidate, bool) {
	return bestAccepted(candidates,
		func(candidate greekCandidate) sentencequality.SentenceQuality {
			return greekQualityOf(candidate, overlay)
		},
		func(candidate greekCandidate) uint64 { return candidate.sentence.Location.StartOffset },
		func(candidate greekCandidate) string { return candidate.sentence.Text },
	)
}

func greekQualityOf(candidate greekCandidate, overlay bool) sentencequality.SentenceQuality {
	if overlay {
		return candidate.overlayQuality
	}
	return candidate.genericQuality
}
