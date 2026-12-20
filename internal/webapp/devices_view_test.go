package webapp

import (
	"context"
	"html"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/justin-hayes/mouseion/internal/auth"
	"github.com/justin-hayes/mouseion/internal/domain"
	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func berlin(t *testing.T, year int, month time.Month, day, hour, minute int) time.Time {
	t.Helper()
	return time.Date(year, month, day, hour, minute, 0, 0, domain.StudyLocation())
}

func TestLocalMomentIsEuropeBerlinAndNeverUTC(t *testing.T) {
	t.Parallel()
	now := berlin(t, 2026, time.December, 3, 12, 0)
	cases := map[string]struct {
		at   time.Time
		want string
	}{
		"earlier today":          {berlin(t, 2026, time.December, 3, 7, 22), "Today, 07:22"},
		"yesterday":              {berlin(t, 2026, time.December, 2, 18, 3), "Yesterday, 18:03"},
		"earlier this year":      {berlin(t, 2026, time.March, 1, 14, 5), "Mar 1, 14:05"},
		"another year":           {berlin(t, 2025, time.December, 31, 23, 59), "Dec 31, 2025, 23:59"},
		"UTC midnight is Berlin": {time.Date(2026, time.December, 2, 23, 30, 0, 0, time.UTC), "Today, 00:30"},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, localMoment(tc.at, now))
		})
	}
}

func TestLocalMomentOrNeverNamesADeviceNeverHeardFrom(t *testing.T) {
	t.Parallel()
	now := berlin(t, 2026, time.December, 3, 12, 0)
	at := berlin(t, 2026, time.December, 3, 9, 0)
	zero := time.Time{}
	assert.Equal(t, "Never", localMomentOrNever(nil, now))
	assert.Equal(t, "Never", localMomentOrNever(&zero, now))
	assert.Equal(t, "Today, 09:00", localMomentOrNever(&at, now))
	assert.Equal(t, "Never", utcOrNever(nil))
	assert.Equal(t, "2026-12-03 08:00:00 UTC", utcOrNever(&at))
}

func TestResolveDocumentsTabPrefersTheRequestedTabThenWhatWaits(t *testing.T) {
	t.Parallel()
	rows := func(unlinked, ambiguous, linked int) DevicesView {
		return DevicesView{
			Unlinked:  UnlinkedDocumentsView{Rows: make([]UnlinkedDocumentRow, unlinked)},
			Ambiguous: AmbiguousDocumentsView{Rows: make([]AmbiguousDocumentRow, ambiguous)},
			Confirmed: ConfirmedLinksView{Rows: make([]ConfirmedLinkRow, linked)},
		}
	}
	cases := map[string]struct {
		view      DevicesView
		requested string
		want      string
	}{
		"requested tab wins even when empty": {rows(2, 0, 0), documentsTabLinked, documentsTabLinked},
		"unlinked first":                     {rows(1, 1, 1), "", documentsTabUnlinked},
		"several when nothing is unlinked":   {rows(0, 1, 1), "", documentsTabAmbiguous},
		"linked when nothing waits":          {rows(0, 0, 3), "", documentsTabLinked},
		"unlinked when nothing exists":       {rows(0, 0, 0), "", documentsTabUnlinked},
		"an unknown tab falls back":          {rows(0, 1, 0), "elsewhere", documentsTabAmbiguous},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			assert.Equal(t, tc.want, tc.view.resolveDocumentsTab(tc.requested))
		})
	}
	view := rows(19, 1, 1)
	assert.Equal(t, 20, view.documentsNeedAttention())
	assert.Equal(t, "19", view.documentsTabCountText(documentsTabUnlinked))
	assert.Equal(t, "1", view.documentsTabCountText(documentsTabAmbiguous))
	assert.Equal(t, "1", view.documentsTabCountText(documentsTabLinked))
	assert.Equal(t, "20 need your attention", documentsAttentionLabel(20))
}

