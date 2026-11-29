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

// maxLookupsBody caps a Lookup batch. A full batch of bounded Lookups
// (domain.MaxLookupsPerBatch) fits with its documents; nothing larger does.
const maxLookupsBody = 1 << 20

// LookupStore records the Lookups the KOReader plugin sends. It is separate from
// auth.DeviceStore: it holds the learner's lookup log, not credentials.
type LookupStore interface {
	// RecordLookups stores the batch's Lookups under the owner's Document
	// digests on behalf of the Device and counts the new and the duplicate ones.
	RecordLookups(ctx context.Context, ownerID, deviceID string, batch domain.LookupBatch, at time.Time) (domain.LookupReceipt, error)
}

// The refusal bodies for a bad batch use the kosync error envelope the rest of
// the Device surface answers with.
var (
	errLookupsInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid lookup batch."}
	errLookupsTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Lookup batch too large."}
)

type koreaderLookups struct {
	store LookupStore
	now   func() time.Time
}

// postLookups stores a batch of Lookups. A Lookup is a signal only: it is kept
// under its Document digest and changes nothing else.
func (k koreaderLookups) postLookups(w http.ResponseWriter, r *http.Request) {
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
		Lookups []struct {
			Digest        string `json:"digest"`
			Word          string `json:"word"`
			Selection     string `json:"selection"`
			ContextBefore string `json:"context_before"`
			ContextAfter  string `json:"context_after"`
			LookedUpAt    int64  `json:"looked_up_at"`
		} `json:"lookups"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxLookupsBody)).Decode(&wire); err != nil {
		if tooLarge, ok := errors.AsType[*http.MaxBytesError](err); ok && tooLarge != nil {
			writeDeviceJSON(w, http.StatusRequestEntityTooLarge, errLookupsTooLarge)
			return
		}
		writeDeviceJSON(w, http.StatusBadRequest, errLookupsInvalid)
		return
	}
	var batch domain.LookupBatch
	for _, d := range wire.Documents {
		batch.Documents = append(batch.Documents, domain.PluginDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors})
	}
	for _, l := range wire.Lookups {
		batch.Lookups = append(batch.Lookups, domain.Lookup{
			Digest: l.Digest, Word: l.Word, Selection: l.Selection,
			ContextBefore: l.ContextBefore, ContextAfter: l.ContextAfter, LookedUpAt: time.Unix(l.LookedUpAt, 0).UTC(),
		})
	}
	if err := batch.Validate(); err != nil {
		writeDeviceJSON(w, http.StatusBadRequest, errLookupsInvalid)
		return
	}
	receipt, err := k.store.RecordLookups(r.Context(), identity.OwnerID, identity.Device.ID, batch, k.now())
	if err != nil {
		log.Printf("koreader: record lookups: %v", err)
		writeDeviceJSON(w, http.StatusInternalServerError, errUnknown)
		return
	}
	writeDeviceJSON(w, http.StatusOK, struct {
		Accepted   int `json:"accepted"`
		Duplicates int `json:"duplicates"`
	}{receipt.Accepted, receipt.Duplicates})
}
