package domain

// UpcomingMinCount is how often a word must come up in a Started Book's
// upcoming text before it leads the Study stream (spec #3261, tier 2).
const UpcomingMinCount = 2

// UpcomingHorizon is how many word tokens after its Reading position a Book's
// upcoming text holds. It counts the occurrences that count towards Personal
// analyzed-Book occurrences, so punctuation, non-vocabulary and excluded tokens
// do not use it up.
const UpcomingHorizon = 15000

// StudyTier is where the New-word stream placed an item (spec #3261). Boosts
// lead until Spec B retires them; the reading tiers follow in order, and tier 5
// is today's frequency order. Later tickets fill the gaps: tier 1 is an
// upcoming word looked up in the Current reading, tier 3 another Started Book,
// and tier 4 a word looked up repeatedly.
type StudyTier int

const (
	// StudyTierBoost is an item an active Boost placed.
	StudyTierBoost StudyTier = 0
	// StudyTierUpcomingCurrent is tier 2: upcoming at least UpcomingMinCount
	// times in the Current reading.
	StudyTierUpcomingCurrent StudyTier = 2
	// StudyTierFrequency is tier 5: today's frequency order.
	StudyTierFrequency StudyTier = 5
)

// StudyPlacement is where the stream placed one item and the evidence behind its
// New-word reason.
type StudyPlacement struct {
	Tier StudyTier
	// UpcomingCount is the item's count in the upcoming text that placed it.
	UpcomingCount int
	// BookID is the Book whose upcoming text placed it; empty for a Boost or
	// frequency placement.
	BookID string
}

// StudyUnreadPart is where one Started Book's unread part starts, in reading
// order. Study material is never prepared from it: a new word or Idiom waits
// until its Reading position moves past a passing sentence (spec #3261).
type StudyUnreadPart struct {
	BookID string
	// StartBookOffset is the Book-absolute offset of the first unread token.
	StartBookOffset int64
}

// StudyReadingSignals are the reading facts that place new words in tiers. They
// are read from the store and order the stream without reading any stored state
// here. Later tickets add the other Started Books' upcoming counts and the
// Lookup counts (tiers 1, 3 and 4).
type StudyReadingSignals struct {
	// CurrentBookID is the Current reading in the Study language, empty when
	// there is none or it is in another language.
	CurrentBookID string
	// UpcomingCurrent is each word's count in the Current reading's upcoming
	// text.
	UpcomingCurrent map[StudyItem]int
	// Unread are every Started Book's unread-part start, whether or not it has
	// an anchor.
	Unread []StudyUnreadPart
}

// StudyPlacementOf is where the signals place one item: tier 2 when a word comes
// up at least UpcomingMinCount times in the Current reading, otherwise today's
// frequency tier. A Boost and tier 5 placement both show no New-word reason; the
// caller tells a Boost's place from the stream's Boost list.
func StudyPlacementOf(item StudyItem, signals StudyReadingSignals) StudyPlacement {
	if !item.IsIdiom() && signals.CurrentBookID != "" {
		if count := signals.UpcomingCurrent[item]; count >= UpcomingMinCount {
			return StudyPlacement{Tier: StudyTierUpcomingCurrent, UpcomingCount: count, BookID: signals.CurrentBookID}
		}
	}
	return StudyPlacement{Tier: StudyTierFrequency}
}

// StudyOrder is the ordered stream with where each item was placed.
type StudyOrder struct {
	Candidates []StudyCandidate
	// Placements is each candidate's placement by item. A candidate an active
	// Boost placed is StudyTierBoost.
	Placements map[StudyItem]StudyPlacement
}
