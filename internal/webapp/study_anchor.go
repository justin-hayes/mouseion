package webapp

import (
	"context"
	"sort"
	"strings"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/sentencequality"
)

// cardAnchor is a byte span of a card's stored sentence text.
type cardAnchor struct {
	start, end int
	found      bool
}

// sentenceKey identifies one persisted corpus sentence by corpus and sentence
// ordinal, the shape every card source stores for its occurrence.
type sentenceKey struct {
	corpusID        string
	sentenceOrdinal int64
}

// loadSentencesByCorpus reads the requested persisted sentences in one read
// per corpus.
func loadSentencesByCorpus(ctx context.Context, store studySentencesStore, owner string, keys []sentenceKey) (map[sentenceKey]analyzer.Sentence, error) {
	ordinals := map[string][]int64{}
	for _, key := range keys {
		if key.corpusID == "" {
			continue
		}
		ordinals[key.corpusID] = append(ordinals[key.corpusID], key.sentenceOrdinal)
	}
	loaded := map[sentenceKey]analyzer.Sentence{}
	for corpusID, list := range ordinals {
		sentences, err := store.ListCorpusSentences(ctx, owner, corpusID, list)
		if err != nil {
			return nil, err
		}
		for ordinal, sentence := range sentences {
			loaded[sentenceKey{corpusID: corpusID, sentenceOrdinal: ordinal}] = sentence
		}
	}
	return loaded, nil
}

// applyCardOccurrence marks a word card's sentence from its stored occurrence
// (ADR 0198): the occurrence's own persisted token span, including the written
// form of a Multiword token, then any stored component token spans. loaded is
// the corpus sentence at the occurrence, found reports whether the store could
// read it, and sentenceText is the card's stored trimmed sentence. When the
// occurrence has no persisted offsets, or the sentence can no longer be read,
// the surface fallback keeps the card's previous marking.
func applyCardOccurrence(face *cardFace, sentenceText string, loaded analyzer.Sentence, found bool, tokenOrdinal int64, targetWord string, marks []int) {
	applyCardSingleTarget(face, sentenceText, loaded, found, tokenOrdinal, targetWord)
	if len(marks) > 0 {
		applyCardTokenMarks(face, sentenceText, loaded, found, marks)
	}
}

// applyCardSingleTarget sets the face's single-target marking from the
// occurrence at tokenOrdinal. An occurrence whose persisted offsets fail
// verification is left without a bold target rather than anchoring another
// occurrence.
func applyCardSingleTarget(face *cardFace, sentenceText string, loaded analyzer.Sentence, found bool, tokenOrdinal int64, targetWord string) {
	anchor := resolveCardAnchor(sentenceText, loaded, found, tokenOrdinal, targetWord)
	setFaceTarget(face, sentenceText, anchor)
	if anchor.found || !found {
		return
	}
	// A word inside a Multiword token with no persisted offsets keeps the
	// old card fallback of finding the written form's text.
	if !sentencequality.OccurrenceHasPersistedOffsets(loaded, tokenOrdinal) {
		face.markWrittenForm(loaded.MultiwordTokens, tokenOrdinal)
	}
}

// setFaceTarget replaces the face's single-target marking with anchor. A
// missing anchor renders the sentence unmarked, as a card whose target is not
// found does.
func setFaceTarget(face *cardFace, sentenceText string, anchor cardAnchor) {
	if !anchor.found {
		face.Before, face.Target, face.After, face.Marked = sentenceText, "", "", false
		face.Segments = nil
		return
	}
	face.Before, face.Target, face.After, face.Marked =
		sentenceText[:anchor.start], sentenceText[anchor.start:anchor.end], sentenceText[anchor.end:], true
	face.Segments = nil
}

