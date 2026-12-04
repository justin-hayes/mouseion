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

// NotReadRecentlyWindow is how long a Started Book stays recently read: after
// it, or without a Last read at all, Reading lists the Book as Not read
// recently (ADR 0155 §4).
const NotReadRecentlyWindow = 14 * 24 * time.Hour

// IsNotReadRecently reports whether a Started Book with the given Last read is
// Not read recently at now: it has none, or its Last read is more than
// NotReadRecentlyWindow before now. A Last read exactly one window before now
// is still recent.
func IsNotReadRecently(lastRead *time.Time, now time.Time) bool {
	if lastRead == nil {
		return true
	}
	return lastRead.Before(now.Add(-NotReadRecentlyWindow))
}

// Label is the bucket's learner-facing name, the one Reading and the OPDS feed
// show. It is empty for an unknown bucket.
func (b ReadingBucket) Label() string {
	switch b {
	case ReadingBucketStarted:
		return "Started"
	case ReadingBucketOnHold:
		return "On hold"
	case ReadingBucketToRead:
		return "To Read"
	case ReadingBucketRead:
		return "Read"
	default:
		return ""
	}
}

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
	// Spans are the Reading time of the Page visits of the Book's linked
	// Document digests, grouped by Reading day and Berlin calendar start date.
	Spans []ReadingDaySpan
}

// ReadingDaySpan is one Book's Reading time for one Reading day and one Berlin
// calendar start date. A Reading day runs from 05:00 to 05:00, so it can hold
// visits that started on either of two calendar dates. Splitting them at the
// calendar midnight keeps the run-start filter exact: a visit counts when it
// started at or after midnight of the run's status date, and the after-midnight
// part of the day before that status date still counts.
type ReadingDaySpan struct {
	// Day is the Reading day, as YYYY-MM-DD.
	Day string
	// StartDate is the Berlin calendar date the visits started on, as
	// YYYY-MM-DD.
	StartDate string
	// Total is the total Reading time of the span's visits.
	Total time.Duration
	// LatestEnd is the end of the latest visit in the span.
	LatestEnd time.Time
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
	// LastRead is the end of the Book's latest Page visit over all its
	// Reading-day spans, nil when it has none.
	LastRead *time.Time
}

// CurrentReadingProjection is the Current reading in one study language.
type CurrentReadingProjection struct {
	Language string
	BookID   string
	// ReadingSince is the Book's Reading since date as YYYY-MM-DD: the earliest
	// qualifying Reading day in a tier-1 Book's run, the run's first Reading day
	// for a tier-2 stand-in, or the run-starting report's status date for a
	// tier-3 Book.
	ReadingSince string
}

// ReadingProjection is what the stored facts imply: every Book in Reading with
// its bucket, the Current reading in each study language, and the one Current
// reading across them all.
type ReadingProjection struct {
	Books   []BookReadingBucket
	Current []CurrentReadingProjection
	// CurrentAcrossLanguages is the one Current reading across every study
	// language, nil when no Book is Started. Its Language is the winning Book's
	// language.
	CurrentAcrossLanguages *CurrentReadingProjection
}

// ProjectReadingState works out each Book's bucket, each study language's
// Current reading, and the one Current reading across every language from the
// stored facts (ADR 0153, ADR 0155 §2). The tiers apply in order: a qualifying
// Reading day wins first, then the most recently read Started Book, then the
// most recently reported Started Book; the cross-language result ranks the
// same candidates without partitioning by language, so a lower tier never
// wins across languages either. It reads no stored state itself, and the
// order the facts arrive in does not change the result.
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
			LastRead: readingLastRead(book.Spans),
		})
		if bucket != ReadingBucketStarted || book.Language == "" {
			continue
		}
		var candidate currentReadingCandidate
		if days, ok := readingRunQualifyingDays(book.Spans, runStart); ok {
			candidate = currentReadingCandidate{bookID: book.BookID, tier: 1, since: days.earliest, days: days}
		} else if since, latestEnd, ok := readingRunStandIn(book.Spans, runStart); ok {
			candidate = currentReadingCandidate{bookID: book.BookID, tier: 2, since: since, latestEnd: latestEnd}
		} else {
			// No Page visit in the run, so the run-starting report's status date
			// is both the tier-3 date and its Reading since.
			candidate = currentReadingCandidate{bookID: book.BookID, tier: 3, since: runStart}
		}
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
			ReadingSince: candidate.since,
		})
	}
	projection.CurrentAcrossLanguages = projectAcrossLanguages(languages, candidates)
	return projection
}

