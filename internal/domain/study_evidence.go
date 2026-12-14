package domain

import (
	"strings"
	"time"
)

// StudyEvidenceState is a word's Study state at the moment the learner met it
// while reading. It is rebuilt from the review log, never stored.
type StudyEvidenceState int

const (
	// StudyEvidenceNotInStudy is a word with no graded review and no
	// Already-known answer yet at the moment. A Discarded word is not in study
	// too: a discard changes no review history.
	StudyEvidenceNotInStudy StudyEvidenceState = iota
	// StudyEvidenceInStudy is a word in study whose latest review left it below
	// the Mature interval.
	StudyEvidenceInStudy
	// StudyEvidenceMature is a word whose latest review left at least
	// MatureDays, or which the learner answered Already known.
	StudyEvidenceMature
)

// StudyEvidenceRows lists the evidence table's rows, in its order.
func StudyEvidenceRows() []StudyEvidenceRow {
	return []StudyEvidenceRow{
		StudyEvidenceRowNotInStudyPrimed,
		StudyEvidenceRowNotInStudyNotPrimed,
		StudyEvidenceRowInStudy,
		StudyEvidenceRowMatureShown,
		StudyEvidenceRowMatureDistinctNotShown,
		StudyEvidenceRowMatureOtherNotShown,
	}
}

// StudyEvidenceRow is one row of the evidence table: a word's Study state at the
// moment it was met, with Mature split by whether Study had shown the event's
// written form before that moment (ADR 0165 decision 6), and Not in study split
// by whether a Primer card of the word had a first answer before that moment
// (ADR 0178 decision 8).
type StudyEvidenceRow int

const (
	// StudyEvidenceRowNotInStudyPrimed is a word not in study whose Primer card
	// had a first answer before the moment the learner met it.
	StudyEvidenceRowNotInStudyPrimed StudyEvidenceRow = iota
	// StudyEvidenceRowNotInStudyNotPrimed is a word not in study with no Primer
	// card first answered before the moment.
	StudyEvidenceRowNotInStudyNotPrimed
	// StudyEvidenceRowInStudy is the state unchanged by the two splits.
	StudyEvidenceRowInStudy
	// StudyEvidenceRowMatureShown is a Mature word met in a form Study had
	// already shown the learner.
	StudyEvidenceRowMatureShown
	// StudyEvidenceRowMatureDistinctNotShown is a Mature word met in a form
	// Study had not shown, which is Distinct from the forms Study had shown the
	// word before that moment (ADR 0165 decision 2).
	StudyEvidenceRowMatureDistinctNotShown
	// StudyEvidenceRowMatureOtherNotShown is a Mature word met in a form Study
	// had not shown which is not Distinct, or whose written form is empty.
	StudyEvidenceRowMatureOtherNotShown
)

// StudyEvidenceAt is a word's classification at one moment.
type StudyEvidenceAt struct {
	State StudyEvidenceState
	// FormShown is whether the event's written form is one Study had shown
	// before the moment. The evidence page uses it to split the Mature row.
	FormShown bool
	// FormDistinct is whether the event's written form is Distinct from the
	// forms Study had shown the word before the moment (ADR 0165 decision 2).
	// It is worked out only for a Mature word met in a form Study had not
	// shown; elsewhere it is false.
	FormDistinct bool
	// Primed is whether a Primer card of the word had its first answer before
	// the moment. The evidence page uses it to split the Not-in-study row
	// (ADR 0178 decision 8).
	Primed bool
}

// Row is the table row the classification belongs to.
func (a StudyEvidenceAt) Row() StudyEvidenceRow {
	switch a.State {
	case StudyEvidenceInStudy:
		return StudyEvidenceRowInStudy
	case StudyEvidenceMature:
		switch {
		case a.FormShown:
			return StudyEvidenceRowMatureShown
		case a.FormDistinct:
			return StudyEvidenceRowMatureDistinctNotShown
		default:
			return StudyEvidenceRowMatureOtherNotShown
		}
	case StudyEvidenceNotInStudy:
	}
	if a.Primed {
		return StudyEvidenceRowNotInStudyPrimed
	}
	return StudyEvidenceRowNotInStudyNotPrimed
}