func TestDocumentsBackURLKeepsTheTabAnActionWasTakenFrom(t *testing.T) {
	t.Parallel()
	cases := map[string]struct {
		tab    string
		values url.Values
		want   string
	}{
		"Not linked keeps its notice": {
			tab: documentsTabUnlinked, values: url.Values{"notice": {documentLinkedNoticeKey}},
			want: "/devices?documents=unlinked&notice=" + documentLinkedNoticeKey,
		},
		"Several matches keeps its refusal": {
			tab: documentsTabAmbiguous, values: url.Values{"error": {"already-linked"}},
			want: "/devices?documents=several&error=already-linked",
		},
		"Linked keeps its notice": {
			tab: documentsTabLinked, values: url.Values{"notice": {documentUnlinkedNoticeKey}},
			want: "/devices?documents=linked&notice=" + documentUnlinkedNoticeKey,
		},
		"a request without a tab falls back to the page's choice": {
			tab: "", values: url.Values{"notice": {documentLinkedNoticeKey}},
			want: "/devices?notice=" + documentLinkedNoticeKey,
		},
		"an unknown tab is not an open redirect": {
			tab: "elsewhere", values: url.Values{"notice": {documentLinkedNoticeKey}},
			want: "/devices?notice=" + documentLinkedNoticeKey,
		},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tc.want, documentsBackURL(tc.tab, tc.values))
		})
	}
}

func TestDocumentFormsCarryTheTabTheyWereTakenFrom(t *testing.T) {
	t.Parallel()
	unlinked := DevicesView{
		DocumentsTab: documentsTabUnlinked,
		Unlinked: UnlinkedDocumentsView{
			Rows: []UnlinkedDocumentRow{{
				Digest: strings.Repeat("a", 32), Heading: "One",
				SuggestedBookID: "b1", SuggestedBookTitle: "Buch",
			}},
			Books: []UnlinkedBookOption{{ID: "b1", Title: "Buch"}},
		},
	}
	ambiguous := DevicesView{
		DocumentsTab: documentsTabAmbiguous,
		Ambiguous: AmbiguousDocumentsView{Rows: []AmbiguousDocumentRow{{
			Digest: strings.Repeat("b", 32), Heading: "Two",
			Candidates: []UnlinkedBookOption{{ID: "b1", Title: "Buch"}},
		}}},
	}
	linked := DevicesView{
		DocumentsTab: documentsTabLinked,
		Confirmed:    ConfirmedLinksView{Rows: []ConfirmedLinkRow{{Digest: strings.Repeat("c", 32), BookID: "b1"}}},
	}
	cases := map[string]struct {
		view DevicesView
		tab  string
		want int
	}{
		"the suggestion, the picker and Dismiss return to Not linked": {unlinked, documentsTabUnlinked, 3},
		"Link and Dismiss return to Several matches":                  {ambiguous, documentsTabAmbiguous, 2},
		"Unlink returns to Linked":                                    {linked, documentsTabLinked, 1},
	}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			page := renderDevicesView(t, tc.view)
			require.Equal(t, tc.want, strings.Count(page, `name="documents" value="`+tc.tab+`"`))
		})
	}
}

func TestDocumentsShownLimitsRowsUntilTheLearnerAsksForAll(t *testing.T) {
	t.Parallel()
	assert.Equal(t, 3, documentsShown(3, false))
	assert.Equal(t, documentsPageSize, documentsShown(19, false))
	assert.Equal(t, 19, documentsShown(19, true))
	assert.Equal(t, "Showing 10 of 19", documentsShowing(19, false))
	assert.Equal(t, "Show all 19", documentsShowAllLabel(19))
	assert.Equal(t, "/devices?documents=several&show=all#documents", documentsShowAllURL(documentsTabAmbiguous))
	assert.Equal(t, "/devices?documents=linked#documents", documentsTabURL(documentsTabLinked))
	assert.Equal(t, "documents-tab documents-tab--current", documentsTabClass("linked", "linked"))
	assert.Equal(t, "documents-tab", documentsTabClass("unlinked", "linked"))
	assert.Contains(t, documentsCountClass(documentsTabUnlinked), "attention")
	assert.NotContains(t, documentsCountClass(documentsTabLinked), "attention")
}

