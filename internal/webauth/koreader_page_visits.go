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

// maxPageVisitsBody caps a Page visit batch. A full batch of bounded visits
// (domain.MaxPageVisitsPerBatch) fits with its documents; nothing larger does.
const maxPageVisitsBody = 1 << 20

// PageVisitStore records the Page visits the KOReader plugin sends from
// KOReader's statistics. It is separate from auth.DeviceStore: it holds the
// learner's reading statistics, not credentials.
type PageVisitStore interface {
	// RecordPageVisits stores the batch's Page visits under the owner's Document
	// digests on behalf of the Device and counts the new and the duplicate ones.
	RecordPageVisits(ctx context.Context, ownerID, deviceID string, batch domain.PageVisitBatch, at time.Time) (domain.PageVisitReceipt, error)
}

var (
	errPageVisitsInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid page visit batch."}
	errPageVisitsTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Page visit batch too large."}
)

type koreaderPageVisits struct {
	store PageVisitStore
	now   func() time.Time
}

// postPageVisits stores a batch of Page visits. Statistics are a signal only:
// they are kept under their Document digest and change nothing else.
func (k koreaderPageVisits) postPageVisits(w http.ResponseWriter, r *http.Request) {
	identity, ok := DeviceFromContext(r.Context())
	if !ok {
		writeDeviceJSON(w, http.StatusUnauthorized, errUnauthorized)
		return
	}
	var wire struct {
		Documents []struct {
			Digest   string `json:"digest"`
			Title    string `json:"title"`
			Authors  string `json:"authors"`
			Language string `json:"language"`
			Pages    int    `json:"pages"`
		} `json:"documents"`
		Visits []struct {
			Digest     string `json:"digest"`
			Page       int    `json:"page"`
			TotalPages int    `json:"total_pages"`
			Start      int64  `json:"start"`
			Duration   int    `json:"duration"`
		} `json:"visits"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxPageVisitsBody)).Decode(&wire); err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok && tooLarge != nil {
			writeDeviceJSON(w, http.StatusRequestEntityTooLarge, errPageVisitsTooLarge)
			return
		}
		writeDeviceJSON(w, http.StatusBadRequest, errPageVisitsInvalid)
		return
	}
	var batch domain.PageVisitBatch
	for _, d := range wire.Documents {
		batch.Documents = append(batch.Documents, domain.PageVisitDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors, Language: d.Language, Pages: d.Pages})
	}
	for _, v := range wire.Visits {
		batch.Visits = append(batch.Visits, domain.PageVisit{Digest: v.Digest, Page: v.Page, TotalPages: v.TotalPages, Start: time.Unix(v.Start, 0).UTC(), Duration: v.Duration})
	}
	if err := batch.Validate(); err != nil {
		writeDeviceJSON(w, http.StatusBadRequest, errPageVisitsInvalid)
		return
	}
	receipt, err := k.store.RecordPageVisits(r.Context(), identity.OwnerID, identity.Device.ID, batch, k.now())
	if err != nil {
		log.Printf("koreader: record page visits: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Accepted   int `json:"accepted"`
		Duplicates int `json:"duplicates"`
	}{receipt.Accepted, receipt.Duplicates})
}
