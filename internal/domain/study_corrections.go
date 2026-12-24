package domain

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// StudyOccurrenceRef names one analyzed occurrence: the Book, analysis run,
// corpus, sentence and token a Study sentence was taken from. It is plain
// data, not a foreign key, so a replaced analysis never deletes a sentence the
// learner has been shown (ADR 0134 §2).
type StudyOccurrenceRef struct {
	BookID, AnalysisRunID, CorpusID string
	SentenceOrdinal, TokenOrdinal   int64
	// UnitID, StartOffset and EndOffset locate the token in the Book's
	// extracted unit. They are what an Analysis update carries decisions across
	// runs by (ADR 0126), so they find the same occurrence in a new run. They
	// are empty when unknown.
	UnitID                 string
	StartOffset, EndOffset int64
}

// StudyRef names the occurrence as a Study occurrence reference, with the
// locator an Analysis update carries decisions across runs by.
func (o LemmaReviewOccurrence) StudyRef() StudyOccurrenceRef {
	return StudyOccurrenceRef{
		BookID: o.BookID, AnalysisRunID: o.AnalysisRunID, CorpusID: o.CorpusID,
		SentenceOrdinal: o.SentenceOrdinal, TokenOrdinal: o.TokenOrdinal,
		UnitID: o.SourceDocumentID, StartOffset: o.StartOffset, EndOffset: o.EndOffset,
	}
}

// sameRun reports that the other ref is this occurrence in the same analysis
// run: the same sentence and token ordinals.
func (r StudyOccurrenceRef) sameRun(o StudyOccurrenceRef) bool {
	return r.BookID == o.BookID && r.AnalysisRunID == o.AnalysisRunID && r.CorpusID == o.CorpusID &&
		r.SentenceOrdinal == o.SentenceOrdinal && r.TokenOrdinal == o.TokenOrdinal
}

// sameToken reports that the other ref is the same token of the same Book,
// wherever its run puts it.
func (r StudyOccurrenceRef) sameToken(o StudyOccurrenceRef) bool {
	return r.UnitID != "" && r.BookID == o.BookID && r.UnitID == o.UnitID && r.StartOffset == o.StartOffset && r.EndOffset == o.EndOffset
}

// StudySentence is an analyzed occurrence with the sentence holding it, as one
// analysis run stores them.
type StudySentence struct {
	Occurrence StudyOccurrenceRef
	Text       string
}

// StudyRefreshAction is what an Analysis update leaves a stored sentence
// needing (ADR 0154).
type StudyRefreshAction string

const (
	// StudyRefreshNone leaves the stored material as it is.
	StudyRefreshNone StudyRefreshAction = ""
	// StudyRefreshRelocate names the occurrence in the Book's current analysis:
	// the same token still sits in the same sentence.
	StudyRefreshRelocate StudyRefreshAction = "relocate"
	// StudyRefreshRefresh replaces the stored material: the same token now sits
	// in a different sentence.
	StudyRefreshRefresh StudyRefreshAction = "refresh"
)

// StudySentenceEvidence compares the sentence stored with Study material or a
// Review context with the sentence that holds the same token in the Book's
// current analysis. Source carries the stored occurrence and its locator;
// Current is the occurrence the locator now finds, zero when the current
// analysis does not hold it.
type StudySentenceEvidence struct {
	Source, Current           StudyOccurrenceRef
	Sentence, CurrentSentence string
}

// StudyOccurrenceIdentifies reports whether an occurrence still resolves to the
// item's identity under current decisions: it is not excluded, its effective
// lemma is the item's, and its part of speech matches. An Idiom's occurrence is
// one of the words in its headword, never the headword itself, so only the
// exclusion applies to it.
func StudyOccurrenceIdentifies(item StudyItem, excluded bool, effectiveLemma string, upos UPOS) bool {
	if excluded {
		return false
	}
	if item.IsIdiom() {
		return true
	}
	return effectiveLemma == item.CanonicalLemma && (item.UPOS == "" || upos == item.UPOS)
}

