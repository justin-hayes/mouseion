// Measurement harness for #3061: how counting Named-entity spans plus the PROPN
// words outside them instead of every PROPN word changes German GDEX sentence
// quality and the Representative sentence choice (ADR 0148 decision 6).
//
// The test skips unless GDEX_MEASUREMENT_ANALYSIS names a normalized-corpus
// proto JSON produced by the real NLP producer. The committed report under
// doc/evidence/ records the sample, the producer command and the result.
package gdex_test

import (
	"fmt"
	"os"
	"slices"
	"sort"
	"strings"
	"testing"
	"unicode"

	mouseionv1 "github.com/justin-hayes/mouseion/gen/go/mouseion/v1"
	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
	"github.com/stretchr/testify/require"
	"google.golang.org/protobuf/encoding/protojson"
)

// measurementTargets are the fixed canonical lemmas measured. The list covers
// recurring people and ordinary words that occur near and inside predicted
// entities.
var measurementTargets = []string{
	"friedrich", "margret", "johannes", "simon",
	"haus", "hand", "kind", "mutter", "geld", "zeit", "kopf", "junge",
	"wald", "nacht", "mond", "auge",
}

type measurementCandidate struct {
	target   string
	sentence analyzer.Sentence
	before   sentencequality.SentenceQuality
	after    sentencequality.SentenceQuality
}

func TestMeasureNamedEntityDensity(t *testing.T) {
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

	report, err := measureEntityDensity(result)
	require.NoError(t, err)
	t.Log("\n" + report)
}

func measureEntityDensity(result analyzer.Result) (string, error) {
	sentences, tokens, entities, multiwordEntities := corpusCounts(result)

	var candidates, changedCandidateCount, changedChoices int
	var changedRows []measurementCandidate
	choiceRows := make([]string, 0, len(measurementTargets))
	for _, target := range measurementTargets {
		measured := scoreTarget(result, target)
		changed := changedCandidates(measured)
		choiceRow, choiceChanged, err := chooseRepresentative(target, measured, len(changed))
		if err != nil {
			return "", err
		}
		candidates += len(measured)
		changedCandidateCount += len(changed)
		if choiceChanged {
			changedChoices++
		}
		choiceRows = append(choiceRows, choiceRow)
		changedRows = append(changedRows, changed...)
	}

	var b strings.Builder
	b.WriteString("| Measure | Value |\n| --- | ---: |\n")
	fmt.Fprintf(&b, "| Sentences | %d |\n| Tokens | %d |\n", sentences, tokens)
	fmt.Fprintf(&b, "| Named-entity spans | %d |\n| Multi-word Named-entity spans | %d |\n", entities, multiwordEntities)
	fmt.Fprintf(&b, "| Fixed targets | %d |\n", len(measurementTargets))
	fmt.Fprintf(&b, "| Candidate occurrences | %d |\n", candidates)
	fmt.Fprintf(&b, "| Candidates whose entity count changed | %d |\n", changedCandidateCount)
	fmt.Fprintf(&b, "| Targets whose Representative sentence changed | %d |\n", changedChoices)

	b.WriteString("\n## Representative sentence choice\n\n")
	b.WriteString("| Target | Candidates | Count changed | Before: GDEX / sentence | After: GDEX / sentence | Choice |\n")
	b.WriteString("| --- | ---: | ---: | --- | --- | --- |\n")
	for _, row := range choiceRows {
		b.WriteString(row)
	}

	b.WriteString("\n## Candidate sentences whose entity count changed\n\n")
	b.WriteString("Only these candidates can score differently: every other sentence counts the same entities before and after. `PROPN words` is the old count, `spans` the new count (spans plus the PROPN words outside them), and `before`/`after` are the GDEX scores.\n\n")
	b.WriteString("| Target | Sentence start | PROPN words | Spans | Multi-word spans | Before | After | Reasons before | Reasons after |\n")
	b.WriteString("| --- | ---: | ---: | ---: | ---: | ---: | ---: | --- | --- |\n")
	sort.SliceStable(changedRows, func(i, j int) bool {
		if changedRows[i].target != changedRows[j].target {
			return changedRows[i].target < changedRows[j].target
		}
		if changedRows[i].sentence.Location.StartOffset != changedRows[j].sentence.Location.StartOffset {
			return changedRows[i].sentence.Location.StartOffset < changedRows[j].sentence.Location.StartOffset
		}
		return changedRows[i].sentence.Text < changedRows[j].sentence.Text
	})
	for _, candidate := range changedRows {
		fmt.Fprintf(&b, "| %s | %d | %d | %d | %d | %.3f | %.3f | %s | %s |\n",
			candidate.target, candidate.sentence.Location.StartOffset,
			oldEntityCount(candidate.sentence), newEntityCount(candidate.sentence),
			multiWordSpans(candidate.sentence),
			candidate.before.GDEXScore, candidate.after.GDEXScore,
			strings.Join(candidate.before.Reasons, ", "),
			strings.Join(candidate.after.Reasons, ", "))
	}
	swept, err := sweep(result)
	if err != nil {
		return "", err
	}
	b.WriteString(swept)
	return b.String(), nil
}

