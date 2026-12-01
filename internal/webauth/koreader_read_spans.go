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

// maxReadSpansBody caps a Read span batch. A full batch of bounded spans
// (domain.MaxReadSpansPerBatch) fits with its documents; nothing larger does.
const maxReadSpansBody = 1 << 20

// ReadSpanStore records the Read spans the KOReader plugin sends from what the
// screen showed. It is separate from auth.DeviceStore: it holds the learner's
// reading record, not credentials.
type ReadSpanStore interface {
	// RecordReadSpans stores the batch's Read spans under the owner's Document
	// digests on behalf of the Device and counts the new and the duplicate ones.
	RecordReadSpans(ctx context.Context, ownerID, deviceID string, batch domain.ReadSpanBatch, at time.Time) (domain.ReadSpanReceipt, error)
}

var (
	errReadSpansInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid read span batch."}
	errReadSpansTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Read span batch too large."}
)

type koreaderReadSpans struct {
	store ReadSpanStore
	now   func() time.Time
}

// postReadSpans stores a batch of Read spans. A span is a signal only: it is
// kept under its Document digest and changes nothing else.
func (k koreaderReadSpans) postReadSpans(w http.ResponseWriter, r *http.Request) {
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
		Spans []struct {
			Digest        string `json:"digest"`
			StartXPointer string `json:"start_xpointer"`
			EndXPointer   string `json:"end_xpointer"`
			Start         int64  `json:"start"`
			Duration      int    `json:"duration"`
		} `json:"spans"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxReadSpansBody)).Decode(&wire); err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok && tooLarge != nil {
			writeDeviceJSON(w, http.StatusRequestEntityTooLarge, errReadSpansTooLarge)
			return
		}
		writeDeviceJSON(w, http.StatusBadRequest, errReadSpansInvalid)
		return
	}
	var batch domain.ReadSpanBatch
	for _, d := range wire.Documents {
		batch.Documents = append(batch.Documents, domain.ReadSpanDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors})
	}
	for _, s := range wire.Spans {
		batch.Spans = append(batch.Spans, domain.ReadSpan{
			Digest: s.Digest, StartXPointer: s.StartXPointer, EndXPointer: s.EndXPointer,
			Start: time.Unix(s.Start, 0).UTC(), Duration: s.Duration,
		})
	}
	now := k.now()
	if err := batch.Validate(now); err != nil {
		writeDeviceJSON(w, http.StatusBadRequest, errReadSpansInvalid)
		return
	}
	receipt, err := k.store.RecordReadSpans(r.Context(), identity.OwnerID, identity.Device.ID, batch, now)
	if err != nil {
		log.Printf("koreader: record read spans: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Accepted   int `json:"accepted"`
		Duplicates int `json:"duplicates"`
	}{receipt.Accepted, receipt.Duplicates})
}
