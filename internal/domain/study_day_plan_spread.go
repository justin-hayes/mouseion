package domain

import (
	"errors"
	"fmt"
	"sort"
)

// ErrDuplicateStudyDayPlanIdentity reports two entries with the same plan
// identity: one kind of one item may appear at most once in a plan (ADR 0193
// §11).
var ErrDuplicateStudyDayPlanIdentity = errors.New("study: duplicate daily plan item identity")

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

// indexedStudyDayPlanItem keeps an entry with its input order so moves and
// ties stay deterministic.
type indexedStudyDayPlanItem struct {
	item  StudyDayPlanItem
	index int
}

// RespreadStudyDayPlanItems spreads a plan's active unshown new-word and
// Production entries evenly again over the rest of the session, using the same
// spread and tie order as making a plan (ADR 0193 §4, §6, §7). Recognition
// reviews and every shown, completed or removed entry keep their exact
// positions and relative order; each movable kind keeps its order. Movable
// entries are placed in the free gaps between fixed entries, evenly inside a
// finite gap. An old dense or exhausted gap overflows into the next feasible
// gap, and entries with no gap left are appended after the last fixed entry;
// anchors are never renumbered. Duplicate plan identities are refused.
//
//nolint:gocognit // one entry pass identifies fixed, movable and anchor entries, then assigns positions.
func RespreadStudyDayPlanItems(items []StudyDayPlanItem) ([]StudyDayPlanItem, error) {
	indexed := make([]indexedStudyDayPlanItem, len(items))
	seen := make(map[studyDayPlanIdentityKey]bool, len(items))
	seenPositions := make(map[int64]bool, len(items))
	for i, item := range items {
		key := studyDayPlanIdentityOfItem(item)
		if seen[key] {
			return nil, ErrDuplicateStudyDayPlanIdentity
		}
		seen[key] = true
		if item.Position < 0 {
			return nil, fmt.Errorf("respread study day plan items: negative position %d", item.Position)
		}
		if seenPositions[item.Position] {
			return nil, fmt.Errorf("respread study day plan items: duplicate position %d", item.Position)
		}
		seenPositions[item.Position] = true
		indexed[i] = indexedStudyDayPlanItem{item: item, index: i}
	}
	if len(indexed) == 0 {
		return []StudyDayPlanItem{}, nil
	}
	var fixed []indexedStudyDayPlanItem
	newWords := make([]indexedStudyDayPlanItem, 0, len(indexed))
	productionReviews := make([]indexedStudyDayPlanItem, 0, len(indexed))
	firstProductions := make([]indexedStudyDayPlanItem, 0, len(indexed))
	for _, entry := range indexed {
		if !respreadableStudyDayPlanItem(entry.item) {
			fixed = append(fixed, entry)
			continue
		}
		switch entry.item.Kind {
		case StudyDayPlanReview:
			// Reviews are fixed and never reach here.
		case StudyDayPlanNewWord:
			newWords = append(newWords, entry)
		case StudyDayPlanProductionReview:
			productionReviews = append(productionReviews, entry)
		case StudyDayPlanFirstProduction:
			firstProductions = append(firstProductions, entry)
		}
	}
	if len(newWords)+len(productionReviews)+len(firstProductions) == 0 {
		return sortStudyDayPlanEntries(fixed), nil
	}
	sortIndexedByPosition(fixed)
	sortIndexedByPosition(newWords)
	sortIndexedByPosition(productionReviews)
	sortIndexedByPosition(firstProductions)
	combined := combineIndexedStudyDayPlanEntries(newWords, productionReviews, firstProductions)

	reviewFixedIndices := make([]int, 0, len(fixed))
	for i, entry := range fixed {
		if entry.item.Kind == StudyDayPlanReview && entry.item.Active() && entry.item.ShownAt.IsZero() {
			reviewFixedIndices = append(reviewFixedIndices, i)
		}
	}
	desiredGaps := make([]int, len(combined))
	if len(reviewFixedIndices) == 0 {
		for i := range desiredGaps {
			desiredGaps[i] = len(fixed)
		}
	} else {
		R, K := len(reviewFixedIndices), len(combined)
		for j := range combined {
			gapReviews := ((j+1)*R + K) / (K + 1)
			if gapReviews >= R {
				desiredGaps[j] = len(fixed)
			} else {
				desiredGaps[j] = reviewFixedIndices[gapReviews]
			}
		}
	}
	positions := respreadAssignPositions(fixed, desiredGaps, len(combined))
	entries := make([]indexedStudyDayPlanItem, 0, len(indexed))
	entries = append(entries, fixed...)
	for i, entry := range combined {
		entry.item.Position = positions[i]
		entries = append(entries, entry)
	}
	return sortStudyDayPlanEntries(entries), nil
}

