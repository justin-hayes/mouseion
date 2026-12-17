package study

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/justin-hayes/mouseion/internal/analyzer"
	"github.com/justin-hayes/mouseion/internal/canonicalization"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/justin-hayes/mouseion/internal/idiom"
	"github.com/justin-hayes/mouseion/internal/persistence"
)

// idiomReviewReadStore is what checking an Idiom against current evidence
// reads.
type idiomReviewReadStore interface {
	ListStudyIdiomCandidates(ctx context.Context, owner, language, indexVersion string) ([]domain.StudyCandidate, int64, error)
	GetStudyMaterial(ctx context.Context, owner, id string) (domain.StudyMaterial, error)
	ListCurrentStudyMaterial(ctx context.Context, owner, language string) ([]domain.StudyMaterial, error)
	ListStudyEffectiveTokens(ctx context.Context, owner, book, run, corpus string, ordinals []int64) (map[int64][]analyzer.Token, error)
	ListStudyIdiomSentenceRefs(ctx context.Context, owner, language, headword string, words []string) ([]persistence.StudyIdiomSentenceRef, error)
	// StudyOccurrenceLocator completes a stored occurrence with the locator an
	// Analysis update carries across runs; StudyOccurrenceSentence finds the
	// same token, and the sentence holding it, in the Book's current analysis.
	StudyOccurrenceLocator(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudyOccurrenceRef, error)
	StudyOccurrenceSentence(ctx context.Context, owner string, ref domain.StudyOccurrenceRef) (domain.StudySentence, error)
}

// idiomReviewWriteStore is what checking an Idiom against current evidence
// writes.
type idiomReviewWriteStore interface {
	SupersedeStudyMaterial(ctx context.Context, owner, materialID string) error
	SetStudyWordWithdrawn(ctx context.Context, owner, progressID string, withdrawn bool, now time.Time) error
	RelocateStudyMaterial(ctx context.Context, owner, materialID string, ref domain.StudyOccurrenceRef) error
	RestoreStudyMaterial(ctx context.Context, owner string, word domain.StudyProgress) error
}

// idiomReviewStore is what checking an Idiom against current evidence reads and
// writes (ADR 0137 §5). The PostgreSQL store satisfies it.
type idiomReviewStore interface {
	idiomReviewReadStore
	idiomReviewWriteStore
}

// KeepIdiomReviewable returns an Idiom that waits for replacement material to
// the material it was last reviewed in, while the language's idiom switch is
// off: no replacement is prepared then, so it would never be reviewed again
// (spec #2748). It reports whether it did. With the switch on, or for a word or
// an Idiom that is not waiting, nothing changes.
func (s *Service) KeepIdiomReviewable(ctx context.Context, owner string, word domain.StudyProgress) (bool, error) {
	if !word.IsIdiom() || word.Held || !word.Reintroducing || word.Withdrawn || s.idioms.active(word.Language) {
		return false, nil
	}
	return true, ignoreMissing(s.idiomReview.RestoreStudyMaterial(ctx, owner, word))
}

// ReviewIdiom checks one Idiom in study against current evidence and applies
// what that requires, reporting whether its progress or material changed
// (ADR 0137 §5). Corrections never create reviews, and the Idiom's progress is
// never deleted.
//
//   - With no candidate left in the Corpus the Idiom is withdrawn. A dictionary
//     or reviewed-list refresh that drops the headword rebuilds the counts
//     without it, so it ends here too. While a Book's counts are not ready the
//     Book is not counted as having none: the Idiom is not withdrawn.
//   - A withdrawn Idiom returns, on new material, when a candidate reappears,
//     unless it was withdrawn because its material could not be prepared.
//   - Otherwise its introducing sentence must still match the headword on the
//     effective lemmas, after Lemma corrections, Occurrence exclusions and
//     Analysis updates; if it does not, the Idiom is re-introduced.
//
// Without an idiom index there is no evidence either way and nothing changes.
func (s *Service) ReviewIdiom(ctx context.Context, owner string, word domain.StudyProgress, now time.Time) (bool, error) {
	// A discarded Idiom is held: its material is left as it is until Restore.
	if s.idioms == nil || s.idioms.Index == nil || word.Held {
		return false, nil
	}
	return reviewIdiom(ctx, s.idiomReview, s.idioms, s.idioms.active(word.Language), owner, word, now)
}

