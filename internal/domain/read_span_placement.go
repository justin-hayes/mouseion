package domain

import "time"

// ReadSpanUnplacedReason is why a Read span has no placement in the Book's
// current analysis.
type ReadSpanUnplacedReason string

const (
	// ReadSpanAnotherFile: the analysis's content revision does not accept the
	// span's Document digest (ADR 0149).
	ReadSpanAnotherFile ReadSpanUnplacedReason = "another_file"
	// ReadSpanClassicalFile: the span's Document digest belongs to a classical
	// Library file Mouseion generated that is not the Book's current one, or the
	// classical locator cannot align an end of it inside its spine file's slice
	// of the Book's one Reading unit (#3395). The span is kept and left unplaced.
	ReadSpanClassicalFile ReadSpanUnplacedReason = "classical_file"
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

// BookReadSpans is what Book detail says about a Book's Read spans: how many
// have no placed piece in its current analysis, by reason, and how many wait for
// an analysis when it has none. A span with at least one placed piece is not
// counted.
type BookReadSpans struct {
	Unplaced []ReadSpanUnplacedCount
}

// OlderCopyDevice is one Device whose latest report linked to a Book came
// after the Book's current pushed Library file became current, under a
// Document digest the Book's current content revision does not accept. It
// names the Device, when it last reported and how many of its Read spans from
// that digest are unplaced as another file in the Book's current analysis.
type OlderCopyDevice struct {
	DeviceID          string
	DeviceName        string
	LastReportAt      time.Time
	UnplacedReadSpans int
}
