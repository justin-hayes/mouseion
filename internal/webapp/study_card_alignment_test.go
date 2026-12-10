package webapp

import (
	"strings"
	"testing"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/require"
)

// studyAlignmentCard is Today's card for a sentence whose stored translation
// carries the given English target alignment.
func studyAlignmentCard(targets []string, showAnswer bool) studyPageView {
	progress := domain.StudyProgress{
		ID: "p-1", StudyItem: domain.WordItem("de", "haus", "NOUN", ""), LearnedMeaning: "house",
		Memory: domain.StudyMemory{State: domain.StudyStateNew},
	}
	face := newCardFace("de", progress, "Anna ist nicht mit dem Haus hier.", "Haus", "Anna is not with the haus.", targets, showAnswer)
	return studyPageView{
		Language: "de", LanguageLabel: "German", Available: true,
		Card: &studyCardView{cardFace: face, ProgressID: "p-1", MaterialID: "m-1", Introduction: true},
	}
}

// An alignment that does not validate leaves the translation plain: the card
// never guesses which word the translation meant to emphasise.
func TestStudyCardLeavesAnInvalidEnglishTargetAlignmentUnemphasised(t *testing.T) {
	t.Parallel()
	page := renderStudyPage(t, studyAlignmentCard([]string{"missing"}, true))
	require.Contains(t, page, "Anna is not with the haus.", "the translation is shown plain")
	require.NotContains(t, page, "<mark>haus</mark>", "an unusable alignment is never guessed")
}

// The translation's emphasis appears only on the answer side, never on the
// question side, and stays once the answer is revealed.
func TestStudyRecognitionCardEmphasisesItsEnglishTargetOnlyOnTheAnswerSide(t *testing.T) {
	t.Parallel()
	question := renderStudyPage(t, studyAlignmentCard([]string{"haus"}, false))
	answerStart := strings.Index(question, `<div class="study-card__back" data-study-answer hidden>`)
	require.NotEqual(t, -1, answerStart, "the card has a hidden answer region")
	require.NotContains(t, question[:answerStart], "<mark>haus</mark>", "the question side never emphasises the translation")
	require.Contains(t, question[answerStart:], "<mark>haus</mark>", "the hidden answer side emphasises the English target alignment")

	revealed := renderStudyPage(t, studyAlignmentCard([]string{"haus"}, true))
	require.Contains(t, revealed, "<mark>haus</mark>", "the revealed answer keeps the emphasis")
}
