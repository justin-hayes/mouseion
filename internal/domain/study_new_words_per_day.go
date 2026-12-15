package domain

import (
	"strconv"
	"strings"
)

// StudyNewWordsPerDay is the learner's per-language new-word intake: the most
// new words a day's plan takes under Acquiring (ADR 0193 §3, §9).
type StudyNewWordsPerDay int

// DefaultStudyNewWordsPerDay is what a language with no stored setting takes:
// ten new words a day, the old batch size.
const DefaultStudyNewWordsPerDay StudyNewWordsPerDay = 10

// StudyNewWordsPerDayOptions are the values the setting may hold.
func StudyNewWordsPerDayOptions() [5]StudyNewWordsPerDay {
	return [5]StudyNewWordsPerDay{0, 5, 10, 20, 30}
}

// ParseStudyNewWordsPerDay reads the setting from a form or stored value. It
// reports false for any other value.
func ParseStudyNewWordsPerDay(text string) (StudyNewWordsPerDay, bool) {
	value, err := strconv.Atoi(strings.TrimSpace(text))
	if err != nil {
		return 0, false
	}
	parsed := StudyNewWordsPerDay(value)
	if !parsed.Valid() {
		return 0, false
	}
	return parsed, true
}

// Valid reports whether the setting is one of the allowed values.
func (v StudyNewWordsPerDay) Valid() bool {
	switch v {
	case 0, 5, 10, 20, 30:
		return true
	}
	return false
}
