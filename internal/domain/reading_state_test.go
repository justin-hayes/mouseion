package domain

import (
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

func TestProjectReadingStateBuckets(t *testing.T) {
	observed := func(date string, hour int) time.Time {
		day, err := time.Parse(time.DateOnly, date)
		require.NoError(t, err)
		return day.Add(time.Duration(hour) * time.Hour)
	}
	report := func(device, digest string, status BookStatus, date string, at time.Time) BookStatusReport {
		return BookStatusReport{
			Digest: digest, DeviceID: device, Status: status, StatusDate: date, ObservedAt: at,
		}
	}
	completion := func(source ReadingCompletionSource, at time.Time) ReadingCompletion {
		return ReadingCompletion{CompletedAt: at, Source: source}
	}
	// The bucket tests leave the language empty so a Started Book does not also
	// become a Current reading; the tier selection is tested separately.
	book := func() BookReadingFacts { return BookReadingFacts{BookID: "book"} }
	withBook := func(change func(*BookReadingFacts)) ReadingFacts {
		facts := book()
		change(&facts)
		return ReadingFacts{Books: []BookReadingFacts{facts}}
	}
	tests := []struct {
		name  string
		facts ReadingFacts
		want  ReadingBucket
	}{
		{
			"no events is To Read",
			withBook(func(*BookReadingFacts) {}),
			ReadingBucketToRead,
		},
		{
			"a Reading status alone is Started",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"an On hold status alone is On hold",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusAbandoned, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketOnHold,
		},
		{
			"a Finished status alone is Read",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusComplete, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketRead,
		},
		{
			"a Reading completion alone is Read",
			withBook(func(b *BookReadingFacts) {
				b.Completions = []ReadingCompletion{
					completion(ReadingCompletionPreviouslyRead, observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketRead,
		},
		{
			"a Finished tap taken back the same day is Started",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusComplete, "2026-01-10", observed("2026-01-10", 10)),
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"a reread days later is Started",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusComplete, "2026-01-01", observed("2026-01-01", 12)),
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"reading an On hold Book again is Started",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusAbandoned, "2026-01-01", observed("2026-01-01", 12)),
					report("device-a", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"a Device opening on a second Device after Finished changes nothing",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusComplete, "2026-01-01", observed("2026-01-01", 12)),
					report("device-b", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
				}
			}),
			ReadingBucketRead,
		},
		{
			"a Device opening on a second Device after On hold changes nothing",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusAbandoned, "2026-01-01", observed("2026-01-01", 12)),
					report("device-b", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
				}
			}),
			ReadingBucketOnHold,
		},
		{
			"a Device opening after a Previously read assertion is Started",
			withBook(func(b *BookReadingFacts) {
				b.Completions = []ReadingCompletion{
					completion(ReadingCompletionPreviouslyRead, observed("2026-01-01", 12)),
				}
				b.StatusReports = []BookStatusReport{
					report("device-b", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"a Device opening after a retired Finish completion is Started",
			withBook(func(b *BookReadingFacts) {
				b.Completions = []ReadingCompletion{
					completion(ReadingCompletionSource("primary_goal"), observed("2026-01-01", 12)),
				}
				b.StatusReports = []BookStatusReport{
					report("device-b", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"events supplied out of order are ordered by date",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
					report("device-a", "digest-1", BookStatusComplete, "2026-01-01", observed("2026-01-01", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"two reports on one status date are ordered by observed time",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
					report("device-a", "digest-1", BookStatusComplete, "2026-01-10", observed("2026-01-10", 10)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"the later observation on one status date wins",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 10)),
					report("device-a", "digest-1", BookStatusComplete, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketRead,
		},
		{
			"a second digest's report is not another Device opening",
			withBook(func(b *BookReadingFacts) {
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusComplete, "2026-01-01", observed("2026-01-01", 12)),
					report("device-b", "digest-1", BookStatusReading, "2026-01-02", observed("2026-01-02", 12)),
					report("device-b", "digest-2", BookStatusReading, "2026-01-03", observed("2026-01-03", 12)),
				}
			}),
			ReadingBucketStarted,
		},
		{
			"a Classical Book ignores Device reports",
			withBook(func(b *BookReadingFacts) {
				b.Classical = true
				b.StatusReports = []BookStatusReport{
					report("device-a", "digest-1", BookStatusReading, "2026-01-10", observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketToRead,
		},
		{
			"a Classical Book is Read from a completion",
			withBook(func(b *BookReadingFacts) {
				b.Classical = true
				b.Completions = []ReadingCompletion{
					completion(ReadingCompletionPreviouslyRead, observed("2026-01-10", 12)),
				}
			}),
			ReadingBucketRead,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projection := ProjectReadingState(tt.facts)
			require.Len(t, projection.Books, 1)
			require.Equal(t, tt.want, projection.Books[0].Bucket)
			require.Nil(t, projection.CurrentAcrossLanguages)
		})
	}
}

func TestProjectReadingStateCurrentReading(t *testing.T) {
	at := func(date string, hour, minute int) time.Time {
		day, err := time.ParseInLocation(time.DateOnly, date, studyLocation)
		require.NoError(t, err)
		return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	visit := func(date string, hour, minute int, duration time.Duration) PageVisit {
		return PageVisit{Digest: "digest", Start: at(date, hour, minute), Duration: int(duration / time.Second)}
	}
	startedBook := func(id, language, runDay string, visits ...PageVisit) BookReadingFacts {
		return BookReadingFacts{
			BookID:   id,
			Language: language,
			StatusReports: []BookStatusReport{{
				Digest: "digest-" + id, DeviceID: "device-" + id, Status: BookStatusReading,
				StatusDate: runDay, ObservedAt: at(runDay, 12, 0),
			}},
			Spans: SummarizeReadingDays(visits),
		}
	}
	tests := []struct {
		name  string
		books []BookReadingFacts
		want  *CurrentReadingProjection
	}{
		{
			"five minutes exactly makes a Book current",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10", visit("2026-01-10", 12, 0, 5*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"just under five minutes stands in as the Current reading",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10", visit("2026-01-10", 12, 0, 5*time.Minute-time.Second)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"a Started Book with no Page visit is current from its report when nothing is read",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"a later qualifying day wins in one language",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01",
					visit("2026-01-01", 12, 0, 10*time.Minute),
					visit("2026-01-05", 12, 0, 10*time.Minute)),
				startedBook("b", "de", "2026-01-01",
					visit("2026-01-06", 12, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-06"},
		},
		{
			"a qualifying Book beats a more recently read stand-in",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, 5*time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-06", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"the most recently read stand-in is current",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-06", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-06"},
		},
		{
			"a stand-in gives way once another Book qualifies",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-06", 12, 0, time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 12, 0, 5*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-05"},
		},
		{
			"Reading since of a stand-in is the run's first Reading day",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10",
					visit("2026-01-11", 12, 0, time.Minute),
					visit("2026-01-12", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-11"},
		},
		{
			"a stand-in does not count visits before the run",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				Completions: []ReadingCompletion{{
					CompletedAt: time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC),
					Source:      ReadingCompletionPreviouslyRead,
				}},
				StatusReports: []BookStatusReport{{
					Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading,
					StatusDate: "2026-01-10", ObservedAt: at("2026-01-10", 12, 0),
				}},
				Spans: SummarizeReadingDays([]PageVisit{
					visit("2026-01-05", 12, 0, 30*time.Minute),
					visit("2026-01-11", 12, 0, time.Minute),
				}),
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-11"},
		},
		{
			"a visit before the run leaves the report to set Reading since",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10", visit("2026-01-09", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"the latest Page visit end wins among stand-ins",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 13, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-05"},
		},
		{
			"a stand-in tie falls to the Book identifier whatever the fact order",
			[]BookReadingFacts{
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 12, 0, time.Minute)),
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"a briefly read Book beats a more recently reported unread one",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-05", visit("2026-01-05", 12, 0, time.Minute)),
				startedBook("b", "de", "2026-01-06"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"among unread Books the latest report wins",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-05"),
				startedBook("b", "de", "2026-01-06"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-06"},
		},
		{
			"an unread Book's Reading since is its run-starting report's status date",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				StatusReports: []BookStatusReport{
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading, StatusDate: "2026-01-05", ObservedAt: at("2026-01-05", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading, StatusDate: "2026-01-08", ObservedAt: at("2026-01-08", 12, 0)},
				},
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"an unread Book ranks by its run-starting report, not a later one",
			[]BookReadingFacts{
				{
					BookID: "a", Language: "de",
					StatusReports: []BookStatusReport{
						{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading, StatusDate: "2026-01-05", ObservedAt: at("2026-01-05", 12, 0)},
						{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading, StatusDate: "2026-01-20", ObservedAt: at("2026-01-20", 12, 0)},
					},
				},
				startedBook("b", "de", "2026-01-06"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-06"},
		},
		{
			"an unread Book tie falls to the Book identifier whatever the fact order",
			[]BookReadingFacts{
				startedBook("b", "de", "2026-01-05"),
				startedBook("a", "de", "2026-01-05"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"a skipped Device opening does not start an unread Book's run",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				StatusReports: []BookStatusReport{
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusComplete, StatusDate: "2026-01-01", ObservedAt: at("2026-01-01", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-b", Status: BookStatusReading, StatusDate: "2026-01-02", ObservedAt: at("2026-01-02", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-b", Status: BookStatusReading, StatusDate: "2026-01-03", ObservedAt: at("2026-01-03", 12, 0)},
				},
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-03"},
		},
		{
			"a day that does not qualify does not beat an earlier one",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01",
					visit("2026-01-05", 12, 0, 10*time.Minute),
					visit("2026-01-10", 12, 0, 5*time.Minute-time.Second)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"two Books qualifying on one day go to the one read later, whatever the Reading time",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, 10*time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 9, 0, 20*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"the latest visit end of the day ranks a Book",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01",
					visit("2026-01-05", 10, 0, 5*time.Minute),
					visit("2026-01-05", 11, 0, 5*time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 9, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"a brief look on a non-qualifying day does not displace a Book that qualified earlier today",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01",
					visit("2026-01-04", 12, 0, 10*time.Minute),
					visit("2026-01-05", 18, 0, 2*time.Minute)),
				startedBook("b", "de", "2026-01-01", visit("2026-01-05", 9, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "b", ReadingSince: "2026-01-05"},
		},
		{
			"the later qualifying day is the one Current reading across languages",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01", visit("2026-01-05", 12, 0, 10*time.Minute)),
				startedBook("b", "it", "2026-01-01", visit("2026-01-06", 12, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "it", BookID: "b", ReadingSince: "2026-01-06"},
		},
		{
			"a qualifying Book beats a reported unread Book in another language",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-05"),
				startedBook("b", "it", "2026-01-06", visit("2026-01-07", 12, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "it", BookID: "b", ReadingSince: "2026-01-07"},
		},
		{
			"Reading since counts only the current run",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				Completions: []ReadingCompletion{{
					CompletedAt: time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC),
					Source:      ReadingCompletionPreviouslyRead,
				}},
				StatusReports: []BookStatusReport{{
					Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading,
					StatusDate: "2026-01-10", ObservedAt: at("2026-01-10", 12, 0),
				}},
				Spans: SummarizeReadingDays([]PageVisit{
					visit("2026-01-05", 12, 0, 30*time.Minute),
					visit("2026-01-10", 12, 0, 10*time.Minute),
					visit("2026-01-12", 12, 0, 10*time.Minute),
				}),
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"a skipped Device opening does not start the run",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				StatusReports: []BookStatusReport{
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusComplete, StatusDate: "2026-01-01", ObservedAt: at("2026-01-01", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-b", Status: BookStatusReading, StatusDate: "2026-01-02", ObservedAt: at("2026-01-02", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-b", Status: BookStatusReading, StatusDate: "2026-01-03", ObservedAt: at("2026-01-03", 12, 0)},
				},
				Spans: SummarizeReadingDays([]PageVisit{
					visit("2026-01-02", 12, 0, 30*time.Minute),
					visit("2026-01-03", 12, 0, 10*time.Minute),
				}),
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-03"},
		},
		{
			"visits from two digests count on one Reading day",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-01",
					PageVisit{Digest: "digest-1", Start: at("2026-01-05", 12, 0), Duration: 3 * 60},
					PageVisit{Digest: "digest-2", Start: at("2026-01-05", 13, 0), Duration: 2 * 60}),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-05"},
		},
		{
			"Reading since resets after a Finished status",
			[]BookReadingFacts{{
				BookID: "a", Language: "de",
				StatusReports: []BookStatusReport{
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusComplete, StatusDate: "2026-01-01", ObservedAt: at("2026-01-01", 12, 0)},
					{Digest: "digest-a", DeviceID: "device-a", Status: BookStatusReading, StatusDate: "2026-01-10", ObservedAt: at("2026-01-10", 12, 0)},
				},
				Spans: SummarizeReadingDays([]PageVisit{
					visit("2026-01-05", 12, 0, 30*time.Minute),
					visit("2026-01-10", 12, 0, 10*time.Minute),
					visit("2026-01-12", 12, 0, 10*time.Minute),
				}),
			}},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"a visit after midnight on the status date counts",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10", visit("2026-01-10", 1, 0, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-09"},
		},
		{
			"a visit before midnight the day before does not make a stand-in",
			[]BookReadingFacts{
				startedBook("a", "de", "2026-01-10", visit("2026-01-09", 23, 50, 10*time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "a", ReadingSince: "2026-01-10"},
		},
		{
			"a Classical Book is never current",
			[]BookReadingFacts{{
				BookID: "a", Language: "de", Classical: true,
				Completions: []ReadingCompletion{{
					CompletedAt: time.Date(2026, time.January, 1, 12, 0, 0, 0, time.UTC),
					Source:      ReadingCompletionPreviouslyRead,
				}},
				Spans: SummarizeReadingDays([]PageVisit{visit("2026-01-05", 12, 0, 30*time.Minute)}),
			}},
			nil,
		},
		{
			"a Started Book without a language is never current",
			[]BookReadingFacts{
				startedBook("a", "", "2026-01-01", visit("2026-01-05", 12, 0, 10*time.Minute)),
			},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projection := ProjectReadingState(ReadingFacts{Books: tt.books})
			require.Equal(t, tt.want, projection.CurrentAcrossLanguages)
		})
	}
}

func TestProjectReadingStateCurrentAcrossLanguages(t *testing.T) {
	at := func(date string, hour, minute int) time.Time {
		day, err := time.ParseInLocation(time.DateOnly, date, studyLocation)
		require.NoError(t, err)
		return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	visit := func(date string, hour, minute int, duration time.Duration) PageVisit {
		return PageVisit{Digest: "digest", Start: at(date, hour, minute), Duration: int(duration / time.Second)}
	}
	startedBook := func(id, language, runDay string, visits ...PageVisit) BookReadingFacts {
		return BookReadingFacts{
			BookID:   id,
			Language: language,
			StatusReports: []BookStatusReport{{
				Digest: "digest-" + id, DeviceID: "device-" + id, Status: BookStatusReading,
				StatusDate: runDay, ObservedAt: at(runDay, 12, 0),
			}},
			Spans: SummarizeReadingDays(visits),
		}
	}
	tests := []struct {
		name  string
		books []BookReadingFacts
		want  *CurrentReadingProjection
	}{
		{
			"no Started Book has no cross-language Current reading",
			nil,
			nil,
		},
		{
			"a tier-1 Book in one language beats a later tier-2 Book in another",
			[]BookReadingFacts{
				startedBook("de", "de", "2026-01-01", visit("2026-01-05", 12, 0, 5*time.Minute)),
				startedBook("it", "it", "2026-01-01", visit("2026-01-06", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "de", BookID: "de", ReadingSince: "2026-01-05"},
		},
		{
			"the later tier-1 day wins across languages",
			[]BookReadingFacts{
				startedBook("de", "de", "2026-01-01", visit("2026-01-05", 12, 0, 5*time.Minute)),
				startedBook("it", "it", "2026-01-01", visit("2026-01-06", 12, 0, 5*time.Minute)),
			},
			&CurrentReadingProjection{Language: "it", BookID: "it", ReadingSince: "2026-01-06"},
		},
		{
			"the latest stand-in wins across languages",
			[]BookReadingFacts{
				startedBook("de", "de", "2026-01-01", visit("2026-01-05", 12, 0, time.Minute)),
				startedBook("it", "it", "2026-01-01", visit("2026-01-06", 12, 0, time.Minute)),
			},
			&CurrentReadingProjection{Language: "it", BookID: "it", ReadingSince: "2026-01-06"},
		},
		{
			"the latest report wins across languages",
			[]BookReadingFacts{
				startedBook("de", "de", "2026-01-05"),
				startedBook("it", "it", "2026-01-06"),
			},
			&CurrentReadingProjection{Language: "it", BookID: "it", ReadingSince: "2026-01-06"},
		},
		{
			"a cross-language tie falls to the Book identifier",
			[]BookReadingFacts{
				startedBook("it", "it", "2026-01-05"),
				startedBook("de", "de", "2026-01-05"),
			},
			&CurrentReadingProjection{Language: "de", BookID: "de", ReadingSince: "2026-01-05"},
		},
		{
			"a Started Book without a language is never current",
			[]BookReadingFacts{
				startedBook("a", "", "2026-01-01", visit("2026-01-05", 12, 0, 10*time.Minute)),
			},
			nil,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projection := ProjectReadingState(ReadingFacts{Books: tt.books})
			require.Equal(t, tt.want, projection.CurrentAcrossLanguages)
		})
	}
}

func TestIsNotReadRecently(t *testing.T) {
	now := time.Date(2026, time.February, 10, 18, 0, 0, 0, time.UTC)
	at := func(age time.Duration) *time.Time {
		value := now.Add(-age)
		return &value
	}
	tests := []struct {
		name     string
		lastRead *time.Time
		want     bool
	}{
		{name: "read now is recent", lastRead: at(0)},
		{name: "read just inside the window is recent", lastRead: at(NotReadRecentlyWindow - time.Minute)},
		{name: "exactly the window ago is recent", lastRead: at(NotReadRecentlyWindow)},
		{name: "just over the window is not recent", lastRead: at(NotReadRecentlyWindow + time.Minute), want: true},
		{name: "no Last read is not recent", lastRead: nil, want: true},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, IsNotReadRecently(tt.lastRead, now))
		})
	}
}

func TestProjectReadingStateLastRead(t *testing.T) {
	at := func(date string, hour, minute int) time.Time {
		day, err := time.ParseInLocation(time.DateOnly, date, studyLocation)
		require.NoError(t, err)
		return day.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}
	visit := func(date string, hour, minute int, duration time.Duration) PageVisit {
		return PageVisit{Digest: "digest", Start: at(date, hour, minute), Duration: int(duration / time.Second)}
	}
	started := func(runDay string, visits ...PageVisit) BookReadingFacts {
		return BookReadingFacts{
			BookID:   "book",
			Language: "de",
			StatusReports: []BookStatusReport{{
				Digest: "digest", DeviceID: "device", Status: BookStatusReading,
				StatusDate: runDay, ObservedAt: at(runDay, 12, 0),
			}},
			Spans: SummarizeReadingDays(visits),
		}
	}
	ptr := func(value time.Time) *time.Time { return &value }
	tests := []struct {
		name  string
		facts BookReadingFacts
		want  *time.Time
	}{
		{
			"the latest visit end across all spans",
			started("2026-01-10",
				visit("2026-01-05", 12, 0, 10*time.Minute),
				visit("2026-01-10", 12, 0, 3*time.Minute),
				visit("2026-01-12", 9, 0, 2*time.Minute)),
			ptr(at("2026-01-12", 9, 2)),
		},
		{
			"a visit before the current run still counts",
			started("2026-01-10", visit("2026-01-05", 12, 0, 10*time.Minute)),
			ptr(at("2026-01-05", 12, 10)),
		},
		{
			"no visit has no Last read",
			started("2026-01-10"),
			nil,
		},
		{
			"a Book outside Started still carries its Last read",
			BookReadingFacts{
				BookID:   "book",
				Language: "de",
				Spans:    SummarizeReadingDays([]PageVisit{visit("2026-01-05", 12, 0, 10*time.Minute)}),
			},
			ptr(at("2026-01-05", 12, 10)),
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			projection := ProjectReadingState(ReadingFacts{Books: []BookReadingFacts{tt.facts}})
			require.Len(t, projection.Books, 1)
			if tt.want == nil {
				require.Nil(t, projection.Books[0].LastRead)
				return
			}
			require.NotNil(t, projection.Books[0].LastRead)
			require.True(t, tt.want.Equal(*projection.Books[0].LastRead), "got %s, want %s", projection.Books[0].LastRead, tt.want)
		})
	}
}
