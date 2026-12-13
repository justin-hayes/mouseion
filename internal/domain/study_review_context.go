package domain

import (
	"errors"
	"time"
)

// StudyReviewRotates reports whether a graded review uses a prepared Review
// context rather than the word's introducing sentence (ADR 0157 §2). Only a
// Mature word rotates: learning, relearning and same-day repeats keep the
// introducing sentence, and an Idiom is learned from its one fixed wording.
func StudyReviewRotates(p StudyProgress) bool {
	return !p.IsIdiom() && IsStudyMature(p)
}

// ReviewContextKind is the kind of sentence a graded review showed: the word's
// introducing Study material, or a prepared Review context. It is stored on
// the review log; a review before D1 has neither.
type ReviewContextKind string

const (
	// ReviewContextIntroducing is the word's introducing Study material.
	ReviewContextIntroducing ReviewContextKind = "introducing"
	// ReviewContextReview is a prepared Review context.
	ReviewContextReview ReviewContextKind = "review-context"
)

// ParseReviewContextKind reads a context kind from its stored or submitted
// name. An empty name is not a kind; callers that preserve old reviews default
// it to introducing.
func ParseReviewContextKind(name string) (ReviewContextKind, bool) {
	switch kind := ReviewContextKind(name); kind {
	case ReviewContextIntroducing, ReviewContextReview:
		return kind, true
	}
	return "", false
}

// ReviewContext is one stored sentence a Mature word can be reviewed in: another
// occurrence of the word that agrees with its Learned meaning (ADR 0157 §13).
// It is words only; preparation never selects an Idiom.
type ReviewContext struct {
	ID, OwnerID, ProgressID string
	// ItemKind is the kind of the word the context belongs to. It is derived
	// from the progress row, never stored on the context.
	ItemKind  StudyItemKind
	Agreement LearnedMeaningAgreement
	// Reason is why the context does or does not use the learned meaning.
	Reason LearnedMeaningReason
	// Source occurrence of the sentence.
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	// Gloss is the contextual Gloss the provider gave this occurrence, and
	// SentenceTranslation its translation. A disagreeing context keeps both as
	// evidence of the word's other meanings.
	Gloss                      string
	SentenceTranslation        string
	SentenceTranslationTargets []string
	// Form is the form the context was chosen for, and RankingStep the
	// preparation step that chose it (1–4).
	Form        StudyContextForm
	RankingStep int
	// MatchedTokenOrdinals are the sentence tokens the card marks: a separable
	// verb's verb token and its particles, or an Italian Full lemma's verb and
	// clitics written apart from it, in sentence order (ADR 0067 decision 3,
	// ADR 0186 §7). It is empty for every other word, for a clitic written on
	// the verb (which the card's Multiword written form covers), and for a
	// context prepared before marks were stored, which marks the word alone.
	MatchedTokenOrdinals []int
	// Cited are the dictionary senses the context's Gloss cites, for a
	// source-evidence language; they are empty for a modern language.
	Cited StudyCitations
	// Used is true once a graded review has shown the context. A used context is
	// never shown again.
	Used bool
	// Retired is true when an Unsuitable-context report retired the context's
	// sentence for the word (ADR 0157 §12). A retiring report never graded the
	// context, so a retired context is unused and is never shown or counted as
	// ready again. It is derived from the word's reports, never stored.
	Retired bool
	// BookStartOffset is where the context's token sits in its Book's reading
	// order, read from the current analysis. It is derived on read, kept out of
	// storage, and lets the card check it against Read text (ADR 0157 §5).
	BookStartOffset int64
	CreatedAt       time.Time
}

// Source is the occurrence the context's sentence comes from.
func (c ReviewContext) Source() StudyOccurrenceRef {
	return StudyOccurrenceRef{
		BookID: c.BookID, AnalysisRunID: c.AnalysisRunID, CorpusID: c.CorpusID,
		SentenceOrdinal: c.SentenceOrdinal, TokenOrdinal: c.TokenOrdinal,
	}
}

// ReviewContextRecord is a Review context ready to be stored.
type ReviewContextRecord struct {
	ProgressID                      string
	Agreement                       LearnedMeaningAgreement
	Reason                          LearnedMeaningReason
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	Sentence, TargetWord            string
	Gloss, SentenceTranslation      string
	SentenceTranslationTargets      []string
	Form                            StudyContextForm
	RankingStep                     int
	// MatchedTokenOrdinals is ReviewContext.MatchedTokenOrdinals.
	MatchedTokenOrdinals []int
	// Cited are empty for a modern language.
	Cited StudyCitations
}

// ErrReviewContextNotStored is returned when a context was not stored because
// the occurrence was already assessed for the word.
var ErrReviewContextNotStored = errors.New("study: review context was not stored")

// ReviewContextPreparationWindowEnd is the end of the next Study day: the
// start of the Study day after the next one. A word whose review is due before
// it gets its next Review context prepared. Computing it from two Study-day
// starts keeps the window correct across daylight-saving changes.
func ReviewContextPreparationWindowEnd(now time.Time) time.Time {
	return NextStudyDayStart(NextStudyDayStart(now))
}

// ReviewContextScan is a recorded scan that found a word's Corpus exhausted
// (ADR 0157 §9). ProgressID is the word, ExhaustedAt when the scan began, and
// LastLapseAt the word's newest "again" review, the zero time when it never
// lapsed.
type ReviewContextScan struct {
	ProgressID               string
	ExhaustedAt, LastLapseAt time.Time
}

