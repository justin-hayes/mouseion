package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func reviewContextNow() time.Time { return time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC) }

func reviewContextFor(progressID string, used bool) ReviewContext {
	return ReviewContext{ID: progressID + "-context", ProgressID: progressID, Agreement: LearnedMeaningAgrees, Used: used}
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
	retiredContext := matureWord("retired", StudyStateReview, 21)
	retiredContext.Memory.Due = now.Add(2 * time.Hour)

	progress := []StudyProgress{dueSoon, dueTomorrow, dueAfter, held, learning, withContext, usedContext, retiredContext}
	contexts := []ReviewContext{
		reviewContextFor("ready", false),
		reviewContextFor("used", true),
		{ID: "disagree", ProgressID: "used", Agreement: LearnedMeaningDisagrees},
		{ID: "retired", ProgressID: "retired", Agreement: LearnedMeaningAgrees, Retired: true},
	}
	t.Run("needs a due word without a ready context", func(t *testing.T) {
		got := ReviewContextsNeeded(progress, contexts, nil, time.Time{}, now)
		ids := make([]string, 0, len(got))
		for _, item := range got {
			ids = append(ids, item.ID)
		}
		require.Equal(t, []string{"due", "tomorrow", "used", "retired"}, ids,
			"only a due word without a ready, used or retired context is needed")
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

	t.Run("a scan newer than the Corpus by more than the margin, and than the last lapse, exhausts it", func(t *testing.T) {
		scans := []ReviewContextScan{{ProgressID: "exhausted", ExhaustedAt: scanned}}
		changed := scanned.Add(-ReviewContextCorpusChangeMargin - time.Minute)
		if got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, changed, now); len(got) != 0 {
			t.Fatalf("ReviewContextsNeeded = %v, want none", got)
		}
	})
	t.Run("a Corpus change just before the scan, within the margin, releases the word", func(t *testing.T) {
		scans := []ReviewContextScan{{ProgressID: "exhausted", ExhaustedAt: scanned}}
		changed := scanned.Add(-ReviewContextCorpusChangeMargin + time.Minute)
		got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, changed, now)
		if len(got) != 1 || got[0].ID != "exhausted" {
			t.Fatalf("ReviewContextsNeeded = %v, want [exhausted]", got)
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
		got := ReviewContextsNeeded([]StudyProgress{word}, nil, scans, scanned.Add(-ReviewContextCorpusChangeMargin-time.Minute), now)
		if len(got) != 1 || got[0].ID != "exhausted" {
			t.Fatalf("ReviewContextsNeeded = %v, want [exhausted]", got)
		}
	})
}

// reviewContextReadBook is a Read text covering every offset of "book".
func reviewContextReadBook() []StudyBookReadText {
	return []StudyBookReadText{{BookID: "book", Ranges: []StudyReadRange{{Start: 0, End: 1000}}}}
}

func TestNextReadyReviewContextUsesCopiesInRankOrder(t *testing.T) {
	at := reviewContextNow()
	context := func(id string, step int, createdAt time.Time, sentence int64) ReviewContext {
		return ReviewContext{
			ID: id, ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book", AnalysisRunID: "run",
			SentenceOrdinal: sentence, RankingStep: step, CreatedAt: createdAt,
		}
	}
	// Copies seeded in one transaction share created_at; the step decides
	// first, then the ranking's occurrence order.
	contexts := []ReviewContext{
		context("step-3", 3, at, 1),
		context("step-1-later", 1, at, 9),
		context("step-1-earlier", 1, at, 4),
		context("step-2", 2, at, 2),
	}
	var order []string
	for range contexts {
		next, ok := NextReadyReviewContext("de", contexts, reviewContextReadBook(), nil)
		require.True(t, ok)
		order = append(order, next.ID)
		for i := range contexts {
			if contexts[i].ID == next.ID {
				contexts[i].Used = true
			}
		}
	}
	require.Equal(t, []string{"step-1-earlier", "step-1-later", "step-2", "step-3"}, order)
	_, ok := NextReadyReviewContext("de", contexts, reviewContextReadBook(), nil)
	require.False(t, ok, "a used context is never shown again")
}

func TestNextReadyReviewContextPrefersADistinctFormWithinAStep(t *testing.T) {
	t.Parallel()
	at := reviewContextNow()
	regular := ReviewContext{
		ID: "regular", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book",
		AnalysisRunID: "run", SentenceOrdinal: 1, TokenOrdinal: 1, RankingStep: 3, CreatedAt: at,
		Form: StudyContextForm{Surface: "hauses"},
	}
	distinct := ReviewContext{
		ID: "distinct", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book",
		AnalysisRunID: "run", SentenceOrdinal: 9, TokenOrdinal: 1, RankingStep: 3, CreatedAt: at,
		Form: StudyContextForm{Surface: "haeuser"},
	}
	t.Run("a Distinct form comes before the occurrence order within its step", func(t *testing.T) {
		t.Parallel()
		next, ok := NextReadyReviewContext("de", []ReviewContext{regular, distinct}, reviewContextReadBook(), []string{"haus"})
		require.True(t, ok)
		require.Equal(t, "distinct", next.ID)
	})

	t.Run("a form Study has shown since is not Distinct at this moment", func(t *testing.T) {
		t.Parallel()
		// The same copies judged against a stem Study has shown by now: the
		// umlaut form is no longer Distinct, so the fixed occurrence order
		// returns.
		next, ok := NextReadyReviewContext("de", []ReviewContext{regular, distinct}, reviewContextReadBook(), []string{"haus", "haeuser"})
		require.True(t, ok)
		require.Equal(t, "regular", next.ID)
	})
}

func TestNextReadyReviewContextKeepsTheStepAboveADistinctForm(t *testing.T) {
	t.Parallel()
	at := reviewContextNow()
	better := ReviewContext{
		ID: "step-2", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book",
		AnalysisRunID: "run", SentenceOrdinal: 1, RankingStep: 2, CreatedAt: at,
		Form: StudyContextForm{Surface: "hauses"},
	}
	lower := ReviewContext{
		ID: "step-3", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book",
		AnalysisRunID: "run", SentenceOrdinal: 2, RankingStep: 3, CreatedAt: at,
		Form: StudyContextForm{Surface: "haeuser"},
	}

	next, ok := NextReadyReviewContext("de", []ReviewContext{lower, better}, reviewContextReadBook(), []string{"haus"})
	require.True(t, ok)
	require.Equal(t, "step-2", next.ID, "the ranking step comes before a Distinct form")
}

func TestNextReadyReviewContextNeverComparesCreationTimes(t *testing.T) {
	at := reviewContextNow()
	older := ReviewContext{ID: "b", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book", RankingStep: 3, SentenceOrdinal: 9, CreatedAt: at}
	newer := ReviewContext{ID: "a", ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book", RankingStep: 3, SentenceOrdinal: 1, CreatedAt: at.Add(time.Second)}
	next, ok := NextReadyReviewContext("de", []ReviewContext{older, newer}, reviewContextReadBook(), nil)
	require.True(t, ok)
	require.Equal(t, "a", next.ID, "within a step the occurrence order decides")
}

func TestNextReadyReviewContextSkipsContextsThatCannotBeShown(t *testing.T) {
	at := reviewContextNow()
	outside := ReviewContext{ID: "outside", Agreement: LearnedMeaningAgrees, BookID: "book", BookStartOffset: 500, RankingStep: 1, CreatedAt: at}
	disagreeing := ReviewContext{ID: "disagrees", Agreement: LearnedMeaningDisagrees, RankingStep: 1, CreatedAt: at}
	ready := ReviewContext{ID: "ready", Agreement: LearnedMeaningAgrees, BookID: "book", BookStartOffset: 10, RankingStep: 4, CreatedAt: at}
	read := []StudyBookReadText{{BookID: "book", Ranges: []StudyReadRange{{Start: 0, End: 100}}}}
	next, ok := NextReadyReviewContext("de", []ReviewContext{outside, disagreeing, ready}, read, nil)
	require.True(t, ok)
	require.Equal(t, "ready", next.ID)
}

func TestNextReadyReviewContextBreaksTiesByOccurrenceThenID(t *testing.T) {
	at := reviewContextNow()
	base := ReviewContext{ProgressID: "p1", Agreement: LearnedMeaningAgrees, BookID: "book", RankingStep: 2, CreatedAt: at, AnalysisRunID: "run-b", SentenceOrdinal: 3, TokenOrdinal: 4}
	with := func(id string, mutate func(*ReviewContext)) ReviewContext {
		item := base
		item.ID = id
		mutate(&item)
		return item
	}
	for _, test := range []struct {
		name   string
		first  ReviewContext
		second ReviewContext
	}{
		{"analysis run", with("z", func(c *ReviewContext) { c.AnalysisRunID = "run-a" }), with("a", func(*ReviewContext) {})},
		{"token", with("z", func(c *ReviewContext) { c.TokenOrdinal = 1 }), with("a", func(*ReviewContext) {})},
		{"id", with("a", func(*ReviewContext) {}), with("b", func(*ReviewContext) {})},
	} {
		t.Run(test.name, func(t *testing.T) {
			next, ok := NextReadyReviewContext("de", []ReviewContext{test.second, test.first}, reviewContextReadBook(), nil)
			require.True(t, ok)
			require.Equal(t, test.first.ID, next.ID)
		})
	}
}
