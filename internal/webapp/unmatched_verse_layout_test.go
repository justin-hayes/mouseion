package webapp

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

type bookSnapshotTextStub struct {
	texts      []string
	err        error
	calls      int
	owner      string
	sourceID   string
	snapshotID string
}

func (s *bookSnapshotTextStub) SnapshotSelectedUnitTexts(_ context.Context, owner, sourceID, snapshotID string) ([]string, error) {
	s.calls++
	s.owner, s.sourceID, s.snapshotID = owner, sourceID, snapshotID
	return s.texts, s.err
}

func unmatchedVerseText(groups ...string) string {
	return strings.Join(groups, "\n\n")
}

func unmatchedVerseLines(count int, group string) string {
	groups := make([]string, count)
	for i := range groups {
		groups[i] = group
	}
	return unmatchedVerseText(groups...)
}

func baseV2SnapshotConvention() *domain.SnapshotConvention {
	return &domain.SnapshotConvention{SnapshotID: "snapshot", SchemaVersion: domain.ExtractedUnitsSchemaVersionV2}
}

func unmatchedVerseDetail(convention *domain.SnapshotConvention) *domain.MyBook {
	return &domain.MyBook{
		Book:               domain.Book{ID: "book"},
		Acquired:           &domain.SourceMaterialSummary{Source: domain.SourceMaterial{ID: "source"}},
		SnapshotConvention: convention,
	}
}

func TestLoadUnmatchedVerseLayoutSkipsBooksOutsideTheGates(t *testing.T) {
	t.Parallel()
	verseTexts := []string{unmatchedVerseLines(200, "Kurze Zeile")}
	tests := []struct {
		name   string
		store  *bookSnapshotTextStub
		detail func() *domain.MyBook
	}{
		{
			name:   "no store",
			detail: func() *domain.MyBook { return unmatchedVerseDetail(baseV2SnapshotConvention()) },
		},
		{
			name:  "no acquired source",
			store: &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook {
				return &domain.MyBook{Book: domain.Book{ID: "book"}, SnapshotConvention: baseV2SnapshotConvention()}
			},
		},
		{
			name:   "no snapshot convention",
			store:  &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook { return unmatchedVerseDetail(nil) },
		},
		{
			name:  "no snapshot identity",
			store: &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook {
				return unmatchedVerseDetail(&domain.SnapshotConvention{SchemaVersion: domain.ExtractedUnitsSchemaVersionV2})
			},
		},
		{
			name:  "v1 snapshot",
			store: &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook {
				return unmatchedVerseDetail(&domain.SnapshotConvention{SnapshotID: "snapshot", SchemaVersion: domain.ExtractedUnitsSchemaVersionV1})
			},
		},
		{
			name:  "matched producer convention",
			store: &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook {
				return unmatchedVerseDetail(&domain.SnapshotConvention{
					SnapshotID:        "snapshot",
					SchemaVersion:     domain.ExtractedUnitsSchemaVersionV2,
					MatchedConvention: domain.MatchedConvention{Identity: "reclam", Version: 1},
				})
			},
		},
		{
			name:  "source structure update candidate",
			store: &bookSnapshotTextStub{texts: verseTexts},
			detail: func() *domain.MyBook {
				detail := unmatchedVerseDetail(baseV2SnapshotConvention())
				detail.Acquired.SourceStructureUpdate = &domain.SourceStructureUpdateCandidate{SnapshotID: "snapshot"}
				return detail
			},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			h := &Handler{}
			if tt.store != nil {
				h.services.Store.SnapshotText = tt.store
			}
			detail := tt.detail()

			h.loadUnmatchedVerseLayout(t.Context(), "owner", detail)

			assert.Nil(t, detail.UnmatchedVerseLayout)
			if tt.store != nil {
				assert.Zero(t, tt.store.calls, "no unit texts are loaded when a gate fails")
			}
		})
	}
}

func TestLoadUnmatchedVerseLayoutJudgesAFiringBaseV2Book(t *testing.T) {
	t.Parallel()
	stub := &bookSnapshotTextStub{texts: []string{unmatchedVerseLines(200, "Kurze Zeile")}}
	h := &Handler{services: Services{Store: StoreDependencies{SnapshotText: stub}}}
	detail := unmatchedVerseDetail(baseV2SnapshotConvention())

	h.loadUnmatchedVerseLayout(t.Context(), "owner", detail)

	require.NotNil(t, detail.UnmatchedVerseLayout)
	assert.True(t, detail.UnmatchedVerseLayout.Judged)
	assert.True(t, detail.UnmatchedVerseLayout.Fired)
	assert.Equal(t, 1, stub.calls)
	assert.Equal(t, "owner", stub.owner)
	assert.Equal(t, "source", stub.sourceID)
	assert.Equal(t, "snapshot", stub.snapshotID)
}

