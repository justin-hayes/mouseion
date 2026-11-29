package domain

import (
	"cmp"
	"errors"
	"slices"
	"strings"
)

// StudyPriorityLanguage is one listed study language as the ordering rule sees
// it (ADR 0145). Position is the learner's place for it; zero means not placed.
type StudyPriorityLanguage struct {
	Language string
	// Name is what ties and unplaced languages are ordered by.
	Name string
	// Served is whether Study serves the language.
	Served   bool
	Status   StudyStatus
	Position int
}

// StudyPriorityGroup is the part of the order a language belongs to; a move
// never leaves it.
type StudyPriorityGroup int

const (
	// StudyPriorityActive is served languages that are not Paused.
	StudyPriorityActive StudyPriorityGroup = iota
	StudyPriorityPaused
	// StudyPriorityUnserved is languages Study does not serve.
	StudyPriorityUnserved
)

// Group is the group the language belongs to.
func (l StudyPriorityLanguage) Group() StudyPriorityGroup {
	switch {
	case !l.Served:
		return StudyPriorityUnserved
	case l.Status == StudyStatusPaused:
		return StudyPriorityPaused
	default:
		return StudyPriorityActive
	}
}

// OrderStudyPriority is the order the Study overview lists languages in: served
// languages that are not Paused, then the Paused ones, then languages Study
// does not serve. In the first two groups the placed languages come first by
// position, ties and unplaced languages by name; the last group is by name.
// Positions are relative, so gaps do not matter. The input is left alone.
func OrderStudyPriority(languages []StudyPriorityLanguage) []StudyPriorityLanguage {
	ordered := slices.Clone(languages)
	slices.SortFunc(ordered, func(a, b StudyPriorityLanguage) int {
		if c := cmp.Compare(a.Group(), b.Group()); c != 0 {
			return c
		}
		if a.Group() != StudyPriorityUnserved {
			if c := cmp.Compare(unplacedLast(a.Position), unplacedLast(b.Position)); c != 0 {
				return c
			}
		}
		return compareStudyPriorityNames(a, b)
	})
	return ordered
}

// unplacedLast sorts a zero position after every placed one.
func unplacedLast(position int) int {
	if position == 0 {
		return int(^uint(0) >> 1)
	}
	return position
}

// StudyMove is a direction the learner moves a language in.
type StudyMove string

const (
	StudyMoveUp   StudyMove = "up"
	StudyMoveDown StudyMove = "down"
)

// ParseStudyMove reads a submitted direction; ok is false for any other value.
func ParseStudyMove(value string) (move StudyMove, ok bool) {
	switch StudyMove(value) {
	case StudyMoveUp, StudyMoveDown:
		return StudyMove(value), true
	default:
		return "", false
	}
}

// Why a move is refused.
var (
	ErrStudyMoveNotListed = errors.New("the language is not one of the study languages")
	ErrStudyMoveUnserved  = errors.New("study does not serve the language")
	ErrStudyMoveAtEnd     = errors.New("the language is already at that end of its group")
)

// StudyMoveResult is a move that can be saved.
type StudyMoveResult struct {
	// Positions are the positions to record; every other language keeps its own.
	Positions map[string]int
}

// MoveStudyPriority swaps the language with its neighbour in its group.
// ordered is OrderStudyPriority's result. When any language in the group is
// unplaced or two share a position, every served language, in both groups, is
// first placed 1..n in one order (placed by position, then unplaced by name,
// ties by name, group ignored). Restricted to either group that order is the
// displayed one, and the languages keep their places across the groups, so a
// language that later changes group lands where it was shown.
func MoveStudyPriority(ordered []StudyPriorityLanguage, language string, move StudyMove) (StudyMoveResult, error) {
	at := slices.IndexFunc(ordered, func(l StudyPriorityLanguage) bool { return l.Language == language })
	if at < 0 {
		return StudyMoveResult{}, ErrStudyMoveNotListed
	}
	group := ordered[at].Group()
	if group == StudyPriorityUnserved {
		return StudyMoveResult{}, ErrStudyMoveUnserved
	}
	members := studyPriorityMembers(ordered, group)
	index := slices.IndexFunc(members, func(l StudyPriorityLanguage) bool { return l.Language == language })
	neighbour := index - 1
	if move == StudyMoveDown {
		neighbour = index + 1
	}
	if neighbour < 0 || neighbour >= len(members) {
		return StudyMoveResult{}, ErrStudyMoveAtEnd
	}
	changed := map[string]int{}
	positions := map[string]int{}
	for _, l := range members {
		positions[l.Language] = l.Position
	}
	if !studyPositionsDistinct(members) {
		positions = map[string]int{}
		for i, l := range studyPriorityGlobalOrder(ordered) {
			positions[l.Language] = i + 1
			changed[l.Language] = i + 1
		}
	}
	a, b := members[index].Language, members[neighbour].Language
	positions[a], positions[b] = positions[b], positions[a]
	changed[a], changed[b] = positions[a], positions[b]
	return StudyMoveResult{Positions: changed}, nil
}

// studyPriorityGlobalOrder is the served languages of every group in one
// order: placed by position, then unplaced, ties by name.
func studyPriorityGlobalOrder(ordered []StudyPriorityLanguage) []StudyPriorityLanguage {
	var served []StudyPriorityLanguage
	for _, l := range ordered {
		if l.Group() != StudyPriorityUnserved {
			served = append(served, l)
		}
	}
	slices.SortFunc(served, func(a, b StudyPriorityLanguage) int {
		return cmp.Or(cmp.Compare(unplacedLast(a.Position), unplacedLast(b.Position)), compareStudyPriorityNames(a, b))
	})
	return served
}

func compareStudyPriorityNames(a, b StudyPriorityLanguage) int {
	return cmp.Or(cmp.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)), cmp.Compare(a.Language, b.Language))
}

// studyPriorityMembers is the languages of one group, in displayed order.
func studyPriorityMembers(ordered []StudyPriorityLanguage, group StudyPriorityGroup) []StudyPriorityLanguage {
	var members []StudyPriorityLanguage
	for _, l := range ordered {
		if l.Group() == group {
			members = append(members, l)
		}
	}
	return members
}

// studyPositionsDistinct is whether every language, in displayed order, is
// placed at a position that differs from the one before it.
func studyPositionsDistinct(members []StudyPriorityLanguage) bool {
	for i, l := range members {
		if l.Position == 0 || (i > 0 && l.Position == members[i-1].Position) {
			return false
		}
	}
	return true
}