// StudyEvidenceReview is one graded review in a word's history: when it was
// answered, the grade, the scheduling state either side, and the context the
// card showed. ContextKind and ReviewContextID are empty for a review logged
// before D1.
type StudyEvidenceReview struct {
	At              time.Time
	Grade           StudyGrade
	Before, After   StudyMemory
	ContextKind     ReviewContextKind
	ReviewContextID string
}

// StudyEvidenceAlreadyKnown is one Already-known answer in a word's history.
// It makes the word Mature from its moment.
type StudyEvidenceAlreadyKnown struct {
	At time.Time
}

// StudyEvidenceForms indexes the forms Study has shown by the word whose
// material showed them and their case-folded written form, remembering the
// earliest moment each was shown. It is an index, not a list of events, so the
// evidence page looks a form up in constant time rather than comparing every
// event with every form.
type StudyEvidenceForms map[StudyItem]map[string]time.Time

// Add records a non-empty form Study showed the word at the moment. A form
// shown more than once keeps its earliest moment, which is the one that
// decides whether an earlier event met it.
func (f StudyEvidenceForms) Add(identity StudyItem, surface string, at time.Time) {
	key := caseFoldVocabularySurface(surface)
	if key == "" {
		return
	}
	forms := f[identity]
	if forms == nil {
		forms = map[string]time.Time{}
		f[identity] = forms
	}
	if first, ok := forms[key]; !ok || at.Before(first) {
		forms[key] = at
	}
}

// Surfaces returns the case-folded written forms Study has shown the word, the
// input the Distinct-form predicate compares against. A word with no shown form
// gives an empty list.
func (f StudyEvidenceForms) Surfaces(identity StudyItem) []string {
	forms := f[identity]
	if len(forms) == 0 {
		return nil
	}
	surfaces := make([]string, 0, len(forms))
	for surface := range forms {
		surfaces = append(surfaces, surface)
	}
	return surfaces
}

// SurfacesShown returns the case-folded written forms Study had shown the word
// before the moment, or at it, the input the Distinct-form predicate compares
// an unshown event against. A word with no form shown by the moment gives an
// empty list.
func (f StudyEvidenceForms) SurfacesShown(identity StudyItem, moment time.Time) []string {
	forms := f[identity]
	if len(forms) == 0 {
		return nil
	}
	surfaces := make([]string, 0, len(forms))
	for surface, first := range forms {
		if !first.After(moment) {
			surfaces = append(surfaces, surface)
		}
	}
	return surfaces
}

// Shown reports whether the word was shown the surface before the moment, or
// at it. Forms and surfaces compare case-folded, as Study compares them.
func (f StudyEvidenceForms) Shown(identity StudyItem, surface string, moment time.Time) bool {
	key := caseFoldVocabularySurface(surface)
	if key == "" {
		return false
	}
	first, ok := f[identity][key]
	return ok && !first.After(moment)
}

// StudyEvidencePrimed indexes the moments a Primer card of a word had its first
// answer, by the word's identity. It is an index of moments, not a list of
// cards: the evidence page only asks whether one came before an event.
type StudyEvidencePrimed map[StudyItem][]time.Time

// Add records a Primer card of the word first answered at the moment.
func (p StudyEvidencePrimed) Add(identity StudyItem, at time.Time) {
	p[identity] = append(p[identity], at)
}

// Before reports whether a Primer card of the word had its first answer strictly
// before the moment. ADR 0178 decision 8 defines a word as primed before an
// event, so a first answer at the same instant does not count.
func (p StudyEvidencePrimed) Before(identity StudyItem, moment time.Time) bool {
	for _, at := range p[identity] {
		if at.Before(moment) {
			return true
		}
	}
	return false
}

// StudyEvidencePrimerAlreadyKnown is the words with a raw Already-known Primer
// card answer. The evidence page leaves them out of both Not-in-study rows
// (ADR 0190 decision 11), whatever the word's Study progress or a cancelling
// Lookup: the answer alone would flatter priming.
type StudyEvidencePrimerAlreadyKnown map[StudyItem]bool

// StudyEvidenceHistory is everything the stored facts say about one word's
// Study state over time. It is keyed by the word's Study item and rebuilt on
// read.
type StudyEvidenceHistory struct {
	Reviews      []StudyEvidenceReview
	AlreadyKnown []StudyEvidenceAlreadyKnown
}

