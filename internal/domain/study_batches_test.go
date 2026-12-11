package domain

import (
	"fmt"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func TestStudyBatchesAllowedFollowsTheForecastThresholds(t *testing.T) {
	cases := []struct{ forecast, allowed int }{
		{0, 3}, {99, 3}, {100, 1}, {149, 1}, {150, 0}, {400, 0},
	}
	for _, tc := range cases {
		assert.Equal(t, tc.allowed, StudyBatchesAllowed(StudyStatusAcquiring, tc.forecast), "forecast %d", tc.forecast)
	}
}

func TestStudyBatchOfferableCapsTheDayByBatchesOffered(t *testing.T) {
	cases := []struct {
		name     string
		ledger   StudyBatchLedger
		forecast int
		want     bool
	}{
		{"first batch of the day", StudyBatchLedger{}, 0, true},
		{"third batch", StudyBatchLedger{Taken: 2}, 0, true},
		{"no fourth batch", StudyBatchLedger{Taken: 3}, 0, false},
		{"a declined batch still counts towards the cap", StudyBatchLedger{Taken: 2, Declined: 1}, 0, true},
		{"offered is not taken", StudyBatchLedger{Offered: 3}, 0, true},
		{"one batch at 100", StudyBatchLedger{}, 100, true},
		{"no second batch at 100", StudyBatchLedger{Taken: 1}, 100, false},
		{"the one batch declined under the brake can still be taken", StudyBatchLedger{Declined: 1}, 100, true},
		{"none at 150", StudyBatchLedger{}, 150, false},
		{"one batch at 99 leaves two more", StudyBatchLedger{Taken: 1}, 99, true},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, StudyBatchOfferable(tc.ledger, StudyStatusAcquiring, tc.forecast))
		})
	}
}

func TestStudyBatchLedgerTakingTheDeclinedBatchConsumesNoOtherBatch(t *testing.T) {
	ledger := StudyBatchLedger{Offered: 1}
	ledger, err := ledger.Decline(3)
	require.NoError(t, err)
	assert.Equal(t, StudyBatchLedger{Offered: 1, Declined: 1}, ledger)
	assert.Equal(t, 1, ledger.OfferNumber(), "the declined batch is still the one on offer")

	for range 3 {
		ledger, err = ledger.Take(3)
		require.NoError(t, err)
	}
	assert.Equal(t, StudyBatchLedger{Offered: 3, Taken: 3}, ledger, "the declined batch was the first taken, so three batches were offered")
	_, err = ledger.Take(3)
	require.ErrorIs(t, err, ErrStudyBatchLimit)
	_, err = ledger.Decline(3)
	require.ErrorIs(t, err, ErrStudyBatchLimit)

	declined, err := StudyBatchLedger{Taken: 1, Offered: 2}.Decline(1)
	require.ErrorIs(t, err, ErrStudyBatchLimit, "the brake allows one batch")
	assert.Zero(t, declined.Declined)
}

func TestStudyForecastCountsReviewsDueOnTheNextStudyDayOrEarlier(t *testing.T) {
	now := berlin(11, 25, 21, 0)
	withdrawn := reviewWord("withdrawn", StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 25, 8, 0))
	withdrawn.Withdrawn = true
	progress := []StudyProgress{
		reviewWord("tomorrow-early", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("tomorrow-evening", StudyStateReview, berlin(11, 26, 20, 0), berlin(11, 20, 8, 0)),
		reviewWord("tomorrow-last-minute", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("overdue", StudyStateReview, berlin(11, 23, 8, 0), berlin(11, 20, 8, 0)),
		reviewWord("repeating-tonight", StudyStateLearning, berlin(11, 25, 21, 10), berlin(11, 25, 21, 0)),
		reviewWord("day-after", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 25, 8, 0)),
		reviewWord("untouched", StudyStateNew, berlin(11, 25, 20, 0), time.Time{}),
		withdrawn,
	}
	assert.Equal(t, 5, StudyForecast(progress, now))
}

func TestStudyForecastUsesTheSameDayBoundaryAsToday(t *testing.T) {
	// 03:00 on 26 November still belongs to the Study day that began on 25 November.
	now := berlin(11, 26, 3, 0)
	progress := []StudyProgress{
		reviewWord("a", StudyStateReview, berlin(11, 26, 4, 0), berlin(11, 20, 8, 0)),
		reviewWord("b", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 20, 8, 0)),
		reviewWord("c", StudyStateReview, berlin(11, 27, 4, 59), berlin(11, 20, 8, 0)),
		reviewWord("d", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 20, 8, 0)),
	}
	assert.Equal(t, 3, StudyForecast(progress, now), "the next Study day began at 05:00 on 26 November and ends at 05:00 on 27 November")
}