// ReviewContextCorpusChangeMargin is how far before a scan a Corpus change
// still releases the word it exhausted. Every Corpus change time is stamped
// while its transaction runs, before it commits, so a change stamped earlier
// than the scan's start can commit after the scan read its candidates and so
// be missed by it. The margin must exceed the longest transaction that stamps a
// change time. That is analysis publishing, which stamps completed_at with the
// transaction's start (now()) and runs inside the analysis job's context, so it
// is bounded by the job timeout (30 minutes by default,
// MOUSEION_ANALYSIS_JOB_TIMEOUT) and in practice lasts seconds; the margin adds
// five minutes. Raise it if that default is raised. The cost of a longer margin
// is one extra scan after a change shortly before a scan (#2820).
const ReviewContextCorpusChangeMargin = 35 * time.Minute

// Exhausts reports whether the scan still stands for a word: it is later than
// the word's last lapse, and later than the newest change to the language's
// Corpus by more than ReviewContextCorpusChangeMargin. Nothing clears a scan;
// it stops applying once either time moves past it. The scan's time is taken
// from the database clock (DatabaseNow); the margin also absorbs any drift
// from an app-stamped change time.
func (s ReviewContextScan) Exhausts(corpusChangedAt time.Time) bool {
	// The lapse time is app-stamped too, so it gets the same margin.
	floor := s.ExhaustedAt.Add(-ReviewContextCorpusChangeMargin)
	return floor.After(corpusChangedAt) && floor.After(s.LastLapseAt)
}

// ReviewContextsNeeded reports which words have no ready Review context and
// need one prepared one ahead: a Mature word, not held, whose next review is
// due by the end of the next Study day (ADR 0157 §7). A ready context is an
// agreeing one no graded review has used and that no report
// has retired. A word whose scan still exhausts its Corpus is left out until
// the Corpus changes or the word lapses (ADR 0157 §9).
func ReviewContextsNeeded(progress []StudyProgress, contexts []ReviewContext, scans []ReviewContextScan, corpusChangedAt, now time.Time) []StudyProgress {
	windowEnd := ReviewContextPreparationWindowEnd(now)
	var needed []StudyProgress
	for _, item := range ReviewContextsLackingReady(progress, contexts, scans, corpusChangedAt) {
		if StudyReviewDue(item).Before(windowEnd) {
			needed = append(needed, item)
		}
	}
	return needed
}

// ReviewContextsLackingReady is ReviewContextsNeeded without its due window: the
// Mature words with no ready Review context that may have one prepared, whatever
// their next review's date. Keep going uses it to plan a context for the words it
// scored, where the due date is not what makes them leading.
func ReviewContextsLackingReady(progress []StudyProgress, contexts []ReviewContext, scans []ReviewContextScan, corpusChangedAt time.Time) []StudyProgress {
	ready := map[string]bool{}
	for _, context := range contexts {
		if context.Ready() {
			ready[context.ProgressID] = true
		}
	}
	exhausted := map[string]bool{}
	for _, scan := range scans {
		if scan.Exhausts(corpusChangedAt) {
			exhausted[scan.ProgressID] = true
		}
	}
	var needed []StudyProgress
	for _, item := range progress {
		if !StudyReviewRotates(item) || item.Held || ready[item.ID] || exhausted[item.ID] {
			continue
		}
		needed = append(needed, item)
	}
	return needed
}

// NextReadyReviewContext returns the Review context a word's Mature review uses
// next: one that is ready and whose sentence is in its Book's Read text now
// (ADR 0157 §3 and §5, spec #3349). A word's contexts are used in rank order
// (ADR 0157 §8, amended 2026-12-06; ADR 0165 decision 3): the lowest stored
// ranking step first, then a Distinct form against the surfaces Study has shown
// the word, then the ranking's own deterministic occurrence order, then the id.
// The creation time is never compared: copies seeded in one transaction share
// it. One-ahead preparation keeps one context ready, so the order matters only
// for a word with several copies. ok is false when none is usable.
func NextReadyReviewContext(language string, contexts []ReviewContext, readText []StudyBookReadText, shown []string) (ReviewContext, bool) {
	distinct := make(map[string]bool, len(contexts))
	for _, item := range contexts {
		distinct[item.ID] = IsDistinctForm(language, item.Form.Surface, shown)
	}
	var next ReviewContext
	found := false
	for _, item := range contexts {
		if !item.Ready() || !InStudyReadText(readText, item.BookID, item.BookStartOffset) {
			continue
		}
		if !found || reviewContextUsedBefore(item, next, distinct[item.ID], distinct[next.ID]) {
			next, found = item, true
		}
	}
	return next, found
}

// reviewContextUsedBefore reports whether a is used before b: by ranking step,
// then a Distinct form, then occurrence, then id.
func reviewContextUsedBefore(a, b ReviewContext, distinctA, distinctB bool) bool {
	if a.RankingStep != b.RankingStep {
		return a.RankingStep < b.RankingStep
	}
	if distinctA != distinctB {
		return distinctA
	}
	if a.AnalysisRunID != b.AnalysisRunID {
		return a.AnalysisRunID < b.AnalysisRunID
	}
	if a.SentenceOrdinal != b.SentenceOrdinal {
		return a.SentenceOrdinal < b.SentenceOrdinal
	}
	if a.TokenOrdinal != b.TokenOrdinal {
		return a.TokenOrdinal < b.TokenOrdinal
	}
	return a.ID < b.ID
}

// Ready reports whether the context may be shown in a review: it agrees with
// the Learned meaning, no graded review has used it, and no report retired its
// sentence (ADR 0157 §3, §10, §12). It is the one readiness check preparation,
// the stores and the page share.
func (c ReviewContext) Ready() bool {
	return c.Agreement == LearnedMeaningAgrees && !c.Used && !c.Retired
}