// StudyEvidenceFacts is the language-wide evidence the page reads: every
// Encounter and Lookup, each word's Study history, every form Study showed the
// learner in the language, when each Primer card of a word was first answered,
// and the raw Already-known answers. It is computed on read and stored nowhere.
type StudyEvidenceFacts struct {
	Events             []StudyEvidenceEvent
	Histories          map[StudyItem]StudyEvidenceHistory
	Forms              StudyEvidenceForms
	Primed             StudyEvidencePrimed
	PrimerAlreadyKnown StudyEvidencePrimerAlreadyKnown
	// WaitingWords is how many new words wait on the current reading evidence:
	// every passing sentence lies outside Read text, and the word is not in
	// study, discarded or held, nor below the Study frequency floor (spec #3349,
	// ADR 0160).
	WaitingWords int
}

// At classifies the word at the moment of an event with the given written
// surface. It is pure: it reads the facts' history, shown forms and Primer
// answers only.
func (e StudyEvidenceFacts) At(identity StudyItem, moment time.Time, surface string) StudyEvidenceAt {
	at := StudyEvidenceAt{
		State:  e.Histories[identity].StateAt(moment),
		Primed: e.Primed.Before(identity, moment),
	}
	at.FormShown = e.Forms.Shown(identity, surface, moment)
	if at.State == StudyEvidenceMature && !at.FormShown {
		at.FormDistinct = IsDistinctForm(identity.Language, surface, e.Forms.SurfacesShown(identity, moment))
	}
	return at
}

// StateAt is the word's Study state at the moment, without the form lookup. An
// answer or review at the same instant counts as having happened: the event is
// "at" that moment, not before it.
func (h StudyEvidenceHistory) StateAt(moment time.Time) StudyEvidenceState {
	state, latest := StudyEvidenceNotInStudy, time.Time{}
	consider := func(at time.Time, next StudyEvidenceState) {
		if at.After(moment) || (!latest.IsZero() && at.Before(latest)) {
			return
		}
		state, latest = next, at
	}
	for _, answer := range h.AlreadyKnown {
		consider(answer.At, StudyEvidenceMature)
	}
	for _, review := range h.Reviews {
		next := StudyEvidenceInStudy
		if review.After.State == StudyStateReview && review.After.ScheduledDays >= MatureDays {
			next = StudyEvidenceMature
		}
		consider(review.At, next)
	}
	return state
}

// caseFoldVocabularySurface is the one case-folded form Study and the
// concordance compare written forms by: trimmed, lowercased, and with Greek
// final sigma folded to sigma, so a form shown in capitals ("ΛΟΓΟΣ") matches
// the same form read ("λόγος"). The SQL reads fold the same way
// (translate(lower(...), 'ς', 'σ')).
func caseFoldVocabularySurface(surface string) string {
	return strings.ReplaceAll(strings.ToLower(strings.TrimSpace(surface)), "ς", "σ")
}

// StudyEvidenceEventKind is whether one reading signal was an Encounter or a
// Lookup.
type StudyEvidenceEventKind int

const (
	// StudyEvidenceEncounter is a word met in a counting Read span.
	StudyEvidenceEncounter StudyEvidenceEventKind = iota
	// StudyEvidenceLookup is a word the learner looked up.
	StudyEvidenceLookup
)

// StudyEvidenceEvent is one Encounter or Lookup of a vocabulary identity, with
// when it happened and the written form the learner met.
type StudyEvidenceEvent struct {
	Identity StudyItem
	Kind     StudyEvidenceEventKind
	At       time.Time
	Surface  string
}

// HasData reports whether any Device reading signal exists. A page with Study
// progress but no Encounter and no Lookup has no evidence to show yet.
func (e StudyEvidenceFacts) HasData() bool { return len(e.Events) > 0 }

// HasReviewData reports whether the review log holds any history. The
// Again-rate table and readiness read only that log, so they are available
// even when no Device reading signal exists.
func (e StudyEvidenceFacts) HasReviewData() bool {
	for _, history := range e.Histories {
		if len(history.Reviews) > 0 {
			return true
		}
	}
	return false
}

// StudyEvidenceTally is the Encounters and Lookups one row counts.
type StudyEvidenceTally struct {
	Encounters, Lookups int64
}

