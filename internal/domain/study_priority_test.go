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

func TestOrderStudyPriority(t *testing.T) {
	t.Run("placed before unplaced and unplaced by name", func(t *testing.T) {
		assert.Equal(t, []string{"it", "el", "de", "fr"}, order(lang("fr", 0), lang("de", 0), lang("el", 5), lang("it", 2)))
	})
	t.Run("position ties break by name and gaps do not matter", func(t *testing.T) {
		assert.Equal(t, []string{"de", "it", "el"}, order(lang("it", 3), lang("el", 90), lang("de", 3)))
	})
	t.Run("paused after the others and unserved last", func(t *testing.T) {
		paused := lang("de", 1)
		paused.Status = StudyStatusPaused
		unserved := lang("aa", 1)
		unserved.Served = false
		maintaining := lang("zz", 0)
		maintaining.Status = StudyStatusMaintaining
		assert.Equal(t, []string{"zz", "de", "aa"}, order(unserved, paused, maintaining))
	})
	t.Run("paused and unserved keep their own rules", func(t *testing.T) {
		a, b, c := lang("fr", 1), lang("de", 2), lang("it", 0)
		for _, l := range []*StudyPriorityLanguage{&a, &b, &c} {
			l.Status = StudyStatusPaused
		}
		assert.Equal(t, []string{"fr", "de", "it"}, order(a, b, c), "the Paused group is placed then by name")
		x, y := lang("it", 1), lang("de", 9)
		x.Served, y.Served = false, false
		assert.Equal(t, []string{"de", "it"}, order(x, y), "unserved languages ignore positions")
	})
	t.Run("does not change its input", func(t *testing.T) {
		input := []StudyPriorityLanguage{lang("b", 0), lang("a", 0)}
		OrderStudyPriority(input)
		assert.Equal(t, "b", input[0].Language)
	})
}

func paused(l StudyPriorityLanguage) StudyPriorityLanguage {
	l.Status = StudyStatusPaused
	return l
}

func TestMoveStudyPriority(t *testing.T) {
	t.Run("a placed group swaps only two", func(t *testing.T) {
		ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 10), lang("it", 20), lang("el", 30)})
		result, err := MoveStudyPriority(ordered, "el", StudyMoveUp)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"el": 20, "it": 30}, result.Positions)
	})
	t.Run("an unplaced group is placed, then swapped", func(t *testing.T) {
		ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 0), lang("it", 0), lang("el", 4)})
		result, err := MoveStudyPriority(ordered, "de", StudyMoveUp)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"el": 2, "de": 1, "it": 3}, result.Positions, "el 4 was first, so de swaps with it")
	})
	t.Run("tied positions are placed", func(t *testing.T) {
		ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 3), lang("it", 3)})
		result, err := MoveStudyPriority(ordered, "it", StudyMoveUp)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"it": 1, "de": 2}, result.Positions)
	})
	t.Run("recording places every served language, so the other group's places are kept", func(t *testing.T) {
		ordered := OrderStudyPriority([]StudyPriorityLanguage{
			lang("de", 1), lang("it", 2), paused(lang("el", 3)), paused(lang("ru", 4)), paused(lang("fr", 0)),
		})
		result, err := MoveStudyPriority(ordered, "fr", StudyMoveUp)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"de": 1, "it": 2, "el": 3, "fr": 4, "ru": 5}, result.Positions)
	})
	t.Run("an unserved language is not placed", func(t *testing.T) {
		unserved := lang("aa", 0)
		unserved.Served = false
		ordered := OrderStudyPriority([]StudyPriorityLanguage{unserved, lang("de", 0), lang("it", 0)})
		result, err := MoveStudyPriority(ordered, "it", StudyMoveUp)
		require.NoError(t, err)
		assert.Equal(t, map[string]int{"it": 1, "de": 2}, result.Positions)
	})
	t.Run("stays in its group", func(t *testing.T) {
		ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 1), paused(lang("it", 1))})
		_, err := MoveStudyPriority(ordered, "it", StudyMoveUp)
		require.ErrorIs(t, err, ErrStudyMoveAtEnd)
		_, err = MoveStudyPriority(ordered, "de", StudyMoveDown)
		require.ErrorIs(t, err, ErrStudyMoveAtEnd)
	})
	t.Run("refusals", func(t *testing.T) {
		unserved := lang("xx", 0)
		unserved.Served = false
		ordered := OrderStudyPriority([]StudyPriorityLanguage{lang("de", 0), unserved})
		_, err := MoveStudyPriority(ordered, "xx", StudyMoveUp)
		require.ErrorIs(t, err, ErrStudyMoveUnserved)
		_, err = MoveStudyPriority(ordered, "fr", StudyMoveUp)
		require.ErrorIs(t, err, ErrStudyMoveNotListed)
	})
}

func TestParseStudyMove(t *testing.T) {
	t.Run("a direction", func(t *testing.T) {
		move, ok := ParseStudyMove("down")
		assert.True(t, ok)
		assert.Equal(t, StudyMoveDown, move)
	})
	t.Run("anything else", func(t *testing.T) {
		_, ok := ParseStudyMove("sideways")
		assert.False(t, ok)
	})
}