func reviewIdiom(ctx context.Context, store idiomReviewStore, avoidance *IdiomAvoidance, active bool, owner string, word domain.StudyProgress, now time.Time) (bool, error) {
	if !word.IsIdiom() {
		return false, nil
	}
	candidates, pending, err := store.ListStudyIdiomCandidates(ctx, owner, word.Language, avoidance.IndexVersion)
	if err != nil {
		return false, err
	}
	hasCandidate := false
	for _, candidate := range candidates {
		if candidate.StudyItem == word.StudyItem {
			hasCandidate = true
			break
		}
	}
	switch {
	case !hasCandidate && pending > 0:
		// A Book's counts are not ready: it may hold candidates, so it does not
		// count as having none. Nothing changes until the counts are rebuilt.
		return false, nil
	case !hasCandidate:
		if word.Withdrawn {
			return false, nil
		}
		return true, ignoreMissing(store.SetStudyWordWithdrawn(ctx, owner, word.ID, true, now))
	case !active:
		// With the language's switch off no Idiom material is prepared, so a
		// replacement would never arrive: the Idiom keeps its reviews as they are.
		return false, nil
	case word.Withdrawn:
		return returnIdiom(ctx, store, avoidance, owner, word, now)
	}
	material, err := store.GetStudyMaterial(ctx, owner, word.MaterialID)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	matches, err := introducingSentenceMatches(ctx, store, avoidance, owner, word, material)
	if err != nil || matches {
		return false, err
	}
	return true, ignoreMissing(store.SupersedeStudyMaterial(ctx, owner, word.MaterialID))
}

// returnIdiom brings a withdrawn Idiom back when evidence reappears, and
// replaces its material so it is re-introduced in a current sentence. One
// withdrawn because its material was unpreparable stays withdrawn until its
// sentences differ from the ones that attempt saw.
func returnIdiom(ctx context.Context, store idiomReviewStore, avoidance *IdiomAvoidance, owner string, word domain.StudyProgress, now time.Time) (bool, error) {
	all, err := store.ListCurrentStudyMaterial(ctx, owner, word.Language)
	if err != nil {
		return false, err
	}
	var current domain.StudyMaterial
	for _, item := range all {
		if item.StudyItem == word.StudyItem {
			current = item
			break
		}
	}
	if current.State == domain.StudyMaterialUnpreparable {
		// It returns only on evidence the failed attempt did not see.
		seen, err := idiomEvidence(ctx, store, avoidance, owner, word.StudyItem)
		if err != nil || current.EvidenceFingerprint == domain.StudyEvidenceFingerprint(seen) {
			return false, err
		}
	}
	if err := store.SetStudyWordWithdrawn(ctx, owner, word.ID, false, now); err != nil {
		return false, ignoreMissing(err)
	}
	if current.ID == "" {
		return true, nil
	}
	return true, ignoreMissing(store.SupersedeStudyMaterial(ctx, owner, current.ID))
}

