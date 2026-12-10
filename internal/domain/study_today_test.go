package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func berlin(month time.Month, day, hour, minute int) time.Time {
	return time.Date(2026, month, day, hour, minute, 0, 0, studyLocation)
}

func reviewWord(lemma string, state StudyCardState, due, last time.Time) StudyProgress {
	p := StudyProgress{
		ID:           lemma,
		IntroducedAt: berlin(1, 1, 9, 0),
		Memory:       StudyMemory{State: state, Due: due.UTC(), LastReview: last.UTC(), Reps: 1},
	}
	p.CanonicalLemma, p.UPOS = lemma, "NOUN"
	return p
}

func TestStudyReviewsDueAtTheStartOfTheStudyDay(t *testing.T) {
	now := berlin(11, 25, 9, 0) // the Study day began at 05:00 today
	cases := []struct {
		name     string
		progress StudyProgress
		shown    bool
		counts   bool
	}{
		{"due before the day began", reviewWord("a", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 21, 20, 0)), true, true},
		{"due exactly at the start", reviewWord("b", StudyStateReview, berlin(11, 25, 5, 0), berlin(11, 24, 8, 0)), true, true},
		{"due at 20:00 is due that same Study day", reviewWord("c", StudyStateReview, berlin(11, 25, 20, 0), berlin(11, 22, 20, 0)), true, true},
		{"due just before the next Study day starts", reviewWord("c2", StudyStateReview, berlin(11, 26, 4, 59), berlin(11, 22, 20, 0)), true, true},
		{"due at the next Study day start waits for it", reviewWord("c3", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0)), false, false},
		{"answered today is not due again today", reviewWord("c4", StudyStateReview, berlin(11, 26, 4, 0), berlin(11, 25, 6, 0)), false, false},
		{"due tomorrow", reviewWord("d", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0)), false, false},
		{"three missed days are all due", reviewWord("e", StudyStateReview, berlin(11, 22, 7, 0), berlin(11, 20, 7, 0)), true, true},
		{"a repeat that is due", reviewWord("f", StudyStateRelearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40)), true, true},
		{"a repeat that is not due yet still counts", reviewWord("g", StudyStateRelearning, berlin(11, 25, 9, 10), berlin(11, 25, 9, 0)), false, true},
		{"a new word never counts", func() StudyProgress {
			p := reviewWord("h", StudyStateNew, berlin(11, 25, 8, 0), time.Time{})
			p.IntroducedAt = berlin(11, 25, 8, 0)
			return p
		}(), true, false},
		{"an introduction repeat never counts", reviewWord("i", StudyStateLearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40)), true, false},
		{"a withdrawn word is not due", func() StudyProgress {
			p := reviewWord("j", StudyStateReview, berlin(11, 20, 5, 0), berlin(11, 19, 5, 0))
			p.Withdrawn = true
			return p
		}(), false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			assert.Equal(t, tc.shown, StudyCardIsDue(tc.progress, now), "shown")
			assert.Equal(t, tc.counts, StudyCountsToday(tc.progress, now), "counts towards the finish line")
		})
	}
}

// An Again graded in the last minutes before 05:00 is due after the boundary.
// It is a same-day repeat, so it must come due at the boundary rather than
// wait for the next Study day.
func TestStudyRepeatAcrossTheStudyDayBoundaryIsDueAtTheBoundary(t *testing.T) {
	last := berlin(11, 25, 4, 55)
	repeat := reviewWord("haus", StudyStateRelearning, berlin(11, 25, 5, 5), last)
	assert.True(t, berlin(11, 25, 5, 0).Equal(StudyReviewDue(repeat)))
	assert.False(t, StudyCardIsDue(repeat, berlin(11, 25, 4, 58)), "it comes back after its short wait, not at once")
	assert.True(t, StudyCardIsDue(repeat, berlin(11, 25, 5, 0)), "the new Study day starts with it due")
	assert.True(t, StudyCountsToday(repeat, berlin(11, 25, 5, 0)))
	// An introduction graded Again just before the boundary is due then too.
	intro := reviewWord("buch", StudyStateLearning, berlin(11, 25, 5, 1), last)
	assert.True(t, StudyCardIsDue(intro, berlin(11, 25, 5, 0)))
	assert.False(t, StudyCountsToday(intro, berlin(11, 25, 5, 0)))
	// A repeat inside the day is untouched.
	inside := reviewWord("tisch", StudyStateRelearning, berlin(11, 25, 9, 10), berlin(11, 25, 9, 0))
	assert.True(t, berlin(11, 25, 9, 10).Equal(StudyReviewDue(inside)))
}