func TestStudyForecastReachesTheBrakeThresholds(t *testing.T) {
	now := berlin(11, 25, 12, 0)
	for _, tc := range []struct{ count, allowed int }{{99, 3}, {100, 1}, {149, 1}, {150, 0}} {
		progress := make([]StudyProgress, 0, tc.count)
		for i := range tc.count {
			progress = append(progress, reviewWord(fmt.Sprintf("w%03d", i), StudyStateReview, berlin(11, 26, 9, 0), berlin(11, 25, 8, 0)))
		}
		assert.Equal(t, tc.allowed, StudyBatchesAllowed(StudyStatusAcquiring, StudyForecast(progress, now)), "%d reviews", tc.count)
	}
}

func untouched(lemma string, introduced time.Time) StudyProgress {
	p := reviewWord(lemma, StudyStateNew, introduced, time.Time{})
	p.Memory.Reps, p.IntroducedAt, p.MaterialID = 0, introduced, "material-"+lemma
	return p
}

func TestStudyCarryOverIsTheWordsTakenOnEarlierDaysAndNeverAnswered(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	older := untouched("older", berlin(11, 24, 9, 0))
	newer := untouched("newer", berlin(11, 25, 9, 0))
	today := untouched("today", berlin(11, 26, 5, 0))
	graded := reviewWord("graded", StudyStateReview, berlin(11, 27, 5, 0), berlin(11, 25, 9, 0))
	all := []StudyProgress{newer, today, graded, older}

	carried := StudyCarryOver(all, now)
	require.Len(t, carried, 2)
	assert.Equal(t, []string{"older", "newer"}, []string{carried[0].CanonicalLemma, carried[1].CanonicalLemma})
	pending := StudyUnintroduced(all, now)
	require.Len(t, pending, 1, "only the batch taken today is waiting to be answered")
	assert.Equal(t, "today", pending[0].CanonicalLemma)

	assert.False(t, StudyCardIsDue(older, now), "a carried-over word is held until its batch is taken")
	assert.True(t, StudyCardIsDue(today, now))
	assert.False(t, StudyCardIsDue(newer, berlin(11, 25, 20, 0).Add(-24*time.Hour)), "a word taken later than now is not due")
}

func TestNextStudyBatchLeadsWithTheCarryOverAndFillsFromTheStream(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	carried := []StudyProgress{untouched("alt", berlin(11, 24, 9, 0)), untouched("neu", berlin(11, 25, 9, 0))}
	carried[0].ID, carried[1].ID = "p-alt", "p-neu"
	var ordered []StudyCandidate
	var material []StudyMaterial
	for i := range 12 {
		identity := StudyItem{Language: "de", CanonicalLemma: fmt.Sprintf("w%02d", i), UPOS: "NOUN"}
		ordered = append(ordered, StudyCandidate{StudyItem: identity})
		material = append(material, StudyMaterial{ID: "m" + identity.CanonicalLemma, StudyItem: identity, State: StudyMaterialReady})
	}
	batch := NextStudyBatch(ordered, material, carried, nil, now)
	require.Len(t, batch, StudyBatchSize, "the carry-over counts towards the batch size")
	assert.Equal(t, "p-alt", batch[0].ProgressID)
	assert.Equal(t, "p-neu", batch[1].ProgressID)
	assert.Equal(t, "material-alt", batch[0].MaterialID)
	assert.Empty(t, batch[2].ProgressID)
	assert.Equal(t, "w00", batch[2].CanonicalLemma, "the stream fills the rest")

	var many []StudyProgress
	for i := range 12 {
		many = append(many, untouched(fmt.Sprintf("c%02d", i), berlin(11, 24, 9, i)))
	}
	assert.Len(t, NextStudyBatch(ordered, material, many, nil, now), StudyBatchSize, "a large carry-over still makes one batch")
}