// introducingSentenceMatches reports whether the Idiom's introducing token still
// holds a candidate of its headword in a current analysis of a Book in the
// language. The token is found by its locator, as a word's is, so an Analysis
// update that re-published an unchanged sentence moves the material to the new
// analysis, and a changed sentence is refreshed from the same token instead of
// re-introducing the Idiom (ADR 0154 §7). A token the current analysis no longer
// holds, or a sentence no longer a candidate of the Book, does not match.
func introducingSentenceMatches(ctx context.Context, store idiomReviewStore, avoidance *IdiomAvoidance, owner string, word domain.StudyProgress, material domain.StudyMaterial) (bool, error) {
	located, err := store.StudyOccurrenceLocator(ctx, owner, material.Source())
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	current, err := store.StudyOccurrenceSentence(ctx, owner, located)
	if errors.Is(err, domain.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	ref, action := domain.ReviewStudySentence(domain.StudySentenceEvidence{
		Source: located, Current: current.Occurrence, Sentence: material.Sentence, CurrentSentence: current.Text,
	})
	switch action {
	case domain.StudyRefreshRefresh:
		return false, nil
	case domain.StudyRefreshRelocate:
		if err := store.RelocateStudyMaterial(ctx, owner, material.ID, ref); err != nil {
			return false, err
		}
	case domain.StudyRefreshNone:
	}
	headword, _ := word.Headword()
	reader := &idiomReader{avoidance: avoidance, index: idiom.NewCachedIndex(avoidance.Index), language: canonicalization.NormalizeLanguage(word.Language)}
	entry, found, err := reader.entry(ctx, headword)
	if err != nil || !found {
		// A refresh dropped the headword: its Corpus counts say so once they
		// are rebuilt, and the Idiom is withdrawn then. Until then there is
		// no sentence to compare it with.
		return true, err
	}
	// The sentence must still be a candidate of a Book in the language, found
	// in the Book's current analysis. The identity view carries no language, so
	// the query adds it.
	inLibrary, err := idiomSentenceInLibrary(ctx, store, owner, word.Language, entry, current.Occurrence)
	if err != nil || !inLibrary {
		return false, err
	}
	tokens, err := store.ListStudyEffectiveTokens(ctx, owner, current.Occurrence.BookID, current.Occurrence.AnalysisRunID, current.Occurrence.CorpusID, []int64{current.Occurrence.SentenceOrdinal})
	if err != nil {
		return false, err
	}
	sentence := tokens[current.Occurrence.SentenceOrdinal]
	if len(sentence) == 0 {
		return false, nil
	}
	return idiomCandidateHoldsAnchor(ctx, reader, headword, sentence, current.Occurrence.TokenOrdinal)
}

// idiomCandidateHoldsAnchor reports whether the sentence has a candidate of the
// headword that holds the token ordinal.
func idiomCandidateHoldsAnchor(ctx context.Context, reader *idiomReader, headword string, sentence []analyzer.Token, anchor int64) (bool, error) {
	candidates, err := idiom.CandidatesInSentence(ctx, reader.index, reader.language, sentence)
	if err != nil {
		return false, fmt.Errorf("study: idiom candidates: %w", err)
	}
	for _, candidate := range candidates {
		if strings.EqualFold(candidate.Entry.Headword, headword) && slices.Contains(candidate.MatchedTokenOrdinals, int(anchor)) {
			return true, nil
		}
	}
	return false, nil
}

// idiomSentenceInLibrary reports whether the occurrence's sentence is one of
// the Idiom's candidate sentences in a current analysis of a Book in the
// language.
func idiomSentenceInLibrary(ctx context.Context, store idiomReviewStore, owner, language string, entry idiom.Entry, occurrence domain.StudyOccurrenceRef) (bool, error) {
	refs, err := store.ListStudyIdiomSentenceRefs(ctx, owner, language, entry.Headword, entry.MatchingWords())
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(refs, func(ref persistence.StudyIdiomSentenceRef) bool {
		return ref.BookID == occurrence.BookID && ref.AnalysisRunID == occurrence.AnalysisRunID &&
			ref.CorpusID == occurrence.CorpusID && ref.SentenceOrdinal == occurrence.SentenceOrdinal
	}), nil
}

// idiomEvidence names the candidate sentences the Idiom has now, as the
// evidence an unpreparable attempt saw and a later check compares with.
func idiomEvidence(ctx context.Context, store interface {
	ListStudyIdiomSentenceRefs(ctx context.Context, owner, language, headword string, words []string) ([]persistence.StudyIdiomSentenceRef, error)
}, avoidance *IdiomAvoidance, owner string, item domain.StudyItem,
) ([]domain.StudyOccurrenceRef, error) {
	headword, _ := item.Headword()
	reader := &idiomReader{avoidance: avoidance, index: idiom.NewCachedIndex(avoidance.Index), language: canonicalization.NormalizeLanguage(item.Language)}
	entry, found, err := reader.entry(ctx, headword)
	if err != nil || !found {
		return nil, err
	}
	refs, err := store.ListStudyIdiomSentenceRefs(ctx, owner, reader.language, entry.Headword, entry.MatchingWords())
	if err != nil {
		return nil, err
	}
	seen := make([]domain.StudyOccurrenceRef, len(refs))
	for i, ref := range refs {
		seen[i] = domain.StudyOccurrenceRef{BookID: ref.BookID, AnalysisRunID: ref.AnalysisRunID, CorpusID: ref.CorpusID, SentenceOrdinal: ref.SentenceOrdinal}
	}
	return seen, nil
}

// ignoreMissing drops the not-found of a word or material another request
// already changed.
func ignoreMissing(err error) error {
	if errors.Is(err, domain.ErrNotFound) {
		return nil
	}
	return err
}
