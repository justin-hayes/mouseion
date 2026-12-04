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
	// FluencyMaturityDays, or which the learner answered Already known.
	StudyEvidenceMature
)

// StudyEvidenceRows lists the evidence table's rows, in its order.
func StudyEvidenceRows() []StudyEvidenceRow {
	return []StudyEvidenceRow{
		StudyEvidenceRowNotInStudy,
		StudyEvidenceRowInStudy,
		StudyEvidenceRowMatureShown,
		StudyEvidenceRowMatureNotShown,
	}
}

// StudyEvidenceRow is one row of the evidence table: a word's Study state at the
// moment it was met, with Mature split by whether Study had shown the event's
// written form before that moment.
type StudyEvidenceRow int

const (
	// StudyEvidenceRowNotInStudy and StudyEvidenceRowInStudy are the states
	// unchanged by the form split.
	StudyEvidenceRowNotInStudy StudyEvidenceRow = iota
	StudyEvidenceRowInStudy
	// StudyEvidenceRowMatureShown is a Mature word met in a form Study had
	// already shown the learner.
	StudyEvidenceRowMatureShown
	// StudyEvidenceRowMatureNotShown is a Mature word met in a form Study had
	// not shown, or whose written form is empty.
	StudyEvidenceRowMatureNotShown
)

// Row is the table row the classification belongs to.
func (a StudyEvidenceAt) Row() StudyEvidenceRow {
	switch a.State {
	case StudyEvidenceInStudy:
		return StudyEvidenceRowInStudy
	case StudyEvidenceMature:
		if a.FormShown {
			return StudyEvidenceRowMatureShown
		}
		return StudyEvidenceRowMatureNotShown
	default:
		return StudyEvidenceRowNotInStudy
	}
}

// StudyEvidenceReview is one graded review in a word's history: when it was
// answered and the scheduling state it left.
type StudyEvidenceReview struct {
	At    time.Time
	After StudyMemory
}

// StudyEvidenceAlreadyKnown is one Already-known answer in a word's history.
// It makes the word Mature from its moment.
type StudyEvidenceAlreadyKnown struct {
	At time.Time
}

// StudyEvidenceForm is a written form Study showed the learner, and when.
type StudyEvidenceForm struct {
	Surface string
	ShownAt time.Time
}

// StudyEvidenceHistory is everything the stored facts say about one word's
// Study state over time. It is keyed by the word's Study item and rebuilt on
// read.
type StudyEvidenceHistory struct {
	Reviews      []StudyEvidenceReview
	AlreadyKnown []StudyEvidenceAlreadyKnown
}

// StudyEvidenceAt is a word's classification at one moment.
type StudyEvidenceAt struct {
	State StudyEvidenceState
	// FormShown is whether the event's written form is one Study had shown
	// before the moment. The evidence page uses it to split the Mature row.
	FormShown bool
}

// At classifies the word at the moment of an event with the given written
// surface. It is pure: it reads the facts' history and shown forms only.
func (e StudyEvidenceFacts) At(identity StudyItem, moment time.Time, surface string) StudyEvidenceAt {
	return StudyEvidenceAt{State: e.Histories[identity].StateAt(moment), FormShown: e.formShown(surface, moment)}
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
		if review.After.State == StudyStateReview && review.After.ScheduledDays >= FluencyMaturityDays {
			next = StudyEvidenceMature
		}
		consider(review.At, next)
	}
	return state
}

// formShown reports whether the surface is one of the forms Study showed before
// the moment. Forms and surfaces compare case-folded, as Fluency compares them.
func (e StudyEvidenceFacts) formShown(surface string, moment time.Time) bool {
	key := studyEvidenceSurfaceKey(surface)
	if key == "" {
		return false
	}
	for _, form := range e.Forms {
		if form.ShownAt.After(moment) {
			continue
		}
		if studyEvidenceSurfaceKey(form.Surface) == key {
			return true
		}
	}
	return false
}

// studyEvidenceSurfaceKey is the case-folded form the evidence page compares.
func studyEvidenceSurfaceKey(surface string) string {
	return strings.ToLower(strings.TrimSpace(surface))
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

// StudyEvidenceFacts is the language-wide evidence the page reads: every Encounter
// and Lookup, each word's Study history, and every form Study showed the learner
// in the language. It is computed on read and stored nowhere.
type StudyEvidenceFacts struct {
	Events    []StudyEvidenceEvent
	Histories map[StudyItem]StudyEvidenceHistory
	Forms     []StudyEvidenceForm
}

// HasData reports whether any Device reading signal exists. A page with Study
// progress but no Encounter and no Lookup has no evidence to show yet.
func (e StudyEvidenceFacts) HasData() bool { return len(e.Events) > 0 }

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
		row := e.At(event.Identity, event.At, event.Surface).Row()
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