func TestDeviceCardsListDevicesThenCalibreLibrariesInLocalTime(t *testing.T) {
	t.Parallel()
	now := berlin(t, 2026, time.December, 3, 12, 0)
	seen := berlin(t, 2026, time.December, 3, 7, 22)
	pushed := berlin(t, 2026, time.December, 2, 6, 53)
	revoked := now
	view := DevicesView{
		Now: now,
		Devices: []domain.Device{
			{ID: "d1", Name: "Palma", Username: "palma-1", CreatedAt: berlin(t, 2026, time.November, 20, 10, 0), LastSeenAt: &seen},
			{ID: "d2", Name: "Old Kobo", Username: "kobo-1", CreatedAt: berlin(t, 2026, time.November, 1, 10, 0), RevokedAt: &revoked},
		},
		CalibreLibraries:    []domain.CalibreLibrary{{ID: "c1", Name: "Shelf", Username: "shelf-1", CreatedAt: berlin(t, 2026, time.November, 2, 10, 0), LastPushAt: &pushed}},
		PluginUpdateDevices: map[string]bool{"d1": true, "d2": true},
	}

	cards := view.deviceCards()

	require.Len(t, cards, 3)
	assert.Equal(t, "Last sync", cards[0].Activity)
	assert.Equal(t, "Today, 07:22", cards[0].LastText)
	assert.Equal(t, "Nov 20, 2026", cards[0].AddedText)
	assert.True(t, cards[0].NeedsPluginUpdate)
	assert.Equal(t, "/devices/d1/revoke", cards[0].RevokeAction)
	assert.Equal(t, "Never", cards[1].LastText)
	assert.True(t, cards[1].Revoked)
	assert.False(t, cards[1].NeedsPluginUpdate, "a revoked Device is not asked to update")
	assert.Equal(t, "Last push", cards[2].Activity)
	assert.Equal(t, "Yesterday, 06:53", cards[2].LastText)
	assert.True(t, cards[2].Calibre)
	assert.Equal(t, "/devices/calibre-libraries/c1/revoke", cards[2].RevokeAction)
	assert.Equal(t, "#calibre-plugin", cards[2].SetupHref)
}

func renderDevicesView(t *testing.T, view DevicesView) string {
	t.Helper()
	var out strings.Builder
	require.NoError(t, DevicesPage(domain.User{Username: "learner"}, "csrf", view).Render(context.Background(), &out))
	return out.String()
}

func TestDevicesPageRendersCardsWithRevokeAsAConfirmedTextAction(t *testing.T) {
	t.Parallel()
	seen := berlin(t, 2026, time.December, 3, 7, 22)
	revoked := seen
	page := renderDevicesView(t, DevicesView{
		Now: berlin(t, 2026, time.December, 3, 12, 0), DocumentsTab: documentsTabUnlinked,
		Devices: []domain.Device{
			{ID: "d1", Name: "Palma", Username: "palma-1", CreatedAt: seen, LastSeenAt: &seen},
			{ID: "d2", Name: "Old Kobo", Username: "kobo-1", CreatedAt: seen, RevokedAt: &revoked},
		},
	})

	assert.Contains(t, page, `<dd class="device-card__last">Today, 07:22</dd>`)
	assert.Contains(t, page, "Technical details", "UTC stays behind a disclosure")
	assert.Contains(t, page, "2026-12-03 06:22:00 UTC")
	assert.Equal(t, 1, strings.Count(page, `action="/devices/d1/revoke"`), "an active Device has one Revoke")
	assert.NotContains(t, page, `/devices/d2/revoke`, "a revoked Device cannot be revoked again")
	assert.Contains(t, page, "Revoke access to Palma")
	assert.Contains(t, page, `class="confirmation confirmation--danger"`)
	assert.Contains(t, page, "Revoked")
	assert.Contains(t, page, `href="#koreader-plugin"`)
	assert.Contains(t, page, `id="calibre-plugin"`, "other pages link to the Calibre plugin anchor")
	assert.Contains(t, page, `id="reading-feed"`)
	assert.Contains(t, page, `/static/devices.js`)
}

func TestDevicesPageHasThePreparingEPUBsGuide(t *testing.T) {
	t.Parallel()
	page := renderDevicesView(t, DevicesView{})

	t.Run("the guide has its own card with a heading", func(t *testing.T) {
		require.Contains(t, page, `id="preparing-epubs"`)
		require.Contains(t, page, `id="preparing-epubs-heading">Preparing EPUBs</h3>`)
	})

	t.Run("the guide names the Calibre main-text command", func(t *testing.T) {
		require.Contains(t, page, "Tools → Set semantics and choose Text")
	})

	t.Run("the guide's pitfalls are behind a disclosure", func(t *testing.T) {
		require.Contains(t, page, "<summary>Pitfalls</summary>")
	})

	t.Run("the KOReader pitfall points to the plugin update and reset fallback", func(t *testing.T) {
		require.Contains(t, page, "If your reading doesn't count after replacing a book, update the Mouseion KOReader plugin to 0.8.0 or later, or long-press the book in KOReader's file browser and choose Reset.")
	})

	t.Run("the old KOReader remembers the old file pitfall is absent", func(t *testing.T) {
		require.NotContains(t, page, "KOReader remembers the old file")
	})

	t.Run("the Calibre plugin card links to the guide", func(t *testing.T) {
		start := strings.Index(page, `<article id="calibre-plugin"`)
		require.NotEqual(t, -1, start, "the Calibre plugin card is on the page")
		card := page[start:]
		end := strings.Index(card, "</article>")
		require.NotEqual(t, -1, end, "the Calibre plugin card closes")
		require.Contains(t, card[:end], `href="#preparing-epubs"`)
	})

	t.Run("the guide says new or changed books need a Main text decision", func(t *testing.T) {
		require.Contains(t, page, "A new or changed book needs a Main text decision before Mouseion accepts it: marked landmarks, a publisher format Mouseion recognises, or your confirmation in the Calibre plugin that the whole book is main text.")
	})

	t.Run("the push-refusal code is not shown", func(t *testing.T) {
		require.NotContains(t, page, "main_text_undeclared")
	})
}