// sweep repeats the comparison over every canonical lemma in the sample, not
// only the fixed targets, so the report does not hide a changed choice that
// the illustrative list happens to miss.
func sweep(result analyzer.Result) (string, error) {
	lemmas := allLemmas(result)
	var measured, accepted, changed int
	var rows strings.Builder
	for _, lemma := range lemmas {
		measuredCandidates := scoreTarget(result, lemma)
		if len(measuredCandidates) == 0 {
			continue
		}
		measured++
		before, okBefore := best(measuredCandidates, false)
		after, okAfter := best(measuredCandidates, true)
		if okBefore != okAfter {
			return "", fmt.Errorf("lemma %q changed acceptance", lemma)
		}
		if !okBefore {
			continue
		}
		accepted++
		if before.sentence.Location.StartOffset == after.sentence.Location.StartOffset {
			continue
		}
		changed++
		fmt.Fprintf(&rows, "| %s | %.3f / %s | %.3f / %s |\n",
			lemma, before.before.GDEXScore, quote(before.sentence.Text),
			after.after.GDEXScore, quote(after.sentence.Text))
	}

	var b strings.Builder
	b.WriteString("\n## Every lemma in the sample\n\n")
	fmt.Fprintf(&b, "Lemmas measured: %d; lemmas with an accepted Representative sentence: %d; lemmas whose choice changed: %d.\n\n", measured, accepted, changed)
	if changed == 0 {
		b.WriteString("No lemma's Representative sentence changed on this sample.\n")
		return b.String(), nil
	}
	b.WriteString("| Lemma | Before: GDEX / sentence | After: GDEX / sentence |\n")
	b.WriteString("| --- | --- | --- |\n")
	b.WriteString(rows.String())
	return b.String(), nil
}

func allLemmas(result analyzer.Result) []string {
	seen := make(map[string]bool)
	for _, sentence := range result.Sentences {
		for _, token := range sentence.Tokens {
			lemma := strings.TrimSpace(token.CanonicalLemma)
			if lemma != "" && containsLetter(lemma) {
				seen[lemma] = true
			}
		}
	}
	lemmas := make([]string, 0, len(seen))
	for lemma := range seen {
		lemmas = append(lemmas, lemma)
	}
	sort.Strings(lemmas)
	return lemmas
}

func containsLetter(value string) bool {
	for _, r := range value {
		if unicode.IsLetter(r) {
			return true
		}
	}
	return false
}

// overlayCandidate is one vocabulary-eligible occurrence scored under both
// rubrics by the language-overlay measurement harnesses: the generic text rubric
// and the production gate with the language's GDEX overlay.
type overlayCandidate struct {
	lemma          string
	target         string
	sentence       analyzer.Sentence
	genericQuality sentencequality.SentenceQuality
	overlayQuality sentencequality.SentenceQuality
}