// ReviewStudySentence decides what an Analysis update leaves a stored sentence
// needing. An occurrence still in its own run with the sentence it stores needs
// nothing. The same token keeps its material, which then names the current
// analysis, when the sentence around it is unchanged, and needs a refresh when
// the sentence changed. That includes an occurrence a relocation already moved
// into its new run while the stored sentence stayed the one from the old run.
// An occurrence the current analysis does not hold needs nothing here: the
// correction check decides what an occurrence that left the library needs.
func ReviewStudySentence(e StudySentenceEvidence) (StudyOccurrenceRef, StudyRefreshAction) {
	if e.Current.BookID == "" || !e.Source.sameToken(e.Current) {
		return StudyOccurrenceRef{}, StudyRefreshNone
	}
	if strings.TrimSpace(e.Sentence) == strings.TrimSpace(e.CurrentSentence) {
		if e.Source.sameRun(e.Current) {
			return StudyOccurrenceRef{}, StudyRefreshNone
		}
		return e.Current, StudyRefreshRelocate
	}
	return e.Current, StudyRefreshRefresh
}

// StudyEvidenceFingerprint identifies a set of occurrences, whatever their
// order, so a word whose material could not be prepared is only tried again
// when its evidence is not what the failed attempt saw.
func StudyEvidenceFingerprint(refs []StudyOccurrenceRef) string {
	lines := make([]string, 0, len(refs))
	for _, ref := range refs {
		lines = append(lines, fmt.Sprintf("%s|%s|%s|%d|%d", ref.BookID, ref.AnalysisRunID, ref.CorpusID, ref.SentenceOrdinal, ref.TokenOrdinal))
	}
	slices.Sort(lines)
	sum := sha256.Sum256([]byte(strings.Join(lines, "\n")))
	return hex.EncodeToString(sum[:])
}

// Source is the occurrence the material's sentence was taken from.
func (m StudyMaterial) Source() StudyOccurrenceRef {
	return StudyOccurrenceRef{
		BookID: m.BookID, AnalysisRunID: m.AnalysisRunID, CorpusID: m.CorpusID,
		SentenceOrdinal: m.SentenceOrdinal, TokenOrdinal: m.TokenOrdinal,
	}
}

// StudyEvidenceAction is what a word's progress needs once its introducing
// occurrence is checked against current evidence (ADR 0134 §6).
type StudyEvidenceAction string

const (
	// StudyEvidenceNone leaves the word as it is.
	StudyEvidenceNone StudyEvidenceAction = ""
	// StudyEvidenceReintroduce replaces the word's Study material: its
	// introducing occurrence no longer resolves to its identity, but another
	// occurrence does. The FSRS state is kept.
	StudyEvidenceReintroduce StudyEvidenceAction = "reintroduce"
	// StudyEvidenceWithdraw withdraws the word: no valid occurrence of its
	// identity remains in the library. Its progress is kept.
	StudyEvidenceWithdraw StudyEvidenceAction = "withdraw"
	// StudyEvidenceReturn returns a withdrawn word whose introducing
	// occurrence resolves to its identity again.
	StudyEvidenceReturn StudyEvidenceAction = "return"
	// StudyEvidenceReturnReintroduce returns a withdrawn word whose evidence
	// reappeared elsewhere, and re-introduces it there.
	StudyEvidenceReturnReintroduce StudyEvidenceAction = "return-reintroduce"
)

// StudyEvidence is what is known about one word in study when it is checked:
// whether it is withdrawn, the occurrence its material was taken from, and the
// occurrences that resolve to its identity under current evidence (confirmed
// Lemma corrections, Occurrence exclusions and the published analysis).
type StudyEvidence struct {
	Withdrawn bool
	Source    StudyOccurrenceRef
	// Valid lists occurrences of the identity under current evidence: all of
	// them, or the few that decide the review (see StudyEvidenceWitnesses). A
	// withdrawn word whose material was found unpreparable needs all of them,
	// for the fingerprint.
	Valid []StudyOccurrenceRef
	// CurrentUnpreparable reports that the word's current Study material was
	// found unpreparable, and FailedEvidence is the fingerprint of the
	// occurrences that attempt saw. A withdrawn word is only tried again when
	// its evidence differs, so an unpreparable record never loops through the
	// provider.
	CurrentUnpreparable bool
	FailedEvidence      string
}