func TestStudyFinishLineStaysFinishedUntilTheNextStudyDay(t *testing.T) {
	due := reviewWord("a", StudyStateReview, berlin(11, 24, 8, 0), berlin(11, 22, 8, 0))
	assert.Equal(t, StudyToday{Remaining: 1}, StudyFinishLine([]StudyProgress{due}, berlin(11, 25, 9, 0)))

	// Answered Got it: due days later.
	answered := reviewWord("a", StudyStateReview, berlin(11, 28, 9, 0), berlin(11, 25, 9, 0))
	// New material and a freshly introduced word do not reopen the day.
	fresh := reviewWord("b", StudyStateNew, berlin(11, 25, 9, 1), time.Time{})
	progress := []StudyProgress{answered, fresh}
	for _, now := range []time.Time{berlin(11, 25, 9, 5), berlin(11, 25, 23, 59), berlin(11, 26, 4, 59)} {
		assert.True(t, StudyFinishLine(progress, now).Finished, now.String())
	}
	// A word introduced Got it is due at the next Study day start.
	introduced := reviewWord("c", StudyStateReview, NextStudyDayStart(berlin(11, 25, 9, 0)), berlin(11, 25, 9, 0))
	assert.True(t, StudyFinishLine([]StudyProgress{introduced}, berlin(11, 26, 4, 59)).Finished)
	assert.Equal(t, 1, StudyFinishLine([]StudyProgress{introduced}, berlin(11, 26, 5, 0)).Remaining)
}

// Both daylight-saving changes move the clock by an hour, so the Study day is
// 23 or 25 hours long, and the boundary stays at 05:00 local.
func TestStudyFinishLineAcrossDaylightSavingChanges(t *testing.T) {
	cases := []struct {
		name      string
		answered  time.Time // a review answered late in the Study day that is ending
		length    time.Duration
		startsDay string
	}{
		{"spring forward", berlin(3, 28, 22, 0), 23 * time.Hour, "2026-03-28"},
		{"autumn back", berlin(10, 24, 22, 0), 25 * time.Hour, "2026-10-24"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			start := StudyDayStart(tc.answered)
			boundary := NextStudyDayStart(tc.answered)
			assert.Equal(t, tc.length, boundary.Sub(start), "the Study day is as long as the clock change makes it")
			assert.Equal(t, 5, start.In(studyLocation).Hour())
			assert.Equal(t, 5, boundary.In(studyLocation).Hour())
			assert.Equal(t, tc.startsDay, StudyDay(tc.answered))
			// Every instant just before the boundary, including the repeated or
			// skipped hour after midnight, belongs to the day that is ending.
			assert.Equal(t, tc.startsDay, StudyDay(boundary.Add(-time.Second)))
			assert.Equal(t, tc.startsDay, StudyDay(boundary.Add(-3*time.Hour)))
			assert.NotEqual(t, tc.startsDay, StudyDay(boundary))

			// A word answered Got it on first sight is due at the boundary: not
			// yet due a second before, due at it, and counted once.
			word := reviewWord("haus", StudyStateReview, boundary, tc.answered)
			assert.False(t, StudyCardIsDue(word, boundary.Add(-time.Second)))
			assert.Equal(t, StudyToday{Finished: true}, StudyFinishLine([]StudyProgress{word}, boundary.Add(-time.Second)))
			assert.True(t, StudyCardIsDue(word, boundary))
			assert.Equal(t, StudyToday{Remaining: 1}, StudyFinishLine([]StudyProgress{word}, boundary))
		})
	}
}

func TestNextStudyReviewOrdersTheFinishLineFirst(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	review := reviewWord("zebra", StudyStateReview, berlin(11, 24, 20, 0), berlin(11, 20, 20, 0))
	older := reviewWord("apfel", StudyStateReview, berlin(11, 23, 20, 0), berlin(11, 20, 20, 0))
	fresh := reviewWord("baum", StudyStateNew, berlin(11, 25, 8, 0), time.Time{})
	got, ok := NextStudyReview([]StudyProgress{fresh, review, older}, now)
	assert.True(t, ok)
	assert.Equal(t, "apfel", got.ID, "the most overdue review comes first")
	got, _ = NextStudyReview([]StudyProgress{fresh, review}, now)
	assert.Equal(t, "zebra", got.ID, "reviews come before a word just introduced")
	got, _ = NextStudyReview([]StudyProgress{fresh}, now)
	assert.Equal(t, "baum", got.ID)
	_, ok = NextStudyReview([]StudyProgress{reviewWord("x", StudyStateReview, berlin(11, 28, 5, 0), now)}, now)
	assert.False(t, ok)
}