func TestDevicesPageTabsAreLinksWithCountsAndTheCurrentOneMarked(t *testing.T) {
	t.Parallel()
	view := DevicesView{
		DocumentsTab: documentsTabAmbiguous,
		Unlinked:     UnlinkedDocumentsView{Rows: []UnlinkedDocumentRow{{Digest: "aaaa", Heading: "One"}}},
		Confirmed:    ConfirmedLinksView{Rows: []ConfirmedLinkRow{{Digest: "bbbb", BookID: "b", BookTitle: "Two"}}},
	}

	page := renderDevicesView(t, view)

	assert.Contains(t, page, `href="/devices?documents=unlinked#documents"`)
	assert.Contains(t, page, `href="/devices?documents=linked#documents"`)
	assert.Contains(t, page, `aria-current`)
	assert.Equal(t, 1, strings.Count(page, `aria-current="page"`), "one tab is current, with a value assistive technology reads")
	assert.NotContains(t, page, `aria-current `)
	assert.NotContains(t, page, `aria-current>`)
	assert.Contains(t, page, "1 need your attention")
	assert.Contains(t, page, `id="ambiguous-documents"`)
	assert.Contains(t, page, "No document matches several of your Books.")
	assert.NotContains(t, page, `id="unlinked-documents"`, "only the current tab's rows render")
	assert.NotContains(t, page, "data-confirmed-link")
}

func TestDevicesPageListsOnlyTheFirstDocumentsUntilShowAll(t *testing.T) {
	t.Parallel()
	rows := make([]UnlinkedDocumentRow, 12)
	for i := range rows {
		digest := strings.Repeat(string(rune('a'+i)), 32)
		rows[i] = UnlinkedDocumentRow{Digest: digest, Heading: "Doc " + digest[:2], ShortDigest: digest[:8]}
	}
	view := DevicesView{DocumentsTab: documentsTabUnlinked, Unlinked: UnlinkedDocumentsView{Rows: rows}}

	page := renderDevicesView(t, view)
	assert.Equal(t, documentsPageSize, strings.Count(page, "data-unlinked-document="))
	assert.Contains(t, page, "Showing 10 of 12")
	assert.Contains(t, page, `href="/devices?documents=unlinked&amp;show=all#documents"`)

	view.DocumentsShowAll = true
	all := renderDevicesView(t, view)
	assert.Equal(t, 12, strings.Count(all, "data-unlinked-document="))
	assert.Contains(t, all, "Showing 12 of 12")
	assert.NotContains(t, all, "show=all")
}

func TestDevicesPageRendersAmbiguousRowsWithTheirRemedy(t *testing.T) {
	t.Parallel()
	byTitles := AmbiguousDocumentRow{
		Digest: strings.Repeat("a", 32), Heading: "Erlöste und Verdammte", ShortDigest: "aaaaaaaa",
		TitleAmbiguous: true, Titles: []string{"Tyll", "Erlöste und Verdammte"},
		Candidates: []UnlinkedBookOption{{ID: "b1", Title: "Der ferne Spiegel"}},
	}
	byBooks := AmbiguousDocumentRow{
		Digest: strings.Repeat("b", 32), Heading: "Zwei", ShortDigest: "bbbbbbbb",
		Candidates: []UnlinkedBookOption{{ID: "b1", Title: "Eins"}, {ID: "b2", Title: "Zwei"}, {ID: "b3", Title: "Drei"}},
	}
	page := renderDevicesView(t, DevicesView{DocumentsTab: documentsTabAmbiguous, Ambiguous: AmbiguousDocumentsView{Rows: []AmbiguousDocumentRow{byTitles, byBooks}}})

	assert.Contains(t, page, "Saved under 2 titles")
	assert.Contains(t, page, "Matches 3 books")
	assert.Contains(t, page, "KOReader recorded it under these titles:")
	assert.Contains(t, page, "Matching Books:")
	assert.Contains(t, page, html.EscapeString(ambiguousDocumentRemedy))
	assert.Contains(t, page, "Or choose the right book here")
	assert.Contains(t, page, `action="/devices/documents/`+strings.Repeat("a", 32)+`/resolve"`)
	assert.Contains(t, page, "No position yet")
}

