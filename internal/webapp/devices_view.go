package webapp

import (
	"fmt"
	"net/url"
	"strconv"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// The Documents worklist on the Devices page has three tabs, chosen by the
// documents query value so they work as plain links.
const (
	documentsTabUnlinked  = "unlinked"
	documentsTabAmbiguous = "several"
	documentsTabLinked    = "linked"

	// documentsPageSize is how many rows a tab shows until the learner asks
	// for all of them (show=all).
	documentsPageSize = 10
)

// documentsTabs are the tabs, in order, with their visible names.
var documentsTabs = []struct{ Key, Label string }{
	{documentsTabUnlinked, "Not linked"},
	{documentsTabAmbiguous, "Several matches"},
	{documentsTabLinked, "Linked"},
}

// documentsTabCount is how many documents the tab lists.
func (v DevicesView) documentsTabCount(tab string) int {
	switch tab {
	case documentsTabUnlinked:
		return len(v.Unlinked.Rows)
	case documentsTabAmbiguous:
		return len(v.Ambiguous.Rows)
	default:
		return len(v.Confirmed.Rows)
	}
}

func (v DevicesView) documentsTabCountText(tab string) string {
	return strconv.Itoa(v.documentsTabCount(tab))
}

// documentsNeedAttention is how many documents wait for the learner: those not
// linked and those that match several Books.
func (v DevicesView) documentsNeedAttention() int {
	return len(v.Unlinked.Rows) + len(v.Ambiguous.Rows)
}

// isDocumentsTab reports whether name is one of the worklist's tabs.
func isDocumentsTab(name string) bool {
	for _, tab := range documentsTabs {
		if tab.Key == name {
			return true
		}
	}
	return false
}

// resolveDocumentsTab is the tab the page shows: the requested one when it is
// a tab, otherwise the first that has documents waiting, then Linked, then
// Not linked.
func (v DevicesView) resolveDocumentsTab(requested string) string {
	if isDocumentsTab(requested) {
		return requested
	}
	switch {
	case len(v.Unlinked.Rows) > 0:
		return documentsTabUnlinked
	case len(v.Ambiguous.Rows) > 0:
		return documentsTabAmbiguous
	case len(v.Confirmed.Rows) > 0:
		return documentsTabLinked
	}
	return documentsTabUnlinked
}

// documentsTabURL is the link to a tab, landing on the worklist.
func documentsTabURL(tab string) string {
	return "/devices?documents=" + tab + "#documents"
}

// documentsBackURL is where an action on the worklist returns: the tab it was
// taken from, when it names one, and the notice or error it answers with.
func documentsBackURL(tab string, values url.Values) string {
	if isDocumentsTab(tab) {
		values.Set("documents", tab)
	}
	return "/devices?" + values.Encode()
}

// documentsShowAllURL is the link that lists every document of a tab.
func documentsShowAllURL(tab string) string {
	return "/devices?documents=" + tab + "&show=all#documents"
}

// documentsShown is how many of total rows the tab lists.
func documentsShown(total int, showAll bool) int {
	if showAll || total <= documentsPageSize {
		return total
	}
	return documentsPageSize
}

func documentsShowing(total int, showAll bool) string {
	return fmt.Sprintf("Showing %d of %d", documentsShown(total, showAll), total)
}

func documentsShowAllLabel(total int) string {
	return "Show all " + strconv.Itoa(total)
}

func documentsAttentionLabel(count int) string {
	return strconv.Itoa(count) + " need your attention"
}

func documentsTabClass(tab, current string) string {
	if tab == current {
		return "documents-tab documents-tab--current"
	}
	return "documents-tab"
}

func documentsCountClass(tab string) string {
	if tab == documentsTabLinked {
		return "documents-tab__count"
	}
	return "documents-tab__count documents-tab__count--attention"
}

// localMoment writes t in Europe/Berlin for a card or row: "Today, 07:22",
// "Yesterday, 18:03", or the date for anything older ("Dec 1, 14:05", with the
// year when it is not now's). UTC appears only behind Technical details.
func localMoment(t, now time.Time) string {
	zone := domain.StudyLocation()
	local, today := t.In(zone), now.In(zone)
	clock := local.Format("15:04")
	ty, tm, td := today.Date()
	yesterday := time.Date(ty, tm, td-1, 0, 0, 0, 0, zone)
	switch {
	case sameLocalDate(local, today):
		return "Today, " + clock
	case sameLocalDate(local, yesterday):
		return "Yesterday, " + clock
	case local.Year() == ty:
		return local.Format("Jan 2, ") + clock
	}
	return local.Format("Jan 2, 2006, ") + clock
}

// localMomentOrNever is localMoment for an optional time, "Never" when the
// Device or library has not been heard from.
func localMomentOrNever(t *time.Time, now time.Time) string {
	if t == nil || t.IsZero() {
		return "Never"
	}
	return localMoment(*t, now)
}

// deviceCard is one KOReader Device or Calibre library as a card shows it.
type deviceCard struct {
	ID, DOMID, Name, Kind, Username string
	// Activity is what the card's last-contact row is called ("Last sync",
	// "Last push"); LastText is its local time or "Never".
	Activity, LastText string
	Sends              string
	AddedText          string
	LastUTC, AddedUTC  string
	Revoked            bool
	NeedsPluginUpdate  bool
	SetupHref          string
	RevokeAction       string
	RevokeSummary      string
	RevokeDescription  string
	Calibre            bool
}

const (
	deviceRevokeConfirmation  = "This stops the device syncing with Mouseion. Its credential no longer works, and it stays listed as revoked. Add a new device to sync again. This cannot be undone."
	calibreRevokeConfirmation = "This stops the library pushing books to Mouseion. Its credential no longer works, and it stays listed as revoked. Add a new Calibre library to push again. This cannot be undone."
)

func utcOrNever(t *time.Time) string {
	if t == nil || t.IsZero() {
		return "Never"
	}
	return completedAtLabel(t)
}

// deviceCards are the page's cards: every Device, then every Calibre library.
func (v DevicesView) deviceCards() []deviceCard {
	now := v.Now
	cards := make([]deviceCard, 0, len(v.Devices)+len(v.CalibreLibraries))
	for _, device := range v.Devices {
		created := device.CreatedAt
		cards = append(cards, deviceCard{
			ID: device.ID, DOMID: "device-" + device.ID, Name: device.Name, Kind: "KOReader e-reader", Username: device.Username,
			Activity: "Last sync", LastText: localMomentOrNever(device.LastSeenAt, now), Sends: "Reading position · reading time · lookups",
			AddedText: localShortDate(created), LastUTC: utcOrNever(device.LastSeenAt), AddedUTC: completedAtLabel(&created),
			Revoked: device.RevokedAt != nil, NeedsPluginUpdate: v.PluginUpdateDevices[device.ID] && device.RevokedAt == nil,
			SetupHref: "#koreader-plugin", RevokeAction: "/devices/" + device.ID + "/revoke",
			RevokeSummary: "Revoke access to " + device.Name, RevokeDescription: deviceRevokeConfirmation,
		})
	}
	for _, library := range v.CalibreLibraries {
		created := library.CreatedAt
		cards = append(cards, deviceCard{
			ID: library.ID, DOMID: "calibre-library-" + library.ID, Name: library.Name, Kind: "Calibre library", Username: library.Username,
			Activity: "Last push", LastText: localMomentOrNever(library.LastPushAt, now), Sends: "Books and their files",
			AddedText: localShortDate(created), LastUTC: utcOrNever(library.LastPushAt), AddedUTC: completedAtLabel(&created),
			Revoked: library.RevokedAt != nil, SetupHref: "#calibre-plugin", Calibre: true,
			RevokeAction:  "/devices/calibre-libraries/" + library.ID + "/revoke",
			RevokeSummary: "Revoke access to " + library.Name, RevokeDescription: calibreRevokeConfirmation,
		})
	}
	return cards
}

// localTitle is the tooltip of a relative age: the local date and time.
func localTitle(t time.Time) string { return localDateTime(t) }
