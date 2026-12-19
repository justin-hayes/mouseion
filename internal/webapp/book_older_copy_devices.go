package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookOlderCopyDevicesStore reads the Devices reading an older copy of a Book.
// A nil store leaves Book detail without the notice.
type BookOlderCopyDevicesStore interface {
	// BookOlderCopyDevices is the owner's Devices whose latest report linked
	// to the Book came after its current pushed Library file became current,
	// under a Document digest the current content revision does not accept,
	// newest report first.
	BookOlderCopyDevices(ctx context.Context, owner, bookID string) ([]domain.OlderCopyDevice, error)
}

// bookOlderCopyDevicesView is the Devices Book detail names as reading an
// older copy of the Book, with the last report time and unplaced Read span
// count of each.
type bookOlderCopyDevicesView struct {
	Devices []bookOlderCopyDeviceLine
	// Failed is set when the Devices could not be read, so the notice says so
	// instead of the whole Book page failing.
	Failed bool
}

// bookOlderCopyDeviceLine is one Device reading an older copy of the Book.
type bookOlderCopyDeviceLine struct {
	DeviceID          string
	DeviceName        string
	LastReportAt      time.Time
	UnplacedReadSpans int
}

// loadBookOlderCopyDevices reads the Devices reading an older copy of the Book.
// It is empty when the store is absent or no Device is out of date, so the
// notice shows nothing. A failed read is logged and marks the view Failed: the
// notice is a signal, and the Book page still serves.
func (h *Handler) loadBookOlderCopyDevices(r *http.Request, owner, bookID string) bookOlderCopyDevicesView {
	if h.services.Store.OlderCopyDevices == nil {
		return bookOlderCopyDevicesView{}
	}
	devices, err := h.services.Store.OlderCopyDevices.BookOlderCopyDevices(r.Context(), owner, bookID)
	if err != nil {
		log.Printf("mouseion: read Devices reading an older copy of Book %s: %v", bookID, err)
		return bookOlderCopyDevicesView{Failed: true}
	}
	view := bookOlderCopyDevicesView{}
	for _, device := range devices {
		view.Devices = append(view.Devices, bookOlderCopyDeviceLine{
			DeviceID: device.DeviceID, DeviceName: device.DeviceName,
			LastReportAt: device.LastReportAt, UnplacedReadSpans: device.UnplacedReadSpans,
		})
	}
	return view
}

// olderCopyDeviceCountingSuffix is the parenthetical after a Device's "isn't
// counting", empty when no Read span from that copy is unplaced.
func olderCopyDeviceCountingSuffix(unplaced int) string {
	if unplaced <= 0 {
		return ""
	}
	return " (" + readingStretchCount(unplaced) + ")"
}

// readingStretchCount names how many reading stretches the notice counts, with
// the singular for one.
func readingStretchCount(count int) string {
	if count == 1 {
		return "1 reading stretch"
	}
	return fmt.Sprintf("%d reading stretches", count)
}