// overlayCandidates scores every eligible occurrence against the generic rubric
// and the production overlay. It mirrors selection: an occurrence counts only
// when its lemma is eligible and no person entity holds the target.
func overlayCandidates(result analyzer.Result) (candidates []overlayCandidate, sentences, tokens, lemmas int) {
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
			candidates = append(candidates, overlayCandidate{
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

// overlayChoice is one lemma's Representative under each rubric.
type overlayChoice struct {
	lemma     string
	generic   overlayCandidate
	overlay   overlayCandidate
	genericOK bool
	overlayOK bool
}

// overlayChoices returns each lemma's Representative under both rubrics: the
// generic score then source order, and the production overlay's GDEX score,
// gate score then source order.
func overlayChoices(candidates []overlayCandidate) []overlayChoice {
	byLemma := make(map[string][]overlayCandidate)
	for _, candidate := range candidates {
		byLemma[candidate.lemma] = append(byLemma[candidate.lemma], candidate)
	}
	lemmas := make([]string, 0, len(byLemma))
	for lemma := range byLemma {
		lemmas = append(lemmas, lemma)
	}
	sort.Strings(lemmas)

	choices := make([]overlayChoice, 0, len(lemmas))
	for _, lemma := range lemmas {
		generic, genericOK := bestOverlay(byLemma[lemma], false)
		overlay, overlayOK := bestOverlay(byLemma[lemma], true)
		choices = append(choices, overlayChoice{
			lemma: lemma, generic: generic, overlay: overlay,
			genericOK: genericOK, overlayOK: overlayOK,
		})
	}
	return choices
}

func bestOverlay(candidates []overlayCandidate, overlay bool) (overlayCandidate, bool) {
	return bestAccepted(candidates,
		func(candidate overlayCandidate) sentencequality.SentenceQuality {
			return overlayQualityOf(candidate, overlay)
		},
		func(candidate overlayCandidate) uint64 { return candidate.sentence.Location.StartOffset },
		func(candidate overlayCandidate) string { return candidate.sentence.Text },
	)
}

func overlayQualityOf(candidate overlayCandidate, overlay bool) sentencequality.SentenceQuality {
	if overlay {
		return candidate.overlayQuality
	}
	return candidate.genericQuality
}

// overlayTally aggregates one measurement sample: candidate acceptance, the
// deictic count and each lemma's Representative under both rubrics, with the
// changed and dropped rows rendered as they appear in the report.
type overlayTally struct {
	genericAccepted   int
	overlayAccepted   int
	deicticCandidates int
	acceptedBoth      int
	changed           int
	dropped           int
	deicticDriven     int
	changedRows       strings.Builder
	droppedRows       strings.Builder
}

// hasDeicticReason reports whether a rubric marked the sentence deictic.
func hasDeicticReason(quality sentencequality.SentenceQuality) bool {
	return slices.Contains(quality.Reasons, "deictic context")
}

// tallyOverlay counts the two rubrics over one sample and renders the changed
// and dropped rows. A lemma that gains an accepted sentence under the overlay
// is an error: the overlay can only narrow acceptance.
func tallyOverlay(candidates []overlayCandidate) (overlayTally, error) {
	tally := overlayTally{}
	for _, candidate := range candidates {
		if candidate.genericQuality.Accepted {
			tally.genericAccepted++
		}
		if candidate.overlayQuality.Accepted {
			tally.overlayAccepted++
		}
		if hasDeicticReason(candidate.overlayQuality) {
			tally.deicticCandidates++
		}
	}

	for _, choice := range overlayChoices(candidates) {
		switch {
		case choice.genericOK == choice.overlayOK:
			if choice.genericOK {
				tally.acceptedBoth++
			}
			if choice.genericOK && choice.generic.sentence.Location.StartOffset != choice.overlay.sentence.Location.StartOffset {
				tally.changed++
				if hasDeicticReason(choice.generic.overlayQuality) && !hasDeicticReason(choice.overlay.overlayQuality) {
					tally.deicticDriven++
				}
				fmt.Fprintf(&tally.changedRows, "| %s | %d / %s | %.3f / %s |\n",
					choice.lemma,
					choice.generic.genericQuality.Score, quote(choice.generic.sentence.Text),
					choice.overlay.overlayQuality.GDEXScore, quote(choice.overlay.sentence.Text))
			}
		case choice.genericOK && !choice.overlayOK:
			tally.dropped++
			fmt.Fprintf(&tally.droppedRows, "| %s | %d / %s | %s |\n",
				choice.lemma, choice.generic.genericQuality.Score, quote(choice.generic.sentence.Text),
				strings.Join(choice.generic.overlayQuality.Reasons, ", "))
		default:
			return overlayTally{}, fmt.Errorf("lemma %q gained an accepted sentence under the overlay", choice.lemma)
		}
	}
	return tally, nil
}

// inPersonEntity reports whether an ordinal is inside a person Named entity.
func inPersonEntity(sentence analyzer.Sentence, ordinal int) bool {
	for _, entity := range sentence.Entities {
		if entity.Type == analyzer.NamedEntityPerson && ordinal >= int(entity.FirstWord) && ordinal <= int(entity.LastWord) {
			return true
		}
	}
	return false
}

func corpusCounts(result analyzer.Result) (sentences, tokens, entities, multiword int) {
	for _, sentence := range result.Sentences {
		sentences++
		tokens += len(sentence.Tokens)
		entities += len(sentence.Entities)
		multiword += multiWordSpans(sentence)
	}
	return sentences, tokens, entities, multiword
}

func scoreTarget(result analyzer.Result, target string) []measurementCandidate {
	seen := make(map[string]bool)
	measured := make([]measurementCandidate, 0, 8)
	for _, sentence := range result.Sentences {
		for _, token := range sentence.Tokens {
			if strings.TrimSpace(token.CanonicalLemma) != target {
				continue
			}
			key := fmt.Sprintf("%d/%s", sentence.Location.StartOffset, token.Surface)
			if seen[key] {
				continue
			}
			seen[key] = true
			withoutEntities := sentence
			withoutEntities.Entities = nil
			before := sentencequality.ScoreSentenceQuality(result.Language, token.Surface, 0, withoutEntities)
			after := sentencequality.ScoreSentenceQuality(result.Language, token.Surface, 0, sentence)
			measured = append(measured, measurementCandidate{target: target, sentence: sentence, before: before, after: after})
		}
	}
	return measured
}

// best mirrors the worker's representative-sentence ordering: only candidates
// the gate accepted, then descending GDEX score, descending gate score, then
// source position.
func best(candidates []measurementCandidate, after bool) (measurementCandidate, bool) {
	return bestAccepted(candidates,
		func(candidate measurementCandidate) sentencequality.SentenceQuality {
			return qualityOf(candidate, after)
		},
		func(candidate measurementCandidate) uint64 { return candidate.sentence.Location.StartOffset },
		func(candidate measurementCandidate) string { return candidate.sentence.Text },
	)
}

// bestAccepted is the worker's ordering shared by the measurement harnesses:
// accepted candidates only, then descending GDEX score, descending gate score,
// then source position.
func bestAccepted[T any](candidates []T, quality func(T) sentencequality.SentenceQuality, startOffset func(T) uint64, text func(T) string) (T, bool) {
	accepted := make([]T, 0, len(candidates))
	for _, candidate := range candidates {
		if quality(candidate).Accepted {
			accepted = append(accepted, candidate)
		}
	}
	var zero T
	if len(accepted) == 0 {
		return zero, false
	}
	sort.SliceStable(accepted, func(i, j int) bool {
		a, b := quality(accepted[i]), quality(accepted[j])
		switch {
		case a.GDEXScore != b.GDEXScore:
			return a.GDEXScore > b.GDEXScore
		case a.Score != b.Score:
			return a.Score > b.Score
		case startOffset(accepted[i]) != startOffset(accepted[j]):
			return startOffset(accepted[i]) < startOffset(accepted[j])
		default:
			return text(accepted[i]) < text(accepted[j])
		}
	})
	return accepted[0], true
}

func qualityOf(candidate measurementCandidate, after bool) sentencequality.SentenceQuality {
	if after {
		return candidate.after
	}
	return candidate.before
}

func changedCandidates(measured []measurementCandidate) []measurementCandidate {
	changed := make([]measurementCandidate, 0, len(measured))
	for _, candidate := range measured {
		if oldEntityCount(candidate.sentence) != newEntityCount(candidate.sentence) {
			changed = append(changed, candidate)
		}
	}
	return changed
}

func chooseRepresentative(target string, measured []measurementCandidate, changed int) (string, bool, error) {
	bestBefore, okBefore := best(measured, false)
	bestAfter, okAfter := best(measured, true)
	if okBefore != okAfter {
		return "", false, fmt.Errorf("target %q changed acceptance", target)
	}
	changedChoice := okBefore && bestBefore.sentence.Location.StartOffset != bestAfter.sentence.Location.StartOffset
	return choiceRow(target, len(measured), changed, bestBefore, bestAfter, okBefore), changedChoice, nil
}

func choiceRow(target string, candidates, changed int, bestBefore, bestAfter measurementCandidate, ok bool) string {
	if !ok {
		return fmt.Sprintf("| %s | 0 | 0 | — | — | none accepted |\n", target)
	}
	verdict := "same"
	if bestBefore.sentence.Location.StartOffset != bestAfter.sentence.Location.StartOffset {
		verdict = "**changed**"
	}
	return fmt.Sprintf("| %s | %d | %d | %.3f / %s | %.3f / %s | %s |\n",
		target, candidates, changed,
		bestBefore.before.GDEXScore, quote(bestBefore.sentence.Text),
		bestAfter.after.GDEXScore, quote(bestAfter.sentence.Text),
		verdict)
}

func quote(text string) string {
	text = strings.TrimSpace(strings.Join(strings.Fields(text), " "))
	if len([]rune(text)) > 90 {
		text = string([]rune(text)[:90]) + "…"
	}
	return "„" + text + "“"
}

func oldEntityCount(sentence analyzer.Sentence) int {
	count := 0
	for _, token := range sentence.Tokens {
		if strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PROPN") {
			count++
		}
	}
	return count
}

func newEntityCount(sentence analyzer.Sentence) int {
	count := len(sentence.Entities)
	spanned := make(map[int]struct{}, count*2)
	for _, entity := range sentence.Entities {
		for ordinal := int(entity.FirstWord); ordinal <= int(entity.LastWord); ordinal++ {
			spanned[ordinal] = struct{}{}
		}
	}
	for ordinal, token := range sentence.Tokens {
		if !strings.EqualFold(strings.TrimSpace(string(token.UPOS)), "PROPN") {
			continue
		}
		if _, inside := spanned[ordinal]; inside {
			continue
		}
		count++
	}
	return count
}

func multiWordSpans(sentence analyzer.Sentence) int {
	count := 0
	for _, entity := range sentence.Entities {
		if entity.LastWord > entity.FirstWord {
			count++
		}
	}
	return count
}
