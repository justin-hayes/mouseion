package domain

import (
	"fmt"
	"sort"
)

// SpreadStudyDayPlanItems places a day's plan entries around its recognition
// reviews and assigns their initial sparse positions (ADR 0193 §3, §4). The
// reviews are anchors in due order. The non-review entries are combined by
// round-robin across kinds in the fixed tie order new-word,
// production-review, first-production, each kind keeping its order. For R
// reviews and K combined entries, entry e_j follows ceil((j+1)*R/(K+1))
// reviews, entries whose gap coincides keeping combined order; with no reviews
// the entries are emitted in order, and with no entries the reviews are. The
// output position of index i is int64(i) << 32, leaving bigint gaps so a later
// re-spread can insert between reviews without moving them.
func SpreadStudyDayPlanItems(reviews, newWords, productionReviews, firstProductions []StudyDayPlanItem) []StudyDayPlanItem {
	entries := combineStudyDayPlanNonReviews(newWords, productionReviews, firstProductions)
	out := make([]StudyDayPlanItem, 0, len(reviews)+len(entries))
	assign := func(item StudyDayPlanItem) {
		item.Position = int64(len(out)) << 32
		out = append(out, item)
	}
	if len(reviews) == 0 {
		for _, entry := range entries {
			assign(entry)
		}
		return out
	}
	if len(entries) == 0 {
		for _, review := range reviews {
			assign(review)
		}
		return out
	}
	reviewIndex := 0
	R, K := len(reviews), len(entries)
	for j, entry := range entries {
		gap := ((j+1)*R + K) / (K + 1) // ceiling division, denominator K+1
		for reviewIndex < gap && reviewIndex < len(reviews) {
			assign(reviews[reviewIndex])
			reviewIndex++
		}
		assign(entry)
	}
	for reviewIndex < len(reviews) {
		assign(reviews[reviewIndex])
		reviewIndex++
	}
	return out
}

// combineStudyDayPlanNonReviews orders the non-review entries round-robin
// across kinds in the fixed tie order new-word, production-review,
// first-production, preserving each kind's internal order.
func combineStudyDayPlanNonReviews(newWords, productionReviews, firstProductions []StudyDayPlanItem) []StudyDayPlanItem {
	byKind := [][]StudyDayPlanItem{newWords, productionReviews, firstProductions}
	combined := make([]StudyDayPlanItem, 0, len(newWords)+len(productionReviews)+len(firstProductions))
	for index := 0; ; index++ {
		added := false
		for _, kindItems := range byKind {
			if index < len(kindItems) {
				combined = append(combined, kindItems[index])
				added = true
			}
		}
		if !added {
			return combined
		}
	}
}

