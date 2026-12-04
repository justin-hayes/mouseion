package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func reviewContextNow() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) }

func reviewContextFor(progressID string, used bool) ReviewContext {
	return ReviewContext{ID: progressID + "-context", ProgressID: progressID, Agreement: FluencyAgrees, Used: used}
}

func TestStudyReviewRotatesOnlyAMatureWord(t *testing.T) {
	tests := []struct {
		name  string
		word  StudyProgress
		rotat bool
	}{
		{"mature review", matureWord("mature", StudyStateReview, 30), true},
		{"review just below maturity", matureWord("learning", StudyStateReview, 20), false},
		{"learning", matureWord("learning", StudyStateLearning, 30), false},
		{"relearning", matureWord("relearning", StudyStateRelearning, 30), false},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			if got := StudyReviewRotates(test.word); got != test.rotat {
				t.Fatalf("StudyReviewRotates = %v, want %v", got, test.rotat)
			}
		})
	}
	t.Run("an Idiom never rotates", func(t *testing.T) {
		idiom := matureWord("idiom", StudyStateReview, 30)
		idiom.ItemKind = StudyItemIdiom
		if StudyReviewRotates(idiom) {
			t.Fatal("an Idiom must keep its one sentence")
		}
	})
	t.Run("a withdrawn word never rotates", func(t *testing.T) {
		word := matureWord("withdrawn", StudyStateReview, 30)
		word.Withdrawn = true
		if StudyReviewRotates(word) {
			t.Fatal("a withdrawn word is not mature")
		}
	})
}

func TestReviewContextsNeededKeepsOneAheadWithinTheWindow(t *testing.T) {
	now := reviewContextNow()
	dueSoon := matureWord("due", StudyStateReview, 21)
	dueSoon.Memory.Due = now.Add(6 * time.Hour)
	dueTomorrow := matureWord("tomorrow", StudyStateReview, 21)
	dueTomorrow.Memory.Due = NextStudyDayStart(now).Add(14 * time.Hour)
	dueAfter := matureWord("after", StudyStateReview, 21)
	dueAfter.Memory.Due = ReviewContextPreparationWindowEnd(now)
	held := matureWord("held", StudyStateReview, 21)
	held.Held = true
	learning := matureWord("learning", StudyStateLearning, 21)
	withContext := matureWord("ready", StudyStateReview, 21)
	withContext.Memory.Due = now.Add(2 * time.Hour)
	usedContext := matureWord("used", StudyStateReview, 21)
	usedContext.Memory.Due = now.Add(2 * time.Hour)
	staleContext := matureWord("stale", StudyStateReview, 21)
	staleContext.Memory.Due = now.Add(2 * time.Hour)
	retiredContext := matureWord("retired", StudyStateReview, 21)
	retiredContext.Memory.Due = now.Add(2 * time.Hour)

	progress := []StudyProgress{dueSoon, dueTomorrow, dueAfter, held, learning, withContext, usedContext, staleContext, retiredContext}
	contexts := []ReviewContext{
		reviewContextFor("ready", false),
		reviewContextFor("used", true),
		{ID: "stale-context", ProgressID: "stale", Agreement: FluencyAgrees, Stale: true},
		{ID: "disagree", ProgressID: "used", Agreement: FluencyDisagrees},
		{ID: "retired", ProgressID: "retired", Agreement: FluencyAgrees, Retired: true},
	}
	t.Run("needs a due word without a ready context", func(t *testing.T) {
		got := ReviewContextsNeeded(progress, contexts, nil, time.Time{}, now)
		ids := make([]string, 0, len(got))
		for _, item := range got {
			ids = append(ids, item.ID)
		}
		require.Equal(t, []string{"due", "tomorrow", "used", "stale", "retired"}, ids,
			"only a due word without a ready, used, stale or retired context is needed")
	})
	t.Run("the preparation window ends two Study days ahead", func(t *testing.T) {
		require.Equal(t, NextStudyDayStart(NextStudyDayStart(now)), ReviewContextPreparationWindowEnd(now))
	})
}

func TestReviewContextsNeededSkipsAWordWhoseScanStillExhaustsItsCorpus(t *testing.T) {
	now := reviewContextNow()
	word := matureWord("exhausted", StudyStateReview, 21)
	word.Memory.Due = now.Add(time.Hour)
	scanned := now.Add(-time.Hour)

	t.Run("a scan newer than the Corpus and the last lapse exhausts it", func(t *testing.T) {
		scans := []ReviewContextScan{{ProgressID: "exhausted", ExhaustedAt: scanned}}
		if got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, scanned.Add(-time.Minute), now); len(got) != 0 {
			t.Fatalf("ReviewContextsNeeded = %v, want none", got)
		}
	})
	t.Run("a Corpus change since the scan makes it scannable again", func(t *testing.T) {
		scans := []ReviewContextScan{{ProgressID: "exhausted", ExhaustedAt: scanned}}
		got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, scanned.Add(time.Minute), now)
		if len(got) != 1 || got[0].ID != "exhausted" {
			t.Fatalf("ReviewContextsNeeded = %v, want [exhausted]", got)
		}
	})
	t.Run("a lapse since the scan makes it scannable again", func(t *testing.T) {
		scans := []ReviewContextScan{{ProgressID: "exhausted", ExhaustedAt: scanned, LastLapseAt: scanned.Add(time.Minute)}}
		got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, scanned.Add(-time.Minute), now)
		if len(got) != 1 || got[0].ID != "exhausted" {
			t.Fatalf("ReviewContextsNeeded = %v, want [exhausted]", got)
		}
	})
}
