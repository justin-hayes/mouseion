package webauth

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"time"

	"github.com/justin-hayes/mouseion/internal/domain"
)

// maxBookStatusesBody caps a Book status batch. A full batch of bounded reports
// (domain.MaxBookStatusesPerBatch) fits with its documents; nothing larger does.
const maxBookStatusesBody = 1 << 20

// BookStatusStore records the Book statuses the KOReader plugin sends from
// KOReader's sidecars. It is separate from auth.DeviceStore: it holds the
// learner's reading record, not credentials.
type BookStatusStore interface {
	// RecordBookStatuses stores the batch's Book status reports under the
	// owner's Document digests on behalf of the Device and counts the new and
	// the duplicate ones.
	RecordBookStatuses(ctx context.Context, ownerID, deviceID string, batch domain.BookStatusBatch, at time.Time) (domain.BookStatusReceipt, error)
}

var (
	errBookStatusesInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid book status batch."}
	errBookStatusesTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Book status batch too large."}
)

type koreaderBookStatuses struct {
	store BookStatusStore
	now   func() time.Time
}

// postBookStatuses stores a batch of Book status reports. A report is a signal
// only: it is kept under its Document digest and changes nothing else.
func (k koreaderBookStatuses) postBookStatuses(w http.ResponseWriter, r *http.Request) {
	identity, ok := DeviceFromContext(r.Context())
	if !ok {
		writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		return
	}
	var wire struct {
		Documents []struct {
			Digest  string `json:"digest"`
			Title   string `json:"title"`
			Authors string `json:"authors"`
		} `json:"documents"`
		Statuses []struct {
			Digest     string `json:"digest"`
			Status     string `json:"status"`
			StatusDate string `json:"status_date"`
			ObservedAt int64  `json:"observed_at"`
			Backfill   bool   `json:"backfill"`
		} `json:"statuses"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBookStatusesBody)).Decode(&wire); err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok && tooLarge != nil {
			writeDeviceJSON(w, http.StatusRequestEntityTooLarge, errBookStatusesTooLarge)
			return
		}
		writeDeviceJSON(w, http.StatusBadRequest, errBookStatusesInvalid)
		return
	}
	var batch domain.BookStatusBatch
	for _, d := range wire.Documents {
		batch.Documents = append(batch.Documents, domain.BookStatusDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors})
	}
	for _, s := range wire.Statuses {
		batch.Statuses = append(batch.Statuses, domain.BookStatusReport{
			Digest: s.Digest, Status: domain.BookStatus(s.Status), StatusDate: s.StatusDate,
			ObservedAt: time.Unix(s.ObservedAt, 0).UTC(), Backfill: s.Backfill,
		})
	}
	now := k.now()
	if err := batch.Validate(now); err != nil {
		writeDeviceJSON(w, http.StatusBadRequest, errBookStatusesInvalid)
		return
	}
	receipt, err := k.store.RecordBookStatuses(r.Context(), identity.OwnerID, identity.Device.ID, batch, now)
	if err != nil {
		log.Printf("koreader: record book statuses: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Accepted   int `json:"accepted"`
		Duplicates int `json:"duplicates"`
	}{receipt.Accepted, receipt.Duplicates})
}