// StudyEvidenceWitnesses reduces the identity's occurrences to those that decide
// ReviewStudyEvidence: the source occurrence in its own run, else the same token
// in a new run, else any one occurrence, else none. A store that cannot list
// every occurrence cheaply returns the same witness, so the decision is the one
// the full list gives (#2705).
func StudyEvidenceWitnesses(valid []StudyOccurrenceRef, source StudyOccurrenceRef) []StudyOccurrenceRef {
	if i := slices.IndexFunc(valid, source.sameRun); i >= 0 {
		return valid[i : i+1]
	}
	if i := slices.IndexFunc(valid, source.sameToken); i >= 0 {
		return valid[i : i+1]
	}
	if len(valid) > 0 {
		return valid[:1]
	}
	return nil
}

// StudyRelocation finds the word's introducing occurrence in a new analysis
// run: the same token of the same Book, which still resolves to the word's
// identity. ok is false when the occurrence is still in its own run or cannot
// be found.
func StudyRelocation(e StudyEvidence) (StudyOccurrenceRef, bool) {
	if slices.ContainsFunc(e.Valid, e.Source.sameRun) {
		return StudyOccurrenceRef{}, false
	}
	for _, occurrence := range e.Valid {
		if e.Source.sameToken(occurrence) {
			return occurrence, true
		}
	}
	return StudyOccurrenceRef{}, false
}

// ReviewStudyEvidence decides what a word's introducing occurrence requires. A
// word whose introducing occurrence still resolves to its identity is left
// alone. One that no longer does is re-introduced when another occurrence is
// valid, and withdrawn when none is. A withdrawn word returns when evidence
// reappears. The identity a correction points to is never put into study here:
// this only acts on words already in study.
func ReviewStudyEvidence(e StudyEvidence) StudyEvidenceAction {
	_, relocated := StudyRelocation(e)
	resolves := relocated || slices.ContainsFunc(e.Valid, e.Source.sameRun)
	switch {
	case e.Withdrawn && (len(e.Valid) == 0 || (e.CurrentUnpreparable && e.FailedEvidence == StudyEvidenceFingerprint(e.Valid))):
		return StudyEvidenceNone
	case e.Withdrawn && resolves && !e.CurrentUnpreparable:
		return StudyEvidenceReturn
	case e.Withdrawn:
		return StudyEvidenceReturnReintroduce
	case len(e.Valid) == 0:
		return StudyEvidenceWithdraw
	case resolves:
		return StudyEvidenceNone
	default:
		return StudyEvidenceReintroduce
	}
}

// RetiredStudyOccurrence reports whether the occurrence is in a sentence the
// learner retired as the word's context with an Unsuitable-context report
// (ADR 0135 §3). The report retires the sentence, so every token of the word in
// it is retired, whichever token was reported. The retired refs name the
// sentence in each run it is known in: the run it was reported in, and the
// Book's current run when an Analysis update carried the reported token there
// (same source span, surface and source lemma, as a Lemma correction is
// carried). The store resolves them; this matches by run and sentence.
func RetiredStudyOccurrence(retired []StudyOccurrenceRef, ref StudyOccurrenceRef) bool {
	for _, item := range retired {
		if item.sameSentence(ref) {
			return true
		}
	}
	return false
}

// sameSentence reports that the other ref is in the same sentence of the same
// analysis run, whatever its token.
func (r StudyOccurrenceRef) sameSentence(o StudyOccurrenceRef) bool {
	return r.BookID == o.BookID && r.AnalysisRunID == o.AnalysisRunID && r.CorpusID == o.CorpusID && r.SentenceOrdinal == o.SentenceOrdinal
}

// StudyRef is the occurrence a concordance result names, with its locator.
func (o ConcordanceResultOccurrence) StudyRef() StudyOccurrenceRef {
	return StudyOccurrenceRef{
		BookID: o.BookID, AnalysisRunID: o.AnalysisRunID, CorpusID: o.CorpusID,
		SentenceOrdinal: o.SentenceOrdinal, TokenOrdinal: o.TokenOrdinal,
		UnitID: o.UnitID, StartOffset: o.UnitStartOffset, EndOffset: o.UnitEndOffset,
	}
}
