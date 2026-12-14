package domain

import "slices"

// StudyPreScreenedWord is one Pre-screened-word candidate as planning reads it:
// the word a Primer card first answered Already known, with the facts that
// decide whether it enters study now (ADR 0190 §5). Occurrences are the word's
// occurrences in Read text, whose sentences the counting Read spans cover
// entirely; meeting the word in one of them carries the claim.
type StudyPreScreenedWord struct {
	StudyItem
	// InStudy is whether the learner has Study progress in the word, withdrawn
	// included.
	InStudy bool
	// HasResolvedLookup is whether a Lookup resolved to the word, which cancels
	// the pre-screen.
	HasResolvedLookup bool
	// Occurrences are the word's occurrences in Read text. An empty list means
	// the learner has not met the word in Read text, so it stays pre-screened.
	Occurrences []StudyOccurrenceRef
}

// StudyPreScreenedEnters reports whether a Pre-screened word enters study now:
// it is still Pre-screened and the learner has met it in Read text (ADR 0190
// §5). A word already in study stays untouched, and one never met in Read text
// stays pre-screened with no expiry.
func StudyPreScreenedEnters(word StudyPreScreenedWord) bool {
	return StudyPreScreened(StudyPreScreenedFacts{
		AlreadyKnownAnswer: true,
		InStudy:            word.InStudy,
		HasResolvedLookup:  word.HasResolvedLookup,
	}) && len(word.Occurrences) > 0
}

// StudyItemBefore orders two Study items by their vocabulary identity: lemma,
// then part of speech, then lexical discriminator. A Pre-screened read and the
// fixture store both return their words in this order, so one comparator keeps
// the two in agreement.
func StudyItemBefore(a, b StudyItem) bool {
	if a.CanonicalLemma != b.CanonicalLemma {
		return a.CanonicalLemma < b.CanonicalLemma
	}
	if a.UPOS != b.UPOS {
		return a.UPOS < b.UPOS
	}
	return a.LexicalDiscriminator < b.LexicalDiscriminator
}

// StudyPreScreenedEntrance is one Pre-screened word that entered study. Material
// Kept reports that its current Study material already quotes Read text, so it
// serves the first review and needs no replacement (ADR 0179 §8).
type StudyPreScreenedEntrance struct {
	StudyItem
	MaterialKept bool
}

// StudyPreScreenedKeepsMaterial reports whether a word's current Study material
// already quotes a sentence the learner read, so it can serve as the word's
// first material (ADR 0179 §8, ADR 0190 §5). Only ready material does: a pending
// or unpreparable record has no sentence to quote, and material from another
// occurrence is prepared again from Read text.
func StudyPreScreenedKeepsMaterial(material StudyMaterial, occurrences []StudyOccurrenceRef) bool {
	if material.State != StudyMaterialReady {
		return false
	}
	source := material.Source()
	return slices.ContainsFunc(occurrences, source.sameRun)
}
