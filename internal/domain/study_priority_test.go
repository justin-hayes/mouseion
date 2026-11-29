package domain

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func lang(code string, position int) StudyPriorityLanguage {
	return StudyPriorityLanguage{Language: code, Name: code, Served: true, Status: StudyStatusAcquiring, Position: position}
}

func order(languages ...StudyPriorityLanguage) []string {
	var codes []string
	for _, l := range OrderStudyPriority(languages) {
		codes = append(codes, l.Language)
	}
	return codes
}

func TestOrderStudyPlacedBeforeUnplacedAndUnplacedByName(t *testing.T) {
	assert.Equal(t, []string{"it", "el", "de", "fr"}, order(lang("fr", 0), lang("de", 0), lang("el", 5), lang("it", 2)))
}

func TestOrderStudyPositionTiesBreakByNameAndGapsDoNotMatter(t *testing.T) {
	assert.Equal(t, []string{"de", "it", "el"}, order(lang("it", 3), lang("el", 90), lang("de", 3)))
}

func TestOrderStudyPausedAfterOthersAndUnservedLast(t *testing.T) {
	paused := lang("de", 1)
	paused.Status = StudyStatusPaused
	unserved := lang("aa", 1)
	unserved.Served = false
	maintaining := lang("zz", 0)
	maintaining.Status = StudyStatusMaintaining
	assert.Equal(t, []string{"zz", "de", "aa"}, order(unserved, paused, maintaining))
}

func TestOrderStudyPausedAndUnservedKeepTheirOwnRules(t *testing.T) {
	a, b, c := lang("fr", 1), lang("de", 2), lang("it", 0)
	for _, l := range []*StudyPriorityLanguage{&a, &b, &c} {
		l.Status = StudyStatusPaused
	}
	assert.Equal(t, []string{"fr", "de", "it"}, order(a, b, c), "the Paused group is placed then by name")
	x, y := lang("it", 1), lang("de", 9)
	x.Served, y.Served = false, false
	assert.Equal(t, []string{"de", "it"}, order(x, y), "unserved languages ignore positions")
}

func TestOrderStudyDoesNotChangeItsInput(t *testing.T) {
	input := []StudyPriorityLanguage{lang("b", 0), lang("a", 0)}
	OrderStudyPriority(input)
	assert.Equal(t, "b", input[0].Language)
}

func TestMoveStudyPriorityPlacedGroupSwapsOnlyTwo(t *testing.T) {
	ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 10), lang("it", 20), lang("el", 30)})
	result, err := MoveStudyPriority(ordered, "el", StudyMoveUp)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"el": 20, "it": 30}, result.Positions)
}

func TestMoveStudyPriorityPlacesAnUnplacedGroupThenSwaps(t *testing.T) {
	ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 0), lang("it", 0), lang("el", 4)})
	result, err := MoveStudyPriority(ordered, "de", StudyMoveUp)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"el": 2, "de": 1, "it": 3}, result.Positions, "el 4 was first, so de swaps with it")
}

func TestMoveStudyPriorityPlacesTiedPositions(t *testing.T) {
	ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 3), lang("it", 3)})
	result, err := MoveStudyPriority(ordered, "it", StudyMoveUp)
	require.NoError(t, err)
	assert.Equal(t, map[string]int{"it": 1, "de": 2}, result.Positions)
}

func TestMoveStudyPriorityStaysInItsGroup(t *testing.T) {
	paused := lang("it", 1)
	paused.Status = StudyStatusPaused
	ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 1), paused})
	_, err := MoveStudyPriority(ordered, "it", StudyMoveUp)
	require.ErrorIs(t, err, ErrStudyMoveAtEnd)
	_, err = MoveStudyPriority(ordered, "de", StudyMoveDown)
	require.ErrorIs(t, err, ErrStudyMoveAtEnd)
}

func TestMoveStudyPriorityRefusals(t *testing.T) {
	unserved := lang("xx", 0)
	unserved.Served = false
	ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 0), unserved})
	_, err := MoveStudyPriority(ordered, "xx", StudyMoveUp)
	require.ErrorIs(t, err, ErrStudyMoveUnserved)
	_, err = MoveStudyPriority(ordered, "fr", StudyMoveUp)
	require.ErrorIs(t, err, ErrStudyMoveNotListed)
}

func TestParseStudyMove(t *testing.T) {
	move, ok := ParseStudyMove("down")
	assert.True(t, ok)
	assert.Equal(t, StudyMoveDown, move)
	_, ok = ParseStudyMove("sideways")
	assert.False(t, ok)
}