// An Again on a review leaves it in a relearning step. Selection serves that
// repeat once nothing of the finish line is due, before its step ends, so a
// session never stops on an empty page; introductions stay behind it.
func TestNextStudyReviewServesAWaitingFinishLineRepeat(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	waiting := reviewWord("haus", StudyStateRelearning, berlin(11, 25, 9, 10), berlin(11, 25, 9, 0))
	intro := reviewWord("baum", StudyStateNew, berlin(11, 25, 8, 0), time.Time{})

	t.Run("it is served before its step ends, ahead of an introduction", func(t *testing.T) {
		got, ok := NextStudyReview([]StudyProgress{waiting, intro}, now)
		require.True(t, ok)
		assert.Equal(t, "haus", got.ID, "new words wait for the last review's repeat")
	})
	t.Run("a card already due comes first", func(t *testing.T) {
		due := reviewWord("tisch", StudyStateRelearning, berlin(11, 25, 8, 50), berlin(11, 25, 8, 40))
		got, ok := NextStudyReview([]StudyProgress{waiting, due}, now)
		require.True(t, ok)
		assert.Equal(t, "tisch", got.ID, "the waiting repeat still comes after the due one")
	})
	t.Run("two waiting repeats come in due order", func(t *testing.T) {
		first := reviewWord("apfel", StudyStateRelearning, berlin(11, 25, 9, 2), berlin(11, 25, 8, 52))
		got, ok := NextStudyReview([]StudyProgress{waiting, first}, now)
		require.True(t, ok)
		assert.Equal(t, "apfel", got.ID, "the soonest repeat comes first")
	})
	t.Run("the introduction is served once the repeat is answered", func(t *testing.T) {
		answered := reviewWord("haus", StudyStateReview, NextStudyDayStart(now), now)
		got, ok := NextStudyReview([]StudyProgress{answered, intro}, now)
		require.True(t, ok)
		assert.Equal(t, "baum", got.ID)
	})
	t.Run("a review due on a later Study day is never pulled forward", func(t *testing.T) {
		later := reviewWord("tag", StudyStateReview, berlin(11, 26, 5, 0), berlin(11, 25, 8, 0))
		_, ok := NextStudyReview([]StudyProgress{later}, now)
		assert.False(t, ok)
	})
	t.Run("a repeat capped at the next Study day is served at once", func(t *testing.T) {
		late := berlin(11, 25, 4, 55)
		capped := reviewWord("nacht", StudyStateRelearning, late.Add(10*time.Minute), late)
		before := berlin(11, 25, 4, 58)
		got, ok := NextStudyReview([]StudyProgress{capped}, before)
		require.True(t, ok, "the repeat is still a same-day repeat")
		assert.Equal(t, "nacht", got.ID)
		intro := reviewWord("baum", StudyStateNew, berlin(11, 25, 4, 0), time.Time{})
		got, ok = NextStudyReview([]StudyProgress{capped, intro}, before)
		require.True(t, ok)
		assert.Equal(t, "nacht", got.ID, "and it still holds introductions back")
		got, ok = NextStudyReview([]StudyProgress{capped}, berlin(11, 25, 5, 0))
		require.True(t, ok)
		assert.Equal(t, "nacht", got.ID)
	})
	t.Run("a reintroducing repeat waits for its material", func(t *testing.T) {
		reintroducing := waiting
		reintroducing.Reintroducing = true
		_, ok := NextStudyReview([]StudyProgress{reintroducing}, now)
		assert.False(t, ok)
	})
	t.Run("a context-replaced repeat is not served early", func(t *testing.T) {
		replaced := waiting
		replaced.ContextReportedAt = now
		_, ok := NextStudyReview([]StudyProgress{replaced}, now)
		assert.False(t, ok)
	})
	t.Run("a carried-over word is never served", func(t *testing.T) {
		carried := reviewWord("alt", StudyStateNew, berlin(11, 25, 8, 0), time.Time{})
		carried.Memory.Reps = 0
		carried.IntroducedAt = berlin(11, 24, 9, 0)
		_, ok := NextStudyReview([]StudyProgress{carried}, now)
		assert.False(t, ok)
	})
}