func TestStudyBatchNeedsTheStreamOnlyWhenItCanChangeTheBatch(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	ordered, material := batchStream(3)
	lookup := StudyBatchLookup(material, nil, nil)
	carried := []StudyProgress{untouched("alt", berlin(11, 24, 9, 0))}
	var full []StudyProgress
	for i := range StudyBatchSize {
		full = append(full, untouched(fmt.Sprintf("c%02d", i), berlin(11, 24, 9, i)))
	}

	assert.True(t, StudyBatchNeedsStream(lookup, carried, now), "a ready word fills the room the carry-over leaves")
	assert.False(t, StudyBatchNeedsStream(nil, carried, now), "with no ready word the stream orders nothing")
	assert.False(t, StudyBatchNeedsStream(lookup, full, now), "a full carry-over leaves no room")
	assert.Equal(t, NextStudyBatch(ordered, material, full, nil, now), NextStudyBatch(nil, material, full, nil, now),
		"skipping the stream gives the same batch")
	assert.Equal(t, NextStudyBatch(nil, nil, carried, nil, now), NextStudyBatch(ordered, nil, carried, nil, now),
		"with no ready material the stream adds nothing")
}

func TestStudyBatchIsShortOnlyWhileWordsArePreparing(t *testing.T) {
	assert.True(t, StudyBatchIsShort(make([]StudyBatchItem, 4), 2))
	assert.False(t, StudyBatchIsShort(make([]StudyBatchItem, 4), 0), "a short batch with nothing more coming is not explained")
	assert.False(t, StudyBatchIsShort(make([]StudyBatchItem, StudyBatchSize), 5))
}

func batchStream(n int) (ordered []StudyCandidate, material []StudyMaterial) {
	for i := range n {
		identity := StudyItem{Language: "de", CanonicalLemma: fmt.Sprintf("w%02d", i), UPOS: "NOUN"}
		ordered = append(ordered, StudyCandidate{StudyItem: identity})
		material = append(material, StudyMaterial{ID: "m" + identity.CanonicalLemma, StudyItem: identity, State: StudyMaterialReady})
	}
	return ordered, material
}

func TestNextStudyBatchSkipsHeldWordsAndFillsFromTheNextCandidate(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	ordered, material := batchStream(12)
	held := []StudyItem{ordered[0].StudyItem, ordered[3].StudyItem}

	batch := NextStudyBatch(ordered, material, nil, held, now)

	require.Len(t, batch, StudyBatchSize, "the batch fills from the next candidates")
	var lemmas []string
	for _, item := range batch {
		lemmas = append(lemmas, item.CanonicalLemma)
	}
	assert.Equal(t, []string{"w01", "w02", "w04", "w05", "w06", "w07", "w08", "w09", "w10", "w11"}, lemmas)
	for _, identity := range held {
		assert.NotContains(t, StudyBatchLookup(material, nil, held), identity, "a held word is not read from the stream")
	}
	assert.Len(t, StudyBatchLookup(material, nil, held), 10)
}

func TestAHeldWordIsNotCarriedOverOrWaitingToBeAnswered(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	carried := untouched("alt", berlin(11, 24, 9, 0))
	carried.Held = true
	today := untouched("heute", berlin(11, 26, 5, 0))
	today.Held = true
	other := untouched("neu", berlin(11, 25, 9, 0))
	all := []StudyProgress{carried, today, other}

	require.Len(t, StudyCarryOver(all, now), 1, "a held word does not come back to the front of the stream")
	assert.Equal(t, "neu", StudyCarryOver(all, now)[0].CanonicalLemma)
	assert.Empty(t, StudyUnintroduced(all, now), "a held word does not block the next batch offer")
	ordered, material := batchStream(2)
	for _, word := range NextStudyBatch(ordered, material, all, nil, now) {
		assert.NotEqual(t, "alt", word.CanonicalLemma)
	}
	assert.Equal(t, "p-neu", NextStudyBatch(ordered, material, []StudyProgress{func() StudyProgress { o := other; o.ID = "p-neu"; return o }(), carried}, nil, now)[0].ProgressID)
}

func TestStudyHeldIdentitiesAreTheOpenWrongWordReports(t *testing.T) {
	a := StudyItem{Language: "de", CanonicalLemma: "a", UPOS: "NOUN"}
	b := StudyItem{Language: "de", CanonicalLemma: "b", UPOS: "NOUN"}
	reports := []StudyReport{
		{StudyItem: a, Kind: StudyReportWrongWord},
		{StudyItem: b, Kind: StudyReportUnsuitableContext},
		{StudyItem: b, Kind: StudyReportWrongWord, EndedAt: berlin(11, 26, 9, 0)},
	}
	assert.Equal(t, []StudyItem{a}, StudyHeldIdentities(reports))
}