func respreadableStudyDayPlanItem(item StudyDayPlanItem) bool {
	if !item.Active() || !item.ShownAt.IsZero() || item.ReturnsAfter != nil {
		return false
	}
	switch item.Kind {
	case StudyDayPlanReview:
		return false
	case StudyDayPlanNewWord, StudyDayPlanProductionReview, StudyDayPlanFirstProduction:
		return true
	}
	return false
}

func sortIndexedByPosition(entries []indexedStudyDayPlanItem) {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].item.Position != entries[j].item.Position {
			return entries[i].item.Position < entries[j].item.Position
		}
		return entries[i].index < entries[j].index
	})
}

func sortStudyDayPlanEntries(entries []indexedStudyDayPlanItem) []StudyDayPlanItem {
	sort.SliceStable(entries, func(i, j int) bool {
		if entries[i].item.Position != entries[j].item.Position {
			return entries[i].item.Position < entries[j].item.Position
		}
		return entries[i].index < entries[j].index
	})
	out := make([]StudyDayPlanItem, len(entries))
	for i, entry := range entries {
		out[i] = entry.item
	}
	return out
}

func combineIndexedStudyDayPlanEntries(newWords, productionReviews, firstProductions []indexedStudyDayPlanItem) []indexedStudyDayPlanItem {
	byKind := [][]indexedStudyDayPlanItem{newWords, productionReviews, firstProductions}
	combined := make([]indexedStudyDayPlanItem, 0, len(newWords)+len(productionReviews)+len(firstProductions))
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

// respreadAssignPositions assigns each combined entry a position in its
// desired fixed gap, overflowing an exhausted gap into the next and appending
// beyond the last anchor.
//
//nolint:gocognit // gap capacity, overflow and dense fallback live in one assignment pass.
func respreadAssignPositions(fixed []indexedStudyDayPlanItem, desiredGaps []int, count int) []int64 {
	fixedPositions := make([]int64, len(fixed))
	for i, entry := range fixed {
		fixedPositions[i] = entry.item.Position
	}
	buckets := make([][]int, len(fixed)+1)
	for i, gap := range desiredGaps {
		if gap < 0 || gap > len(fixed) {
			gap = len(fixed)
		}
		buckets[gap] = append(buckets[gap], i)
	}
	positions := make([]int64, count)
	var overflow []int
	for gap := 0; gap <= len(fixed); gap++ {
		queue := make([]int, 0, len(overflow)+len(buckets[gap]))
		queue = append(queue, overflow...)
		queue = append(queue, buckets[gap]...)
		if gap == len(fixed) {
			var base int64
			var start int64
			if gap > 0 {
				base = fixedPositions[gap-1]
				start = 1
			}
			for i, entryIndex := range queue {
				positions[entryIndex] = base + (int64(i)+start)<<32
			}
			overflow = nil
			continue
		}
		low := int64(0)
		if gap > 0 {
			low = fixedPositions[gap-1] + 1
		}
		high := fixedPositions[gap] - 1
		if high < low {
			overflow = queue
			continue
		}
		capacity := high - low + 1
		place := len(queue)
		if capacity < int64(place) {
			place = int(capacity)
		}
		if place > 0 {
			positions = distributeRespreadPositions(positions, queue[:place], low, capacity)
		}
		overflow = queue[place:]
	}
	return positions
}

// distributeRespreadPositions spreads the entries evenly in [low, low+capacity-1]
// without multiplying capacities that could overflow an int64.
func distributeRespreadPositions(positions []int64, entries []int, low, capacity int64) []int64 {
	parts := int64(len(entries) + 1)
	quotient, remainder := capacity/parts, capacity%parts
	for i, entryIndex := range entries {
		step := int64(i + 1)
		offset := quotient*step + (remainder*step)/parts
		positions[entryIndex] = low + offset
	}
	return positions
}

// studyDayPlanIdentityKey is one plan entry's stored identity without its
// language (the plan owns it).
type studyDayPlanIdentityKey struct {
	kind      StudyDayPlanItemKind
	itemKind  StudyItemKind
	lemma     string
	upos      UPOS
	discourse string
}

func studyDayPlanIdentityOfItem(item StudyDayPlanItem) studyDayPlanIdentityKey {
	return studyDayPlanIdentityKey{
		kind: item.Kind, itemKind: item.Item.ItemKind,
		lemma: item.Item.CanonicalLemma, upos: item.Item.UPOS, discourse: item.Item.LexicalDiscriminator,
	}
}