func TestDevicesPageRendersLinkedRowsWithAnUnlinkConfirmation(t *testing.T) {
	t.Parallel()
	pushed := berlin(t, 2026, time.December, 3, 7, 0)
	page := renderDevicesView(t, DevicesView{DocumentsTab: documentsTabLinked, Confirmed: ConfirmedLinksView{Rows: []ConfirmedLinkRow{{
		Digest: strings.Repeat("c", 32), ShortDigest: "cccccccc", BookID: "book-1", BookTitle: "Der ferne Spiegel",
		DeviceName: "Palma", LastPushAt: pushed, Age: "5 hours ago",
	}}}})

	assert.Contains(t, page, `href="/books/book-1"`)
	assert.Contains(t, page, "Last pushed from Palma")
	assert.Contains(t, page, `title="December 3, 2026, 07:00"`, "the tooltip is local time")
	assert.NotContains(t, page, "UTC")
	assert.Contains(t, page, "Unlink document cccccccc")
	assert.Contains(t, page, "Only links you confirmed are listed.")
}

func TestCredentialDialogsRenderOpenInlineWithCopyButtonsHidden(t *testing.T) {
	t.Parallel()
	device := auth.DeviceCredential{Device: domain.Device{Name: "Palma", Username: "palma-k3f9"}, Password: "abcd-efgh-jkmn-pqrs"}
	library := auth.CalibreCredential{Library: domain.CalibreLibrary{Name: "Shelf", Username: "shelf-1"}, Password: "wxyz-wxyz-wxyz-wxyz"}

	deviceDialog := renderDevicesView(t, DevicesView{Issued: &device, MouseionAddress: "http://mouseion.test", KosyncAddress: "http://mouseion.test/kosync"})
	libraryDialog := renderDevicesView(t, DevicesView{IssuedLibrary: &library, MouseionAddress: "http://mouseion.test"})

	assert.Contains(t, deviceDialog, `<dialog class="credential-dialog" id="device-credential" open aria-labelledby="device-credential-title" data-credential-dialog>`)
	assert.Contains(t, deviceDialog, "Palma is ready")
	assert.Contains(t, deviceDialog, `<code id="device-password">abcd-efgh-jkmn-pqrs</code>`, "the password is selectable text")
	assert.Contains(t, deviceDialog, `<code id="device-username">palma-k3f9</code>`)
	assert.Contains(t, deviceDialog, `<code id="device-mouseion-address">http://mouseion.test</code>`)
	assert.Contains(t, deviceDialog, `<code id="device-address">http://mouseion.test/kosync</code>`)
	assert.Contains(t, deviceDialog, "This password will not be shown again.")
	assert.Contains(t, deviceDialog, "revoke this e-reader and add it again")
	assert.Contains(t, deviceDialog, `data-copy="#device-password" hidden`, "Copy needs JavaScript, so it ships hidden")
	assert.Contains(t, deviceDialog, `href="/devices"`, "Done works without JavaScript")
	assert.NotContains(t, deviceDialog, `id="calibre-credential"`)

	assert.Contains(t, libraryDialog, `id="calibre-credential"`)
	assert.Contains(t, libraryDialog, `<code id="calibre-password">wxyz-wxyz-wxyz-wxyz</code>`)
	assert.Contains(t, libraryDialog, `<code id="calibre-address">http://mouseion.test</code>`)
	assert.Contains(t, libraryDialog, "revoke this Calibre library and add it again")
	assert.NotContains(t, libraryDialog, `id="device-credential"`)
}

func TestDevicesPageShowsNoCredentialWithoutAnIssue(t *testing.T) {
	t.Parallel()
	page := renderDevicesView(t, DevicesView{})
	assert.NotContains(t, page, "<dialog")
	assert.NotContains(t, page, "will not be shown again")
	assert.Contains(t, page, "No e-reader connected")
}