func TestStudyBatchesLeftCountsTakenAndDeclinedAgainstTheLimit(t *testing.T) {
	cases := []struct {
		name     string
		ledger   StudyBatchLedger
		forecast int
		want     int
	}{
		{"full cap", StudyBatchLedger{}, 0, 3},
		{"offered is not taken", StudyBatchLedger{Offered: 3}, 0, 3},
		{"one taken", StudyBatchLedger{Taken: 1}, 0, 2},
		{"one declined", StudyBatchLedger{Declined: 1}, 0, 2},
		{"taken and declined", StudyBatchLedger{Taken: 1, Declined: 1}, 0, 1},
		{"cap reached", StudyBatchLedger{Taken: 3}, 0, 0},
		{"never negative", StudyBatchLedger{Taken: 2, Declined: 2}, 0, 0},
		{"99 forecast keeps the cap", StudyBatchLedger{}, 99, 3},
		{"100 forecast leaves one", StudyBatchLedger{}, 100, 1},
		{"100 forecast, that one taken", StudyBatchLedger{Taken: 1}, 100, 0},
		{"100 forecast, that one declined", StudyBatchLedger{Declined: 1}, 100, 0},
		{"149 forecast leaves one", StudyBatchLedger{}, 149, 1},
		{"150 forecast leaves none", StudyBatchLedger{}, 150, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			require.Equal(t, tc.want, StudyBatchesLeft(tc.ledger, StudyStatusAcquiring, tc.forecast))
		})
	}
}

// Offerable is exactly "a batch is left, or a declined one is still takeable":
// a batch left is always offerable, and the converse fails by design, since a
// declined batch is no longer left yet stays takeable from the finished Today.
func TestStudyBatchesLeftImpliesOfferableAndOnlyADeclinedBatchIsTakeableWithNoneLeft(t *testing.T) {
	for _, forecast := range []int{0, 99, 100, 149, 150} {
		for taken := range 4 {
			for declined := range 4 {
				ledger := StudyBatchLedger{Taken: taken, Declined: declined}
				left := StudyBatchesLeft(ledger, StudyStatusAcquiring, forecast)
				offerable := StudyBatchOfferable(ledger, StudyStatusAcquiring, forecast)
				retakeable := declined > 0 && taken < StudyBatchesAllowed(StudyStatusAcquiring, forecast)
				assert.Equal(t, left > 0 || retakeable, offerable, "%+v at %d", ledger, forecast)
				if left > 0 {
					assert.True(t, offerable, "%+v at %d", ledger, forecast)
				}
				if offerable && left == 0 {
					assert.Positive(t, declined, "%+v at %d", ledger, forecast)
				}
			}
		}
	}
}

func TestStudyBatchesAllowedIsZeroUnlessAcquiring(t *testing.T) {
	for _, status := range []StudyStatus{StudyStatusMaintaining, StudyStatusPaused} {
		for _, forecast := range []int{0, 99, 100, 149, 150, 400} {
			assert.Zero(t, StudyBatchesAllowed(status, forecast), "%s at %d", status, forecast)
		}
	}
	assert.Equal(t, StudyBatchesPerDay, StudyBatchesAllowed(StudyStatusAcquiring, 0))
}

func TestStudyBatchRulesFollowAZeroAllowanceForNonAcquiringStatuses(t *testing.T) {
	ledgers := []StudyBatchLedger{{}, {Offered: 2}, {Taken: 1}, {Declined: 1}, {Taken: 1, Declined: 1}, {Taken: 3}}
	for _, status := range []StudyStatus{StudyStatusMaintaining, StudyStatusPaused} {
		for _, ledger := range ledgers {
			assert.Zero(t, StudyBatchesLeft(ledger, status, 0), "%s %+v", status, ledger)
			assert.False(t, StudyBatchOfferable(ledger, status, 0), "%s %+v", status, ledger)
			assert.False(t, StudyBatchTakeable(ledger, StudyBatchesAllowed(status, 0)), "%+v", ledger)
		}
	}
}

// Switching back to Acquiring the same day leaves what was taken or declined
// counting against the cap.
func TestStudyBatchesLeftAfterSwitchingBackToAcquiringKeepsTheEarlierLedger(t *testing.T) {
	ledger := StudyBatchLedger{Taken: 1, Declined: 1}
	assert.Zero(t, StudyBatchesLeft(ledger, StudyStatusMaintaining, 0))
	assert.Equal(t, 1, StudyBatchesLeft(ledger, StudyStatusAcquiring, 0))
}