// An Again on an introduction leaves it in a learning step. Its repeat is
// served once nothing is due, after the rest of its batch and after any repeat
// of the finish line, so a batch ends only when every word in it is Got it.
func TestNextStudyReviewServesAWaitingIntroductionRepeat(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	waiting := reviewWord("haus", StudyStateLearning, berlin(11, 25, 9, 1), berlin(11, 25, 9, 0))
	intro := reviewWord("baum", StudyStateNew, berlin(11, 25, 8, 0), time.Time{})

	t.Run("it is served when nothing else is due", func(t *testing.T) {
		got, ok := NextStudyReview([]StudyProgress{waiting}, now)
		require.True(t, ok)
		assert.Equal(t, "haus", got.ID)
	})
	t.Run("an unanswered batch word comes first", func(t *testing.T) {
		got, ok := NextStudyReview([]StudyProgress{waiting, intro}, now)
		require.True(t, ok)
		assert.Equal(t, "baum", got.ID, "the rest of the batch comes before the repeat")
	})
	t.Run("a finish-line repeat comes first", func(t *testing.T) {
		finish := reviewWord("tisch", StudyStateRelearning, berlin(11, 25, 9, 5), berlin(11, 25, 9, 0))
		got, ok := NextStudyReview([]StudyProgress{waiting, finish}, now)
		require.True(t, ok)
		assert.Equal(t, "tisch", got.ID, "Today's reviews and their repeats keep priority")
	})
	t.Run("two introduction repeats come in due order", func(t *testing.T) {
		later := reviewWord("apfel", StudyStateLearning, berlin(11, 25, 9, 3), berlin(11, 25, 9, 0))
		got, ok := NextStudyReview([]StudyProgress{waiting, later}, now)
		require.True(t, ok)
		assert.Equal(t, "haus", got.ID, "the soonest repeat comes first")
	})
	t.Run("a repeat capped at the next Study day is served when nothing is due", func(t *testing.T) {
		late := berlin(11, 25, 4, 55)
		capped := reviewWord("nacht", StudyStateLearning, late.Add(10*time.Minute), late)
		before := berlin(11, 25, 4, 58)
		got, ok := NextStudyReview([]StudyProgress{capped}, before)
		require.True(t, ok, "the repeat is still a same-day repeat")
		assert.Equal(t, "nacht", got.ID)
		earlyIntro := reviewWord("baum", StudyStateNew, berlin(11, 25, 4, 0), time.Time{})
		got, ok = NextStudyReview([]StudyProgress{capped, earlyIntro}, before)
		require.True(t, ok)
		assert.Equal(t, "baum", got.ID, "a due introduction still comes first")
	})
	for name, exclude := range map[string]func(StudyProgress) StudyProgress{
		"a held repeat is not served early": func(p StudyProgress) StudyProgress {
			p.Held = true
			return p
		},
		"a withdrawn repeat is not served early": func(p StudyProgress) StudyProgress {
			p.Withdrawn = true
			return p
		},
		"a reintroducing repeat waits for its material": func(p StudyProgress) StudyProgress {
			p.Reintroducing = true
			return p
		},
		"a context-replaced repeat is not served early": func(p StudyProgress) StudyProgress {
			p.ContextReportedAt = now
			return p
		},
	} {
		t.Run(name, func(t *testing.T) {
			_, ok := NextStudyReview([]StudyProgress{exclude(waiting)}, now)
			assert.False(t, ok)
		})
	}
	t.Run("the introduction is served once the repeat is answered", func(t *testing.T) {
		answered := reviewWord("haus", StudyStateReview, NextStudyDayStart(now), now)
		got, ok := NextStudyReview([]StudyProgress{answered, intro}, now)
		require.True(t, ok)
		assert.Equal(t, "baum", got.ID)
	})
}

func TestStudyFinishLineIgnoresAWordWaitingForNewMaterial(t *testing.T) {
	now := berlin(11, 25, 9, 0)
	waiting := reviewWord("a", StudyStateReview, berlin(11, 24, 8, 0), berlin(11, 22, 8, 0))
	waiting.Reintroducing = true
	progress := []StudyProgress{waiting}
	assert.Equal(t, StudyToday{Finished: true}, StudyFinishLine(progress, now), "a review without material does not hold the finish line open")
	assert.False(t, StudyCardIsDue(waiting, now))
	assert.True(t, StudyAwaitsMaterial(waiting, now))

	// Once its material is ready it is an ordinary due review again.
	waiting.Reintroducing = false
	assert.Equal(t, 1, StudyFinishLine([]StudyProgress{waiting}, now).Remaining)
	assert.False(t, StudyAwaitsMaterial(waiting, now))

	// A waiting word that is not due today is not counted as waiting.
	later := reviewWord("b", StudyStateReview, berlin(11, 30, 8, 0), berlin(11, 25, 8, 0))
	later.Reintroducing = true
	assert.False(t, StudyAwaitsMaterial(later, now))
}
