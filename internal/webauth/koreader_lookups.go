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

// LookupResolver queues the resolution of Lookups once they are stored. Queueing
// is a cheap insert: the resolution itself runs in a River job, never in the
// plugin's request.
type LookupResolver interface {
	// EnqueueLookupResolution queues the resolution of the Books the owner's
	// Document digests are linked to.
	EnqueueLookupResolution(ctx context.Context, owner string, digests []string) error
}

// The refusal bodies for a bad batch use the kosync error envelope the rest of
// the Device surface answers with.
var (
	errLookupsInvalid  = deviceError{Code: domain.KosyncInvalidFields, Message: "Invalid lookup batch."}
	errLookupsTooLarge = deviceError{Code: domain.KosyncInvalidFields, Message: "Lookup batch too large."}
)

type koreaderLookups struct {
	store    LookupStore
	resolver LookupResolver
	now      func() time.Time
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
		batch.Documents = append(batch.Documents, domain.LookupDocument{Digest: d.Digest, Title: d.Title, Authors: d.Authors})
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
	k.queueResolution(r.Context(), identity.OwnerID, batch)
	writeDeviceJSON(w, http.StatusOK, struct {
		Accepted   int `json:"accepted"`
		Duplicates int `json:"duplicates"`
	}{receipt.Accepted, receipt.Duplicates})
}

// queueResolution queues the resolution of the Books the batch's digests are
// linked to. A failure is logged and does not fail the request: the Lookups are
// stored, and the next start queues what is missing.
func (k koreaderLookups) queueResolution(ctx context.Context, owner string, batch domain.LookupBatch) {
	if k.resolver == nil || (len(batch.Lookups) == 0 && len(batch.Documents) == 0) {
		return
	}
	seen := map[string]bool{}
	var digests []string
	// A batch's documents may link a digest whose earlier Lookups were waiting.
	add := func(digest string) {
		if !seen[digest] {
			seen[digest] = true
			digests = append(digests, digest)
		}
	}
	for _, l := range batch.Lookups {
		add(l.Digest)
	}
	for _, d := range batch.Documents {
		add(d.Digest)
	}
	if err := k.resolver.EnqueueLookupResolution(ctx, owner, digests); err != nil {
		log.Printf("koreader: queue Lookup resolution: %v", err)
	}
}