func TestStudyNewWordAllowanceIsTheBatchSizeTimesTheBrakeAllowance(t *testing.T) {
	cases := []struct {
		name     string
		status   StudyStatus
		forecast int
		want     int
	}{
		{"the full cap", StudyStatusAcquiring, 0, 30},
		{"below the brake", StudyStatusAcquiring, 99, 30},
		{"one batch at 100", StudyStatusAcquiring, 100, 10},
		{"one batch at 149", StudyStatusAcquiring, 149, 10},
		{"none at 150", StudyStatusAcquiring, 150, 0},
		{"Maintaining gives none", StudyStatusMaintaining, 0, 0},
		{"Paused gives none", StudyStatusPaused, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, StudyNewWordAllowance(tc.status, tc.forecast))
		})
	}
}

func TestStudyNewWordCountCountsTakenAlreadyKnownAndRetakenWords(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	taken := untouched("taken", berlin(11, 26, 5, 0))
	known := untouched("known", berlin(11, 26, 6, 0))
	known.Memory = StudyAlreadyKnownMemory(known.Memory, known.IntroducedAt)
	carried := untouched("carried", berlin(11, 25, 9, 0))
	all := []StudyProgress{taken, known, carried}

	assert.Equal(t, 2, StudyNewWordCount(all, now), "a carried-over word still belongs to the earlier Study day")
	require.True(t, studyCarriedOver(carried, now))

	// Taking the batch re-takes the carried-over word, which resets its
	// introduction time to the take.
	carried.IntroducedAt = berlin(11, 26, 7, 0)
	retaken := []StudyProgress{taken, known, carried}
	assert.False(t, studyCarriedOver(carried, now), "a re-taken word is no longer carried over")
	assert.Equal(t, 3, StudyNewWordCount(retaken, now), "a re-taken word counts on the day it is re-taken")
	require.Len(t, StudyUnintroduced(retaken, now), 2, "the taken and re-taken words still wait to be answered")
}

func TestStudyCurrentBatchLeavesScreenedWordsOut(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	batch := untouched("batch", berlin(11, 26, 6, 0))
	screened := reviewWord("screened", StudyStateReview, NextStudyDayStart(now), now)
	screened.Screened = true
	screened.IntroducedAt = berlin(11, 26, 7, 0)

	current := StudyCurrentBatch([]StudyProgress{batch, screened}, now)
	require.Len(t, current, 1)
	assert.Equal(t, "batch", current[0].CanonicalLemma, "a screened word never becomes the current batch")
}

func TestStudyUnintroducedBatchWordsLeaveScreenedWordsOut(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	batch := untouched("batch", berlin(11, 26, 6, 0))
	screened := reviewWord("screened", StudyStateReview, NextStudyDayStart(now), now)
	screened.Screened = true
	screened.IntroducedAt = berlin(11, 26, 7, 0)

	words := StudyUnintroducedBatchWords([]StudyProgress{batch, screened}, StudyBatchLedger{Taken: 1}, now)
	require.Len(t, words, 1)
	assert.Equal(t, "batch", words[0].CanonicalLemma, "a screened introduction is not a batch's instant")
}

func TestStudyForecastCountsScreenedFirstReviews(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	next := NextStudyDayStart(now)
	screened := reviewWord("screened", StudyStateReview, next, now)
	screened.Memory.ScheduledDays = StudyAlreadyKnownDays
	screened.Screened = true

	assert.Equal(t, 1, StudyForecast([]StudyProgress{screened}, now), "a screened first review is an ordinary review in the forecast")
	assert.Equal(t, StudyBatchesPerDay, StudyBatchesAllowed(StudyStatusAcquiring, StudyForecast([]StudyProgress{screened}, now)))

	many := make([]StudyProgress, 0, StudyBrakeOneBatchForecast)
	for i := range StudyBrakeOneBatchForecast {
		word := screened
		word.CanonicalLemma = fmt.Sprintf("screened%03d", i)
		many = append(many, word)
	}
	assert.Equal(t, 1, StudyBatchesAllowed(StudyStatusAcquiring, StudyForecast(many, now)),
		"the backlog brake responds to screened reviews")
}

func TestStudyNewWordCountLeavesScreenedWordsOut(t *testing.T) {
	now := berlin(11, 26, 9, 0)
	batch := untouched("batch", berlin(11, 26, 5, 0))
	screened := untouched("screened", berlin(11, 26, 6, 0))
	screened.Memory = StudyAlreadyKnownMemory(screened.Memory, screened.IntroducedAt)
	screened.Screened = true

	assert.Zero(t, StudyNewWordCount([]StudyProgress{screened}, now), "Screening is not a New-word introduction")
	allowance := StudyNewWordAllowance(StudyStatusAcquiring, 0)
	assert.Equal(t, 3, StudyNewWordBatchesLeft(StudyNewWordCount([]StudyProgress{screened}, now), allowance),
		"a screened word leaves the day's allowance unchanged")
	assert.Equal(t, 1, StudyNewWordCount([]StudyProgress{batch, screened}, now),
		"a batch's word still counts beside a screened one")
}

