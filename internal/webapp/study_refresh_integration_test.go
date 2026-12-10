//go:build integration

package webapp

import (
	"strings"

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
	tag, err := s.store.Pool().Exec(s.ctx, `UPDATE corpus_sentences SET sentence_text=$4 WHERE owner_id=$1 AND analysis_run_id=$2 AND sentence_text=$3`, s.owner.ID, runID, from, to)
	require.NoError(s.t, err)
	require.EqualValues(s.t, 1, tag.RowsAffected(), "the old sentence is in the new run once")
}
