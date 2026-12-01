package webapp

import (
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// zumSentence is "Er geht zum Haus" with zum expanded to zu + dem, which share
// zum's span as the analyzer stores them.
func zumSentence(multiwords ...domain.SentenceStudyMultiwordToken) domain.SentenceStudy {
	const text = "Er geht zum Haus"
	study := studySentence(text, studyEnd(text),
		studyWord(0, 0, 2, "Er", "PRON", nil),
		studyWord(1, 3, 7, "geht", "VERB", nil),
		studyWord(2, 8, 11, "zu", "ADP", nil),
		studyWord(3, 8, 11, "dem", "DET", map[string]string{"Gender": "Neut", "Case": "Dat", "Number": "Sing"}),
		studyWord(4, 12, 16, "Haus", "NOUN", nil),
	)
	study.MultiwordTokens = multiwords
	return study
}

func TestSentenceStudyLineShowsAMultiwordTokenOnceWithItsWords(t *testing.T) {
	t.Parallel()
	line := alignSentenceStudy(zumSentence(domain.SentenceStudyMultiwordToken{FirstWord: 2, LastWord: 3, WrittenForm: "zum", StartOffset: 8, EndOffset: 11}))

	require.False(t, line.WholeLineFallback)
	assert.False(t, line.Degraded, "words inside a Multiword token do not overlap and degrade")
	assert.Equal(t, "Er geht zum Haus", studyLineText(line))
	var multiwords []sentenceStudyMultiword
	for _, segment := range line.Segments {
		if segment.Multiword != nil {
			multiwords = append(multiwords, *segment.Multiword)
		}
	}
	require.Len(t, multiwords, 1)
	assert.Equal(t, "zum", multiwords[0].Text)
	require.Len(t, multiwords[0].Words, 2)
	assert.Equal(t, "zu", multiwords[0].Words[0].Text)
	assert.Equal(t, "dem", multiwords[0].Words[1].Text)
	assert.Equal(t, "SG.N.DAT", sentenceStudyWordLabels(multiwords[0].Words[1]))
}

func TestSentenceStudyLineWithoutMultiwordTokensDegradesSharedSpansAsBefore(t *testing.T) {
	t.Parallel()
	line := alignSentenceStudy(zumSentence())

	assert.True(t, line.Degraded)
	assert.Equal(t, "Er geht zum Haus", studyLineText(line))
}

func TestSentenceStudyLineIgnoresAMultiwordTokenThatDoesNotMatchTheSource(t *testing.T) {
	t.Parallel()
	line := alignSentenceStudy(zumSentence(domain.SentenceStudyMultiwordToken{FirstWord: 2, LastWord: 3, WrittenForm: "zur", StartOffset: 8, EndOffset: 11}))

	assert.True(t, line.Degraded)
	for _, segment := range line.Segments {
		assert.Nil(t, segment.Multiword)
	}
}

// studyLineText returns the source text the line shows, written forms once.
func studyLineText(line sentenceStudyLine) string {
	text := ""
	for _, segment := range line.Segments {
		switch {
		case segment.Word != nil:
			text += segment.Word.Text
		case segment.Multiword != nil:
			text += segment.Multiword.Text
		default:
			text += segment.Text
		}
	}
	return text
}
