package webapp

import "github.com/justin-hayes/mouseion/internal/domain"

// PillTone is a Status pill's colour. Each Book state group has one look
// (doc/design/redesign/HANDOFF.md, Book states): the Fine group is blue for
// Started, green for Read and neutral for To Read and On hold; Wait and
// Updates are blue; Maybe stuck is amber or red; Retry is red, with a failed
// re-analysis amber; Dead end and Stopped are neutral; a withdrawn preparation
// is grey.
type PillTone string

const (
	PillBlue    PillTone = "blue"
	PillGreen   PillTone = "green"
	PillNeutral PillTone = "neutral"
	PillAmber   PillTone = "amber"
	PillRed     PillTone = "red"
	PillGrey    PillTone = "grey"
)

func statusPillClass(tone PillTone) string {
	switch tone {
	case PillBlue, PillGreen, PillAmber, PillRed, PillGrey:
		return "status-pill status-pill--" + string(tone)
	case PillNeutral:
		return "status-pill status-pill--neutral"
	default:
		// Unknown tones use the neutral look.
		return "status-pill status-pill--neutral"
	}
}

// readingStatusPillTone is the Fine-group colour of a Book's Reading status:
// blue while Started, green once Read, neutral for To Read and On hold.
func readingStatusPillTone(bucket domain.MyBookBucket) PillTone {
	switch bucket {
	case domain.MyBookBucketStarted:
		return PillBlue
	case domain.MyBookBucketRead:
		return PillGreen
	case domain.MyBookBucketOnHold, domain.MyBookBucketToRead, domain.MyBookBucketNone:
		return PillNeutral
	default:
		return PillNeutral
	}
}
