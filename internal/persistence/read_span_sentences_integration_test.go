//go:build integration

package persistence

import (
	"context"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// The reads behind Encounters, Read text and Study material positions look only
// at the sentences a placed piece or a token lies in (#3451). These tests hold
// their answers where a piece covers part of a unit, a sentence straddles a
// piece boundary, and several pieces share one unit.

const pieceUnit = "epub-unit-v1:0:chapter"

// pieceSentences is one unit of five sentences, one word pair each, so every
// word is its own identity.
func pieceSentences() []concordanceSentence {
	return []concordanceSentence{
		upcomingSentence(pieceUnit, 0, 0, "eins zwei", noun("eins", 0, 4), noun("zwei", 5, 9)),
		upcomingSentence(pieceUnit, 1, 10, "drei vier", noun("drei", 10, 14), noun("vier", 15, 19)),
		upcomingSentence(pieceUnit, 2, 20, "fuenf sechs", noun("fuenf", 20, 25), noun("sechs", 26, 31)),
		upcomingSentence(pieceUnit, 3, 32, "sieben acht", noun("sieben", 32, 38), noun("acht", 39, 43)),
		upcomingSentence(pieceUnit, 4, 44, "neun zehn", noun("neun", 44, 48), noun("zehn", 49, 53)),
	}
}

// newPieceBook is a Book of pieceSentences read in three placed pieces of one
// unit, an hour apart: [0,12) covers sentence 0 and ends inside sentence 1,
// [12,19) finishes sentence 1, and [35,53) starts inside sentence 3 and covers
// sentence 4. No piece touches sentence 2.
func newPieceBook(t *testing.T, ctx context.Context, store *PostgresStore, name string) *upcomingBook {
	t.Helper()
	owner, err := store.CreateUser(ctx, name)
	require.NoError(t, err)
	unit := concordanceUnit(0, "chapter", "eins zwei drei vier fuenf sechs sieben acht neun zehn", 0, 53)
	book := newUpcomingBook(t, ctx, store, owner.ID, name, "reading", []domain.ExtractedUnit{unit}, pieceSentences())
	started := time.Now().UTC().Add(-6 * time.Hour)
	for i, piece := range [][2]int64{{0, 12}, {12, 19}, {35, 53}} {
		book.placeReadSpan(t, pieceUnit, piece[0], piece[1], 30, started.Add(time.Duration(i)*time.Hour))
	}
	return book
}

// Encounters count the words that start inside a piece: a word of a sentence
// straddling a piece boundary counts on the side it starts, and a sentence no
// piece touches gives none.
func TestBookEncountersCountTheWordsStartingInsideEachPieceOfAUnit(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book := newPieceBook(t, ctx, store, "pieceencounters")

	counts, err := store.BookEncounters(ctx, book.owner, "de", book.book.ID)
	require.NoError(t, err)

	met := make(map[string]int64, len(counts))
	for identity, count := range counts {
		met[identity.CanonicalLemma] = count
	}
	assert.Equal(t, map[string]int64{
		"eins": 1, "zwei": 1, "drei": 1, "vier": 1, "acht": 1, "neun": 1, "zehn": 1,
	}, met, "sieben starts before the third piece, and no piece touches fuenf or sechs")
}

// Read text is the sentences the pieces cover together: one finished by a
// second piece is read, one a piece starts inside is not, and neither is one no
// piece touches.
func TestStudyReadTextCoversTheSentencesSeveralPiecesOfAUnitCover(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book := newPieceBook(t, ctx, store, "piecereadtext")

	readText, err := store.StudyReadText(ctx, book.owner, "de")
	require.NoError(t, err)
	require.Len(t, readText, 1)
	unitStart, _, _ := book.offsetAt(0)
	assert.Equal(t, []domain.StudyReadRange{
		{Start: unitStart + 0, End: unitStart + 9},
		{Start: unitStart + 10, End: unitStart + 19},
		{Start: unitStart + 44, End: unitStart + 53},
	}, readText[0].Ranges, "sentences 0 and 1 across two pieces, and sentence 4")
}

// A Study material's occurrence is found in the current analysis's sentence
// that holds it, even where the current analysis draws the unit's sentence
// boundaries differently from the run the material was taken from.
func TestStudyMaterialSentencesFindTheCurrentSentenceHoldingTheToken(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	book := newPieceBook(t, ctx, store, "piecematerial")
	sourceRun, sourceCorpus := book.runID, book.corpus

	seedReadyMaterial := func(lemma string, sentence, token int64, text string) string {
		t.Helper()
		id, created, err := store.ReserveStudyMaterial(ctx, book.owner, book.word(lemma))
		require.NoError(t, err)
		require.True(t, created)
		require.NoError(t, store.RecordStudyMaterialReady(ctx, book.owner, id, domain.StudyMaterialReadyContent{
			BookID: book.book.ID, AnalysisRunID: sourceRun, CorpusID: sourceCorpus,
			Sentence: text, TargetWord: lemma, Gloss: lemma, SentenceTranslation: text,
			SentenceOrdinal: sentence, TokenOrdinal: token,
		}))
		return id
	}
	drei := seedReadyMaterial("drei", 1, 0, "drei vier")
	acht := seedReadyMaterial("acht", 3, 1, "sieben acht")

	// The current analysis joins sentences 0 and 1 and splits sentence 3.
	book.reanalyseAs([]concordanceSentence{
		upcomingSentence(pieceUnit, 0, 0, "eins zwei drei vier",
			noun("eins", 0, 4), noun("zwei", 5, 9), noun("drei", 10, 14), noun("vier", 15, 19)),
		upcomingSentence(pieceUnit, 1, 20, "fuenf sechs", noun("fuenf", 20, 25), noun("sechs", 26, 31)),
		upcomingSentence(pieceUnit, 2, 32, "sieben", noun("sieben", 32, 38)),
		upcomingSentence(pieceUnit, 3, 39, "acht", noun("acht", 39, 43)),
		upcomingSentence(pieceUnit, 4, 44, "neun zehn", noun("neun", 44, 48), noun("zehn", 49, 53)),
	})

	sentences, err := store.ListStudyMaterialSentences(ctx, book.owner, "de")
	require.NoError(t, err)
	require.Len(t, sentences, 2)
	unitStart, _, _ := book.offsetAt(0)
	cases := []struct {
		name, id, sentence string
		ordinal, token     int64
		start, bookOffset  int64
	}{
		{
			name: "a token whose sentence the current analysis joined to the one before", id: drei,
			sentence: "eins zwei drei vier", ordinal: 0, token: 2, start: 10, bookOffset: unitStart + 10,
		},
		{
			name: "a token whose sentence the current analysis split", id: acht,
			sentence: "acht", ordinal: 3, token: 0, start: 39, bookOffset: unitStart + 39,
		},
	}
	for _, want := range cases {
		t.Run(want.name, func(t *testing.T) {
			got, ok := sentences[want.id]
			require.True(t, ok)
			require.Equal(t, book.runID, got.Current.AnalysisRunID)
			require.Equal(t, want.sentence, got.CurrentSentence)
			require.Equal(t, want.ordinal, got.Current.SentenceOrdinal)
			require.Equal(t, want.token, got.Current.TokenOrdinal)
			require.Equal(t, want.start, got.Current.StartOffset)
			require.Equal(t, want.bookOffset, got.CurrentBookStartOffset)
		})
	}
}

// A piece touches a sentence at its ends too: an empty sentence where a piece
// ends lies inside it, so it is Read text, and a Book whose every sentence is
// read is read whole.
func TestStudyReadTextKeepsAnEmptySentenceWhereAPieceEnds(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	store := openIntegrationStore(t, ctx, integrationDatabase(t, ctx))
	owner, err := store.CreateUser(ctx, "pieceedge")
	require.NoError(t, err)
	unit := concordanceUnit(0, "chapter", "eins", 0, 4)
	book := newUpcomingBook(t, ctx, store, owner.ID, "pieceedge", "reading", []domain.ExtractedUnit{unit}, []concordanceSentence{
		upcomingSentence(pieceUnit, 0, 0, "eins", noun("eins", 0, 4)),
		upcomingSentence(pieceUnit, 1, 4, ""),
	})
	book.placeReadSpan(t, pieceUnit, 0, 4, 30, time.Now().UTC().Add(-time.Hour))

	readText, err := store.StudyReadText(ctx, owner.ID, "de")
	require.NoError(t, err)
	require.Len(t, readText, 1)
	require.Equal(t, []domain.StudyReadRange{{Start: 0, End: domain.StudyReadToEnd}}, readText[0].Ranges,
		"both sentences are read, the empty one at the piece's end included")
}