// Tallies counts every event in the row its word had at the event's moment.
func (e StudyEvidenceFacts) Tallies() map[StudyEvidenceRow]StudyEvidenceTally {
	tallies := make(map[StudyEvidenceRow]StudyEvidenceTally, len(StudyEvidenceRows()))
	for _, row := range StudyEvidenceRows() {
		tallies[row] = StudyEvidenceTally{}
	}
	for _, event := range e.Events {
		at := e.At(event.Identity, event.At, event.Surface)
		// A word answered Already known on a Primer card is left out of both
		// Not-in-study rows (ADR 0190 decision 11). Its other rows still count
		// it: the exclusion is about the priming comparison, not the word.
		if at.State == StudyEvidenceNotInStudy && e.PrimerAlreadyKnown[event.Identity] {
			continue
		}
		row := at.Row()
		tally := tallies[row]
		switch event.Kind {
		case StudyEvidenceEncounter:
			tally.Encounters++
		case StudyEvidenceLookup:
			tally.Lookups++
		}
		tallies[row] = tally
	}
	return tallies
}

// StudyEvidenceContextRows lists the Again-rate table's rows, in its order.
func StudyEvidenceContextRows() []StudyEvidenceContextRow {
	return []StudyEvidenceContextRow{
		StudyEvidenceContextReview,
		StudyEvidenceContextIntroducing,
	}
}

// StudyEvidenceContextRow is one row of the Again-rate table: the kind of
// context a Mature review showed.
type StudyEvidenceContextRow int

const (
	// StudyEvidenceContextReview is a Mature review that used a prepared Review
	// context.
	StudyEvidenceContextReview StudyEvidenceContextRow = iota
	// StudyEvidenceContextIntroducing is a Mature review that used the word's
	// introducing Study material.
	StudyEvidenceContextIntroducing
)

// StudyEvidenceContextTally is the reviews one Again-rate row counts and how
// many were answered Again.
type StudyEvidenceContextTally struct {
	Reviews, Again int64
}

// AgainRate is the share of the row's reviews answered Again, as a percentage,
// and false when the row has no reviews.
func (t StudyEvidenceContextTally) AgainRate() (float64, bool) {
	if t.Reviews == 0 {
		return 0, false
	}
	return float64(t.Again) / float64(t.Reviews) * 100, true
}

// StudyEvidenceReadiness is the share of qualifying Mature reviews that used a
// Review context: the D2 gate's measure.
type StudyEvidenceReadiness struct {
	// Used is the reviews that showed a Review context; Qualifying is every
	// counted Mature review.
	Used, Qualifying int64
}

// Share is the percentage Used of Qualifying, and false when no review
// qualifies.
func (r StudyEvidenceReadiness) Share() (float64, bool) {
	if r.Qualifying == 0 {
		return 0, false
	}
	return float64(r.Used) / float64(r.Qualifying) * 100, true
}

// ContextTallies counts the Mature reviews since D1 in their context row and
// returns readiness. A review counts when its context kind is recorded and the
// word was Mature before it: its interval before the review was at least
// MatureDays. Already-known answers are not graded reviews and never
// count.
func (e StudyEvidenceFacts) ContextTallies() (map[StudyEvidenceContextRow]StudyEvidenceContextTally, StudyEvidenceReadiness) {
	tallies := make(map[StudyEvidenceContextRow]StudyEvidenceContextTally, len(StudyEvidenceContextRows()))
	for _, row := range StudyEvidenceContextRows() {
		tallies[row] = StudyEvidenceContextTally{}
	}
	var readiness StudyEvidenceReadiness
	for _, history := range e.Histories {
		for _, review := range history.Reviews {
			if review.ContextKind == "" || review.Before.State != StudyStateReview || review.Before.ScheduledDays < MatureDays {
				continue
			}
			row := StudyEvidenceContextIntroducing
			if review.ContextKind == ReviewContextReview {
				row = StudyEvidenceContextReview
				readiness.Used++
			}
			tally := tallies[row]
			tally.Reviews++
			if review.Grade == StudyGradeAgain {
				tally.Again++
			}
			tallies[row] = tally
			readiness.Qualifying++
		}
	}
	return tallies, readiness
}