// resolveCardAnchor finds the byte span of targetWord in the card's stored
// sentence under ADR 0198 decisions 1–5. It reports not found both for an
// occurrence whose offsets fail verification (no bold target) and for a target
// the fallback cannot find.
func resolveCardAnchor(sentenceText string, loaded analyzer.Sentence, found bool, tokenOrdinal int64, targetWord string) cardAnchor {
	if !found || loaded.Text == "" {
		return surfaceCardAnchor(sentenceText, targetWord)
	}
	if sentencequality.OccurrenceHasPersistedOffsets(loaded, tokenOrdinal) {
		start, end, ok := sentencequality.OccurrenceAnchorSpan(loaded, tokenOrdinal, targetWord)
		if !ok {
			return cardAnchor{}
		}
		return cardAnchorFromDocument(loaded, sentenceText, start, end)
	}
	// The occurrence has no persisted offsets: the ADR 0102 surface matcher is
	// the fallback, then the card's own surface search for forms it cannot
	// express.
	if start, end, ok := sentencequality.OccurrenceAnchorSpan(loaded, tokenOrdinal, targetWord); ok {
		if anchor := cardAnchorFromDocument(loaded, sentenceText, start, end); anchor.found {
			return anchor
		}
	}
	return surfaceCardAnchor(sentenceText, targetWord)
}

// surfaceCardAnchor is the card's surface search fallback: the ADR 0102
// case-folded word-bounded matcher when no sentence tokens are available, then
// the card's own surface search for forms it cannot express.
func surfaceCardAnchor(sentenceText, targetWord string) cardAnchor {
	if targetWord == "" {
		return cardAnchor{}
	}
	standalone := analyzer.Sentence{Text: sentenceText}
	if start, end, ok := sentencequality.AnchorSpan(standalone, targetWord); ok {
		if anchor := cardAnchorFromDocument(standalone, sentenceText, start, end); anchor.found {
			return anchor
		}
	}
	before, marked, _, found := markTarget(sentenceText, targetWord)
	if !found {
		return cardAnchor{}
	}
	start := len(before)
	return cardAnchor{start: start, end: start + len(marked), found: true}
}

// cardAnchorFromDocument converts a document-absolute code-point span to a
// byte span of the card's stored sentence. The card shows the trimmed source
// sentence; a stored sentence that no longer matches the source text cannot
// verify the span.
func cardAnchorFromDocument(loaded analyzer.Sentence, sentenceText string, start, end uint64) cardAnchor {
	if sentenceText != strings.TrimSpace(loaded.Text) {
		return cardAnchor{}
	}
	startByte, endByte, ok := sentencequality.TrimmedByteSpan(loaded, start, end)
	if !ok {
		return cardAnchor{}
	}
	return cardAnchor{start: startByte, end: endByte, found: true}
}

// anchoredTargetText splits sentenceText around the occurrence's own anchor.
func anchoredTargetText(sentenceText string, loaded analyzer.Sentence, found bool, tokenOrdinal int64, targetWord string) (before, marked, after string, ok bool) {
	anchor := resolveCardAnchor(sentenceText, loaded, found, tokenOrdinal, targetWord)
	if !anchor.found && found && !sentencequality.OccurrenceHasPersistedOffsets(loaded, tokenOrdinal) {
		if written := sentencequality.WrittenFormOf(loaded.MultiwordTokens, tokenOrdinal); written != "" {
			anchor = surfaceCardAnchor(sentenceText, written)
		}
	}
	if !anchor.found {
		return sentenceText, "", "", false
	}
	return sentenceText[:anchor.start], sentenceText[anchor.start:anchor.end], sentenceText[anchor.end:], true
}

// applyCardTokenMarks marks a separable verb's verb and particles or an
// Italian Full lemma's verb and clitics from the stored token ordinals (ADR
// 0067 decision 3, ADR 0186 §7, ADR 0198). Each ordinal anchors on its own
// persisted span; the surface search remains only the fallback when offsets
// are not persisted.
func applyCardTokenMarks(face *cardFace, sentenceText string, loaded analyzer.Sentence, found bool, marks []int) {
	if len(marks) < 2 {
		return
	}
	if spans, attempted, ok := persistedMarkSpans(loaded, found, sentenceText, marks); attempted {
		if ok && len(spans) >= 2 {
			if segments, segmented := segmentSpans(sentenceText, spans); segmented {
				face.Segments = segments
			}
		}
		return
	}
	if !found {
		return
	}
	face.markSeparable(loaded.Tokens, marks)
}

