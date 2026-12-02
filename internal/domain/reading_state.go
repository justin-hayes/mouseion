package domain

import (
	"slices"
	"strings"
	"time"
)

// ReadingBucket is the one bucket a Book in Reading has (ADR 0153).
type ReadingBucket string

const (
	// ReadingBucketToRead is a Book in Reading with no reading event.
	ReadingBucketToRead ReadingBucket = "to_read"
	// ReadingBucketStarted is a Book in Reading whose latest reading event is a
	// Reading Book status.
	ReadingBucketStarted ReadingBucket = "started"
	// ReadingBucketOnHold is a Book in Reading whose latest reading event is an
	// On hold Book status.
	ReadingBucketOnHold ReadingBucket = "on_hold"
	// ReadingBucketRead is a Book in Reading whose latest reading event is a
	// Finished Book status or a Reading completion.
	ReadingBucketRead ReadingBucket = "read"
)

// CurrentReadingQualifyingTime is the Reading time a Reading day needs to make
// a Started Book its language's Current reading (ADR 0153).
const CurrentReadingQualifyingTime = 5 * time.Minute

// BookReadingFacts are one Book in Reading and the stored facts its reading
// state rests on: its Book status reports from every Device, its Reading
// completions of every source, and the Page visits of its linked Document
// digests.
type BookReadingFacts struct {
	BookID string
	// Language is the Book's study language; empty when it has none.
	Language string
	// Classical reports a Book with a Reading unit. A classical Book has no
	// Document digest and so no Device signals.
	Classical     bool
	StatusReports []BookStatusReport
	Completions   []ReadingCompletion
	// Visits are the Page visits of the Book's linked Document digests.
	Visits []PageVisit
}

// ReadingFacts are one owner's Books in Reading.
type ReadingFacts struct {
	Books []BookReadingFacts
}

// BookReadingBucket is one Book's bucket.
type BookReadingBucket struct {
	BookID   string
	Language string
	Bucket   ReadingBucket
}

// CurrentReadingProjection is the Current reading in one study language.
type CurrentReadingProjection struct {
	Language string
	BookID   string
	// ReadingSince is the earliest qualifying Reading day in the Book's run, as
	// YYYY-MM-DD.
	ReadingSince string
}

// ReadingProjection is what the stored facts imply: every Book in Reading with
// its bucket, and the Current reading in each study language.
type ReadingProjection struct {
	Books   []BookReadingBucket
	Current []CurrentReadingProjection
}

// ProjectReadingState works out each Book's bucket and each study language's
// Current reading from the stored facts (ADR 0153). It reads no stored state
// itself, and the order the facts arrive in does not change the result.
func ProjectReadingState(facts ReadingFacts) ReadingProjection {
	projection := ReadingProjection{
		Books:   make([]BookReadingBucket, 0, len(facts.Books)),
		Current: []CurrentReadingProjection{},
	}
	candidates := map[string]currentReadingCandidate{}
	for _, book := range facts.Books {
		bucket, runStart := projectBookBucket(book)
		projection.Books = append(projection.Books, BookReadingBucket{
			BookID:   book.BookID,
			Language: book.Language,
			Bucket:   bucket,
		})
		if bucket != ReadingBucketStarted || book.Language == "" {
			continue
		}
		days, ok := readingRunQualifyingDays(book.Visits, runStart)
		if !ok {
			continue
		}
		candidate := currentReadingCandidate{bookID: book.BookID, days: days}
		if existing, ok := candidates[book.Language]; !ok || candidate.leads(existing) {
			candidates[book.Language] = candidate
		}
	}
	languages := make([]string, 0, len(candidates))
	for language := range candidates {
		languages = append(languages, language)
	}
	slices.Sort(languages)
	for _, language := range languages {
		candidate := candidates[language]
		projection.Current = append(projection.Current, CurrentReadingProjection{
			Language:     language,
			BookID:       candidate.bookID,
			ReadingSince: candidate.days.earliest,
		})
	}
	return projection
}

// readingStateEvent is one reading event: a Book status report or a Reading
// completion, in the order that decides the bucket.
type readingStateEvent struct {
	status     BookStatus
	completion bool
	device     string
	digest     string
	// date is the event's date as YYYY-MM-DD: a report's status date or a
	// completion's UTC date.
	date string
	// at is when the event happened within its date: a report's observed time
	// or a completion's time.
	at      time.Time
	skipped bool
}

func (e readingStateEvent) isReadingStatus() bool {
	return !e.completion && e.status == BookStatusReading
}

// projectBookBucket returns the Book's bucket and, when it is Started, the
// date its run began.
func projectBookBucket(book BookReadingFacts) (ReadingBucket, string) {
	if book.Classical {
		if len(book.Completions) > 0 {
			return ReadingBucketRead, ""
		}
		return ReadingBucketToRead, ""
	}
	events := bookReadingEvents(book)
	var latest *readingStateEvent
	for i := range events {
		if !events[i].skipped {
			latest = &events[i]
		}
	}
	if latest == nil {
		return ReadingBucketToRead, ""
	}
	switch {
	case latest.completion || latest.status == BookStatusComplete:
		return ReadingBucketRead, ""
	case latest.status == BookStatusReading:
		return ReadingBucketStarted, readingRunStart(events)
	default:
		return ReadingBucketOnHold, ""
	}
}

