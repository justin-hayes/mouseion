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

// StudyEvidenceStates lists the states the evidence page shows, in its order.
func StudyEvidenceStates() []StudyEvidenceState {
	return []StudyEvidenceState{StudyEvidenceNotInStudy, StudyEvidenceInStudy, StudyEvidenceMature}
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
// Study state and the forms it showed over time. It is keyed by the word's
// Study item and rebuilt on read.
type StudyEvidenceHistory struct {
	Reviews      []StudyEvidenceReview
	AlreadyKnown []StudyEvidenceAlreadyKnown
	Forms        []StudyEvidenceForm
}

// StudyEvidenceAt is a word's classification at one moment.
type StudyEvidenceAt struct {
	State StudyEvidenceState
	// FormShown is whether the event's written form is one Study had shown
	// before the moment. The evidence page uses it to split the Mature row.
	FormShown bool
}

// At classifies the word at the moment of an event with the given written
// surface. It is pure: it reads the history only.
func (h StudyEvidenceHistory) At(moment time.Time, surface string) StudyEvidenceAt {
	return StudyEvidenceAt{State: h.StateAt(moment), FormShown: h.formShown(surface, moment)}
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
func (h StudyEvidenceHistory) formShown(surface string, moment time.Time) bool {
	key := studyEvidenceSurfaceKey(surface)
	if key == "" {
		return false
	}
	for _, form := range h.Forms {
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
// and Lookup, and each word's Study history. It is computed on read and stored
// nowhere.
type StudyEvidenceFacts struct {
	Events    []StudyEvidenceEvent
	Histories map[StudyItem]StudyEvidenceHistory
}

// HasData reports whether any Device reading signal exists. A page with Study
// progress but no Encounter and no Lookup has no evidence to show yet.
func (e StudyEvidenceFacts) HasData() bool { return len(e.Events) > 0 }

// StudyEvidenceTally is the Encounters and Lookups one state row counts.
type StudyEvidenceTally struct {
	Encounters, Lookups int64
}

// Tallies counts every event in the state its word had at the event's moment.
func (e StudyEvidenceFacts) Tallies() map[StudyEvidenceState]StudyEvidenceTally {
	tallies := make(map[StudyEvidenceState]StudyEvidenceTally, len(StudyEvidenceStates()))
	for _, state := range StudyEvidenceStates() {
		tallies[state] = StudyEvidenceTally{}
	}
	for _, event := range e.Events {
		state := e.Histories[event.Identity].StateAt(event.At)
		tally := tallies[state]
		switch event.Kind {
		case StudyEvidenceEncounter:
			tally.Encounters++
		case StudyEvidenceLookup:
			tally.Lookups++
		}
		tallies[state] = tally
	}
	return tallies
}