// applyIdiomOccurrence marks an Idiom card's matched words from the stored
// token ordinals, each on its own persisted span. Its surface search remains
// the fallback when offsets are not persisted or the sentence can no longer be
// read.
func applyIdiomOccurrence(face *cardFace, sentenceText string, loaded analyzer.Sentence, found bool, marks []int, targetWord string) {
	face.Idiom = true
	if spans, attempted, ok := persistedMarkSpans(loaded, found, sentenceText, marks); attempted {
		if ok && len(spans) > 0 {
			if segments, segmented := segmentSpans(sentenceText, spans); segmented {
				face.Segments = segments
				return
			}
		}
		face.Segments = []sentenceSegment{{Text: sentenceText}}
		return
	}
	if len(marks) > 0 && found && len(loaded.Tokens) > 0 {
		if forms := matchedSurfaces(loaded.Tokens, marks); len(forms) > 0 {
			face.markIdiom(sentenceText, forms)
			return
		}
	}
	face.markIdiom(sentenceText, idiomForms(targetWord))
}

// persistedMarkSpans returns the ordered spans of marks anchored on their own
// persisted occurrences. attempted is false when the marks have no persisted
// offsets to anchor on (or the sentence could not be read), so the caller keeps
// the surface fallback. attempted true with ok false means persisted offsets
// failed verification.
func persistedMarkSpans(loaded analyzer.Sentence, found bool, sentenceText string, marks []int) (spans []markedSpan, attempted, ok bool) {
	if len(marks) == 0 || !found || loaded.Text == "" || !occurrenceMarksHaveOffsets(loaded, marks) {
		return nil, false, false
	}
	spans, ok = occurrenceMarkSpans(loaded, sentenceText, marks)
	return spans, true, ok
}

// occurrenceMarksHaveOffsets reports whether every stored mark's occurrence has
// persisted offsets to anchor on.
func occurrenceMarksHaveOffsets(loaded analyzer.Sentence, marks []int) bool {
	for _, ordinal := range marks {
		if ordinal < 0 || ordinal >= len(loaded.Tokens) {
			return false
		}
		if !sentencequality.OccurrenceHasPersistedOffsets(loaded, int64(ordinal)) {
			return false
		}
	}
	return true
}

// occurrenceMarkSpans returns the ordered, de-duplicated spans of marks, each
// anchored on its own persisted occurrence. ok is false when any occurrence's
// offsets fail verification.
func occurrenceMarkSpans(loaded analyzer.Sentence, sentenceText string, marks []int) ([]markedSpan, bool) {
	seen := make(map[markedSpan]bool, len(marks))
	spans := make([]markedSpan, 0, len(marks))
	for _, ordinal := range marks {
		if ordinal < 0 || ordinal >= len(loaded.Tokens) {
			return nil, false
		}
		start, end, ok := sentencequality.OccurrenceAnchorSpan(loaded, int64(ordinal), loaded.Tokens[ordinal].Surface)
		if !ok {
			return nil, false
		}
		anchor := cardAnchorFromDocument(loaded, sentenceText, start, end)
		if !anchor.found {
			return nil, false
		}
		span := markedSpan{start: anchor.start, end: anchor.end}
		if seen[span] {
			continue
		}
		seen[span] = true
		spans = append(spans, span)
	}
	sort.Slice(spans, func(i, j int) bool {
		if spans[i].start != spans[j].start {
			return spans[i].start < spans[j].start
		}
		return spans[i].end < spans[j].end
	})
	return spans, true
}
