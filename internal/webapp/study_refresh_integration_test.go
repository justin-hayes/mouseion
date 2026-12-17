//go:build integration

package webapp

import (
	"strings"
	"unicode/utf8"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// wholeSentence is the sentence an Analysis update gives the word haus when it
// puts the fragment back together.
const wholeSentence = "Gestern war Anna nicht mit dem haus da."

// cardSentence is the material's sentence as the card shows it, with the target
// word marked.
func cardSentence(material domain.StudyMaterial) string {
	mark := `<mark class="study-card__target">` + material.TargetWord + `</mark>`
	return strings.Replace(material.Sentence, material.TargetWord, mark, 1)
}

// changeSentenceText rewrites the sentence in an analysis run as an Analysis
// update whose boundaries changed does.
func (s *studyHarness) changeSentenceText(runID, from, to string) {
	s.t.Helper()
	var oldRun string
	var oldOrdinal int64
	err := s.store.Pool().QueryRow(s.ctx, `
SELECT analysis_run_id::text, sentence_ordinal
  FROM corpus_sentences
 WHERE owner_id=$1 AND sentence_text=$2 AND analysis_run_id<>$3
 ORDER BY sentence_ordinal, analysis_run_id
 LIMIT 1`, s.owner.ID, from, runID).Scan(&oldRun, &oldOrdinal)
	require.NoError(s.t, err)
	var newOrdinal, sentenceStart int64
	require.NoError(s.t, s.store.Pool().QueryRow(s.ctx, `
SELECT sentence_ordinal, start_offset
  FROM corpus_sentences
 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_text=$3`, s.owner.ID, runID, from).Scan(&newOrdinal, &sentenceStart))
	tag, err := s.store.Pool().Exec(s.ctx, `UPDATE corpus_sentences SET sentence_text=$4 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_text=$3`, s.owner.ID, runID, from, to)
	require.NoError(s.t, err)
	require.EqualValues(s.t, 1, tag.RowsAffected(), "the old sentence is in the new run once")
	newEnd := sentenceStart + int64(utf8.RuneCountInString(to))
	for _, place := range []struct {
		run     string
		ordinal int64
	}{{runID, newOrdinal}, {oldRun, oldOrdinal}} {
		_, err = s.store.Pool().Exec(s.ctx, `UPDATE corpus_sentences SET end_offset=$4 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=$3`, s.owner.ID, place.run, place.ordinal, newEnd)
		require.NoError(s.t, err)
	}
	// A real Analysis update rewrites each token's persisted span with the
	// sentence. Move the existing tokens to their place in the new text in both
	// runs (the locator reads the earlier run), so the occurrence's persisted
	// offsets still verify (ADR 0198 decision 2) and keep locating the token.
	rows, err := s.store.Pool().Query(s.ctx, `
SELECT token_ordinal, surface
  FROM corpus_tokens
 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=$3
 ORDER BY token_ordinal`, s.owner.ID, runID, newOrdinal)
	require.NoError(s.t, err)
	type tokenPlace struct {
		ordinal int64
		surface string
	}
	var places []tokenPlace
	for rows.Next() {
		var place tokenPlace
		require.NoError(s.t, rows.Scan(&place.ordinal, &place.surface))
		places = append(places, place)
	}
	require.NoError(s.t, rows.Err())
	rows.Close()
	for _, place := range places {
		byteIndex := strings.Index(to, place.surface)
		if byteIndex < 0 {
			continue
		}
		start := sentenceStart + int64(utf8.RuneCountInString(to[:byteIndex]))
		end := start + int64(utf8.RuneCountInString(place.surface))
		_, err := s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET start_offset=$4, end_offset=$5
 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=$3 AND token_ordinal=$6`,
			s.owner.ID, runID, newOrdinal, start, end, place.ordinal)
		require.NoError(s.t, err)
		_, err = s.store.Pool().Exec(s.ctx, `
UPDATE corpus_tokens SET start_offset=$4, end_offset=$5
 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_ordinal=$3 AND token_ordinal=$6`,
			s.owner.ID, oldRun, oldOrdinal, start, end, place.ordinal)
		require.NoError(s.t, err)
	}
}
