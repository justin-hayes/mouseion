package webapp

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// BookOldCopyDevicesStore reads the Devices whose latest report linked to a Book
// came after its current Library file became current, under a Document digest
// the Book's current content revision does not accept. A nil store leaves Book
// detail without the notice.
type BookOldCopyDevicesStore interface {
	BookOldCopyDevices(ctx context.Context, owner, bookID string) (domain.BookOldCopyDevices, error)
}

// bookOldCopyDevicesView is the Devices Book detail names as reading an older
// copy of the Book, with the last report time and unplaced Read span count of
// each.
type bookOldCopyDevicesView struct {
	Devices []bookOldCopyDeviceLine
	// Failed is set when the Devices could not be read, so the notice says so
	// instead of the whole Book page failing.
	Failed bool
}

// bookOldCopyDeviceLine is one Device reading an older copy of the Book.
type bookOldCopyDeviceLine struct {
	Name         string
	LastReportAt time.Time
	ReadSpans    int
}

// loadBookOldCopyDevices reads the Devices reading an older copy of the Book. It
// is empty when the store is absent or no Device is out of date, so the notice
// shows nothing. A failed read is logged and marks the view Failed: the notice
// is a signal, and the Book page still serves.
func (h *Handler) loadBookOldCopyDevices(r *http.Request, owner, bookID string) bookOldCopyDevicesView {
	if h.services.Store.OldCopyDevices == nil {
		return bookOldCopyDevicesView{}
	}
	devices, err := h.services.Store.OldCopyDevices.BookOldCopyDevices(r.Context(), owner, bookID)
	if err != nil {
		log.Printf("mouseion: read Devices reading an older copy of Book %s: %v", bookID, err)
		return bookOldCopyDevicesView{Failed: true}
	}
	view := bookOldCopyDevicesView{}
	for _, device := range devices.Devices {
		view.Devices = append(view.Devices, bookOldCopyDeviceLine{
			Name: device.Name, LastReportAt: device.LastReportAt, ReadSpans: device.AnotherFileReadSpans,
		})
	}
	return view
}

// oldCopyReadSpansLabel is how the notice counts a Device's Read spans, with
// the singular for one.
func oldCopyReadSpansLabel(count int) string {
	if count == 1 {
		return "1 Read span"
	}
	return fmt.Sprintf("%d Read spans", count)
}