// Both daylight-saving changes move the clock by an hour, so the Study day is
// 23 or 25 hours long, and the count follows the boundary at 05:00 local.
func TestStudyNewWordCountUsesTheStudyDayBoundaryAcrossDaylightSavingChanges(t *testing.T) {
	cases := []struct {
		name string
		late time.Time
	}{
		{"spring forward", berlin(3, 28, 22, 0)},
		{"autumn back", berlin(10, 24, 22, 0)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := StudyDayStart(tc.late)
			boundary := NextStudyDayStart(tc.late)
			words := []StudyProgress{
				untouched("at-start", start),
				untouched("late", tc.late),
				untouched("through-the-clock-change", boundary.Add(-3*time.Hour)),
				untouched("just-before-boundary", boundary.Add(-time.Second)),
				untouched("yesterday", start.Add(-time.Second)),
				untouched("next-day", boundary),
			}
			assert.Equal(t, 4, StudyNewWordCount(words, tc.late), "the day is as long as the clock change makes it")
			assert.Zero(t, StudyNewWordCount([]StudyProgress{untouched("yesterday", start.Add(-time.Second))}, tc.late),
				"a word introduced before 05:00 belongs to the day before")
			assert.Equal(t, 1, StudyNewWordCount(words, boundary), "only the word introduced at the boundary is in the new day")
		})
	}
}

func TestStudyNewWordBatchesLeftKeepsRoomForAFullBatch(t *testing.T) {
	cases := []struct {
		name       string
		introduced int
		allowance  int
		want       int
	}{
		{"nothing introduced", 0, 30, 3},
		{"one batch introduced", 10, 30, 2},
		{"two batches introduced", 20, 30, 1},
		{"less than a batch left", 21, 30, 0},
		{"the allowance reached", 30, 30, 0},
		{"past the allowance", 35, 30, 0},
		{"the brake leaves one batch", 0, 10, 1},
		{"the brake's one batch introduced", 10, 10, 0},
		{"no allowance", 0, 0, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.want, StudyNewWordBatchesLeft(tc.introduced, tc.allowance))
		})
	}
}

func TestStudyCurrentBatchIsTheLatestBatchTakenToday(t *testing.T) {
	now := berlin(11, 26, 12, 0)
	first, second := berlin(11, 26, 9, 0), berlin(11, 26, 11, 0)
	answered := untouched("beta", second)
	answered.Memory.Reps = 1
	held := untouched("held", second)
	held.Held = true
	all := []StudyProgress{
		untouched("yesterday", berlin(11, 25, 9, 0)),
		untouched("first", first),
		untouched("gamma", second),
		answered,
		held,
	}

	batch := StudyCurrentBatch(all, now)
	require.Len(t, batch, 2, "only the latest take of today, without the held word")
	assert.Equal(t, []string{"beta", "gamma"}, []string{batch[0].CanonicalLemma, batch[1].CanonicalLemma})
	assert.Empty(t, StudyCurrentBatch([]StudyProgress{untouched("yesterday", berlin(11, 25, 9, 0))}, now), "no batch was taken today")
}

func TestStudyBatchCompletedByIsTheLastUnansweredWord(t *testing.T) {
	now := berlin(11, 26, 12, 0)
	taken := berlin(11, 26, 11, 0)
	answered, last, other := untouched("answered", taken), untouched("last", taken), untouched("other", taken)
	answered.ID, last.ID, other.ID = "p-answered", "p-last", "p-other"
	answered.Memory.Reps = 1

	assert.False(t, StudyBatchCompletedBy([]StudyProgress{answered, last, other}, "p-last", now), "another word is still unanswered")
	other.Memory.Reps = 1
	all := []StudyProgress{answered, last, other}
	assert.True(t, StudyBatchCompletedBy(all, "p-last", now))
	assert.False(t, StudyBatchCompletedBy(all, "p-answered", now), "a repeat of an answered word completes nothing")
	assert.False(t, StudyBatchCompletedBy(all, "p-missing", now), "a word outside the batch completes nothing")
}
