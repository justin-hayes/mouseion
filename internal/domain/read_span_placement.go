package domain

// ReadSpanUnplacedReason is why a Read span has no placement in the Book's
// current analysis.
type ReadSpanUnplacedReason string

const (
	// ReadSpanNoLink: the span's Document digest is linked to no Book.
	ReadSpanNoLink ReadSpanUnplacedReason = "no_link"
	// ReadSpanAnotherFile: the analysis's content revision does not accept the
	// span's Document digest (ADR 0149).
	ReadSpanAnotherFile ReadSpanUnplacedReason = "another_file"
	// ReadSpanNoAnalysis: the Book has no completed analysis in effect.
	ReadSpanNoAnalysis ReadSpanUnplacedReason = "no_analysis"
	// ReadSpanOutsideAnalysedText: the span falls in text the analysis leaves
	// out, such as an unselected unit.
	ReadSpanOutsideAnalysedText ReadSpanUnplacedReason = "outside_analysed_text"
	// ReadSpanTooCoarse: an end could be placed only to its unit.
	ReadSpanTooCoarse ReadSpanUnplacedReason = "too_coarse"
	// ReadSpanEndsOutOfOrder: the placed start is at or after the placed end.
	ReadSpanEndsOutOfOrder ReadSpanUnplacedReason = "ends_out_of_order"
)

// ReadSpanUnplacedCount is how many of a Book's Read spans are unplaced for one
// reason in its current analysis.
type ReadSpanUnplacedCount struct {
	Reason ReadSpanUnplacedReason
	Count  int
}

// BookReadSpans is what Book detail says about a Book's Read spans: how many are
// unplaced in its current analysis, by reason. Spans still waiting for placement
// are not counted.
type BookReadSpans struct {
	Unplaced []ReadSpanUnplacedCount
}