// RespreadStudyDayPlanItems places the plan's active unseen non-review entries
// around its remaining recognition reviews and returns every entry in position
// order (ADR 0193 §4, §6). Recognition reviews that are still active and unseen
// are anchors: their order and positions stay fixed. Shown, completed and
// removed entries are history and keep their positions too, so a re-spread
// never reuses a history position. The active unseen non-review entries are
// combined by round-robin across kinds in the fixed tie order new-word,
// production-review, first-production, each kind keeping its existing order,
// and placed by the same spread rule as SpreadStudyDayPlanItems: entry j of K
// follows ceil((j+1)*R/(K+1)) review anchors for R anchors. Entries are placed
// in the free integer positions of each gap; an old dense or exhausted gap
// spills to the next feasible gap and finally appends after the last anchor,
// never renumbering an anchor. With no review anchors the entries follow the
// frozen entries in order. Invalid or duplicate input positions are refused.
//
//nolint:funlen,gocognit // one pass validates, freezes anchors and history, and spreads the tail.
func RespreadStudyDayPlanItems(items []StudyDayPlanItem) ([]StudyDayPlanItem, error) {
	out := append([]StudyDayPlanItem(nil), items...)
	if len(out) == 0 {
		return out, nil
	}
	seenPositions := make(map[int64]bool, len(out))
	for _, item := range out {
		if item.Position < 0 {
			return nil, fmt.Errorf("respread study day plan items: negative position %d", item.Position)
		}
		if seenPositions[item.Position] {
			return nil, fmt.Errorf("respread study day plan items: duplicate position %d", item.Position)
		}
		seenPositions[item.Position] = true
	}

	occupied := make(map[int64]bool, len(out))
	byKind := make([][]int, 3)
	anchors := make([]int, 0, len(out))
	for index, item := range out {
		if studyDayPlanItemRespreads(item) {
			switch item.Kind {
			case StudyDayPlanReview:
				occupied[item.Position] = true
			case StudyDayPlanNewWord:
				byKind[0] = append(byKind[0], index)
			case StudyDayPlanProductionReview:
				byKind[1] = append(byKind[1], index)
			case StudyDayPlanFirstProduction:
				byKind[2] = append(byKind[2], index)
			default:
				occupied[item.Position] = true
			}
			continue
		}
		occupied[item.Position] = true
		if item.Kind == StudyDayPlanReview && item.Active() && item.ShownAt.IsZero() {
			anchors = append(anchors, index)
		}
	}
	if len(byKind[0])+len(byKind[1])+len(byKind[2]) == 0 {
		return out, nil
	}
	for _, group := range byKind {
		sort.SliceStable(group, func(i, j int) bool {
			if out[group[i]].Position != out[group[j]].Position {
				return out[group[i]].Position < out[group[j]].Position
			}
			return group[i] < group[j]
		})
	}
	combined := combineStudyDayPlanItemIndexes(byKind)
	sort.SliceStable(anchors, func(i, j int) bool { return out[anchors[i]].Position < out[anchors[j]].Position })

	if len(anchors) == 0 {
		lower := int64(-1)
		for position := range occupied {
			if position > lower {
				lower = position
			}
		}
		assignRespreadTail(out, combined, lower, occupied)
		return sortedStudyDayPlanItems(out), nil
	}

	R, K := len(anchors), len(combined)
	var tail []int
	spilled := false
	for j := 0; j < K; {
		gap := ((j+1)*R + K) / (K + 1)
		start := j
		for j < K && ((j+1)*R+K)/(K+1) == gap {
			j++
		}
		entries := combined[start:j]
		if spilled || gap >= R {
			tail = append(tail, entries...)
			continue
		}
		lo, hi := out[anchors[gap-1]].Position, out[anchors[gap]].Position
		if hi <= lo {
			tail = append(tail, entries...)
			continue
		}
		if spill := assignRespreadGap(out, entries, lo, hi, occupied); len(spill) > 0 {
			tail = append(tail, spill...)
			spilled = true
		}
	}
	assignRespreadTail(out, tail, out[anchors[R-1]].Position, occupied)
	return sortedStudyDayPlanItems(out), nil
}

func studyDayPlanItemRespreads(item StudyDayPlanItem) bool {
	if item.Kind == StudyDayPlanReview || !item.Active() || item.ReturnsAfter != nil {
		return false
	}
	return item.ShownAt.IsZero()
}

func combineStudyDayPlanItemIndexes(byKind [][]int) []int {
	combined := make([]int, 0, len(byKind[0])+len(byKind[1])+len(byKind[2]))
	for index := 0; ; index++ {
		added := false
		for _, group := range byKind {
			if index < len(group) {
				combined = append(combined, group[index])
				added = true
			}
		}
		if !added {
			return combined
		}
	}
}

// assignRespreadGap places entries in the free integer positions strictly
// between lo and hi. Entries that cannot fit before hi are returned to spill to
// the next feasible gap.
func assignRespreadGap(items []StudyDayPlanItem, entries []int, lo, hi int64, occupied map[int64]bool) []int {
	var spill []int
	span := hi - lo
	previous := lo
	for i, index := range entries {
		target := lo + int64(i+1)*span/int64(len(entries)+1)
		if target <= previous {
			target = previous + 1
		}
		for target < hi && occupied[target] {
			target++
		}
		if target >= hi {
			spill = append(spill, entries[i:]...)
			return spill
		}
		items[index].Position = target
		occupied[target] = true
		previous = target
	}
	return spill
}

// assignRespreadTail places entries after lower, using the sparse gap step and
// avoiding occupied positions. A negative lower means no anchor or frozen
// entry yet: the entries take the initial sparse positions.
func assignRespreadTail(items []StudyDayPlanItem, entries []int, lower int64, occupied map[int64]bool) {
	for i, index := range entries {
		var position int64
		if lower < 0 {
			position = int64(i) << 32
		} else {
			position = lower + int64(i+1)<<32
		}
		for occupied[position] {
			position++
		}
		items[index].Position = position
		occupied[position] = true
	}
}

func sortedStudyDayPlanItems(items []StudyDayPlanItem) []StudyDayPlanItem {
	sort.SliceStable(items, func(i, j int) bool { return items[i].Position < items[j].Position })
	return items
}
