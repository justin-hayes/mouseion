package domain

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
		gap := ((j+1)*R + K) / (K + 1) // rounded-up division gives the ceiling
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