func TestLoadUnmatchedVerseLayoutDistinguishesJudgedFromNotJudged(t *testing.T) {
	t.Parallel()
	for _, tt := range []struct {
		name       string
		text       string
		wantJudged bool
	}{
		{name: "fewer than 200 groups is not judged", text: unmatchedVerseLines(199, "Kurze Zeile"), wantJudged: false},
		{name: "long closed prose is judged but does not fire", text: unmatchedVerseLines(200, "Dies ist ein langer Prosasatz mit deutlich mehr als fuenfundvierzig Zeichen."), wantJudged: true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			stub := &bookSnapshotTextStub{texts: []string{tt.text}}
			h := &Handler{services: Services{Store: StoreDependencies{SnapshotText: stub}}}
			detail := unmatchedVerseDetail(baseV2SnapshotConvention())

			h.loadUnmatchedVerseLayout(t.Context(), "owner", detail)

			if !tt.wantJudged {
				assert.Nil(t, detail.UnmatchedVerseLayout)
				return
			}
			require.NotNil(t, detail.UnmatchedVerseLayout)
			assert.True(t, detail.UnmatchedVerseLayout.Judged)
			assert.False(t, detail.UnmatchedVerseLayout.Fired)
		})
	}
}

func TestLoadUnmatchedVerseLayoutLogsAndOmitsAFailedRead(t *testing.T) {
	t.Parallel()
	stub := &bookSnapshotTextStub{err: errors.New("database down")}
	h := &Handler{services: Services{Store: StoreDependencies{SnapshotText: stub}}}
	detail := unmatchedVerseDetail(baseV2SnapshotConvention())

	h.loadUnmatchedVerseLayout(t.Context(), "owner", detail)

	assert.Nil(t, detail.UnmatchedVerseLayout)
}

func TestUnmatchedVerseLayoutNoticeIsANeutralConfirmationWithoutAction(t *testing.T) {
	t.Parallel()
	render := func(book domain.MyBook) string {
		var output bytes.Buffer
		require.NoError(t, UnmatchedVerseLayoutNotice(book).Render(context.Background(), &output))
		return output.String()
	}
	assert.Empty(t, strings.TrimSpace(render(domain.MyBook{})))
	assert.Empty(t, strings.TrimSpace(render(domain.MyBook{UnmatchedVerseLayout: &domain.UnmatchedVerseLayoutResult{Judged: true}})))

	html := render(domain.MyBook{UnmatchedVerseLayout: &domain.UnmatchedVerseLayoutResult{Judged: true, Fired: true}})
	requireMarkup(t, html,
		`<div class="unmatched-verse-layout">`,
		`<details class="confirmation">`,
		`<summary>This Book may be verse or drama that Mouseion can&#39;t read as such.</summary>`,
		`Its lines look like one verse line per paragraph, or contain printed line numbers, and no Markup convention covers how this edition marks them.`,
		`Sentences, Concordance and Study material may treat line numbers and speaker names as text and split verse at every line.`,
	)
	assert.NotContains(t, html, "confirmation--danger")
	assert.NotContains(t, html, "<form")
	assert.NotContains(t, html, "<button")
	assert.NotContains(t, html, "<a ")
	assert.NotContains(t, html, "href=")
}

func TestUnmatchedVerseLayoutNoticeSitsDirectlyAfterSourceStructureUpdateNotice(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	book := domain.MyBook{
		Book:                 domain.Book{ID: "book", LanguageTag: "de"},
		ReadingBucket:        domain.ReadingBucketStarted,
		Acquired:             &domain.SourceMaterialSummary{SourceStructureUpdate: &domain.SourceStructureUpdateCandidate{SnapshotID: "snapshot"}},
		UnmatchedVerseLayout: &domain.UnmatchedVerseLayoutResult{Judged: true, Fired: true},
	}
	var output bytes.Buffer
	require.NoError(t, BookDetailActions(book, domain.ClassifyBookState(book, now, nil), "csrf", false, now).Render(context.Background(), &output))
	html := output.String()
	sourceAt := strings.Index(html, "A source structure update is available.")
	noticeAt := strings.Index(html, "This Book may be verse or drama that Mouseion can&#39;t read as such.")
	require.NotEqual(t, -1, sourceAt)
	require.NotEqual(t, -1, noticeAt)
	assert.Less(t, sourceAt, noticeAt)
	between := html[sourceAt:noticeAt]
	assert.NotContains(t, between, "Confirmation", "no other notice sits between the two")
}
