//go:build integration

package persistence

import (
	"context"
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// TestStudyPrimerSignalsCountsTheSpanFromTheReadingPosition holds the Primer
// read to the Upcoming text's start and counting rule (ADR 0178 §3): each
// word's count and first position come from the text after the Reading
// position, and the count agrees with the Upcoming text when every occurrence
// lies inside the Primer span.
func TestStudyPrimerSignalsCountsTheSpanFromTheReadingPosition(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primersignals")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	f := newUpcomingBook(t, ctx, store, owner.ID, "primersignals", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins alt zwei neu drei neu vier neu fünf", 0, 44)},
		[]concordanceSentence{
			upcomingSentence(unit, 0, 0, "alt eins", noun("alt", 0, 3), noun("eins", 4, 8)),
			upcomingSentence(unit, 1, 9, "alt zwei", noun("alt", 9, 12), noun("zwei", 13, 17)),
			upcomingSentence(unit, 2, 18, "neu drei", noun("neu", 18, 21), noun("drei", 22, 26)),
			upcomingSentence(unit, 3, 27, "neu vier", noun("neu", 27, 30), noun("vier", 31, 35)),
			upcomingSentence(unit, 4, 36, "neu fünf", noun("neu", 36, 39), noun("fünf", 40, 44)),
		})

	t.Run("no anchor counts from the Book's beginning", func(t *testing.T) {
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		require.Equal(t, f.book.ID, signals.Source.BookID)
		assert.Equal(t, domain.StudyPrimerSignal{Count: 2, First: 0}, signals.Words[f.word("alt")])
		assert.Equal(t, domain.StudyPrimerSignal{Count: 1, First: 1}, signals.Words[f.word("eins")])
		assert.Equal(t, domain.StudyPrimerSignal{Count: 3, First: 4}, signals.Words[f.word("neu")],
			"the first occurrence is its position among the counted word tokens")
	})

	t.Run("the count agrees with the Upcoming text", func(t *testing.T) {
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		reading, err := store.StudyReadingSignals(ctx, owner.ID, "de")
		require.NoError(t, err)
		for item, signal := range signals.Words {
			assert.Equal(t, reading.UpcomingCurrent[item], signal.Count,
				"a word inside the Primer span counts as Upcoming text counts it: %s", item.CanonicalLemma)
		}
	})

	t.Run("a sentence anchor starts at the anchored sentence", func(t *testing.T) {
		f.anchorAt(2, domain.PositionPrecisionExact)
		signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
		require.NoError(t, err)
		assert.Zero(t, signals.Words[f.word("alt")].Count, "read text before the position is not upcoming")
		assert.Equal(t, domain.StudyPrimerSignal{Count: 3, First: 0}, signals.Words[f.word("neu")],
			"the anchored sentence and the text after it count")
		assert.Equal(t, 0, signals.Words[f.word("neu")].First, "the span restarts at the Reading position")
	})
}

// TestStudyPrimerSourceNeedsUpcomingText holds the Primer read empty when the
// language has no Primer source Book or the Book has no current analysed
// upcoming text (ADR 0178 §3): no error, no signals.
func TestStudyPrimerSourceNeedsUpcomingText(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primernoanalysis")
	require.NoError(t, err)
	newUpcomingBook(t, ctx, store, owner.ID, "primernoanalysis", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", "alt eins", 0, 8)}, nil)

	source, err := store.StudyPrimerSource(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Empty(t, source.BookID, "a Book with no current analysis has no upcoming text")

	signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", domain.PrimerSpanDefault)
	require.NoError(t, err)
	assert.Empty(t, signals.Source.BookID)
	assert.Empty(t, signals.Words)

	none, err := store.StudyPrimerSource(ctx, owner.ID, "")
	require.NoError(t, err)
	assert.Empty(t, none.BookID, "no study language has no Primer source Book")
}

// TestStudyPrimerSignalsStopsAtThePrimerSpan holds the Primer read to the span
// it is given, counted from the Reading position as Upcoming text counts it
// (ADR 0178 §3, ADR 0190 §2). With the short span, a word whose first
// occurrence is inside the span and second just past it counts once and is not
// a Primer word, while a word with both occurrences inside counts twice and
// qualifies (UpcomingMinCount).
func TestStudyPrimerSignalsStopsAtThePrimerSpan(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "primerspan")
	require.NoError(t, err)
	const unit = "epub-unit-v1:0:chapter"
	span := domain.PrimerSpanShort
	text, tokens := primerSpanText(span)
	f := newUpcomingBook(t, ctx, store, owner.ID, "primerspan", "reading",
		[]domain.ExtractedUnit{concordanceUnit(0, "chapter", text, 0, uint64(len([]rune(text))))},
		[]concordanceSentence{upcomingSentence(unit, 0, 0, text, tokens...)})

	signals, err := store.StudyPrimerSignals(ctx, owner.ID, "de", span)
	require.NoError(t, err)
	assert.Equal(t, domain.StudyPrimerSignal{Count: 2, First: 0}, signals.Words[f.word("früh")],
		"a word at the span's start and second-to-last position counts twice")
	assert.Equal(t, domain.StudyPrimerSignal{Count: 1, First: span - 3}, signals.Words[f.word("spät")],
		"the first occurrence inside the span counts and the second just past it does not")

	selected := map[string]bool{}
	for _, word := range domain.StudyPrimerWords(domain.StudyPrimerFacts{Signals: signals}) {
		selected[word.CanonicalLemma] = true
	}
	assert.True(t, selected["früh"], "two occurrences inside the span qualify")
	assert.False(t, selected["spät"], "a second occurrence just past the span leaves the word one short")

	reading, err := store.StudyReadingSignals(ctx, owner.ID, "de")
	require.NoError(t, err)
	assert.Equal(t, 2, reading.UpcomingCurrent[f.word("spät")],
		"the Upcoming text's longer horizon counts both occurrences, so the Primer read stops earlier")
}

// primerSpanText is one sentence of span+2 words: "früh" at the span's start
// and second-to-last position, both inside it; "spät" at the third-to-last
// position and the first position past the span, so only its first occurrence
// is inside.
func primerSpanText(span int) (string, []concordanceToken) {
	lemmas := make([]string, 0, span+2)
	lemmas = append(lemmas, "früh")
	for range span - 4 {
		lemmas = append(lemmas, "füll")
	}
	lemmas = append(lemmas, "spät", "früh", "füll", "spät", "füll")
	var text strings.Builder
	tokens := make([]concordanceToken, 0, len(lemmas))
	position := int64(0)
	for i, lemma := range lemmas {
		if i > 0 {
			text.WriteByte(' ')
			position++
		}
		start := position
		text.WriteString(lemma)
		position += int64(len([]rune(lemma)))
		tokens = append(tokens, noun(lemma, start, position))
	}
	return text.String(), tokens
}