// bookReadingEvents returns the Book's reading events in reading order and
// marks the openings that are skipped.
func bookReadingEvents(book BookReadingFacts) []readingStateEvent {
	events := make([]readingStateEvent, 0, len(book.StatusReports)+len(book.Completions))
	for _, report := range book.StatusReports {
		events = append(events, readingStateEvent{
			status: report.Status,
			device: report.DeviceID,
			digest: report.Digest,
			date:   report.StatusDate,
			at:     report.ObservedAt,
		})
	}
	for _, completion := range book.Completions {
		events = append(events, readingStateEvent{
			completion: true,
			device:     completion.DeviceID,
			date:       completion.CompletedAt.UTC().Format(time.DateOnly),
			at:         completion.CompletedAt,
		})
	}
	slices.SortStableFunc(events, compareReadingStateEvents)
	markSkippedOpenings(events)
	return events
}

// compareReadingStateEvents orders events by date, then by time. The remaining
// comparisons only make the order deterministic without changing any bucket: a
// Device completion and the Finished report that recorded it are both Read.
func compareReadingStateEvents(a, b readingStateEvent) int {
	if a.date != b.date {
		return strings.Compare(a.date, b.date)
	}
	if !a.at.Equal(b.at) {
		if a.at.Before(b.at) {
			return -1
		}
		return 1
	}
	if a.device != b.device {
		return strings.Compare(a.device, b.device)
	}
	if a.digest != b.digest {
		return strings.Compare(a.digest, b.digest)
	}
	return strings.Compare(string(a.status), string(b.status))
}

// markSkippedOpenings marks each Device's first Reading report for the Book
// when an earlier Finished or On hold report from another Device exists. A
// Device's later Reading reports are not openings and are never skipped.
func markSkippedOpenings(events []readingStateEvent) {
	seen := make(map[string]bool, len(events))
	for i := range events {
		event := &events[i]
		if !event.isReadingStatus() || seen[event.device] {
			continue
		}
		seen[event.device] = true
		for j := range i {
			earlier := events[j]
			if earlier.completion || earlier.device == event.device {
				continue
			}
			if earlier.status == BookStatusComplete || earlier.status == BookStatusAbandoned {
				event.skipped = true
				break
			}
		}
	}
}

// readingRunStart is the date of the earliest Reading report after the latest
// non-Reading event, or the earliest event when the Book has no non-Reading
// event. Skipped openings do not count, because they never made the Book
// Started.
func readingRunStart(events []readingStateEvent) string {
	latestNonReading := -1
	for i := range events {
		if !events[i].skipped && !events[i].isReadingStatus() {
			latestNonReading = i
		}
	}
	for i := latestNonReading + 1; i < len(events); i++ {
		if !events[i].skipped && events[i].isReadingStatus() {
			return events[i].date
		}
	}
	return ""
}

// readingRunDays are the qualifying Reading days in a Book's run: the earliest,
// and the latest with that day's Reading time and latest visit end.
type readingRunDays struct {
	earliest    string
	latest      string
	latestTotal time.Duration
	latestEnd   time.Time
}

// readingRunQualifyingDays groups the Book's Page visits by Reading day, keeps
// the days from runStart on, and reports the days with at least
// CurrentReadingQualifyingTime of Reading time. The second result is false when
// no day qualifies.
func readingRunQualifyingDays(visits []PageVisit, runStart string) (readingRunDays, bool) {
	totals := map[string]time.Duration{}
	ends := map[string]time.Time{}
	for _, visit := range visits {
		day := ReadingDay(visit.Start)
		if day < runStart {
			continue
		}
		totals[day] += time.Duration(visit.Duration) * time.Second
		end := visit.Start.Add(time.Duration(visit.Duration) * time.Second)
		if end.After(ends[day]) {
			ends[day] = end
		}
	}
	var days readingRunDays
	found := false
	for day, total := range totals {
		if total < CurrentReadingQualifyingTime {
			continue
		}
		if !found || day < days.earliest {
			days.earliest = day
		}
		if !found || day > days.latest {
			days.latest = day
			days.latestTotal = total
			days.latestEnd = ends[day]
		}
		found = true
	}
	return days, found
}

// currentReadingCandidate is a Started Book in the running for its language's
// Current reading.
type currentReadingCandidate struct {
	bookID string
	days   readingRunDays
}

// leads reports whether c wins the Current reading over other: the latest
// qualifying day, then that day's larger Reading time, then that day's latest
// visit end.
func (c currentReadingCandidate) leads(other currentReadingCandidate) bool {
	if c.days.latest != other.days.latest {
		return c.days.latest > other.days.latest
	}
	if c.days.latestTotal != other.days.latestTotal {
		return c.days.latestTotal > other.days.latestTotal
	}
	if !c.days.latestEnd.Equal(other.days.latestEnd) {
		return c.days.latestEnd.After(other.days.latestEnd)
	}
	return c.bookID < other.bookID
}