// projectAcrossLanguages picks the best per-language candidate without
// partitioning by language: the same tier order applies across languages.
func projectAcrossLanguages(languages []string, candidates map[string]currentReadingCandidate) *CurrentReadingProjection {
	var across *CurrentReadingProjection
	var best currentReadingCandidate
	for _, language := range languages {
		candidate := candidates[language]
		if across != nil && !candidate.leads(best) {
			continue
		}
		best = candidate
		across = &CurrentReadingProjection{
			Language:     language,
			BookID:       candidate.bookID,
			ReadingSince: candidate.since,
		}
	}
	return across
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

// SummarizeReadingDays groups Page visits by Reading day and Berlin calendar
// start date, keeping each group's total Reading time and latest visit end. A
// store that aggregates the visits in SQL builds the same spans.
func SummarizeReadingDays(visits []PageVisit) []ReadingDaySpan {
	index := map[[2]string]int{}
	spans := make([]ReadingDaySpan, 0, len(visits))
	for _, visit := range visits {
		day := ReadingDay(visit.Start)
		startDate := visit.Start.In(studyLocation).Format(time.DateOnly)
		key := [2]string{day, startDate}
		i, ok := index[key]
		if !ok {
			i = len(spans)
			index[key] = i
			spans = append(spans, ReadingDaySpan{Day: day, StartDate: startDate})
		}
		duration := time.Duration(visit.Duration) * time.Second
		spans[i].Total += duration
		end := visit.Start.Add(duration)
		if end.After(spans[i].LatestEnd) {
			spans[i].LatestEnd = end
		}
	}
	return spans
}

// readingLastRead is the end of the latest Page visit across the Book's
// Reading-day spans, nil without one. It spans every Reading day, including
// days before the current run, because Last read is a signal of its own.
func readingLastRead(spans []ReadingDaySpan) *time.Time {
	var latest time.Time
	for _, span := range spans {
		if span.LatestEnd.After(latest) {
			latest = span.LatestEnd
		}
	}
	if latest.IsZero() {
		return nil
	}
	return &latest
}

// readingRunDays are the qualifying Reading days in a Book's run: the earliest,
// and the latest with that day's Reading time and latest visit end.
type readingRunDays struct {
	earliest    string
	latest      string
	latestTotal time.Duration
	latestEnd   time.Time
}

// readingRunQualifyingDays keeps the spans whose visits started at or after
// midnight of the run's status date, groups them by Reading day, and reports
// the days with at least CurrentReadingQualifyingTime of Reading time. The
// second result is false when no day qualifies.
func readingRunQualifyingDays(spans []ReadingDaySpan, runStart string) (readingRunDays, bool) {
	totals := map[string]time.Duration{}
	ends := map[string]time.Time{}
	for _, span := range spans {
		if span.StartDate < runStart {
			continue
		}
		totals[span.Day] += span.Total
		if span.LatestEnd.After(ends[span.Day]) {
			ends[span.Day] = span.LatestEnd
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

// readingRunStandIn reports the first Reading day in a Book's run and the end of
// its latest Page visit there. The second result is false when the run holds no
// Page visit. Like readingRunQualifyingDays, it keeps only spans whose visits
// started at or after midnight of the run's status date, so a visit before the
// run neither starts the stand-in nor ranks it.
func readingRunStandIn(spans []ReadingDaySpan, runStart string) (since string, latestEnd time.Time, ok bool) {
	for _, span := range spans {
		if span.StartDate < runStart {
			continue
		}
		if !ok || span.Day < since {
			since = span.Day
		}
		if span.LatestEnd.After(latestEnd) {
			latestEnd = span.LatestEnd
		}
		ok = true
	}
	return since, latestEnd, ok
}

// currentReadingCandidate is a Started Book in the running for its language's
// Current reading. A lower tier wins over a higher one: tier 1 has a qualifying
// Reading day, tier 2 is a stand-in with a Page visit in its current run, and
// tier 3 has no Page visit there but a Reading report that started it.
type currentReadingCandidate struct {
	bookID string
	tier   int
	// since is the candidate's Reading since date.
	since string
	days  readingRunDays
	// latestEnd is a tier-2 stand-in's latest Page visit end in its run.
	latestEnd time.Time
}

// leads reports whether c wins the Current reading over other: a lower tier
// first, then the tier's rule (the latest qualifying day, that day's larger
// Reading time, then that day's latest visit end for tier 1; the latest Page
// visit end for tier 2; the latest run-starting report's status date for tier
// 3). Remaining ties fall to the Book identifier.
func (c currentReadingCandidate) leads(other currentReadingCandidate) bool {
	if c.tier != other.tier {
		return c.tier < other.tier
	}
	switch c.tier {
	case 1:
		if c.days.latest != other.days.latest {
			return c.days.latest > other.days.latest
		}
		if c.days.latestTotal != other.days.latestTotal {
			return c.days.latestTotal > other.days.latestTotal
		}
		if !c.days.latestEnd.Equal(other.days.latestEnd) {
			return c.days.latestEnd.After(other.days.latestEnd)
		}
	case 2:
		if !c.latestEnd.Equal(other.latestEnd) {
			return c.latestEnd.After(other.latestEnd)
		}
	default:
		if c.since != other.since {
			return c.since > other.since
		}
	}
	return c.bookID < other.bookID
}
